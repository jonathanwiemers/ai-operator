package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/cache/informertest"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// The command that runs is agent text: only a user who may see the transcript
// gets it, and only in the task's health.
func TestTaskActivityNeedsTheTranscriptPermission(t *testing.T) {
	env := newTestEnv(t, oidcConfig(
		Rule{Roles: []string{"shop-devs"}, Projects: []string{"team-a/*"}},
		Rule{Roles: []string{"shop-leads"}, Projects: []string{"team-a/*"}, Transcript: true},
	))
	since := metav1.NewTime(time.Date(2026, 11, 12, 18, 51, 54, 0, time.UTC))
	set := func(a *aiv1.RunActivity) {
		t.Helper()
		var task aiv1.AgentTask
		if err := env.reader.Get(context.Background(), client.ObjectKey{Namespace: "team-a", Name: "shop-42-add-paypal"}, &task); err != nil {
			t.Fatal(err)
		}
		task.Status.Run.CurrentStep, task.Status.Run.Activity = "", a
		if a.InTool() {
			apimeta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue,
				Reason: aiv1.StallReasonOverdue, Message: a.OverdueMessage(since.Add(16 * time.Minute))})
		} else {
			task.Status.Conditions = nil
		}
		if err := env.reader.Update(context.Background(), &task); err != nil {
			t.Fatal(err)
		}
	}
	// health is the task's health; no answer carries the command elsewhere.
	health := func() json.RawMessage {
		t.Helper()
		var out json.RawMessage
		for _, url := range []string{"/api/v1/projects/team-a/shop", "/api/v1/projects/team-a/shop/milestones/3", shopTask} {
			var answer map[string]json.RawMessage
			if code := env.get(t, url, &answer); code != http.StatusOK {
				t.Fatalf("%s: status %d", url, code)
			}
			out = answer["health"]
			delete(answer, "health")
			rest, _ := json.Marshal(answer)
			if strings.Contains(string(rest), "web-check") || strings.Contains(string(rest), `"tool"`) {
				t.Errorf("%s has the command:\n%s", url, rest)
			}
			if !strings.Contains(string(rest), "shop-42-add-paypal") {
				t.Errorf("%s has no task", url)
			}
		}
		return out
	}
	login := func(role string) {
		env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
		env.idp.info = map[string]any{"urn:zitadel:iam:org:project:roles": map[string]any{role: map[string]any{}}}
		env.login(t, "/")
	}

	const stall = `"stalled":true,"stalledReason":"Overdue","stalledMessage":"one command for 16m (limit 10m)"`
	set(&aiv1.RunActivity{Tool: "Bash", Input: "make web-check", Since: &since, TimeoutSeconds: 600})
	login("shop-devs")
	sameJSON(t, health(), `{`+stall+`,"activity":{"since":"2026-11-12T18:51:54Z","timeoutSeconds":600}}`)
	login("shop-leads")
	sameJSON(t, health(), `{`+stall+`,"activity":{"since":"2026-11-12T18:51:54Z","timeoutSeconds":600,"tool":"Bash","command":"make web-check"}}`)

	set(&aiv1.RunActivity{SampledAt: &since})
	sameJSON(t, health(), `{"activity":{"thinking":true}}`)
	set(nil) // an older agent image
	sameJSON(t, health(), `{}`)
}

// An update of nothing but the activity, or the jobs, is an event of its own kind; every
// other update of a task stays one of kind task.
func TestActivityEvents(t *testing.T) {
	scheme := newTestEnv(t, &Config{Auth: AuthConfig{Mode: AuthNone}}).reader.Scheme()
	informers := &informertest.FakeInformers{Scheme: scheme}
	hub := NewHub()
	if err := Watch(context.Background(), informers, hub, false, false, false); err != nil {
		t.Fatal(err)
	}
	inf, err := informers.FakeInformerFor(context.Background(), &aiv1.AgentTask{})
	if err != nil {
		t.Fatal(err)
	}
	events, cancel := hub.Subscribe(func(Event) bool { return true })
	defer cancel()
	now := metav1.Now()
	was := &aiv1.AgentTask{Namespace: "team-a", Name: "x", ResourceVersion: "1", Spec: aiv1.AgentTaskSpec{ProjectRef: "shop"}}
	was.Status.Run.Activity = &aiv1.RunActivity{SampledAt: &now}
	was.Status.CI = &aiv1.CIStatus{SHA: "a", State: aiv1.CIStateRunning, PipelineID: 7, Companions: []aiv1.CompanionCI{{Project: "g/c", PipelineID: 8}}}
	was.Status.Autopilot = &aiv1.AutopilotStatus{Releases: []aiv1.ReleaseRecord{{ID: 1, PipelineID: 9}}}
	jobs := &aiv1.CIJobs{PipelineID: 7, Running: 1}
	for name, tc := range map[string]struct {
		change func(*aiv1.AgentTask)
		want   string
	}{
		"activity":           {func(t *aiv1.AgentTask) { t.Status.Run.Activity = &aiv1.RunActivity{Tool: "Bash", Since: &now} }, EventActivity},
		"activity ended":     {func(t *aiv1.AgentTask) { t.Status.Run.Activity = nil }, EventActivity},
		"activity and step":  {func(t *aiv1.AgentTask) { t.Status.Run.Activity, t.Status.Run.CurrentStep = nil, "5 push" }, "task"},
		"step":               {func(t *aiv1.AgentTask) { t.Status.Run.CurrentStep = "5 push" }, "task"},
		"activity and spec":  {func(t *aiv1.AgentTask) { t.Status.Run.Activity, t.Spec.Suspend = nil, true }, "task"},
		"activity and label": {func(t *aiv1.AgentTask) { t.Status.Run.Activity, t.Labels = nil, map[string]string{"a": "b"} }, "task"},
		"jobs":               {func(t *aiv1.AgentTask) { t.Status.CI.Jobs = jobs }, EventCI},
		"companion jobs":     {func(t *aiv1.AgentTask) { t.Status.CI.Companions[0].Jobs = jobs }, EventCI},
		"release jobs":       {func(t *aiv1.AgentTask) { t.Status.Autopilot.Releases[0].Jobs = jobs }, EventCI},
		"jobs and activity":  {func(t *aiv1.AgentTask) { t.Status.CI.Jobs, t.Status.Run.Activity = jobs, nil }, EventActivity},
		"jobs and CI state":  {func(t *aiv1.AgentTask) { t.Status.CI.Jobs, t.Status.CI.State = jobs, aiv1.CIStateFailed }, "task"},
		"jobs and step":      {func(t *aiv1.AgentTask) { t.Status.CI.Jobs, t.Status.Run.CurrentStep = jobs, "5 push" }, "task"},
		"release state":      {func(t *aiv1.AgentTask) { t.Status.Autopilot.Releases[0].State = aiv1.ReleaseFailed }, "task"},
		"resync":             {func(*aiv1.AgentTask) {}, "task"},
	} {
		next := was.DeepCopy()
		next.ResourceVersion = "2"
		next.ManagedFields = []metav1.ManagedFieldsEntry{{Manager: "runner"}}
		tc.change(next)
		inf.Update(was, next)
		if e := <-events; e != (Event{Kind: tc.want, Namespace: "team-a", Name: "x", Project: "shop"}) {
			t.Errorf("%s: %+v, want kind %s", name, e, tc.want)
		}
	}
	if was.ResourceVersion != "1" || was.Status.Run.Activity == nil || was.Status.CI.Companions[0].Project != "g/c" {
		t.Error("the cache's object was changed")
	}
}

// Many activities and changes of jobs never cost a subscriber another event.
func TestActivityEventsLeaveRoom(t *testing.T) {
	hub := NewHub()
	events, cancel := hub.Subscribe(func(Event) bool { return true })
	defer cancel()
	for range 100 {
		hub.Publish(Event{Kind: EventActivity})
		hub.Publish(Event{Kind: EventCI})
	}
	hub.Publish(Event{Kind: "task"})
	n := len(events)
	for range n - 1 {
		if e := <-events; e.Kind != EventActivity && e.Kind != EventCI {
			t.Fatalf("event %+v", e)
		}
	}
	if e := <-events; e.Kind != "task" {
		t.Fatalf("the task's event is missing: %+v", e)
	}
}

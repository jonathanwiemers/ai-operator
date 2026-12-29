package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// raw fetches path as JSON text.
func raw(t *testing.T, env *testEnv, path string) json.RawMessage {
	t.Helper()
	var out json.RawMessage
	if code := env.get(t, path, &out); code != http.StatusOK {
		t.Fatalf("%s: status %d", path, code)
	}
	return out
}

// TestProjectStateEverywhere: the project list, the project, its milestone and
// its task answer with the same state (Acceptance 8), the count is the
// Inbox's, and no answer has the command.
func TestProjectStateEverywhere(t *testing.T) {
	env := milestonesEnv(t)
	ago := func(n int) *metav1.Time {
		return &metav1.Time{Time: time.Now().Add(-time.Duration(n) * time.Minute).Truncate(time.Second)}
	}
	command := ago(12)
	update[aiv1.AgentTask](t, env, "shop-42-add-paypal", func(x *aiv1.AgentTask) {
		x.Status.Run.ActiveRunRequest, x.Status.Run.LastActivityTime, x.Status.Run.Interruptions = x.Spec.RunRequest, ago(60), 2
		x.Status.Run.Activity = &aiv1.RunActivity{Tool: "Bash", Input: "make web-check", Since: command, ProgressAt: ago(1)}
	})
	update[aiv1.AgentTask](t, env, "shop-spec-m5", func(x *aiv1.AgentTask) { x.Status.Autopilot.PausedAt = ago(30) })
	// states checks all answers against the list's and returns that.
	states := func() ProjectState {
		t.Helper()
		var list []ProjectSummary
		all := raw(t, env, "/api/v1/projects")
		if err := json.Unmarshal(all, &list); err != nil || len(list) != 1 {
			t.Fatalf("%d projects, %v", len(list), err)
		}
		want, _ := json.Marshal(list[0].State)
		answers := []json.RawMessage{all, raw(t, env, "/api/v1/overview")}
		for path, field := range map[string]string{"": "state", "/milestones/3": "projectState", "/milestones/4": "projectState", "/tasks/shop-42-add-paypal": "state"} {
			body := raw(t, env, "/api/v1/projects/team-a/shop"+path)
			answers = append(answers, body)
			var fields map[string]json.RawMessage
			_ = json.Unmarshal(body, &fields)
			if p := fields["project"]; path != "" && field == "state" {
				fields = nil
				_ = json.Unmarshal(p, &fields)
			}
			sameJSON(t, fields[field], string(want))
		}
		for _, a := range answers {
			if strings.Contains(string(a), "web-check") || strings.Contains(string(a), `"tool"`) {
				t.Errorf("an answer has the command:\n%s", a)
			}
		}
		return list[0].State
	}

	var inbox InboxResponse
	env.get(t, "/api/v1/inbox", &inbox)
	if len(inbox.Items) == 0 {
		t.Fatal("the paused %5 is no Inbox item")
	}
	s := states()
	if s.State != ProjectNeedsYou || s.Needs == nil || s.Needs.Count != len(inbox.Items) || s.Run == nil || s.Run.State != RunSlow {
		t.Errorf("state = %+v, the Inbox has %d", s, len(inbox.Items))
	}

	// Nothing waits for an owner any more: the 12 minute command shows.
	update[aiv1.AgentTask](t, env, "shop-spec-m5", func(x *aiv1.AgentTask) { x.Status.Autopilot = nil })
	if s = states(); s.State != ProjectSlow || s.Run.IssueIID != 42 || !s.Run.Since.Equal(command.Time) {
		t.Errorf("state = %+v, run %+v", s, s.Run)
	}

	// The running issues: the project's, and only the milestone's own.
	for path, want := range map[string][]int64{"": {42}, "/milestones/3": {42}, "/milestones/4": {}} {
		var v struct{ Working []WorkingNow }
		env.get(t, "/api/v1/projects/team-a/shop"+path, &v)
		got := []int64{}
		for _, w := range v.Working {
			got = append(got, w.IssueIID)
			if w.RunState != RunSlow || w.Restarts != 2 || w.CommandSince == nil || w.ProgressAt == nil || w.Since == nil || w.Task == "" {
				t.Errorf("%q: %+v", path, w)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: running %v, want %v", path, got, want)
		}
	}
}

// TestProjectsWithoutDatabase: the list answers while a query of the history
// database would panic: the store has no pool.
func TestProjectsWithoutDatabase(t *testing.T) {
	env := milestonesEnv(t)
	st := &store.Store{}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("the store answers: this test proves nothing")
			}
		}()
		_, _ = st.SpendSince(context.Background(), []store.ProjectKey{{Namespace: "team-a", Name: "shop"}}, time.Now())
	}()
	env.server.SetResearchStore(st)
	raw(t, env, "/api/v1/projects")
}

// TestStateNeeds: the count per project, with the item that waits longest.
func TestStateNeeds(t *testing.T) {
	item := func(project string, iid int64, at *time.Time) InboxItem {
		return InboxItem{Namespace: "team-a", Project: project, IssueIID: iid, At: at}
	}
	early, late := minutesAgo(90).Time, minutesAgo(5).Time
	got := stateNeeds([]InboxItem{item("shop", 1, nil), item("shop", 2, &late), item("shop", 3, &early), item("cart", 4, nil)})
	sameJSON(t, got, `{"team-a/shop":{"count":3,"issueIID":3,"since":`+atJSON(90)+`},"team-a/cart":{"count":1,"issueIID":4}}`)
}

// TestTasksByProject: every task is in its project's group, none is lost.
func TestTasksByProject(t *testing.T) {
	var tasks []aiv1.AgentTask
	for i, p := range []string{"b", "a", "b", "c", "a", "a", "c", "b"} {
		tasks = append(tasks, aiv1.AgentTask{Namespace: "team-a", Name: p + string(rune('0'+i)), Spec: aiv1.AgentTaskSpec{ProjectRef: p}})
	}
	got := map[string][]string{}
	for k, ts := range tasksByProject(tasks) {
		for i := range ts {
			got[k.Name] = append(got[k.Name], ts[i].Name)
		}
		slices.Sort(got[k.Name])
	}
	sameJSON(t, got, `{"a":["a1","a4","a5"],"b":["b0","b2","b7"],"c":["c3","c6"]}`)
}

package ui

import (
	"strconv"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestInboxEscalation(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	paused := metav1.NewTime(now.Add(-3 * time.Hour))
	sent := metav1.NewTime(now.Add(-time.Hour))
	ap := &aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "orbit"}}
	projects := map[string]*aiv1.AgentProject{"agents/orbit": ap}
	task := func(f func(a *aiv1.AutopilotStatus)) []aiv1.AgentTask {
		a := &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseStuck, PausedAt: &paused,
			TrackingIssueIID: 40,
			Items: []aiv1.AutopilotItem{
				{IID: 912, State: aiv1.AutopilotItemActive, Hold: &aiv1.ItemHold{Kind: aiv1.PauseCIRed, Reason: "CI red"}},
				{IID: 913, State: aiv1.AutopilotItemMerged},
			},
			Escalation: &aiv1.AutopilotEscalation{At: sent, PausedAt: paused, Heads: "abc",
				NoteURL: "https://gitlab.example/g/orbit/-/issues/40#note_9"}}
		if f != nil {
			f(a)
		}
		return []aiv1.AgentTask{{ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "spec"},
			Spec:   aiv1.AgentTaskSpec{ProjectRef: "orbit", Type: aiv1.TaskTypeSpec, Milestone: &aiv1.MilestoneRef{IID: 5, Title: "Poker"}},
			Status: aiv1.AgentTaskStatus{Autopilot: a}}}
	}
	escalations := func(tasks []aiv1.AgentTask) []InboxItem {
		var out []InboxItem
		for _, it := range inboxOf(projects, tasks, now) {
			if it.Kind == "escalation" {
				out = append(out, it)
			}
		}
		return out
	}

	got := escalations(task(nil))
	if len(got) != 1 {
		t.Fatalf("want one escalation item: %+v", got)
	}
	it := got[0]
	if it.Title != "Poker" || it.Reason != "No pilot interventions left: #912 ciRed" || it.MilestoneIID != 5 || it.IssueIID != 0 ||
		it.At == nil || !it.At.Equal(sent.Time) || it.URL != "https://gitlab.example/g/orbit/-/issues/40#note_9" ||
		it.Notify != "problem" {
		t.Errorf("escalation item: %+v", it)
	}
	if want := "agents/orbit/escalation/5/" + strconv.FormatInt(sent.Unix(), 10); it.Key != want {
		t.Errorf("key %q, want %q", it.Key, want)
	}
	// The same escalation on a later poll keeps its key; a new one does not.
	if again := escalations(task(nil)); len(again) != 1 || again[0].Key != it.Key {
		t.Errorf("a later poll changed the key: %+v", again)
	}
	resent := escalations(task(func(a *aiv1.AutopilotStatus) { a.Escalation.At = metav1.NewTime(now) }))
	if len(resent) != 1 || resent[0].Key == it.Key {
		t.Errorf("a new escalation keeps the key %q: %+v", it.Key, resent)
	}

	for name, f := range map[string]func(a *aiv1.AutopilotStatus){
		"not escalated":    func(a *aiv1.AutopilotStatus) { a.Escalation = nil },
		"running":          func(a *aiv1.AutopilotStatus) { a.Phase, a.PauseKind, a.PausedAt = aiv1.AutopilotRunning, "", nil },
		"paused otherwise": func(a *aiv1.AutopilotStatus) { a.PauseKind = aiv1.PauseOwner },
		"an older pause": func(a *aiv1.AutopilotStatus) {
			later := metav1.NewTime(now.Add(-time.Minute))
			a.PausedAt = &later
		},
	} {
		if got := escalations(task(f)); len(got) != 0 {
			t.Errorf("%s: want no escalation item: %+v", name, got)
		}
	}
}

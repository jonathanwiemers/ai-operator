package controller

import (
	"slices"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

func (e *projectEnv) waitsFor(iid int64) []int64 {
	e.t.Helper()
	for _, it := range e.autopilot().Items {
		if it.IID == iid {
			return it.WaitsFor
		}
	}
	return nil
}

// newWaitEnv is the stuck milestone, in which an owner lets #2 start without
// the skipped #1, but only after #20, an issue outside the milestone.
func newWaitEnv(t *testing.T, free bool) *projectEnv {
	t.Helper()
	e := newStuckEnv(t)
	e.gl.FreeTier = free
	e.gl.AddIssue(20, "Agent image lacks Rust")
	e.assessFor(0, "event/pause",
		aiv1.PromptOption{Label: "Wait for #20", Recommended: true, Actions: []aiv1.PilotAction{{Tool: "startAnyway", IssueIID: 2}, {Tool: "waitFor", IssueIID: 2, On: 20}}},
		aiv1.PromptOption{Label: "Do nothing"})
	e.reconcile()
	e.reconcile()
	if e.waitsFor(2) != nil || len(e.gl.Links) != 0 {
		t.Fatalf("nothing runs before an owner's answer: %+v", e.autopilot())
	}
	e.choose("Q1", "A", alice)
	e.reconcile()
	e.reconcile()
	e.reconcile()
	if ap := e.autopilot(); !slices.Equal(e.waitsFor(2), []int64{20}) || e.itemState(2) != aiv1.AutopilotItemPending || ap.Phase != aiv1.AutopilotRunning {
		t.Fatalf("#2 waits for #20, and nobody is asked about it again: %+v", ap)
	}
	return e
}

func TestWaitForEndsWhenTheIssueIsClosed(t *testing.T) {
	for free, link := range map[bool]string{true: gitlab.LinkRelatesTo, false: gitlab.LinkIsBlockedBy} {
		e := newWaitEnv(t, free)
		if l := e.gl.Links; len(l) != 1 || l[0].From != 2 || l[0].To != 20 || l[0].Type != link {
			t.Errorf("free %t: GitLab shows the wait: %+v", free, l)
		}
		if c := trackingComments(e); !strings.Contains(c, "⏳ #2 starts only once #20 is closed (@alice via the pilot).") {
			t.Errorf("the tracking issue says so:\n%s", c)
		}
		e.gl.Issues[20].State = "closed"
		e.reconcile()
		if e.itemState(2) != aiv1.AutopilotItemActive || e.waitsFor(2) != nil {
			t.Errorf("free %t: #2 starts: %+v", free, e.autopilot())
		}
	}
}

func TestStartAnywayEndsAChosenWait(t *testing.T) {
	e := newWaitEnv(t, false)
	e.gl.AddNote(e.tracking(), alice, "/agent startAnyway #2")
	e.reconcile()
	e.reconcile()
	if e.itemState(2) != aiv1.AutopilotItemActive || len(e.gl.Links) != 0 {
		t.Fatalf("#2 starts, and no link is left to hold it back: %+v, %+v", e.autopilot(), e.gl.Links)
	}
	if c := trackingComments(e); !strings.Contains(c, "▶️ #2 no longer waits for #20") {
		t.Fatalf("the tracking issue says so:\n%s", c)
	}
}

// An issue of another autopilot milestone waits for that one's turn, which may
// come only after this one: it is refused, and one that moves there later
// pauses the queue, so the owners hear of it.
func TestWaitForAnIssueOfAnotherMilestone(t *testing.T) {
	e := newWaitEnv(t, true)
	other := e.task(specTaskName).DeepCopy()
	other.ObjectMeta = metav1.ObjectMeta{Namespace: other.Namespace, Name: "shop-m9-later", Labels: other.Labels}
	other.Spec.Milestone = &aiv1.MilestoneRef{ID: 900, IID: 9, Title: "Later"}
	if err := e.c.Create(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	e.gl.AddIssue(21, "Of the later milestone").Milestone = &gitlab.Milestone{ID: 900, IID: 9, Title: "Later"}
	if err := e.r.checkWaitedFor(t.Context(), e.gl, aiv1.AgentProjectSpec{}, e.task(specTaskName), 21); err == nil || !strings.Contains(err.Error(), "#21 is in milestone %9") {
		t.Errorf("refused: %v", err)
	}
	e.gl.Issues[20].Milestone = e.gl.Issues[21].Milestone
	a := &autopilot{gl: e.gl, st: e.task(specTaskName), ap: e.autopilot(), peers: map[int64]*aiv1.AgentTask{9: other}}
	if _, err := a.startable(t.Context()); err != nil || a.waitsOnlyForOwners() {
		t.Errorf("the queue pauses: %v, %+v", err, a.waits)
	}
}

// An issue closed by hand is done with, whatever it waits for.
func TestClosedIssueWaitsForNothing(t *testing.T) {
	e := newWaitEnv(t, true)
	e.gl.Issues[2].State = "closed"
	e.reconcile()
	if s := e.itemState(2); s == aiv1.AutopilotItemPending {
		t.Fatalf("#2 is %s", s)
	}
}

// An openIssue alone is the pilot's to run; one that other issues wait for is
// an owner's choice.
func TestOpenIssueHoldsBackTheIssuesItNames(t *testing.T) {
	e := newManagedEnv(t)
	e.assess("event/stuck/1/sha1@1",
		aiv1.PromptOption{Label: "Fix the image first", Recommended: true, Actions: []aiv1.PilotAction{{Tool: "openIssue", Title: "Agent image lacks Rust", Note: "Add it.", Blocks: []int64{2}}}},
		aiv1.PromptOption{Label: "Do nothing"})
	e.reconcile()
	e.reconcile()
	opened := func() int64 {
		for iid, is := range e.gl.Issues {
			if is.Title == "Agent image lacks Rust" {
				return iid
			}
		}
		return 0
	}
	if opened() != 0 || optionLabels(e.prompt(specTaskName, "Q1")) != "A:Fix the image first* B:Do nothing" {
		t.Fatalf("it waits for an owner: %+v", e.task(specTaskName).Status.Prompts)
	}
	e.gl.AddReply(1, promptNotes(e, 1)[0].ID, alice, "A")
	e.reconcile()
	e.reconcile()
	if n := opened(); n == 0 || !slices.Equal(e.waitsFor(2), []int64{n}) || !strings.Contains(e.prompt(specTaskName, "Q1").Answer.Outcome, "#2 waits for it") {
		t.Fatalf("#2 waits for the new issue #%d: %+v, %+v", n, e.autopilot().Items, e.prompt(specTaskName, "Q1").Answer)
	}
}

func TestCheckWait(t *testing.T) {
	st := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Autopilot: true}, Status: aiv1.AgentTaskStatus{
		Plan: []aiv1.PlannedIssue{{IID: 1}, {IID: 2, DependsOn: []int64{1}}, {IID: 3}, {IID: 4}, {IID: 5}},
		Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{
			{IID: 1, State: aiv1.AutopilotItemPending}, {IID: 2, State: aiv1.AutopilotItemPending}, {IID: 3, State: aiv1.AutopilotItemPending, WaitsFor: []int64{2, 20}},
			{IID: 4, State: aiv1.AutopilotItemActive}, {IID: 5, State: aiv1.AutopilotItemMerged},
		}},
	}}
	for _, tc := range []struct {
		iid, on int64
		want    string
	}{
		{1, 20, ""},
		{1, 4, ""},
		{3, 1, ""},
		{1, 3, "#3 waits for #1, so neither could start"}, // over #2
		{1, 1, "cannot wait for itself"},
		{1, 0, "needs the issue to wait for"},
		{1, 5, "#5 is merged already"},
		{3, 20, "waits for #20 already"},
		{4, 20, "#4 is no pending issue"},
		{9, 20, "#9 is no pending issue"},
	} {
		if err := checkWait(st, tc.iid, tc.on); tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("#%d for #%d: got %v, want %q", tc.iid, tc.on, err, tc.want)
		}
	}
	st.Spec.Type = aiv1.TaskTypeQueue
	for _, a := range []aiv1.PilotAction{{Tool: "waitFor", IssueIID: 1, On: 20}, {Tool: "openIssue", Title: "x", Blocks: []int64{1}}} {
		if validAction(a, st, nil, nil) == nil {
			t.Errorf("no %s on the loose issues queue", a.Tool)
		}
	}
}

package controller

import (
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// missingCompanionEnv is newParallelEnv whose plan gives #iid the companion
// group/cluster, which the milestone has no repo line for.
func missingCompanionEnv(t *testing.T, dependant bool, iid int64) *projectEnv {
	t.Helper()
	e := newParallelEnv(t, 2, dependant)
	e.setMissingCompanion(iid, "group/cluster")
	return e
}

func (e *projectEnv) setMissingCompanion(iid int64, project string) {
	e.t.Helper()
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
		for i := range s.Plan {
			if s.Plan[i].IID == iid {
				s.Plan[i].MissingCompanion, s.Plan[i].MissingCompanionTarget = project, project != ""
			}
		}
	})
}

// pendingHold is iid's hold, failing unless it is pending.
func (e *projectEnv) pendingHold(iid int64) *aiv1.ItemHold {
	e.t.Helper()
	for _, it := range e.autopilot().Items {
		if it.IID == iid {
			if it.State != pending {
				e.t.Fatalf("#%d is %s, want pending", iid, it.State)
			}
			return it.Hold
		}
	}
	e.t.Fatalf("no item #%d", iid)
	return nil
}

// The held issue never starts; when everything else is merged the queue
// waits, neither stuck nor done, and says nothing more over several polls.
// resume leaves the hold.
func TestCompanionMissingHoldsAndWaits(t *testing.T) {
	e := missingCompanionEnv(t, true, 1) // #4 waits for #1 and #2
	e.reconcile()
	e.reconcile()
	e.wantStates("#1 held, #2 runs", map[int64]aiv1.AutopilotItemState{1: pending, 2: active, 4: pending})
	h := e.pendingHold(1)
	if h == nil || h.Kind != aiv1.PauseCompanionMissing || !strings.Contains(h.Reason, "`group/cluster`") {
		t.Fatalf("hold: %+v", h)
	}
	if !e.gl.Issues[1].HasLabel("agent::draft") || e.gl.Issues[1].HasLabel("agent::ready") || e.hasTask(1) {
		t.Fatalf("#1 is not handed over: %v", e.gl.Issues[1].Labels)
	}

	e.mergeItem(2)
	for range 3 {
		e.reconcile()
	}
	ap := e.autopilot()
	if ap.Phase != aiv1.AutopilotRunning || ap.PauseKind != "" {
		t.Fatalf("a wait, not a stuck pause nor done: %+v", ap)
	}
	e.gl.AddNote(e.tracking(), gitlab.User{ID: 1, Username: "jonathan"}, "/agent resume")
	e.gl.AddNote(e.tracking(), gitlab.User{ID: 1, Username: "jonathan"}, "/agent resume #1")
	e.reconcile()
	e.reconcile()
	if h := e.pendingHold(1); h == nil || h.Kind != aiv1.PauseCompanionMissing {
		t.Fatalf("resume leaves the hold: %+v", h)
	}
	c := trackingComments(e)
	if strings.Count(c, "⏸️ #1 is held: the plan gives it the companion `group/cluster`") != 1 || strings.Contains(c, "Autopilot paused") ||
		strings.Contains(c, "#1 goes on") || !strings.Contains(c, "#1 stays held") || !strings.Contains(c, "/agent skip #1") {
		t.Fatalf("one held comment with the exits, no pause, resume refused:\n%s", c)
	}
	if d := e.gl.Issues[e.tracking()].Description; !strings.Contains(d, "#1 API: companionMissing:") || !strings.Contains(d, "**held** (companionMissing)") {
		t.Fatalf("the tracking issue lists the hold:\n%s", d)
	}
	if e.hasTask(1) {
		t.Fatal("#1 never starts")
	}
}

// A re-plan that gives the issue its companion lifts the hold once, and the
// issue starts.
func TestCompanionMissingLiftedByReplan(t *testing.T) {
	e := missingCompanionEnv(t, false, 4)
	e.reconcile()
	e.reconcile()
	e.wantStates("#4 held", map[int64]aiv1.AutopilotItemState{1: active, 2: active, 4: pending})
	e.mergeItem(1)
	e.setMissingCompanion(4, "")
	e.reconcile()
	e.reconcile()
	if s := e.states()[4]; s != active {
		t.Fatalf("#4 starts after the re-plan: %s", s)
	}
	c := trackingComments(e)
	if strings.Count(c, "#4 goes on: the plan no longer gives it a companion the milestone lacks") != 1 {
		t.Fatalf("one goes-on line:\n%s", c)
	}
}

// Closed with the done label, the held issue counts as merged; closed
// otherwise, it is skipped.
func TestCompanionMissingClosed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		labels []string
		want   aiv1.AutopilotItemState
	}{
		{"done by hand", []string{"agent::done"}, aiv1.AutopilotItemMerged},
		{"closed", nil, aiv1.AutopilotItemSkipped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := missingCompanionEnv(t, false, 4)
			e.reconcile()
			e.reconcile()
			e.mergeItem(1)
			e.mergeItem(2)
			e.gl.Issues[4].State = "closed"
			e.gl.Issues[4].Labels = append(e.gl.Issues[4].Labels, tc.labels...)
			e.reconcile()
			e.reconcile()
			for _, it := range e.autopilot().Items {
				if it.IID == 4 && (it.State != tc.want || it.Hold != nil) {
					t.Fatalf("#4: %s, hold %+v; want %s", it.State, it.Hold, tc.want)
				}
			}
		})
	}
}

// hasTask says whether iid has an implement task.
func (e *projectEnv) hasTask(iid int64) bool {
	for _, task := range e.tasks() {
		if task.Spec.Issue != nil && task.Spec.Issue.IID == iid {
			return true
		}
	}
	return false
}

func (e *projectEnv) setMissingCompanions(iid int64, projects ...string) {
	e.t.Helper()
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
		for i := range s.Plan {
			if s.Plan[i].IID == iid {
				s.Plan[i].MissingCompanions = nil
				for _, p := range projects {
					s.Plan[i].MissingCompanions = append(s.Plan[i].MissingCompanions, aiv1.MissingCompanion{Project: p})
				}
			}
		}
	})
}

// The hold names every missing companion of the list and lifts only when
// none is missing any more.
func TestCompanionMissingSeveral(t *testing.T) {
	e := newParallelEnv(t, 2, false)
	e.setMissingCompanions(4, "group/a", "group/b")
	e.reconcile()
	e.reconcile()
	if h := e.pendingHold(4); h == nil || h.Kind != aiv1.PauseCompanionMissing || !strings.Contains(h.Reason, "the companions `group/a`, `group/b`") {
		t.Fatalf("hold: %+v", h)
	}
	st := e.tasks()[specTaskName]
	items := (&autopilot{st: &st, ap: st.Status.Autopilot}).companionMissingItems()
	if k := companionMissingKey(items); k != "4:group/a+group/b" {
		t.Fatalf("prompt key %q", k)
	}
	e.mergeItem(1)
	e.mergeItem(2)
	e.setMissingCompanions(4, "group/b")
	e.reconcile()
	e.reconcile()
	if h := e.pendingHold(4); h == nil || !strings.Contains(h.Reason, "the companion `group/b`") {
		t.Fatalf("one missing companion still holds: %+v", h)
	}
	e.setMissingCompanions(4)
	e.reconcile()
	e.reconcile()
	if s := e.states()[4]; s != active {
		t.Fatalf("#4 starts once none is missing: %s", s)
	}
}

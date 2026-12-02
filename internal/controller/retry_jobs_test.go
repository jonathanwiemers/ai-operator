package controller

import (
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// onMainHead puts issue iid's MR on the head of main (main-h) with a red head
// pipeline of its pushed head, its own retry used (the incident of %67), and
// returns that pipeline. red false leaves it out of the MR and status.ci, so
// the MR is not red on its head.
func (e *projectEnv) onMainHead(iid int64, red bool) int64 {
	e.t.Helper()
	name := e.taskOf(iid)
	run := e.tasks()[name].Status.Run
	mr := e.gl.MRs[run.MergeRequestIID]
	pid := e.gl.AddPipeline(run.PushedSHA, "agent/x", "failed")
	mr.Title, mr.Draft, mr.DetailedMergeStatus = "issue", false, "mergeable"
	mr.DiffRefs = &gitlab.DiffRefs{BaseSHA: "main-h", StartSHA: "main-h", HeadSHA: run.PushedSHA}
	e.gl.BranchHeads = map[string]string{"main": "main-h"}
	if red {
		mr.HeadPipeline = &gitlab.Pipeline{ID: pid, Status: "failed"}
		e.patchStatus(name, func(s *aiv1.AgentTaskStatus) { s.CI.PipelineID, s.CI.Retried = pid, true })
	}
	return pid
}

// wantJobsRetried fails unless pipeline pid of #1 was retried once, nothing
// was rebased, and the CI loop follows the pipeline in working.
func (e *projectEnv) wantJobsRetried(what string, pid int64) {
	e.t.Helper()
	if !slices.Equal(e.gl.Retried, []int64{pid}) || len(e.gl.Rebased) != 0 {
		e.t.Fatalf("%s: want pipeline %d retried and no rebase: retried %v, rebased %v", what, pid, e.gl.Retried, e.gl.Rebased)
	}
	ci := e.tasks()[e.taskOf(1)].Status.CI
	if ci.PipelineID != pid || ci.State.Final() || !ci.Retried || len(ci.FailedJobs) != 0 || !e.gl.Issues[1].HasLabel("agent::working") {
		e.t.Fatalf("%s: the CI loop must follow pipeline %d: %+v %v", what, pid, ci, e.gl.Labels(1))
	}
	r := e.autopilot().Items[0].JobsRetry
	if r == nil || r.PipelineID != pid || r.Head != ci.SHA || r.At.IsZero() {
		e.t.Fatalf("%s: the retry is recorded on the item: %+v", what, r)
	}
}

// The incident of %67, held: an owner's rebase of an MR on main's head with
// red CI retries its failed jobs; the hold ends and does not come back while
// they run; green, the MR merges.
func TestRebaseOnMainHeadRetriesHeldCIRed(t *testing.T) {
	e := heldRed(t)
	pid := e.onMainHead(1, true)
	e.gl.AddNote(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent rebase #1")
	e.reconcile()
	e.wantJobsRetried("rebase on main's head", pid)
	e.wantUnheld("the hold ends", 1, "▶️ #1 goes on: !1 is already on `main`: its failed jobs run again instead (ended by @​jonathan).")
	e.reconcile()
	e.reconcile()
	if it := e.autopilot().Items[0]; it.Hold != nil {
		t.Fatalf("no hold while the retried pipeline runs: %+v", it.Hold)
	}
	e.gl.SetPipelineStatus(pid, "success")
	for range 4 {
		e.reconcile()
	}
	if !slices.Contains(e.gl.Merged, 1) || len(e.gl.Retried) != 1 {
		t.Fatalf("green, !1 merges after one retry: merged %v, retried %v", e.gl.Merged, e.gl.Retried)
	}
}

// Paused ciRed (limit 1), the pilot's rebase of an MR on main's head is the
// retry: the pause lifts, and it counts once.
func TestPilotRebaseOnMainHeadRetriesPausedCIRed(t *testing.T) {
	e := newManagedEnv(t)
	e.pauseBaseFailing()
	pid := e.onMainHead(1, true)
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "rebase", IssueIID: 1})
	e.reconcile()
	e.reconcile()
	e.wantJobsRetried("the pilot's rebase", pid)
	if ap := e.autopilot(); ap.Phase != aiv1.AutopilotRunning || ap.ResumedBy != aiv1.ResolvedByPilot {
		t.Fatalf("the pause lifts: %+v", ap)
	}
	if c := trackingComments(e); !strings.Contains(c, "▶️ Autopilot continues: !1 is already on `main`: its failed jobs run again instead (ended by the pilot).") {
		t.Fatalf("the tracking issue says it:\n%s", c)
	}
	if n := e.pilot().Status.Pilot.Interventions["1"].Count; n != 1 {
		t.Fatalf("the retry counts once: %d", n)
	}
}

// On main's head without red CI on it, the pilot's rebase is refused before
// it runs and not counted; an owner's is answered with the reason.
func TestRebaseOnMainHeadRefused(t *testing.T) {
	e := newManagedEnv(t)
	e.pauseBaseFailing()
	e.onMainHead(1, false)
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "rebase", IssueIID: 1})
	e.reconcile()
	e.reconcile()
	const why = "!1 is already on `main` (main-h): a rebase would not change it"
	if len(e.gl.Rebased) != 0 || len(e.gl.Retried) != 0 || e.autopilot().Phase != aiv1.AutopilotPaused {
		t.Fatalf("nothing runs: rebased %v, retried %v, %+v", e.gl.Rebased, e.gl.Retried, e.autopilot())
	}
	if n := e.pilot().Status.Pilot.Interventions["1"].Count; n != 0 {
		t.Fatalf("a refused rebase is refunded: %d", n)
	}
	if c := trackingComments(e); !strings.Contains(c, why) {
		t.Fatalf("the audit says why:\n%s", c)
	}
	e.gl.AddNote(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "alice"}, "/agent rebase #1")
	e.reconcile()
	if c := trackingComments(e); strings.Count(c, why) != 2 || len(e.gl.Rebased) != 0 {
		t.Fatalf("the owner is answered with the reason: rebased %v\n%s", e.gl.Rebased, c)
	}
}

// Behind main's head, the rebase goes to GitLab as before.
func TestRebaseBehindMainHeadRebases(t *testing.T) {
	e, _ := baseFailingEnv(t)
	e.onMainHead(1, true)
	e.gl.BranchHeads["main"] = "main-y"
	e.gl.AddNote(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent rebase #1")
	e.reconcile()
	if !slices.Equal(e.gl.Rebased, []int64{1}) || len(e.gl.Retried) != 0 {
		t.Fatalf("an MR behind is rebased: rebased %v, retried %v", e.gl.Rebased, e.gl.Retried)
	}
}

func TestRebaseRemedy(t *testing.T) {
	red := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{PushedSHA: "h"},
		CI: &aiv1.CIStatus{SHA: "h", State: aiv1.CIStateFailed, PipelineID: 7}}}
	green := red.DeepCopy()
	green.Status.CI.State = aiv1.CIStateSuccess
	held := &aiv1.AutopilotItem{IID: 1, Hold: &aiv1.ItemHold{Kind: aiv1.PauseCIRed}}
	free := &aiv1.AutopilotItem{IID: 1}
	running := &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning}
	paused := &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PausedFor: 1, PauseKind: aiv1.PauseCIRed}
	onHead := &gitlab.MergeRequest{IID: 3, SHA: "h", DiffRefs: &gitlab.DiffRefs{BaseSHA: "m"}}
	for _, tc := range []struct {
		name         string
		ap           *aiv1.AutopilotStatus
		it           *aiv1.AutopilotItem
		task         *aiv1.AgentTask
		mr           *gitlab.MergeRequest
		head, remedy string
		wantRefused  bool
	}{
		{"behind", running, held, red, onHead, "m2", remedyRebase, false},
		{"head unknown", running, free, green, onHead, "", remedyRebase, false},
		{"no diff refs", running, free, green, &gitlab.MergeRequest{IID: 3, SHA: "h"}, "m", remedyRebase, false},
		{"held red", running, held, red, onHead, "m", remedyRetryJobs, false},
		{"paused red", paused, free, red, onHead, "m", remedyRetryJobs, false},
		{"held green", running, held, green, onHead, "m", "", true},
		{"not ciRed", running, free, red, onHead, "m", "", true},
		{"MR moved on", running, held, red, &gitlab.MergeRequest{IID: 3, SHA: "x", DiffRefs: &gitlab.DiffRefs{BaseSHA: "m"}}, "m", "", true},
	} {
		remedy, refused := rebaseRemedy(tc.ap, tc.it, tc.task, tc.mr, "main", tc.head)
		if remedy != tc.remedy || (refused != "") != tc.wantRefused {
			t.Errorf("%s: got %q, %q", tc.name, remedy, refused)
		}
	}
}

package controller

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// deskResume plays the Desk's "go on" on issue iid as chat command id and
// returns the operator's answer.
func (e *projectEnv) deskResume(id, iid int64) string {
	e.t.Helper()
	st := e.tasks()[specTaskName]
	st.Spec.Source.ChatMessages = append(st.Spec.Source.ChatMessages,
		aiv1.ChatMessage{ID: id, Kind: "command", Text: fmt.Sprintf(`{"cmd":"resume","issue":%d}`, iid), Author: "ada@x", AuthorName: "Ada"})
	if err := e.c.Update(e.ctx, &st); err != nil {
		e.t.Fatal(err)
	}
	e.reconcile()
	for _, a := range e.tasks()[specTaskName].Spec.Source.ChatAnswers {
		if a.MessageID == id {
			return a.Text
		}
	}
	return ""
}

// The owner's "go on" on a ciRed hold of an MR on main's head runs its failed
// jobs again once; the hold ends and comes back only when that pipeline ends
// red. A second "go on" on the same head and pipeline retries nothing and
// lifts the hold as before.
func TestDeskResumeCIRedOnMainHeadRetriesOnce(t *testing.T) {
	e := heldRed(t)
	pid := e.onMainHead(1, true)
	if got := e.deskResume(101, 1); got != "#1 goes on: its failed jobs run again." {
		t.Fatalf("answer %q", got)
	}
	e.wantJobsRetried("go on", pid)
	e.wantUnheld("the hold ends", 1, "▶️ #1 goes on: the failed jobs of !1 run again (ended by Ada via the Desk).")
	e.reconcile()
	e.reconcile()
	if e.heldOf(1) != nil {
		t.Fatalf("no hold while the retried pipeline runs: %+v", e.heldOf(1))
	}

	// The retried jobs fail again: the CI loop ends the pipeline red.
	e.gl.SetPipelineStatus(pid, "failed")
	e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.CI.State, s.CI.FailedJobs = aiv1.CIStateFailed, []string{"web"} })
	e.gl.SetLabels(1, "ai-generated", "agent::review")
	e.reconcile()
	e.wantHeld("red again, held again", 1, aiv1.PauseCIRed)
	if got := e.deskResume(102, 1); got != "#1 goes on." {
		t.Fatalf("second answer %q", got)
	}
	if len(e.gl.Retried) != 1 || len(e.gl.Rebased) != 0 {
		t.Fatalf("no second retry: retried %v, rebased %v", e.gl.Retried, e.gl.Rebased)
	}
	if c := trackingComments(e); !strings.Contains(c, "▶️ #1 goes on: resumed (ended by Ada via the Desk).") {
		t.Fatalf("the hold is lifted as before:\n%s", c)
	}
}

// Behind main's head, "go on" rebases the MR.
func TestResumeCIRedBehindMainRebases(t *testing.T) {
	e := heldRed(t)
	e.onMainHead(1, true)
	e.gl.BranchHeads["main"] = "main-y"
	e.gl.AddNote(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent resume #1")
	e.reconcile()
	if !slices.Equal(e.gl.Rebased, []int64{1}) || len(e.gl.Retried) != 0 {
		t.Fatalf("an MR behind is rebased: rebased %v, retried %v", e.gl.Rebased, e.gl.Retried)
	}
	e.wantUnheld("the hold ends", 1, "▶️ #1 goes on: rebasing !1 onto `main` (ended by @​jonathan).")
}

// A findings hold resumes as before, without a call to GitLab's MR.
func TestResumeFindingsHoldUnchanged(t *testing.T) {
	e := newParallelEnv(t, 2, false)
	e.reconcile()
	e.reconcile()
	e.finishRun(1, "sha-api", func(r *aiv1.RunStatus) { r.BlockingFindings = 1 })
	e.reconcile()
	e.wantHeld("findings hold #1", 1, aiv1.PauseFindings)
	if got := e.deskResume(101, 1); got != "#1 goes on." {
		t.Fatalf("answer %q", got)
	}
	if len(e.gl.Retried) != 0 || len(e.gl.Rebased) != 0 {
		t.Fatalf("nothing runs: retried %v, rebased %v", e.gl.Retried, e.gl.Rebased)
	}
}

// `/agent resume` over a stuck pause runs the remedy of each ciRed hold once,
// then resumes the milestone.
func TestResumeAllStuckRunsEachCIRedRemedy(t *testing.T) {
	e := newParallelEnv(t, 2, false)
	e.reconcile()
	e.reconcile()
	e.redRun(1, "sha-1")
	e.redRun(2, "sha-2")
	e.reconcile()
	e.wantHeld("#1 held", 1, aiv1.PauseCIRed)
	e.wantHeld("#2 held", 2, aiv1.PauseCIRed)
	p1, p2 := e.onMainHead(1, true), e.onMainHead(2, true)
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
		ap := s.Autopilot
		ap.Phase, ap.PauseKind, ap.PausedReason = aiv1.AutopilotPaused, aiv1.PauseStuck, "nothing can move"
	})
	e.gl.AddNote(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent resume")
	e.reconcile()
	if got := e.gl.Retried; !slices.Equal(got, []int64{p1, p2}) || len(e.gl.Rebased) != 0 {
		t.Fatalf("one retry each: retried %v, rebased %v", got, e.gl.Rebased)
	}
	ap := e.autopilot()
	if ap.Phase != aiv1.AutopilotRunning || e.heldOf(1) != nil || e.heldOf(2) != nil {
		t.Fatalf("the pause and the holds end: %+v", ap)
	}
	c := trackingComments(e)
	for _, want := range []string{"▶️ #1 goes on: the failed jobs of !1 run again", "▶️ #2 goes on: the failed jobs of !2 run again", "▶️ Autopilot continues: resumed (ended by @"} {
		if strings.Count(c, want) != 1 {
			t.Fatalf("want %q once:\n%s", want, c)
		}
	}
}

// The hold tells the Desk what "go on" starts: nothing without a red head
// pipeline, a retry on main's head, a rebase behind it, and nothing once the
// jobs of this head and pipeline ran again.
func TestCIRedHoldResumeRemedy(t *testing.T) {
	e := heldRed(t)
	want := func(what, remedy string) {
		t.Helper()
		e.reconcile()
		if h := e.heldOf(1); h == nil || h.ResumeRemedy != remedy {
			t.Fatalf("%s: want resumeRemedy %q: %+v", what, remedy, h)
		}
	}
	want("no red head pipeline", "")
	pid := e.onMainHead(1, true)
	want("on main's head", remedyRetryJobs)
	e.gl.BranchHeads["main"] = "main-y"
	want("behind", remedyRebase)
	e.gl.BranchHeads["main"] = "main-h"
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Autopilot.Items[0].JobsRetry = &aiv1.ItemJobsRetry{Head: "sha-1", PipelineID: pid}
	})
	want("retried already", "")
}

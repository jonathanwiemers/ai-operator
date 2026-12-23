package controller

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

// blockedMR is a milestone at limit with #1 green and reviewed, and its merge
// request blocked by block.
func blockedMR(t *testing.T, limit int32, block func(*gitlab.MergeRequest)) (*projectEnv, *gitlab.MergeRequest) {
	t.Helper()
	e := newParallelEnv(t, limit, false)
	off := false
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Workflow.ResolveConflicts = &off })
	e.reconcile()
	e.reconcile()
	_, iid := e.readyBehind(1, "mergeable")
	// Marked ready before: a draft now is a human's.
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) { s.Autopilot.Items[0].MarkedReady = true })
	mr := e.gl.MRs[iid]
	block(mr)
	e.reconcile()
	return e, mr
}

// mergeCauseOf is the recorded cause of the mergeRequest pause or hold of #1.
func (e *projectEnv) mergeCauseOf(what string, limit int32) string {
	e.t.Helper()
	if limit > 1 {
		return e.wantHeld(what, 1, aiv1.PauseMergeRequest).MergeCause
	}
	ap := e.autopilot()
	if ap.Phase != aiv1.AutopilotPaused || ap.PauseKind != aiv1.PauseMergeRequest || ap.PausedFor != 1 {
		e.t.Fatalf("%s: want a mergeRequest pause over #1: %+v", what, ap)
	}
	return ap.MergeCause
}

func TestAutopilotMergeRequestPauseEndsOnceItsCauseIsGone(t *testing.T) {
	status := func(s string) func(*gitlab.MergeRequest) {
		return func(m *gitlab.MergeRequest) { m.DetailedMergeStatus = s }
	}
	for _, tc := range []struct {
		name, cause, why string
		block, fix       func(*gitlab.MergeRequest)
	}{
		{"approval", "not_approved", "!1 has its approval", status("not_approved"), status("mergeable")},
		{"discussions", "discussions_not_resolved", "the discussions of !1 are resolved", status("discussions_not_resolved"), status("mergeable")},
		{"conflicts", "conflict", "the conflicts of !1 are resolved", status("conflict"), status("mergeable")},
		{"another status", "requested_changes", "GitLab lets !1 merge now", status("requested_changes"), status("mergeable")},
		{"draft", "draft", "!1 is not a draft any more",
			func(m *gitlab.MergeRequest) { m.Draft, m.DetailedMergeStatus = true, "draft_status" },
			func(m *gitlab.MergeRequest) { m.Draft, m.DetailedMergeStatus = false, "mergeable" }},
		{"closed", "closed", "!1 is open",
			func(m *gitlab.MergeRequest) { m.State = "closed" }, func(m *gitlab.MergeRequest) { m.State = "opened" }},
		{"target", "target", "!1 targets the default branch",
			func(m *gitlab.MergeRequest) { m.TargetBranch = "develop" }, func(m *gitlab.MergeRequest) { m.TargetBranch = "main" }},
	} {
		for limit, line := range map[int32]string{1: "▶️ Autopilot continues: ", 2: "▶️ #1 goes on: "} {
			t.Run(fmt.Sprintf("%s at limit %d", tc.name, limit), func(t *testing.T) {
				e, mr := blockedMR(t, limit, tc.block)
				if got := e.mergeCauseOf("blocked", limit); got != tc.cause {
					t.Fatalf("recorded cause %q, want %q", got, tc.cause)
				}
				e.reconcile()
				e.mergeCauseOf("still blocked", limit)
				mr.DetailedMergeStatus = "checking" // GitLab has not settled yet
				e.reconcile()
				e.mergeCauseOf("checking changes nothing", limit)

				tc.fix(mr)
				mr.DetailedMergeStatus = "mergeable"
				for range 3 {
					e.reconcile()
				}
				c := trackingComments(e)
				if !slices.Equal(e.gl.Merged, []int64{mr.IID}) || strings.Count(c, "⏸️") != 1 || strings.Count(c, "▶️") != 1 ||
					!strings.Contains(c, line+tc.why+" (ended by the operator: the cause went away).") {
					t.Fatalf("paused once, continued once with %q, merged: %v\n%s", tc.why, e.gl.Merged, c)
				}
				if ap := e.autopilot(); ap.Phase != aiv1.AutopilotRunning || ap.MergeCause != "" {
					t.Fatalf("running, the cause cleared: %+v", ap)
				}
			})
		}
	}
}

// A merge GitLab refused reads as mergeable: resuming on that would pause and
// resume on every poll. A pause from before the upgrade has no cause either.
func TestAutopilotMergeRequestPauseWithoutACauseWaits(t *testing.T) {
	for name, code := range map[string]int{"forbidden": 403, "refused": 422, "before the upgrade": 0} {
		t.Run(name, func(t *testing.T) {
			for _, limit := range []int32{1, 2} {
				e := newParallelEnv(t, limit, false)
				e.reconcile()
				e.reconcile()
				_, iid := e.readyBehind(1, "mergeable")
				if code != 0 {
					e.gl.MergeErrors = map[int64]error{iid: &gitlab.Error{StatusCode: code, Method: "PUT", Path: "merge"}}
				} else {
					e.gl.MRs[iid].DetailedMergeStatus = "not_approved"
				}
				e.reconcile()
				if code == 0 {
					e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
						s.Autopilot.MergeCause = ""
						if h := s.Autopilot.Items[0].Hold; h != nil {
							h.MergeCause = ""
						}
					})
					e.gl.MRs[iid].DetailedMergeStatus = "mergeable"
				}
				for range 4 {
					e.reconcile()
				}
				if cause := e.mergeCauseOf("waits for a resume", limit); cause != "" {
					t.Fatalf("no cause to read again, got %q", cause)
				}
				if c := trackingComments(e); strings.Count(c, "⏸️") != 1 || strings.Contains(c, "▶️") || len(e.gl.Merged) != 0 {
					t.Fatalf("limit %d: one comment over polls, no merge: %v\n%s", limit, e.gl.Merged, c)
				}
			}
		})
	}
}

// After a rebase that failed, need_rebase is the problem, not its end. Once
// the merge request can be merged, the old rebase error does not count.
func TestAutopilotFailedRebaseDoesNotFlap(t *testing.T) {
	e, mr := blockedMR(t, 2, func(m *gitlab.MergeRequest) { m.DetailedMergeStatus = "need_rebase" })
	mr.DetailedMergeStatus, mr.MergeError = "need_rebase", "Rebase failed: conflicts"
	mr.SHA = "sha-1" // the rebase moved nothing
	for range 4 {
		e.reconcile()
	}
	if cause := e.mergeCauseOf("the rebase failed", 2); cause != "need_rebase" {
		t.Fatalf("cause %q", cause)
	}
	if c := trackingComments(e); strings.Count(c, "⏸️") != 1 || strings.Contains(c, "▶️") {
		t.Fatalf("held once:\n%s", c)
	}
	mr.DetailedMergeStatus = "mergeable"
	for range 3 {
		e.reconcile()
	}
	if c := trackingComments(e); !slices.Equal(e.gl.Merged, []int64{mr.IID}) || strings.Count(c, "⏸️") != 1 {
		t.Fatalf("merged without another hold: %v\n%s", e.gl.Merged, c)
	}
}

// Approved while the default branch moved on: the hold ends, and the gate
// rebases as it would for any issue.
func TestAutopilotApprovedButBehindIsRebased(t *testing.T) {
	e, mr := blockedMR(t, 2, func(m *gitlab.MergeRequest) { m.DetailedMergeStatus = "not_approved" })
	mr.DetailedMergeStatus = "need_rebase"
	e.reconcile()
	e.wantUnheld("approved, but behind", 1, "▶️ #1 goes on: !1 has its approval (ended by the operator: the cause went away).")
	if !slices.Equal(e.gl.Rebased, []int64{mr.IID}) {
		t.Fatalf("the gate rebases it: %v", e.gl.Rebased)
	}
}

func TestAutopilotConfigPauseEndsOnceTheSetupIsFixed(t *testing.T) {
	var pushed aiv1.RunStatus
	for _, tc := range []struct {
		name, reason string
		breaks, fix  func(e *projectEnv)
	}{
		{"label", "has no workflow label",
			func(e *projectEnv) { e.gl.SetLabels(1, "ai-generated") },
			// The issue without a label lost its task: the agent runs again.
			func(e *projectEnv) {
				e.gl.SetLabels(1, "ai-generated", "agent::ready")
				e.reconcile()
				e.reconcile()
				e.readyBehind(1, "mergeable")
			}},
		{"merge request", "without a pushed merge request",
			func(e *projectEnv) {
				pushed = e.tasks()[e.taskOf(1)].Status.Run
				e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.Run.PushedSHA, s.Run.ReviewedSHA = "", "" })
			},
			func(e *projectEnv) { e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.Run = pushed }) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newParallelEnv(t, 1, false)
			e.reconcile()
			e.reconcile()
			e.readyBehind(1, "mergeable")
			tc.breaks(e)
			for range 3 {
				e.reconcile()
			}
			if ap := e.autopilot(); ap.PauseKind != aiv1.PauseConfig || !strings.Contains(ap.PausedReason, tc.reason) {
				t.Fatalf("want a config pause with %q: %+v", tc.reason, ap)
			}
			tc.fix(e)
			for range 3 {
				e.reconcile()
			}
			c := trackingComments(e)
			if e.states()[1] != merged || strings.Count(c, "⏸️") != 1 || strings.Count(c, "▶️") != 1 ||
				!strings.Contains(c, "▶️ Autopilot continues: the setup of #1 is fixed (ended by the operator: the cause went away).") {
				t.Fatalf("paused once, continued once, merged: %v\n%s", e.gl.Merged, c)
			}
		})
	}
}

// The label is back, but on needs-input: the pause goes on with that reason.
func TestAutopilotConfigPauseMovesToAnotherReason(t *testing.T) {
	e := newParallelEnv(t, 1, false)
	e.reconcile()
	e.reconcile()
	e.readyBehind(1, "mergeable")
	e.gl.SetLabels(1, "ai-generated")
	e.reconcile()
	e.gl.SetLabels(1, "ai-generated", "agent::needs-input")
	for range 3 {
		e.reconcile()
	}
	ap, c := e.autopilot(), trackingComments(e)
	if ap.PauseKind != aiv1.PauseNeedsInput || !ap.ResumeWhenReady || strings.Count(c, "⏸️") != 2 || strings.Contains(c, "▶️") {
		t.Fatalf("announced once with the new reason: %+v\n%s", ap, c)
	}
}

// An empty reviewers list does not survive the test client (omitempty), so
// this one calls autoResume itself.
func TestAutopilotConfigPauseEndsOnceReviewersAreConfigured(t *testing.T) {
	gl := gitlabfake.New()
	gl.AddIssue(7, "tracking")
	gl.MRs[9] = &gitlab.MergeRequest{IID: 9, State: "opened", SHA: "sha-1"}
	is := gitlab.Issue{IID: 1, State: "opened", Labels: []string{"agent::review"}}
	task := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{
		Run: aiv1.RunStatus{LastResult: aiv1.RunResultSucceeded, MergeRequestIID: 9, PushedSHA: "sha-1", ReviewedSHA: "sha-1"},
		CI:  &aiv1.CIStatus{SHA: "sha-1", State: aiv1.CIStateSuccess}}}
	ap := &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, TrackingIssueIID: 7, Items: []aiv1.AutopilotItem{{IID: 1, State: active, MergeRequestIID: 9}}}
	a := &autopilot{r: &AgentProjectReconciler{}, gl: gl, spec: aiv1.AgentProjectSpec{}.WithDefaults(), project: &aiv1.AgentProject{}, st: &aiv1.AgentTask{}, ap: ap,
		tasks: map[int64]*aiv1.AgentTask{1: task}, issues: map[int64]gitlab.Issue{1: is}, log: logr.Discard()}
	reviewers := a.spec.Agents.Review.Reviewers
	a.spec.Agents.Review.Reviewers = nil
	if err := a.failGate(t.Context(), &ap.Items[0], is, task, a.gateCheck(&ap.Items[0], is, task)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := a.autoResume(t.Context()); err != nil {
			t.Fatal(err)
		}
		if ap.PauseKind != aiv1.PauseConfig || !strings.HasPrefix(ap.PausedReason, "no reviewers") || len(gl.IssueNotes[7]) != 1 {
			t.Fatalf("paused without reviewers, said once: %+v", ap)
		}
	}
	a.spec.Agents.Review.Reviewers = reviewers
	if err := a.autoResume(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ap.Phase != aiv1.AutopilotRunning || ap.ResumedVia != aiv1.ResumedViaCauseGone || len(gl.IssueNotes[7]) != 2 {
		t.Fatalf("goes on with reviewers: %+v", ap)
	}
}

// A push of someone else is never taken over by itself, whatever it fixed: the
// pause says so once, and ends after an owner's comment had a run take it over.
func TestAutopilotCauseFixedByAPushWaitsForAnOwner(t *testing.T) {
	for _, tc := range []struct{ status, why string }{
		{"conflict", "the conflicts of !1 are resolved"},
		{"not_approved", "!1 has its approval"},
	} {
		for _, limit := range []int32{1, 2} {
			t.Run(fmt.Sprintf("%s at limit %d", tc.status, limit), func(t *testing.T) {
				e, mr := blockedMR(t, limit, func(m *gitlab.MergeRequest) { m.DetailedMergeStatus = tc.status })
				name := e.taskOf(1)
				runs := e.tasks()[name].Spec.RunRequest
				mr.SHA = "sha-fix" // pushed, but the cause is still there
				e.reconcile()
				if e.mergeCauseOf("still blocked", limit) != tc.status {
					t.Fatal("the cause stays recorded")
				}
				mr.DetailedMergeStatus = "mergeable"
				for range 4 {
					e.reconcile()
				}
				e.mergeCauseOf("no owner took the push over", limit)
				c := trackingComments(e)
				if e.tasks()[name].Spec.RunRequest != runs || len(e.gl.Merged) != 0 || strings.Count(c, "⏸️") != 2 || strings.Contains(c, "▶️") ||
					strings.Count(c, tc.why+", but someone pushed to the branch") != 1 {
					t.Fatalf("no run, no merge, said once: merged %v\n%s", e.gl.Merged, c)
				}

				e.gl.AddNote(1, gitlab.User{ID: 1, Username: "jonathan"}, "/agent take the push over")
				e.reconcile()
				task := e.tasks()[name]
				if task.Spec.RunRequest != runs+1 {
					t.Fatalf("the owner's comment starts a run: %d, was %d", task.Spec.RunRequest, runs)
				}
				e.patchStatus(name, func(s *aiv1.AgentTaskStatus) {
					s.Run.ObservedRunRequest = task.Spec.RunRequest
					s.Run.PushedSHA, s.Run.ReviewedSHA = "sha-fix", "sha-fix"
					s.CI = &aiv1.CIStatus{SHA: "sha-fix", State: aiv1.CIStateSuccess}
				})
				e.gl.SetLabels(1, "ai-generated", "agent::review")
				for range 3 {
					e.reconcile()
				}
				if c := trackingComments(e); !slices.Equal(e.gl.Merged, []int64{mr.IID}) || strings.Count(c, "⏸️") != 2 || strings.Count(c, "▶️") != 1 {
					t.Fatalf("merges after the takeover: %v\n%s", e.gl.Merged, c)
				}
			})
		}
	}
}

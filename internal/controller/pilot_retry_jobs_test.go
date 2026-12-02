package controller

import (
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// heldRedPiloted is heldRed with owners, so the milestone has a pilot, which
// manages by default.
func heldRedPiloted(t *testing.T) *projectEnv {
	t.Helper()
	e := newParallelEnv(t, 2, false)
	e.gl.Users = []gitlab.User{alice, mallory}
	e.gl.Milestones[0].Description += "\n/agent owners @alice"
	e.reconcile()
	e.reconcile()
	e.redRun(1, "sha-1")
	e.reconcile()
	e.wantHeld("CI red holds #1", 1, aiv1.PauseCIRed)
	if _, ok := e.tasks()[pilotTaskName]; !ok {
		t.Fatal("the milestone has a pilot")
	}
	return e
}

// The pilot's retryJobs on an issue held ciRed with red pipeline P retries P
// once, ends the hold and counts one intervention for the issue's head.
func TestPilotRetryJobsEndsCIRedHold(t *testing.T) {
	e := heldRedPiloted(t)
	pid := e.onMainHead(1, true)
	e.gl.BranchHeads["main"] = "main-y" // behind: no matter for a retry
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retryJobs", IssueIID: 1})
	e.reconcile()
	e.reconcile()
	e.wantJobsRetried("the pilot's retryJobs", pid)
	e.wantUnheld("the hold ends", 1, "▶️ #1 goes on: the pilot asked to run the failed jobs of !1 again (ended by the pilot).")
	in := e.pilot().Status.Pilot.Interventions["1"]
	if in.Count != 1 || in.Head != "sha-1" {
		t.Fatalf("one intervention for #1's head: %+v", in)
	}
}

// Without a red pipeline of the pushed head, the pilot's retryJobs is refused
// with the reason: nothing is retried or counted.
func TestPilotRetryJobsRefusedWithoutRedPipeline(t *testing.T) {
	e := heldRedPiloted(t)
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retryJobs", IssueIID: 1})
	e.reconcile()
	e.reconcile()
	if len(e.gl.Retried) != 0 || e.pilot().Status.Pilot.Interventions["1"].Count != 0 {
		t.Fatalf("nothing runs or counts: retried %v, %+v", e.gl.Retried, e.pilot().Status.Pilot.Interventions)
	}
	if c := trackingComments(e); !strings.Contains(c, "#1 has no pipeline yet") {
		t.Fatalf("the audit says why:\n%s", c)
	}
	e.wantHeld("still held", 1, aiv1.PauseCIRed)
}

// An owner's `retryjobs #1` (the tracking issue's lower case) retries the red
// head pipeline and ends the hold; on a pipeline that is not red it is
// answered.
func TestRetryJobsCommand(t *testing.T) {
	e := heldRed(t)
	e.onMainHead(1, false)
	e.gl.AddNote(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent retryJobs #1")
	e.reconcile()
	if c := trackingComments(e); !strings.Contains(c, "the pipeline of !1 is not red") || len(e.gl.Retried) != 0 {
		t.Fatalf("not red: answered, nothing retried: %v\n%s", e.gl.Retried, c)
	}
	pid := e.onMainHead(1, true)
	e.gl.AddNote(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent retryjobs #1")
	e.reconcile()
	e.wantJobsRetried("an owner's retryJobs", pid)
	e.wantUnheld("the hold ends", 1, "▶️ #1 goes on: @jonathan asked to run the failed jobs of !1 again (ended by @\u200bjonathan).")
}

func TestValidRetryJobs(t *testing.T) {
	ap := &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{
		{IID: 1, State: aiv1.AutopilotItemActive, MergeRequestIID: 3},
		{IID: 2, State: aiv1.AutopilotItemPending},
	}}
	red := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{PushedSHA: "h"},
		CI: &aiv1.CIStatus{SHA: "h", State: aiv1.CIStateFailed, PipelineID: 7}}}
	with := func(f func(ci *aiv1.CIStatus)) *aiv1.AgentTask {
		t := red.DeepCopy()
		f(t.Status.CI)
		return t
	}
	for _, tc := range []struct {
		name string
		iid  int64
		task *aiv1.AgentTask
		want string
	}{
		{"red", 1, red, ""},
		{"base failing", 1, with(func(ci *aiv1.CIStatus) { ci.State = aiv1.CIStateBaseFailing }), ""},
		{"green", 1, with(func(ci *aiv1.CIStatus) { ci.State = aiv1.CIStateSuccess }), "#1's pipeline 7 is green"},
		{"running", 1, with(func(ci *aiv1.CIStatus) { ci.State = aiv1.CIStateRunning }), "#1's pipeline 7 is not red (running)"},
		{"stale head", 1, with(func(ci *aiv1.CIStatus) { ci.SHA = "old" }), "#1's pipeline 7 is not on the pushed head"},
		{"no pipeline", 1, with(func(ci *aiv1.CIStatus) { ci.PipelineID = 0 }), "#1 has no pipeline yet"},
		{"no task", 1, nil, "#1 has no pushed merge request"},
		{"not active", 2, red, "#2 is not the active issue of the queue"},
		{"not in the queue", 9, red, "#9 is not the active issue of the queue"},
	} {
		err := validRetryJobs(ap, tc.task, tc.iid)
		if got := ""; err != nil && err.Error() != tc.want || err == nil && tc.want != got {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
	fix := ap.DeepCopy()
	fix.MainRedFix = &aiv1.AutopilotItem{IID: 1, State: aiv1.AutopilotItemActive, MergeRequestIID: 3}
	if err := validRetryJobs(fix, red, 1); err == nil || !strings.Contains(err.Error(), "fix of the red default branch") {
		t.Errorf("the main-red fix is refused: %v", err)
	}
}

// The ciRed hold comment lists retryJobs with the issue.
func TestCIRedExitLinesRetryJobs(t *testing.T) {
	a := &autopilot{spec: aiv1.AgentProjectSpec{Workflow: aiv1.WorkflowSpec{CommandPrefix: "/agent"}}}
	got := a.exitLines(aiv1.PauseCIRed, 7, true)
	const want = "- `/agent retryJobs #7` here: the failed jobs of the issue's merge request run again and the pause ends; the retried pipeline decides.\n" +
		"- `/agent rebase #7` here: GitLab rebases"
	if !strings.Contains(got, want) {
		t.Errorf("lacks %q:\n%s", want, got)
	}
}

// The Desk's retryJobs button sends {"cmd":"retryJobs","issue":1} to the
// spec task: it retries the red head pipeline and ends the hold, as the
// tracking issue's word does.
func TestRetryJobsDeskCommand(t *testing.T) {
	e := heldRed(t)
	pid := e.onMainHead(1, true)
	e.sendCommand(specTaskName, 501, "jonathan@example.com", `{"cmd":"retryJobs","issue":1}`)
	e.reconcile()
	e.wantJobsRetried("the Desk's retryJobs", pid)
	if e.autopilot().Items[0].Hold != nil {
		t.Fatalf("the hold ends: %+v", e.autopilot().Items[0].Hold)
	}
}

package ui

import (
	"net/http"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// reported is an autopilot milestone whose #42 is held, and its pilot. The
// problem was recorded an hour ago with a summary.
func reported(at time.Time) (st, pilot *aiv1.AgentTask) {
	opened := metav1.NewTime(at.Add(-time.Hour))
	st = &aiv1.AgentTask{Name: "spec", Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeSpec, Autopilot: true, Milestone: &aiv1.MilestoneRef{IID: 3}},
		Status: aiv1.AgentTaskStatus{
			Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{
				{IID: 42, State: aiv1.AutopilotItemActive, Hold: &aiv1.ItemHold{Kind: aiv1.PauseCIRed, Reason: "job `lint` failed", Since: opened}}}},
			Problems: []aiv1.ProblemStatus{{IssueIID: 42, Kind: "ciRed", OpenedAt: opened, Summary: &aiv1.ProblemSummary{
				What: "The lint job of #42 needs a newer image.", Confidence: aiv1.ProblemLikely, By: aiv1.SummaryByPilot,
				Fixes: []aiv1.ProblemFix{{Text: "Publish the image", PromptID: "Q1", OptionID: "A"}}}}},
		}}
	pilot = &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Pilot: &aiv1.PilotStatus{Acted: []aiv1.PilotActed{
		{At: metav1.NewTime(at.Add(-2 * time.Hour)), Summary: "before it opened", Issues: []int64{42}, Ran: true},
		{At: metav1.NewTime(at.Add(-50 * time.Minute)), Summary: "retried lint", Issues: []int64{42}, Ran: true},
		{At: metav1.NewTime(at.Add(-40 * time.Minute)), Summary: "another issue", Issues: []int64{43}, Ran: true},
		{At: metav1.NewTime(at.Add(-30 * time.Minute)), Summary: "did not run", Issues: []int64{42}},
		{At: metav1.NewTime(at.Add(-20 * time.Minute)), Summary: "rebased", Issues: []int64{42}, Ran: true},
	}}}}
	return st, pilot
}

// triesOf is problemTriesOf with a project's defaults and tasks.
func triesOf(st, pilot *aiv1.AgentTask, tasks ...aiv1.AgentTask) problemTries {
	return problemTriesOf(&aiv1.AgentProject{}, st, pilot, tasks)
}

func TestProblemReport(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	st, pilot := reported(now)
	r := triesOf(st, pilot).report(42)
	if r == nil || r.Summary == nil || r.HandedOverAt != nil || r.LeftByOwner {
		t.Fatalf("report: %+v", r)
	}
	if len(r.Tried) != 2 || r.Tried[0].What != "rebased" || r.Tried[1].What != "retried lint" {
		t.Errorf("tried, newest first and since it opened: %+v", r.Tried)
	}
	if triesOf(st, pilot).report(43) != nil {
		t.Error("an issue without a recorded problem has no report")
	}
	if r := triesOf(st, nil).report(42); r == nil || r.Tried == nil {
		t.Errorf("without a pilot tried is an empty list: %+v", r)
	}

	at := metav1.NewTime(now)
	st.Status.Problems[0].HandedOverAt, st.Status.Problems[0].HandedOverFor = &at, aiv1.HandOverTriesUsed
	if r := triesOf(st, pilot).report(42); r.HandedOverAt == nil || !r.HandedOverAt.Equal(now) || r.HandedOverFor != aiv1.HandOverTriesUsed {
		t.Errorf("handed over: %+v", r)
	}
	if v := liveProblems(triesOf(st, pilot), now)[42]; v.Cause != "The lint job of #42 needs a newer image." || v.Report == nil {
		t.Errorf("live problem: %+v", v)
	}

	st.Spec.Autopilot = false
	if v := liveProblems(triesOf(st, pilot), now)[42]; v.Report != nil || v.Cause != "held (ciRed): job `lint` failed" {
		t.Errorf("without an autopilot nothing changes: %+v", v)
	}
}

// Each try says what it ran and how it ended, and the report what happens now,
// until the problem is an owner's.
func TestProblemReportShowsResultsAndProgress(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	st, pilot := reported(now)
	since := metav1.NewTime(now.Add(-7 * time.Minute))
	ps := pilot.Status.Pilot
	ps.Acted[1].Lines = []string{"- **setTier** #42 to tier strong: its next run uses it"}
	ps.Acted[4].Lines = []string{"- **openIssue** \"Pin the image\"", "- **instruct** #42: `ci-fix`, use the new image"}
	ps.Tries = map[string]aiv1.PilotTries{"42/ciRed": {Count: 1, Seq: 3}}
	task := func(change func(*aiv1.AgentTask)) aiv1.AgentTask {
		c := aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, Issue: &aiv1.IssueRef{IID: 42}, RunRequest: 2},
			Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{ObservedRunRequest: 1}}}
		change(&c)
		return c
	}
	later := metav1.NewTime(time.Date(2099, 1, 2, 15, 4, 0, 0, time.UTC))
	over := func(c *aiv1.AgentTask) { c.Status.Run.ObservedRunRequest = 2 }
	for name, c := range map[string]struct {
		change func(*aiv1.AgentTask)
		text   string
		since  bool
		result TryResult
	}{
		"waits for a slot": {change: func(c *aiv1.AgentTask) { c.Status.Phase, c.Status.QueuedAt = aiv1.TaskPhaseQueued, &since },
			text: "A new run waits for a free slot.", since: true, result: TryRunning},
		"runs": {change: func(c *aiv1.AgentTask) {
			c.Status.Phase, c.Status.Run.CurrentStep, c.Status.Run.CurrentStepSince = aiv1.TaskPhaseRunning, "implement", &since
		}, text: "A new run works on it: implement", since: true, result: TryRunning},
		"starts": {change: func(*aiv1.AgentTask) {}, text: "A new run starts.", result: TryRunning},
		"in CI": {change: func(c *aiv1.AgentTask) {
			over(c)
			c.Status.Run.PushedSHA, c.Status.CI = "sha2", &aiv1.CIStatus{SHA: "sha2", State: aiv1.CIStateRunning}
		}, text: "CI and GitLab check the last fix.", result: TryRunning},
		"over": {change: over, text: "The pilot looks at it next.", result: TryFailed},
		"hangs": {change: func(c *aiv1.AgentTask) {
			c.Status.Run.CurrentStep = "implement"
			c.Status.Conditions = []metav1.Condition{{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue}}
		}, text: "The run hangs. The pilot looks at it.", result: TryRunning},
		"waits for a usage limit": {change: func(c *aiv1.AgentTask) { c.Status.Run.DeferredUntil = &later },
			text: "A new run waits for a usage limit until 2099-01-02 15:04 UTC.", result: TryRunning},
	} {
		r := triesOf(st, pilot, task(c.change)).report(42)
		if p := r.Progress; p == nil || p.Text != c.text || (p.Since != nil) != c.since || p.Used != 1 || p.Max != 3 {
			t.Errorf("%s: progress %+v", name, p)
		}
		if len(r.Tried) != 2 || r.Tried[0].Result != c.result || r.Tried[1].Result != TryDone || len(r.Tried[0].Steps) != 2 ||
			r.Tried[0].Steps[1] != "**instruct** #42: `ci-fix`, use the new image" {
			t.Errorf("%s: tried %+v", name, r.Tried)
		}
	}

	// A rebase counts while GitLab can still show it, and a new issue opened
	// after a try does not end that.
	ps.Acted[1].Lines, ps.Acted[4].Lines = []string{"- **rebase** #42", "- **retry** #42 (not run: a run is pending)"}, []string{"- **openIssue** \"Pin the image\"", "- **retry** #42 (not run: a run is pending)"}
	st.Status.Autopilot = &aiv1.AutopilotStatus{Items: []aiv1.AutopilotItem{{IID: 42, State: aiv1.AutopilotItemActive, RebasedFrom: "sha1"}}}
	for age, want := range map[time.Duration]TryResult{time.Minute: TryRunning, 3 * time.Hour: TryFailed} {
		rebased := metav1.NewTime(time.Now().Add(-age))
		st.Status.Autopilot.Items[0].RebasedAt = &rebased
		if r := triesOf(st, pilot, task(over)).report(42); r.Tried[0].Result != TryDone || r.Tried[1].Result != want {
			t.Errorf("rebased %s ago: %+v, want %s", age, r.Tried, want)
		}
	}
	st.Status.Autopilot.Phase, st.Status.Autopilot.PauseKind = aiv1.AutopilotPaused, aiv1.PauseOwner
	if p := triesOf(st, pilot, task(over)).report(42).Progress; p == nil || p.Text != "It waits until an owner ends the pause." {
		t.Errorf("an owner's pause: %+v", p)
	}
	red := triesOf(st, pilot, task(over))
	red.redIssue = 42
	if p := red.report(42).Progress; p == nil || p.Text == "It waits until an owner ends the pause." {
		t.Errorf("a red default branch does not wait for it: %+v", p)
	}

	at := metav1.NewTime(now)
	st.Status.Problems[0].HandedOverAt = &at
	if r := triesOf(st, pilot, task(over)).report(42); r.Progress != nil {
		t.Errorf("an owner's problem has no progress of the operator: %+v", r.Progress)
	}
}

// Once the fix is in CI the operator has it, also while a question is open.
func TestProblemStatusOfAFixInCI(t *testing.T) {
	tasks := heldQueue(handedOver(time.Hour))
	tasks[0].Status.Autopilot.Items[0].Hold.OnItsWaySince = ptrAgo(time.Minute)
	tasks[0].Status.Prompts = []aiv1.Prompt{ask(12, nil)}
	if got := problemStatus(&tasks[0], nil, 12); got != ProblemActing {
		t.Errorf("status %q, want %q", got, ProblemActing)
	}
}

func TestProblemStatusWaitsOnlyWhenHandedOver(t *testing.T) {
	now := metav1.Now()
	for name, c := range map[string]struct {
		change func(*aiv1.AgentTask)
		want   ProblemStatus
	}{
		"the operator works on it": {func(*aiv1.AgentTask) {}, ProblemActing},
		"a question the operator answers itself": {func(st *aiv1.AgentTask) {
			st.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen, AnswerAt: &now, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 42}}}
		}, ProblemActing},
		"handed over":      {func(st *aiv1.AgentTask) { st.Status.Problems[0].HandedOverAt = &now }, ProblemWaiting},
		"left by an owner": {func(st *aiv1.AgentTask) { st.Status.Problems[0].LeftByOwner = true }, ProblemWaiting},
	} {
		st, pilot := reported(now.Time)
		c.change(st)
		if got := problemStatus(st, pilot, 42); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// The pause and each hold of the milestone view have their own report.
func TestMilestoneViewReports(t *testing.T) {
	p, st, tasks := problemMilestone()
	st.Spec.Autopilot = true
	ap := st.Status.Autopilot
	ap.Phase, ap.PauseKind = aiv1.AutopilotPaused, aiv1.PauseCycle
	st.Status.Problems = []aiv1.ProblemStatus{
		{IssueIID: 0, Kind: "cycle", Summary: &aiv1.ProblemSummary{What: "the milestone"}},
		{IssueIID: 558, Kind: "needsInput", Summary: &aiv1.ProblemSummary{What: "the issue"}},
	}
	v := milestoneView(p, tasks, st, nil, time.Now())
	if r := v.Autopilot.Report; r == nil || r.Summary.What != "the milestone" {
		t.Errorf("pause: %+v", r)
	}
	i := -1
	for j, h := range v.Autopilot.Holds {
		if h.IID == 558 {
			i = j
		}
	}
	if i < 0 || v.Autopilot.Holds[i].Report == nil || v.Autopilot.Holds[i].Report.Summary.What != "the issue" {
		t.Errorf("holds: %+v", v.Autopilot.Holds)
	}
	ap.Phase = aiv1.AutopilotRunning
	if v := milestoneView(p, tasks, st, nil, time.Now()); v.Autopilot.Report != nil {
		t.Errorf("a running milestone has no report: %+v", v.Autopilot.Report)
	}
}

// A blocked issue has no hold: its thread comes from the record. The by-hand
// fix of its question has its steps.
func TestThreadOfARecordedProblem(t *testing.T) {
	env := newTestEnv(t, oidcConfig(Rule{Roles: []string{"devs"}, Projects: []string{"team-a/*"}}))
	withHold(t, env, time.Now())
	var st aiv1.AgentTask
	if err := env.reader.Get(t.Context(), client.ObjectKey{Namespace: "team-a", Name: "shop-spec-m3-checkout"}, &st); err != nil {
		t.Fatal(err)
	}
	st.Status.Autopilot.Items[0].Hold = nil
	st.Status.Problems = []aiv1.ProblemStatus{{IssueIID: 42, Kind: "blocked", OpenedAt: metav1.Now(), Summary: &aiv1.ProblemSummary{What: "#42 is blocked."}}}
	st.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 42},
		Options: []aiv1.PromptOption{{ID: "A", Label: "Publish the image", Steps: "1. Run `make image`"}}}}
	if err := env.reader.Update(t.Context(), &st); err != nil {
		t.Fatal(err)
	}
	loginAs(t, env, "devs")
	var th ProblemThread
	if code := env.get(t, shopProblems+"/issue-42", &th); code != http.StatusOK || th.Problem.Cause != "#42 is blocked." || th.Problem.Report == nil {
		t.Fatalf("thread: %d %+v", code, th.Problem)
	}
	if th.Prompt == nil || len(th.Prompt.Options) != 1 || th.Prompt.Options[0].Steps != "1. Run `make image`" || len(th.Prompt.Options[0].Actions) != 0 || th.Prompt.CanAnswer {
		t.Errorf("prompt: %+v", th.Prompt)
	}
}

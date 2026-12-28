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

func TestProblemReport(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	st, pilot := reported(now)
	r := problemReport(st, pilot, 42)
	if r == nil || r.Summary == nil || r.HandedOverAt != nil || r.LeftByOwner {
		t.Fatalf("report: %+v", r)
	}
	if len(r.Tried) != 2 || r.Tried[0].What != "rebased" || r.Tried[1].What != "retried lint" {
		t.Errorf("tried, newest first and since it opened: %+v", r.Tried)
	}
	if problemReport(st, pilot, 43) != nil {
		t.Error("an issue without a recorded problem has no report")
	}
	if r := problemReport(st, nil, 42); r == nil || r.Tried == nil {
		t.Errorf("without a pilot tried is an empty list: %+v", r)
	}

	at := metav1.NewTime(now)
	st.Status.Problems[0].HandedOverAt, st.Status.Problems[0].HandedOverFor = &at, aiv1.HandOverTriesUsed
	if r := problemReport(st, pilot, 42); r.HandedOverAt == nil || !r.HandedOverAt.Equal(now) || r.HandedOverFor != aiv1.HandOverTriesUsed {
		t.Errorf("handed over: %+v", r)
	}
	if v := liveProblems(st, pilot, now)[42]; v.Cause != "The lint job of #42 needs a newer image." || v.Report == nil {
		t.Errorf("live problem: %+v", v)
	}

	st.Spec.Autopilot = false
	if v := liveProblems(st, pilot, now)[42]; v.Report != nil || v.Cause != "held (ciRed): job `lint` failed" {
		t.Errorf("without an autopilot nothing changes: %+v", v)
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

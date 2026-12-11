package runner

import (
	"slices"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// twoCompanionTask is a task of issue iid whose run has companion merge
// requests on group/infra and group/ops.
func twoCompanionTask(iid, infraMR, opsMR int64) *aiv1.AgentTask {
	t := &aiv1.AgentTask{}
	t.Spec.Issue = &aiv1.IssueRef{IID: iid}
	t.Status.Run.Companions = []aiv1.CompanionRun{{Project: "group/infra", MRIID: infraMR}, {Project: "group/ops", MRIID: opsMR}}
	return t
}

// The retrospective lists every companion merge request of an issue: both
// landing entries of #1, and both unmerged ones of #2.
func TestRetroCompanionsSeveralPerIssue(t *testing.T) {
	entries := []aiv1.CompanionStatus{
		{HomeIssueIID: 1, MilestoneIID: 3, Project: "group/infra", MRIID: 4, State: aiv1.LandingMerged},
		{HomeIssueIID: 1, MilestoneIID: 3, Project: "group/ops", MRIID: 5, State: aiv1.LandingReady},
	}
	items := []aiv1.AutopilotItem{{IID: 1}, {IID: 2}}
	byIID := map[int64]*aiv1.AgentTask{1: twoCompanionTask(1, 4, 5), 2: twoCompanionTask(2, 6, 7)}
	var got []string
	for _, c := range retroCompanions(entries, 3, items, byIID) {
		got = append(got, c.plain())
	}
	if len(got) != 4 || !slices.Contains(got, "group/infra!4 of #1 merged by hand") ||
		!slices.Contains(got, "group/ops!7 of #2 not landed, its home merge request was not merged") {
		t.Fatalf("all four companion merge requests, each once: %q", got)
	}
}

// The pilot sees both companions of an issue, landing or still drafts.
func TestPilotCompanionsSeveralPerIssue(t *testing.T) {
	project := &aiv1.AgentProject{}
	project.Status.Companions = []aiv1.CompanionStatus{
		{HomeIssueIID: 1, MilestoneIID: 3, Project: "group/infra", MRIID: 4, State: aiv1.LandingMerged},
		{HomeIssueIID: 1, MilestoneIID: 3, Project: "group/ops", MRIID: 5, State: aiv1.LandingReady},
	}
	byIID := map[int64]*aiv1.AgentTask{1: twoCompanionTask(1, 4, 5), 2: twoCompanionTask(2, 6, 7)}
	var got []string
	for _, c := range pilotCompanions(project, byIID, 3) {
		got = append(got, c.Project+"/"+c.State)
	}
	want := []string{"group/infra/merged", "group/ops/ready", "group/infra/draft", "group/ops/draft"}
	if !slices.Equal(got, want) {
		t.Fatalf("pilot companions: %v, want %v", got, want)
	}
}

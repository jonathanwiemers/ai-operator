package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// gapSpec is a project with two companion targets.
func gapSpec(spec aiv1.AgentProjectSpec) aiv1.AgentProjectSpec {
	spec.CrossRepo = &aiv1.CrossRepoSpec{Targets: []aiv1.CrossRepoTarget{
		{Project: "group/infra", Paths: []string{"apps/"}},
		{Project: "Group/Cluster", Paths: []string{"clusters/"}},
	}}
	return spec
}

// applyGapPlan applies plan with the milestone's companions and returns the
// gaps and the recorded plan.
func applyGapPlan(t *testing.T, gl *countingGL, m gitlab.Milestone, spec aiv1.AgentProjectSpec, companions []string, plan SpecPlan) (map[string]companionGap, []aiv1.PlannedIssue) {
	t.Helper()
	ctx := context.Background()
	issues, _ := gl.ListIssues(ctx, "g/p", gitlab.ListIssuesOptions{Milestone: m.Title, State: "all"})
	_, _, _, gaps, err := applyPlan(ctx, logr.Discard(), gl, "g/p", &m, spec, companions, plan, issues, planComment{botID: gl.Bot.ID, runID: "s#1"})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := gl.ListIssues(ctx, "g/p", gitlab.ListIssuesOptions{Milestone: m.Title, State: "all"})
	out := planOrder(spec, plan, after)
	markCompanionGaps(out, gaps)
	return gaps, out
}

func planNote(t *testing.T, gl *countingGL, iid int64) string {
	t.Helper()
	for _, n := range gl.IssueNotes[iid] {
		if isPlanDecisions(n, gl.Bot.ID) {
			return n.Body
		}
	}
	return ""
}

// A valid target the milestone has no repo line for: the issue is created
// as a draft without a repo label, the plan comment says it is held, and the
// plan entry names the companion.
func TestPlanApplyMarksAMissingTargetCompanion(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	spec = gapSpec(spec)
	gaps, out := applyGapPlan(t, gl, m, spec, []string{"group/infra"}, repoPlan("https://gitlab.com/group/cluster"))
	if g := gaps["infra"]; g.Project != "Group/Cluster" || !g.Target || len(gaps) != 1 {
		t.Fatalf("gaps = %+v", gaps)
	}
	is := gl.Issues[1]
	if repoLabel(is.Labels) != "" || !is.HasLabel(spec.Workflow.DraftLabel) || !strings.Contains(is.Description, "Config.") {
		t.Fatalf("a draft with the plan's text and no repo label: %v\n%s", is.Labels, is.Description)
	}
	if out[0].MissingCompanion != "Group/Cluster" || !out[0].MissingCompanionTarget || out[1].MissingCompanion != "" {
		t.Fatalf("status.plan = %+v", out)
	}
	body := planNote(t, gl, 1)
	if !strings.Contains(body, "`/agent repo Group/Cluster`") || !strings.Contains(body, "autopilot holds it") {
		t.Fatalf("the plan comment names the line to add and the hold:\n%s", body)
	}
}

// A repo that is no target keeps today's line, plus the hold.
func TestPlanApplyMarksANonTargetCompanion(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	gaps, out := applyGapPlan(t, gl, m, gapSpec(spec), []string{"group/infra"}, repoPlan("group/secrets"))
	if g := gaps["infra"]; g.Project != "group/secrets" || g.Target {
		t.Fatalf("gaps = %+v", gaps)
	}
	if out[0].MissingCompanion != "group/secrets" || out[0].MissingCompanionTarget {
		t.Fatalf("status.plan = %+v", out)
	}
	body := planNote(t, gl, 1)
	if !strings.Contains(body, "none of the milestone's (they are `group/infra`)") || !strings.Contains(body, "autopilot holds it") {
		t.Fatalf("plan comment:\n%s", body)
	}

	// Without crossRepo at all, a repo is no target either.
	gl, m, spec, _ = planApplyEnv(t)
	if gaps, _ := applyGapPlan(t, gl, m, spec, nil, repoPlan("group/infra")); gaps["infra"] != (companionGap{Project: "group/infra"}) {
		t.Fatalf("gaps = %+v", gaps)
	}
}

// A companion on the milestone, and a plan without repos: no gap.
func TestPlanApplyNoGap(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	gaps, out := applyGapPlan(t, gl, m, gapSpec(spec), []string{"group/infra"}, repoPlan("group/infra"))
	if len(gaps) != 0 || out[0].MissingCompanion != "" || !gl.Issues[1].HasLabel(infraLabel) {
		t.Fatalf("gaps %+v, plan %+v, labels %v", gaps, out, gl.Issues[1].Labels)
	}
	gl, m, spec, _ = planApplyEnv(t)
	if gaps, _ := applyGapPlan(t, gl, m, spec, nil, repoPlan("")); len(gaps) != 0 {
		t.Fatalf("gaps = %+v", gaps)
	}
}

// An issue that is no draft any more is left untouched and gets no gap; an
// owner's repo label on a draft gives it its companion.
func TestPlanApplyGapOnlyForDrafts(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	spec = gapSpec(spec)
	applyGapPlan(t, gl, m, spec, nil, repoPlan(""))
	if _, err := gl.UpdateIssue(context.Background(), "g/p", 1, gitlab.UpdateIssueOptions{RemoveLabels: []string{spec.Workflow.DraftLabel}}); err != nil {
		t.Fatal(err)
	}
	gl.LabelBy(2, gitlab.User{ID: 7, Username: "alice"}, infraLabel)
	plan := repoPlan("group/cluster")
	plan.Issues[1].Repo = "group/cluster"
	if gaps, out := applyGapPlan(t, gl, m, spec, nil, plan); len(gaps) != 0 || out[0].MissingCompanion != "" {
		t.Fatalf("gaps %+v, plan %+v", gaps, out)
	}
}

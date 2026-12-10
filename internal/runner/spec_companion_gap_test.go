package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// lookupGL answers GetProject with errs[project], when there is one.
type lookupGL struct {
	*countingGL
	errs    map[string]error
	lookups int
}

func (l *lookupGL) GetProject(ctx context.Context, project string) (*gitlab.Project, error) {
	l.lookups++
	if err := l.errs[project]; err != nil {
		return nil, err
	}
	return l.countingGL.GetProject(ctx, project)
}

// applyGapPlan applies plan under repos and returns the gaps and the
// recorded plan.
func applyGapPlan(t *testing.T, gl *lookupGL, m gitlab.Milestone, spec aiv1.AgentProjectSpec, repos *planRepos, plan SpecPlan) (map[string]companionGap, []aiv1.PlannedIssue) {
	t.Helper()
	ctx := context.Background()
	issues, _ := gl.ListIssues(ctx, "g/p", gitlab.ListIssuesOptions{Milestone: m.Title, State: "all"})
	_, _, _, gaps, err := applyPlan(ctx, logr.Discard(), gl, "g/p", &m, spec, repos, plan, issues, planComment{botID: gl.Bot.ID, runID: "s#1"})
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

// An allowed project without a milestone line: the issue gets its label,
// normalized, and no gap.
func TestPlanApplyGrantsAnyAllowedProject(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	gaps, out := applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), repoPlan("https://gitlab.com/Group/Some-App"))
	if len(gaps) != 0 || out[0].MissingCompanion != "" || !gl.Issues[1].HasLabel("agent-repo::group/some-app") {
		t.Fatalf("gaps %+v, plan %+v, labels %v", gaps, out, gl.Issues[1].Labels)
	}
	if body := planNote(t, gl, 1); strings.Contains(body, "⚠️") {
		t.Fatalf("no warning for a granted companion:\n%s", body)
	}
}

// A refused project: the issue is created as a draft without a repo label,
// the plan entry names the project, and the plan comment names the reason
// and no repo line.
func TestPlanApplyMarksARefusedCompanion(t *testing.T) {
	for name, tc := range map[string]struct {
		repo, project, reason string
		errs                  map[string]error
		repos                 *planRepos
	}{
		"never-listed": {repo: "Group/Secrets", project: "group/secrets", reason: "never a valid target"},
		"home":         {repo: "g/p", project: "g/p", reason: "is the home project"},
		"not allowed":  {repo: "other/x", project: "other/x", reason: "allow-list"},
		"not found": {repo: "group/gone", project: "group/gone", reason: "does not exist",
			errs: map[string]error{"group/gone": &gitlab.Error{StatusCode: 404, Method: "GET", Path: "projects"}}},
		"no path": {repo: "not a project", project: "not a project", reason: "is no project path"},
		"off":     {repo: "group/infra", project: "group/infra", reason: "cross-repo changes are off", repos: &planRepos{home: "g/p"}},
	} {
		t.Run(name, func(t *testing.T) {
			gl, m, spec, _ := planApplyEnv(t)
			repos := tc.repos
			if repos == nil {
				repos = testPlanRepos()
			}
			gaps, out := applyGapPlan(t, &lookupGL{countingGL: gl, errs: tc.errs}, m, spec, repos, repoPlan(tc.repo))
			if g := gaps["infra"]; g.Project != tc.project || len(gaps) != 1 {
				t.Fatalf("gaps = %+v", gaps)
			}
			is := gl.Issues[1]
			if repoLabel(is.Labels) != "" || !is.HasLabel(spec.Workflow.DraftLabel) || !strings.Contains(is.Description, "Config.") {
				t.Fatalf("a draft with the plan's text and no repo label: %v\n%s", is.Labels, is.Description)
			}
			if out[0].MissingCompanion != tc.project || out[0].MissingCompanionTarget || out[1].MissingCompanion != "" {
				t.Fatalf("status.plan = %+v", out)
			}
			body := planNote(t, gl, 1)
			if !strings.Contains(body, "`"+tc.project+"`, but the cluster refuses it. Reason: ") || !strings.Contains(body, tc.reason) ||
				!strings.Contains(body, "autopilot holds it") || strings.Contains(body, "repo line") {
				t.Fatalf("the plan comment names the project, the reason and the hold:\n%s", body)
			}
		})
	}
}

// GitLab is asked once per project; a transient error that outlasts the
// retries fails the plan.
func TestPlanApplyLooksUpACompanionOnce(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	plan := repoPlan("group/infra")
	plan.Issues[1].Repo = "Group/Infra"
	lgl := &lookupGL{countingGL: gl}
	if gaps, _ := applyGapPlan(t, lgl, m, spec, testPlanRepos(), plan); len(gaps) != 0 || lgl.lookups != 1 {
		t.Fatalf("gaps %+v, %d lookups", gaps, lgl.lookups)
	}

	gl, m, spec, _ = planApplyEnv(t)
	lgl = &lookupGL{countingGL: gl, errs: map[string]error{"group/infra": &gitlab.Error{StatusCode: 503, Method: "GET", Path: "projects"}}}
	ctx := context.Background()
	if _, _, _, _, err := applyPlan(ctx, logr.Discard(), lgl, "g/p", &m, spec, testPlanRepos(), repoPlan("group/infra"), nil, planComment{botID: gl.Bot.ID, runID: "s#1"}); err == nil || lgl.lookups < 2 {
		t.Fatalf("err %v after %d lookups", err, lgl.lookups)
	}
}

// A plan without repos has no gap.
func TestPlanApplyNoGap(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	if gaps, _ := applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, nil, repoPlan("")); len(gaps) != 0 {
		t.Fatalf("gaps = %+v", gaps)
	}
}

// An issue that is no draft any more is left untouched and gets no gap; an
// owner's repo label on a draft gives it its companion.
func TestPlanApplyGapOnlyForDrafts(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), repoPlan(""))
	if _, err := gl.UpdateIssue(context.Background(), "g/p", 1, gitlab.UpdateIssueOptions{RemoveLabels: []string{spec.Workflow.DraftLabel}}); err != nil {
		t.Fatal(err)
	}
	gl.LabelBy(2, gitlab.User{ID: 7, Username: "alice"}, infraLabel)
	plan := repoPlan("group/secrets")
	plan.Issues[1].Repo = "group/secrets"
	if gaps, out := applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), plan); len(gaps) != 0 || out[0].MissingCompanion != "" {
		t.Fatalf("gaps %+v, plan %+v", gaps, out)
	}
}

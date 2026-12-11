package runner

import (
	"context"
	"slices"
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
func applyGapPlan(t *testing.T, gl *lookupGL, m gitlab.Milestone, spec aiv1.AgentProjectSpec, repos *planRepos, plan SpecPlan) (map[string][]companionGap, []aiv1.PlannedIssue) {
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
	if len(gaps) != 0 || len(out[0].MissingCompanions) != 0 || !gl.Issues[1].HasLabel("agent-repo:group/some-app") {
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
			if g := gaps["infra"]; len(g) != 1 || g[0].Project != tc.project || len(gaps) != 1 {
				t.Fatalf("gaps = %+v", gaps)
			}
			is := gl.Issues[1]
			if len(repoLabelsOf(is.Labels)) != 0 || !is.HasLabel(spec.Workflow.DraftLabel) || !strings.Contains(is.Description, "Config.") {
				t.Fatalf("a draft with the plan's text and no repo label: %v\n%s", is.Labels, is.Description)
			}
			if l := out[0].MissingCompanionList(); len(l) != 1 || l[0] != tc.project || out[0].MissingCompanion != "" || len(out[1].MissingCompanions) != 0 {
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
// owner's repo label on a draft gives it that companion, and only that one.
func TestPlanApplyGapOnlyForDrafts(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), repoPlan(""))
	if _, err := gl.UpdateIssue(context.Background(), "g/p", 1, gitlab.UpdateIssueOptions{RemoveLabels: []string{spec.Workflow.DraftLabel}}); err != nil {
		t.Fatal(err)
	}
	gl.LabelBy(2, gitlab.User{ID: 7, Username: "alice"}, "agent-repo:group/secrets")
	gl.LabelBy(2, gitlab.User{ID: 7, Username: "alice"}, infraLabel)
	plan := repoPlan("group/secrets")
	plan.Issues[1].Repo = "group/secrets"
	if gaps, out := applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), plan); len(gaps) != 0 || len(out[0].MissingCompanions) != 0 {
		t.Fatalf("gaps %+v, plan %+v", gaps, out)
	}

	// An owner's label of another project leaves the refused one's gap.
	gl.LabelBy(2, gitlab.User{ID: 7, Username: "alice"}, "agent-repo:group/c")
	plan.Issues[1].Repo, plan.Issues[1].Repos = "", []string{"group/a", "group/secrets"}
	gl.Issues[2].Labels = slices.DeleteFunc(gl.Issues[2].Labels, func(l string) bool { return l == "agent-repo:group/secrets" })
	if gaps, _ := applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), plan); len(gaps["code"]) != 1 || gaps["code"][0].Project != "group/secrets" {
		t.Fatalf("gaps %+v", gaps)
	}
}

// An item with two allowed projects gets both labels and records both in
// its marker; a refused one among two gives one gap and keeps the other's
// label.
func TestPlanApplySeveralRepos(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	plan := repoPlan("")
	plan.Issues[0].Repos = []string{"group/a", "Group/B", "group/a"}
	gaps, out := applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), plan)
	is := gl.Issues[1]
	if len(gaps) != 0 || len(out[0].MissingCompanions) != 0 || !is.HasLabel("agent-repo:group/a") || !is.HasLabel("agent-repo:group/b") || len(repoLabelsOf(is.Labels)) != 2 {
		t.Fatalf("gaps %+v, labels %v", gaps, is.Labels)
	}
	if !strings.Contains(is.Description, "<!-- ai-operator:plan-repo=group/a,group/b -->") {
		t.Fatalf("the marker records both:\n%s", is.Description)
	}

	gl, m, spec, _ = planApplyEnv(t)
	plan.Issues[0].Repos = []string{"group/a", "group/secrets"}
	gaps, out = applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), plan)
	is = gl.Issues[1]
	if g := gaps["infra"]; len(g) != 1 || g[0].Project != "group/secrets" {
		t.Fatalf("gaps = %+v", gaps)
	}
	if l := out[0].MissingCompanionList(); len(l) != 1 || l[0] != "group/secrets" || out[0].MissingCompanion != "" {
		t.Fatalf("status.plan = %+v", out[0])
	}
	if l := repoLabelsOf(is.Labels); len(l) != 1 || l[0] != "agent-repo:group/a" || !strings.Contains(is.Description, "plan-repo=group/a -->") {
		t.Fatalf("only the granted label: %v\n%s", l, is.Description)
	}
	if body := planNote(t, gl, 1); strings.Count(body, "⚠️") != 1 || !strings.Contains(body, "`group/secrets`") {
		t.Fatalf("one warning, for the refused project:\n%s", body)
	}
}

// A re-plan that drops a project removes the plan's label of it, keeps an
// owner's label, and keeps the plan's label of a project still listed.
func TestPlanApplyReplanDropsOnlyThePlansLabel(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	plan := repoPlan("")
	plan.Issues[0].Repos = []string{"group/a", "group/b"}
	applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), plan)
	gl.LabelBy(1, gitlab.User{ID: 7, Username: "alice"}, "agent-repo:group/c")

	plan.Issues[0].Repos = []string{"group/a"}
	before := len(gl.LabelEvents[1])
	applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), plan)
	is := gl.Issues[1]
	if !is.HasLabel("agent-repo:group/a") || is.HasLabel("agent-repo:group/b") || !is.HasLabel("agent-repo:group/c") {
		t.Fatalf("labels %v", is.Labels)
	}
	if len(gl.LabelEvents[1]) != before+1 {
		t.Fatalf("only group/b's label changes: %+v", gl.LabelEvents[1][before:])
	}
	if !strings.Contains(is.Description, "<!-- ai-operator:plan-repo=group/a -->") {
		t.Fatalf("the marker keeps the plan's projects only:\n%s", is.Description)
	}
}

// A plan-set label recorded in an old single-value marker, in the old scoped
// form, is removed by a re-plan without it.
func TestPlanApplyReadsTheOldMarker(t *testing.T) {
	gl, m, spec, _ := planApplyEnv(t)
	applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), repoPlan(""))
	gl.Issues[1].Description += "\n<!-- ai-operator:plan-repo=group/infra -->"
	gl.LabelBy(1, gl.Bot, "agent-repo::group/infra")

	plan := repoPlan("")
	plan.Issues[0].Repos = []string{"group/a"}
	applyGapPlan(t, &lookupGL{countingGL: gl}, m, spec, testPlanRepos(), plan)
	if l := repoLabelsOf(gl.Issues[1].Labels); len(l) != 1 || l[0] != "agent-repo:group/a" {
		t.Fatalf("labels %v", gl.Issues[1].Labels)
	}
}

func TestPlanRepoProjects(t *testing.T) {
	for desc, want := range map[string][]string{
		"x":                                      nil,
		"<!-- ai-operator:plan-repo=Group/A -->": {"group/a"},
		"<!-- ai-operator:plan-repo=g/a,G/B/ -->":     {"g/a", "g/b"},
		"<!-- ai-operator:plan-repo=g/a,,g/b -->\nok": {"g/a", "g/b"},
	} {
		if got := planRepoProjects(desc); !slices.Equal(got, want) {
			t.Errorf("planRepoProjects(%q) = %q, want %q", desc, got, want)
		}
	}
}

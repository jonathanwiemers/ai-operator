package ui

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// withCompanionTargets gives shop the companion targets of the %82 replay:
// an infra repo with autoMerge and a docs repo without.
func withCompanionTargets(t *testing.T, env *testEnv) {
	t.Helper()
	var ap aiv1.AgentProject
	if err := env.reader.Get(context.Background(), client.ObjectKey{Namespace: "team-a", Name: "shop"}, &ap); err != nil {
		t.Fatal(err)
	}
	ap.Spec.CrossRepo = &aiv1.CrossRepoSpec{Targets: []aiv1.CrossRepoTarget{
		{Project: "jo.wiemers/infra/cluster", Paths: []string{"clusters/"}, AutoMerge: true},
		{Project: "acme/docs", Paths: []string{"docs/"}},
	}}
	if err := env.reader.Update(context.Background(), &ap); err != nil {
		t.Fatal(err)
	}
}

func TestPlanViewCompanions(t *testing.T) {
	env, _ := planSteerer(t)
	var v PlanView
	if code := env.get(t, shopPlans+"/shop-plan-new", &v); code != http.StatusOK || v.CompanionTargets == nil || len(v.CompanionTargets) != 0 {
		t.Fatalf("without targets: %d %+v", code, v.CompanionTargets)
	}
	withCompanionTargets(t, env)
	pl := env.getPlan(t, "shop-plan-new")
	pl.Status.Drafts = []aiv1.PlanDraft{{Key: 1, Title: "Web", Draft: "x", Revision: 1, Companions: []string{"jo.wiemers/infra/cluster"}}}
	if err := env.reader.Status().Update(context.Background(), pl); err != nil {
		t.Fatal(err)
	}
	if code := env.get(t, shopPlans+"/shop-plan-new", &v); code != http.StatusOK || len(v.CompanionTargets) != 2 ||
		!reflect.DeepEqual(v.CompanionTargets[0], PlanCompanionTarget{Project: "jo.wiemers/infra/cluster", Paths: []string{"clusters/"}, AutoMerge: true}) || !slices.Equal(firstDraft(v).Companions, []string{"jo.wiemers/infra/cluster"}) {
		t.Fatalf("with targets: %d %+v %+v", code, v.CompanionTargets, v.Drafts)
	}
}

func TestPlanMilestoneRepos(t *testing.T) {
	env, fake := planSteerer(t)
	withCompanionTargets(t, env)
	body := planMilestoneBody(true, true)
	body["description"] = "## Goal\n\nRefunds.\n/agent repo jo.wiemers/infra/cluster\n/agent repo other/repo\n"
	body["repos"] = []map[string]any{{"project": "acme/docs", "merge": false}, {"project": "Jo.Wiemers/infra/cluster/", "merge": true}}
	if code, out := env.postJSON(t, newPlanMilestone, body); code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	desc := fake.Milestones[0].Description
	if !strings.HasSuffix(desc, "\n/agent repo acme/docs\n/agent repo jo.wiemers/infra/cluster merge") ||
		strings.Count(desc, "infra/cluster") != 1 || !strings.Contains(desc, "/agent repo other/repo\n") {
		t.Errorf("description:\n%s", desc)
	}
}

func TestPlanMilestoneReposRefused(t *testing.T) {
	infra := map[string]any{"project": "jo.wiemers/infra/cluster", "merge": true}
	many := make([]map[string]any, maxCompanionRepos+1)
	for i := range many {
		many[i] = infra
	}
	for name, c := range map[string]struct {
		repos   []map[string]any
		targets bool
		want    string
	}{
		"unknown":    {[]map[string]any{{"project": "acme/other"}}, true, "`acme/other` is no companion target of the project"},
		"no targets": {[]map[string]any{infra}, false, "`jo.wiemers/infra/cluster` is no companion target of the project"},
		"duplicate":  {[]map[string]any{infra, {"project": "jo.wiemers/infra/cluster/"}}, true, "`jo.wiemers/infra/cluster/` is named twice"},
		"too many":   {many, true, "name at most 10 companion repositories"},
	} {
		t.Run(name, func(t *testing.T) {
			env, fake := planSteerer(t)
			if c.targets {
				withCompanionTargets(t, env)
			}
			body := planMilestoneBody(true, true)
			body["repos"] = c.repos
			code, out := env.postJSON(t, newPlanMilestone, body)
			if code != http.StatusUnprocessableEntity || out["field"] != "repos" || out["error"] != c.want || len(fake.Milestones) != 0 {
				t.Errorf("got %d %v, %d milestones", code, out, len(fake.Milestones))
			}
			if d := planDraft(env.getPlan(t, "shop-plan-new")); d.CreatedMilestoneIID != 0 {
				t.Errorf("the draft stayed claimed: %+v", d)
			}
		})
	}
}

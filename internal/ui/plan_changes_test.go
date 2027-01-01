package ui

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestDraftChanges(t *testing.T) {
	first, later := metav1.NewTime(time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)), metav1.NewTime(time.Date(2027, 1, 1, 9, 5, 0, 0, time.UTC))
	prev := func(text string, undone bool) *aiv1.PlanDraftVersion {
		return &aiv1.PlanDraftVersion{Title: "T", Draft: text, Undone: undone}
	}
	const text = "- R1 Page\n- R2 List"
	reqs := func(one, two PlanChange) []PlanRequirement {
		return []PlanRequirement{{"1", "Page", one}, {"2", "List", two}}
	}
	old, none := aiv1.PlanDraft{Key: 1, CreatedAt: &first}, []PlanRequirement{}
	for name, c := range map[string]struct {
		d    aiv1.PlanDraft
		with aiv1.PlanDraft
		want draftChange
	}{
		"the first answer":       {aiv1.PlanDraft{CreatedAt: &first}, old, draftChange{reqs("", ""), none, "", false, false}},
		"added to an older one":  {aiv1.PlanDraft{CreatedAt: &later}, old, draftChange{reqs("", ""), none, PlanChangeNew, false, false}},
		"older than the field":   {aiv1.PlanDraft{}, old, draftChange{reqs("", ""), none, "", false, false}},
		"beside one of before":   {aiv1.PlanDraft{CreatedAt: &first}, aiv1.PlanDraft{Key: 1}, draftChange{reqs("", ""), none, PlanChangeNew, false, false}},
		"changed":                {aiv1.PlanDraft{Previous: prev("- R1 Page\n- R2 Export", false)}, old, draftChange{reqs("", "changed"), none, PlanChangeChanged, true, false}},
		"added and removed":      {aiv1.PlanDraft{Previous: prev("- R1 Page\n- R3 Export", false)}, old, draftChange{reqs("", "new"), []PlanRequirement{{Number: "3", Title: "Export"}}, PlanChangeChanged, true, false}},
		"whitespace alone":       {aiv1.PlanDraft{Previous: prev("- R1  Page\n\n- R2 List\n", false)}, old, draftChange{reqs("", ""), none, "", true, false}},
		"undone":                 {aiv1.PlanDraft{Previous: prev("- R1 Other", true)}, old, draftChange{reqs("", ""), none, "", true, true}},
		"being created":          {aiv1.PlanDraft{CreatedMilestoneIID: draftCreating, Previous: prev("x", false)}, old, draftChange{reqs("", ""), none, "", false, false}},
		"created, added later":   {aiv1.PlanDraft{CreatedMilestoneIID: 7, CreatedAt: &later}, old, draftChange{reqs("", ""), none, "", false, false}},
		"only companions differ": {aiv1.PlanDraft{Companions: []string{"g/p"}, Previous: prev(text, false)}, old, draftChange{reqs("", ""), none, PlanChangeChanged, true, false}},
	} {
		c.d.Key, c.d.Title, c.d.Draft = 2, "T", text
		if got := draftChanges([]aiv1.PlanDraft{c.with, c.d}, 1); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n%+v\nwant\n%+v", name, got, c.want)
		}
	}
}

// The plan's answer has the marks, and never the previous text.
func TestPlanViewChanges(t *testing.T) {
	env := planWriterEnv(t, "leads")
	updateStatus(t, env, "shop-plan-new", func(pl *aiv1.AgentPlan) {
		pl.Status.Drafts = []aiv1.PlanDraft{{Key: 1, Draft: "- R1 Page", Revision: 2, Previous: &aiv1.PlanDraftVersion{Draft: "- R1 Page\n- R2 List. Secret words."}}}
	})
	var v PlanView
	if code := env.get(t, shopPlans+"/shop-plan-new", &v); code != http.StatusOK || len(v.Drafts) != 1 {
		t.Fatalf("get: %d %+v", code, v)
	}
	if d := v.Drafts[0]; !d.CanUndo || d.Undone || d.Change != PlanChangeChanged || len(d.Requirements) != 1 || len(d.Removed) != 1 || d.Removed[0].Title != "List." {
		t.Errorf("draft %+v", d)
	}
	if _, _, raw := env.getText(t, shopPlans+"/shop-plan-new"); !strings.Contains(raw, "R1 Page") || strings.Contains(raw, "Secret") {
		t.Errorf("the answer: %s", raw)
	}
}

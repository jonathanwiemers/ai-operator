package ui

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

const sourceSHA = "0123456789abcdef0123456789abcdef01234567"

// sourceEntries are shop's Dependencies entries for the source tests.
func sourceEntries() []aiv1.DependencyEntry {
	assessed := func(mr int64, h aiv1.DependencyHandover) aiv1.DependencyEntry {
		return aiv1.DependencyEntry{MR: mr, Title: "Update typescript to v7", SourceBranch: "renovate/typescript-7.x",
			WebURL: "https://gitlab.example.com/acme/shop/-/merge_requests/750", State: aiv1.DependencyAssessed,
			AssessedSHA: sourceSHA, Verdict: aiv1.VerdictRisky, Handover: h}
	}
	queued := assessed(747, aiv1.HandoverQueued)
	queued.HandedOver = &aiv1.DependencyUpdateRef{MR: 747}
	return []aiv1.DependencyEntry{
		assessed(750, ""),
		assessed(749, aiv1.HandoverWaiting),
		assessed(745, aiv1.HandoverPlanned),
		{MR: 748, Title: "Update node", State: aiv1.DependencyPending},
		queued,
		assessed(746, aiv1.HandoverQueued),
		assessed(744, aiv1.HandoverMerged),
	}
}

// enableDependencies turns dependency updates on for shop (when on) and
// gives it a Dependencies task with sourceEntries.
func enableDependencies(t *testing.T, env *testEnv, on bool) {
	t.Helper()
	ctx := context.Background()
	var ap aiv1.AgentProject
	if err := env.reader.Get(ctx, client.ObjectKey{Namespace: "team-a", Name: "shop"}, &ap); err != nil {
		t.Fatal(err)
	}
	ap.Spec.DependencyUpdates.Enabled = on
	if err := env.reader.Update(ctx, &ap); err != nil {
		t.Fatal(err)
	}
	if err := env.reader.Create(ctx, depsTask("team-a", "shop", nil, sourceEntries()...)); err != nil {
		t.Fatal(err)
	}
}

func withSource(mr int64) map[string]any {
	return map[string]any{"title": "TS 7", "message": "plan it", "source": map[string]any{"dependencyUpdate": map[string]any{"mr": mr}}}
}

func TestCreatePlanSourceRefused(t *testing.T) {
	env := planWriterEnv(t, "leads")
	enableDependencies(t, env, true)
	// shop-plan-live links 749; a plan that failed without a milestone or is
	// being deleted does not block (planLinksMR).
	live := &aiv1.AgentPlan{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "shop-plan-live"},
		Spec: aiv1.AgentPlanSpec{ProjectRef: "shop", Title: "Plan typescript update", CreatedBy: "bea",
			Source: &aiv1.PlanSource{DependencyUpdate: &aiv1.PlanDependencyUpdate{MR: 749, SourceBranch: "b", AssessedSHA: sourceSHA}}}}
	if err := env.reader.Create(context.Background(), live); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		body any
		want string
	}{
		"unknown MR":          {withSource(1), "!1 is not an assessed Renovate merge request of this project"},
		"pending":             {withSource(748), "!748 is not an assessed"},
		"queue fix":           {withSource(747), "!747's fix is in the loose issues queue"},
		"queued":              {withSource(746), "!746 is queued already"},
		"merged":              {withSource(744), "!744 is merged already"},
		"no dependencyUpdate": {map[string]any{"message": "m", "source": map[string]any{}}, "dependencyUpdate.mr"},
		"mr 0":                {map[string]any{"message": "m", "source": map[string]any{"dependencyUpdate": map[string]any{"mr": 0}}}, "dependencyUpdate.mr"},
	} {
		code, out := env.postJSON(t, shopPlans, tc.body)
		if msg, _ := out["error"].(string); code != http.StatusBadRequest || out["field"] != "source" || !strings.Contains(msg, tc.want) {
			t.Errorf("%s: %d %v, want 400 on source with %q", name, code, out, tc.want)
		}
	}
	code, out := env.postJSON(t, shopPlans, withSource(749))
	if code != http.StatusConflict || out["error"] != `!749 is planned in "Plan typescript update" (shop-plan-live) already` {
		t.Errorf("linked: %d %v", code, out)
	}
	// A bad title still wins over the source.
	if code, out := env.postJSON(t, shopPlans, map[string]any{"title": "a\nb", "message": "m", "source": map[string]any{}}); code != http.StatusBadRequest || out["field"] != "title" {
		t.Errorf("title first: %d %v", code, out)
	}
	// None of the refusals used up the hourly limit, and none created a plan.
	for i := range plansPerWindow {
		if ok, _ := env.server.planCreates.Allow("ada@example.com", time.Now()); !ok {
			t.Fatalf("limit used up after %d", i)
		}
	}
	var list aiv1.AgentPlanList
	if err := env.reader.List(context.Background(), &list); err != nil || len(list.Items) != 4 {
		t.Errorf("plans: %d %v", len(list.Items), err)
	}
}

func TestCreatePlanSourceProjectOff(t *testing.T) {
	env := planWriterEnv(t, "leads")
	enableDependencies(t, env, false)
	if code, out := env.postJSON(t, shopPlans, withSource(750)); code != http.StatusBadRequest || out["field"] != "source" {
		t.Errorf("dependency updates off: %d %v", code, out)
	}
}

func TestPlanLinksMR(t *testing.T) {
	src := &aiv1.PlanSource{DependencyUpdate: &aiv1.PlanDependencyUpdate{MR: 750}}
	now := metav1.Now()
	for name, tc := range map[string]struct {
		pl   aiv1.AgentPlan
		want bool
	}{
		"idle":                   {aiv1.AgentPlan{Spec: aiv1.AgentPlanSpec{Source: src}, Status: aiv1.AgentPlanStatus{Phase: aiv1.AgentPlanIdle}}, true},
		"other MR":               {aiv1.AgentPlan{Spec: aiv1.AgentPlanSpec{Source: &aiv1.PlanSource{DependencyUpdate: &aiv1.PlanDependencyUpdate{MR: 1}}}}, false},
		"no source":              {aiv1.AgentPlan{}, false},
		"empty source":           {aiv1.AgentPlan{Spec: aiv1.AgentPlanSpec{Source: &aiv1.PlanSource{}}}, false},
		"deleting":               {aiv1.AgentPlan{ObjectMeta: metav1.ObjectMeta{DeletionTimestamp: &now}, Spec: aiv1.AgentPlanSpec{Source: src}}, false},
		"failed":                 {aiv1.AgentPlan{Spec: aiv1.AgentPlanSpec{Source: src}, Status: aiv1.AgentPlanStatus{Phase: aiv1.AgentPlanFailed}}, false},
		"failed after milestone": {aiv1.AgentPlan{Spec: aiv1.AgentPlanSpec{Source: src}, Status: aiv1.AgentPlanStatus{Phase: aiv1.AgentPlanFailed, Drafts: []aiv1.PlanDraft{{Key: 1}, {Key: 2, CreatedMilestoneIID: 9}}}}, true},
		"failed, old milestone":  {aiv1.AgentPlan{Spec: aiv1.AgentPlanSpec{Source: src}, Status: aiv1.AgentPlanStatus{Phase: aiv1.AgentPlanFailed, CreatedMilestoneIID: 9}}, true},
		"created":                {aiv1.AgentPlan{Spec: aiv1.AgentPlanSpec{Source: src}, Status: aiv1.AgentPlanStatus{Phase: aiv1.AgentPlanCreated}}, true},
	} {
		if got := planLinksMR(&tc.pl, 750); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestPlanSourceBuilt(t *testing.T) {
	ap := &aiv1.AgentProject{Spec: aiv1.AgentProjectSpec{DependencyUpdates: aiv1.DependencyUpdatesSpec{Enabled: true}}}
	failed := aiv1.AgentPlan{ObjectMeta: metav1.ObjectMeta{Name: "failed"}, Spec: aiv1.AgentPlanSpec{
		Source: &aiv1.PlanSource{DependencyUpdate: &aiv1.PlanDependencyUpdate{MR: 750}}}, Status: aiv1.AgentPlanStatus{Phase: aiv1.AgentPlanFailed}}
	sc := planScope{Project: ap, Tasks: []aiv1.AgentTask{*depsTask("team-a", "shop", nil, sourceEntries()...)}, Plans: []aiv1.AgentPlan{failed}}
	for _, mr := range []int64{750, 749, 745} {
		src, status, msg := planSource(sc, &planSourceRequest{DependencyUpdate: &struct {
			MR int64 `json:"mr"`
		}{MR: mr}})
		want := aiv1.PlanDependencyUpdate{MR: mr, SourceBranch: "renovate/typescript-7.x", AssessedSHA: sourceSHA}
		if status != 0 || src == nil || src.DependencyUpdate == nil || *src.DependencyUpdate != want {
			t.Errorf("!%d: %v %d %q", mr, src, status, msg)
		}
	}
}

func TestCreatePlanWithSource(t *testing.T) {
	env := planCreateEnv(t, "leads")
	enableDependencies(t, env, true)
	code, out := env.postJSON(t, shopPlans, withSource(750))
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	name, _ := out["name"].(string)
	sameJSON(t, out["source"], `{"dependencyUpdate":{"mr":750,"title":"Update typescript to v7","url":"https://gitlab.example.com/acme/shop/-/merge_requests/750"}}`)
	var pl aiv1.AgentPlan
	if err := env.reader.Get(context.Background(), client.ObjectKey{Namespace: "team-a", Name: name}, &pl); err != nil {
		t.Fatal(err)
	}
	want := aiv1.PlanDependencyUpdate{MR: 750, SourceBranch: "renovate/typescript-7.x", AssessedSHA: sourceSHA}
	if pl.Spec.Source == nil || pl.Spec.Source.DependencyUpdate == nil || *pl.Spec.Source.DependencyUpdate != want {
		t.Errorf("spec.source: %+v", pl.Spec.Source)
	}
	var got PlanView
	if code := env.get(t, shopPlans+"/"+name, &got); code != http.StatusOK || got.Source == nil || got.Source.DependencyUpdate.Title != "Update typescript to v7" {
		t.Errorf("get: %d %+v", code, got.Source)
	}
	if _, list := shopPlanList(t, env); list[name].Source == nil || *list[name].Source.DependencyUpdate != (PlanDependencyUpdateView{MR: 750}) {
		t.Errorf("list item: %+v", list[name].Source)
	}
	code, out = env.postJSON(t, shopPlans, withSource(750))
	if msg, _ := out["error"].(string); code != http.StatusConflict || !strings.Contains(msg, `"TS 7" (`+name+`)`) {
		t.Errorf("second plan: %d %v", code, out)
	}
}

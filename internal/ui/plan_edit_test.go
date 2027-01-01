package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func (e *testEnv) getPlan(t *testing.T, name string) *aiv1.AgentPlan {
	t.Helper()
	return get[aiv1.AgentPlan](t, e, name)
}

// send sends body as JSON with method and decodes the answer into out.
func (e *testEnv) send(t *testing.T, method, path string, body, out any) int {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, e.srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		_ = json.Unmarshal(raw, out)
	}
	return resp.StatusCode
}

type draftEdit struct {
	BaseRevision int64  `json:"baseRevision"`
	Draft        string `json:"draft"`
}

const newDraft = shopPlans + "/shop-plan-new/draft"

// firstDraft is v's first draft, zero without drafts.
func firstDraft(v PlanView) PlanDraftView {
	if len(v.Drafts) == 0 {
		return PlanDraftView{}
	}
	return v.Drafts[0]
}

func TestSavePlanDraft(t *testing.T) {
	env := planWriterEnv(t, "leads")
	var got PlanView
	if code := env.send(t, http.MethodPut, newDraft, draftEdit{0, "## Goal\n\nOwner's words."}, &got); code != http.StatusOK {
		t.Fatalf("save: %d", code)
	}
	if d := firstDraft(got); len(got.Drafts) != 1 || d.Draft != "## Goal\n\nOwner's words." || d.Revision != 1 || d.By != "owner" || d.Key != 1 || !got.Permissions.Steer {
		t.Errorf("view: %+v", got)
	}
	pl := env.getPlan(t, "shop-plan-new")
	if s, d := pl.Status, planDraft(pl); d.Draft != firstDraft(got).Draft || d.Revision != 1 || d.By != "owner" || d.Key != 1 || s.DraftSeq != 1 || s.Phase != aiv1.AgentPlanIdle {
		t.Errorf("status: %+v", s)
	}

	// The next edit builds on revision 1; an edit of revision 0 is stale.
	if code := env.send(t, http.MethodPut, newDraft, draftEdit{1, "## Goal\n\nSecond."}, &got); code != http.StatusOK || firstDraft(got).Revision != 2 {
		t.Fatalf("second save: %d %+v", code, got)
	}
	var stale PlanView
	if code := env.send(t, http.MethodPut, newDraft, draftEdit{1, "stale"}, &stale); code != http.StatusConflict {
		t.Fatalf("stale: %d", code)
	}
	if d := firstDraft(stale); d.Draft != "## Goal\n\nSecond." || d.Revision != 2 || stale.Name != "shop-plan-new" {
		t.Errorf("stale answer is not the current view: %+v", stale)
	}
	if s := planDraft(env.getPlan(t, "shop-plan-new")); s.Draft != "## Goal\n\nSecond." || s.Revision != 2 {
		t.Errorf("stale edit saved: %+v", s)
	}
}

func TestSavePlanDraftRefused(t *testing.T) {
	env := planWriterEnv(t, "leads")
	var out map[string]any
	if code := env.send(t, http.MethodPut, newDraft, draftEdit{0, strings.Repeat("<", maxPlanDraft+1)}, &out); code != http.StatusBadRequest || out["field"] != "draft" {
		t.Errorf("too large: %d %v", code, out)
	}
	// 64 KiB that JSON escapes to six times the size still fit.
	if code := env.send(t, http.MethodPut, newDraft, draftEdit{0, strings.Repeat("<", maxPlanDraft)}, nil); code != http.StatusOK {
		t.Errorf("64 KiB: %d", code)
	}
	if code := env.send(t, http.MethodPut, shopPlans+"/shop-plan-old/draft", draftEdit{4, "late"}, nil); code != http.StatusConflict {
		t.Errorf("created plan: %d", code)
	}
	if code := env.send(t, http.MethodPut, newDraft, "not an object", nil); code != http.StatusBadRequest {
		t.Errorf("invalid body: %d", code)
	}
	if code := env.send(t, http.MethodPut, shopPlans+"/nope/draft", draftEdit{0, "x"}, nil); code != http.StatusNotFound {
		t.Errorf("unknown plan: %d", code)
	}
	if s := planDraft(env.getPlan(t, "shop-plan-old")); s.Draft != "# Refunds" || s.Revision != 4 {
		t.Errorf("created plan changed: %+v", s)
	}
}

// The cache may lag behind the agent's draft: the resourceVersion conflict is
// a 409 with the agent's draft, read from the API.
func TestSavePlanDraftResourceVersionConflict(t *testing.T) {
	env := planEnv(t, true, "leads")
	writer := interceptor.NewClient(env.reader.(client.WithWatch), interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			agent := env.getPlan(t, obj.GetName())
			agent.Status.Drafts, agent.Status.DraftSeq = []aiv1.PlanDraft{{Key: 1, Draft: "## Agent", Revision: 1, By: "agent"}}, 1
			if err := c.Status().Update(ctx, agent); err != nil {
				t.Fatal(err)
			}
			return c.SubResource(sub).Patch(ctx, obj, patch, opts...)
		},
	})
	env.server.SetResearchWriter(writer)
	var got PlanView
	if code := env.send(t, http.MethodPut, newDraft, draftEdit{0, "## Owner"}, &got); code != http.StatusConflict {
		t.Fatalf("conflict: %d", code)
	}
	if d := firstDraft(got); d.Draft != "## Agent" || d.Revision != 1 || d.By != "agent" {
		t.Errorf("view: %+v", got)
	}
	if s := planDraft(env.getPlan(t, "shop-plan-new")); s.Draft != "## Agent" {
		t.Errorf("owner's edit overwrote the agent's: %+v", s)
	}
}

func TestRaisePlanBudget(t *testing.T) {
	env := planWriterEnv(t, "leads")
	budget := shopPlans + "/shop-plan-new/budget"
	for _, v := range []string{"5", "4.99", "20.01", "0", "-1", "ten", ""} {
		var out map[string]any
		if code := env.send(t, http.MethodPost, budget, map[string]string{"maxBudgetUSD": v}, &out); code != http.StatusBadRequest || out["field"] != "maxBudgetUSD" {
			t.Errorf("%q: %d %v", v, code, out)
		}
	}
	if code := env.send(t, http.MethodPost, budget, map[string]float64{"maxBudgetUSD": 10}, nil); code != http.StatusBadRequest {
		t.Errorf("a number: %d", code)
	}
	if b := env.getPlan(t, "shop-plan-new").Spec.MaxBudgetUSD; b != "" {
		t.Fatalf("refused raise saved: %q", b)
	}

	var got PlanView
	if code := env.send(t, http.MethodPost, budget, map[string]string{"maxBudgetUSD": "$7.5"}, &got); code != http.StatusOK || got.BudgetUSD != "7.5000" {
		t.Fatalf("raise: %d %+v", code, got)
	}
	if code := env.send(t, http.MethodPost, budget, map[string]string{"maxBudgetUSD": "7.50"}, nil); code != http.StatusBadRequest {
		t.Errorf("same cap again: %d", code)
	}
	if code := env.send(t, http.MethodPost, budget, map[string]string{"maxBudgetUSD": "20"}, &got); code != http.StatusOK || got.BudgetUSD != "20.0000" {
		t.Errorf("up to the limit: %d %+v", code, got)
	}
	if b := env.getPlan(t, "shop-plan-new").Spec.MaxBudgetUSD; b != "20.0000" {
		t.Errorf("spec: %q", b)
	}
}

func TestPlanEditAccess(t *testing.T) {
	cases := []struct {
		name   string
		chat   bool
		writer bool
		roles  []string
		owners []string
		want   int
	}{
		{"viewer", true, true, []string{"devs"}, nil, http.StatusForbidden},
		{"steer, not an owner-subject", true, true, []string{"leads"}, []string{"bea"}, http.StatusForbidden},
		{"no view of the project", true, true, nil, nil, http.StatusNotFound},
		{"without chat", false, true, []string{"leads"}, nil, http.StatusNotFound},
		{"without writer", true, false, []string{"leads"}, nil, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := planEnv(t, tc.chat, tc.roles...)
			if tc.writer {
				env.server.SetResearchWriter(env.reader)
			}
			if tc.owners != nil {
				setOwners(t, env, tc.owners...)
			}
			if code := env.send(t, http.MethodPut, newDraft, draftEdit{0, "x"}, nil); code != tc.want {
				t.Errorf("draft: %d, want %d", code, tc.want)
			}
			if code := env.send(t, http.MethodPost, shopPlans+"/shop-plan-new/budget", map[string]string{"maxBudgetUSD": "6"}, nil); code != tc.want {
				t.Errorf("budget: %d, want %d", code, tc.want)
			}
			if pl := env.getPlan(t, "shop-plan-new"); len(pl.Status.Drafts) != 0 || pl.Spec.MaxBudgetUSD != "" {
				t.Errorf("plan changed: %+v %+v", pl.Spec, pl.Status)
			}
		})
	}
}

func undoBody(key, base int64) map[string]any {
	return map[string]any{"key": key, "baseRevision": base, "undo": true}
}

// A plan from before the update: its first change can be undone, and a second
// undo is a redo. Companions and title go along.
func TestUndoPlanDraft(t *testing.T) {
	env := planWriterEnv(t, "leads")
	pl := env.getPlan(t, "shop-plan-new")
	pl.Status.Drafts, pl.Status.DraftSeq = []aiv1.PlanDraft{{Key: 1, Title: "One", Draft: "## One", Revision: 3, By: "agent", Companions: []string{"g/p"}}}, 1
	if err := env.reader.Status().Update(context.Background(), pl); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if code := env.send(t, http.MethodPut, newDraft, undoBody(1, 3), &out); code != http.StatusConflict || out["error"] != "the draft has no previous version" {
		t.Fatalf("no previous version: %d %v", code, out)
	}
	if code := env.send(t, http.MethodPut, newDraft, map[string]any{"key": 1, "baseRevision": 3, "draft": "## Two", "title": "Two"}, nil); code != http.StatusOK {
		t.Fatalf("save: %d", code)
	}
	for _, c := range []struct {
		base        int64
		title, text string
		undone      bool
	}{{4, "One", "## One", true}, {5, "Two", "## Two", false}} {
		var got PlanView
		if code := env.send(t, http.MethodPut, newDraft, undoBody(1, c.base), &got); code != http.StatusOK || firstDraft(got).Draft != c.text {
			t.Fatalf("undo of %d: %d %+v", c.base, code, got.Drafts)
		}
		d := env.getPlan(t, "shop-plan-new").Status.Drafts[0]
		if d.Title != c.title || d.Draft != c.text || d.By != "owner" || d.Revision != c.base+1 || len(d.Companions) != 1 || d.Previous.Undone != c.undone {
			t.Errorf("undo of %d: %+v, previous %+v", c.base, d, d.Previous)
		}
	}
}

// A refused undo changes nothing; a newer version and a created draft come
// back in the current view.
func TestUndoPlanDraftRefused(t *testing.T) {
	prev := &aiv1.PlanDraftVersion{Draft: "## Before", By: "agent"}
	for name, c := range map[string]struct {
		body    map[string]any
		iid     int64
		phase   aiv1.AgentPlanPhase
		code    int
		view    bool
		message string
	}{
		"a newer version": {undoBody(1, 1), 0, aiv1.AgentPlanIdle, http.StatusConflict, true, ""},
		"created":         {undoBody(1, 2), 41, aiv1.AgentPlanCreated, http.StatusConflict, true, ""},
		"being created":   {undoBody(1, 2), draftCreating, aiv1.AgentPlanIdle, http.StatusConflict, true, ""},
		"a failed plan":   {undoBody(1, 2), 0, aiv1.AgentPlanFailed, http.StatusConflict, false, "the plan has failed"},
		"an unknown key":  {undoBody(7, 2), 0, aiv1.AgentPlanIdle, http.StatusNotFound, false, "not found"},
		"with a text": {map[string]any{"key": 1, "baseRevision": 2, "undo": true, "draft": ""}, 0, aiv1.AgentPlanIdle,
			http.StatusBadRequest, false, "undo takes no draft and no title"},
	} {
		t.Run(name, func(t *testing.T) {
			env := planWriterEnv(t, "leads")
			pl := env.getPlan(t, "shop-plan-new")
			pl.Status.Phase, pl.Status.DraftSeq = c.phase, 1
			pl.Status.Drafts = []aiv1.PlanDraft{{Key: 1, Draft: "## Now", Revision: 2, By: "agent", CreatedMilestoneIID: c.iid, Previous: prev}}
			if err := env.reader.Status().Update(context.Background(), pl); err != nil {
				t.Fatal(err)
			}
			var got struct {
				PlanView
				Error string `json:"error"`
			}
			if code := env.send(t, http.MethodPut, newDraft, c.body, &got); code != c.code || got.Error != c.message {
				t.Errorf("%d %q", code, got.Error)
			}
			if c.view != (len(got.Drafts) == 1 && got.Drafts[0].Draft == "## Now" && got.Drafts[0].Revision == 2) {
				t.Errorf("view: %+v", got.Drafts)
			}
			if d := env.getPlan(t, "shop-plan-new").Status.Drafts[0]; d.Draft != "## Now" || d.Revision != 2 || d.Previous.Draft != prev.Draft {
				t.Errorf("changed: %+v", d)
			}
		})
	}
}

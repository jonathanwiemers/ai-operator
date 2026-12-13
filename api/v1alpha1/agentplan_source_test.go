package v1alpha1

import (
	"context"
	"strings"
	"testing"

	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/cel"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

const testSHA = "0123456789abcdef0123456789abcdef01234567"

// planObj is an AgentPlan with the given spec.source (none for nil) and one
// chat message per entry of msgs.
func planObj(source map[string]any, msgs ...string) map[string]any {
	s := map[string]any{"projectRef": "shop", "createdBy": "alice"}
	if source != nil {
		s["source"] = source
	}
	var chat []any
	for _, m := range msgs {
		chat = append(chat, map[string]any{"id": int64(len(chat) + 1), "kind": "message", "text": m, "author": "alice", "at": "2026-12-06T10:00:00Z"})
	}
	if chat != nil {
		s["chatMessages"] = chat
	}
	return map[string]any{"apiVersion": "ai.wiemers.me/v1alpha1", "kind": "AgentPlan", "metadata": map[string]any{"name": "p"}, "spec": s}
}

func depSource(mr int64, branch, sha string) map[string]any {
	return map[string]any{"dependencyUpdate": map[string]any{"mr": mr, "sourceBranch": branch, "assessedSHA": sha}}
}

func TestPlanSourceSchema(t *testing.T) {
	crd := loadCRD(t, "agentplans")
	if _, errs := crd.admit(planObj(depSource(750, "renovate/typescript-7.x", testSHA))); len(errs) > 0 {
		t.Fatalf("valid source: %v", errs)
	}
	for _, tc := range []struct {
		name, want string
		src        map[string]any
	}{
		{"mr 0", "spec.source.dependencyUpdate.mr", depSource(0, "b", testSHA)},
		{"short sha", "spec.source.dependencyUpdate.assessedSHA", depSource(1, "b", "abc")},
		{"upper sha", "spec.source.dependencyUpdate.assessedSHA", depSource(1, "b", strings.ToUpper(testSHA))},
		{"empty branch", "spec.source.dependencyUpdate.sourceBranch", depSource(1, "", testSHA)},
		{"missing mr", "spec.source.dependencyUpdate.mr", map[string]any{"dependencyUpdate": map[string]any{"sourceBranch": "b", "assessedSHA": testSHA}}},
	} {
		if _, errs := crd.admit(planObj(tc.src)); !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: %v, want an error on %s", tc.name, errs, tc.want)
		}
	}
}

// TestPlanSourceImmutable evaluates the transition rule on AgentPlanSpec like
// the API server does on update.
func TestPlanSourceImmutable(t *testing.T) {
	crd := loadCRD(t, "agentplans")
	if v := crd.structural.Properties["spec"].XValidations; len(v) != 2 || v[0].Message != "spec.source is immutable" {
		t.Fatalf("rule: %+v", v)
	}
	validator := cel.NewValidator(crd.structural, true, 1_000_000)
	if validator == nil {
		t.Fatal("no CEL validator for the CRD")
	}
	src := depSource(750, "renovate/typescript-7.x", testSHA)
	for _, tc := range []struct {
		name     string
		old, new map[string]any
		reject   bool
	}{
		{"add", planObj(nil), planObj(src), true},
		{"remove", planObj(src), planObj(nil), true},
		{"change mr", planObj(src), planObj(depSource(749, "renovate/typescript-7.x", testSHA)), true},
		{"change sha", planObj(src), planObj(depSource(750, "renovate/typescript-7.x", strings.Repeat("a", 40))), true},
		{"keep, chat changes", planObj(src), planObj(src, "hello"), false},
		{"none, chat changes", planObj(nil), planObj(nil, "hello"), false},
	} {
		oldObj, errs := crd.admit(tc.old)
		if len(errs) > 0 {
			t.Fatalf("%s: old: %v", tc.name, errs)
		}
		newObj, errs := crd.admit(tc.new)
		if len(errs) > 0 {
			t.Fatalf("%s: new: %v", tc.name, errs)
		}
		celErrs, _ := validator.Validate(context.Background(), field.NewPath(""), crd.structural, newObj, oldObj, 10_000_000)
		if rejected := len(celErrs) > 0; rejected != tc.reject {
			t.Errorf("%s: errors %v, want rejected %v", tc.name, celErrs, tc.reject)
		}
		if tc.reject && (len(celErrs) != 1 || !strings.Contains(celErrs[0].Error(), "spec.source is immutable")) {
			t.Errorf("%s: message %v", tc.name, celErrs)
		}
	}
	// A create (no old object) with a source is admitted.
	obj, _ := crd.admit(planObj(src))
	if celErrs, _ := validator.Validate(context.Background(), field.NewPath(""), crd.structural, obj, nil, 10_000_000); len(celErrs) > 0 {
		t.Errorf("create: %v", celErrs)
	}
}

// TestPlanAreaImmutable evaluates the area rule of AgentPlanSpec like the API
// server does on update.
func TestPlanAreaImmutable(t *testing.T) {
	crd := loadCRD(t, "agentplans")
	found := false
	for _, v := range crd.structural.Properties["spec"].XValidations {
		found = found || v.Message == "spec.area is immutable"
	}
	if !found {
		t.Fatalf("rule missing: %+v", crd.structural.Properties["spec"].XValidations)
	}
	validator := cel.NewValidator(crd.structural, true, 1_000_000)
	if validator == nil {
		t.Fatal("no CEL validator for the CRD")
	}
	withArea := func(a map[string]any, msgs ...string) map[string]any {
		o := planObj(nil, msgs...)
		if a != nil {
			o["spec"].(map[string]any)["area"] = a
		}
		return o
	}
	desk := map[string]any{"name": "Desk plans", "description": "The plan pages", "paths": []any{"web/src/views"}}
	other := map[string]any{"name": "Docs", "paths": []any{"docs"}}
	for _, tc := range []struct {
		name     string
		old, new map[string]any
		reject   bool
	}{
		{"add", withArea(nil), withArea(desk), true},
		{"remove", withArea(desk), withArea(nil), true},
		{"change", withArea(desk), withArea(other), true},
		{"change paths", withArea(desk), withArea(map[string]any{"name": "Desk plans", "description": "The plan pages", "paths": []any{"web"}}), true},
		{"keep, chat changes", withArea(desk), withArea(desk, "hello"), false},
		{"none, chat changes", withArea(nil), withArea(nil, "hello"), false},
	} {
		oldObj, errs := crd.admit(tc.old)
		if len(errs) > 0 {
			t.Fatalf("%s: old: %v", tc.name, errs)
		}
		newObj, errs := crd.admit(tc.new)
		if len(errs) > 0 {
			t.Fatalf("%s: new: %v", tc.name, errs)
		}
		celErrs, _ := validator.Validate(context.Background(), field.NewPath(""), crd.structural, newObj, oldObj, 10_000_000)
		if rejected := len(celErrs) > 0; rejected != tc.reject {
			t.Errorf("%s: errors %v, want rejected %v", tc.name, celErrs, tc.reject)
		}
		if tc.reject && (len(celErrs) != 1 || !strings.Contains(celErrs[0].Error(), "spec.area is immutable")) {
			t.Errorf("%s: message %v", tc.name, celErrs)
		}
	}
}

func TestDependencyEntryPlanned(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	entry := map[string]any{"mr": 750, "title": "t", "state": "assessed", "handover": "planned", "plan": "plan-x", "milestone": 84}
	obj := map[string]any{"status": map[string]any{"dependencies": map[string]any{"entries": []any{entry}}}}
	if _, errs := crd.admit(obj); len(errs) > 0 {
		t.Errorf("planned entry: %v", errs)
	}
	entry["plan"] = strings.Repeat("p", 254)
	if _, errs := crd.admit(obj); !strings.Contains(strings.Join(errs, "\n"), "plan") {
		t.Errorf("long plan name admitted: %v", errs)
	}
}

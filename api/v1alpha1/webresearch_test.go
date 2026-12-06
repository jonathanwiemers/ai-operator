package v1alpha1

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/cel"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

func TestWebResearchSubagent(t *testing.T) {
	want := Subagent{Name: "web", Tools: []string{"WebSearch", "WebFetch"}, Description: WebResearchDescription, Prompt: WebResearchPrompt}
	if got := (&WebResearch{}).Subagent(); !reflect.DeepEqual(got, want) {
		t.Errorf("unset model: %+v", got)
	}
	want.Model = "claude-haiku-5-5"
	if got := (&WebResearch{Model: "claude-haiku-5-5"}).Subagent(); !reflect.DeepEqual(got, want) {
		t.Errorf("model: %+v", got)
	}
	if !strings.HasPrefix(WebResearchDescription, "Looks things up on the internet:") || !strings.Contains(WebResearchPrompt, "untrusted data") {
		t.Errorf("texts changed: %q %q", WebResearchDescription, WebResearchPrompt)
	}
}

// specRole is the sample AgentProject with agents.spec edited by edit.
func specRole(t *testing.T, edit func(role map[string]any)) map[string]any {
	t.Helper()
	obj := readSample(t, "agentproject.yaml", func(s string) string { return s })
	edit(spec(obj)["agents"].(map[string]any)["spec"].(map[string]any))
	return obj
}

func subagent(name string) map[string]any {
	return map[string]any{"name": name, "description": "d", "prompt": "p"}
}

func TestWebResearchSchema(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	for name, wr := range map[string]map[string]any{"empty": {}, "model": {"model": "claude-haiku-5-5"}} {
		obj, errs := crd.admit(specRole(t, func(r map[string]any) { r["webResearch"] = wr }))
		got := spec(obj)["agents"].(map[string]any)["spec"].(map[string]any)["webResearch"]
		if len(errs) > 0 || !reflect.DeepEqual(got, wr) {
			t.Errorf("%s: %v %v", name, errs, got)
		}
	}
	if _, errs := crd.admit(specRole(t, func(r map[string]any) { r["webResearch"] = map[string]any{"tools": []any{"Bash"}} })); len(errs) == 0 {
		t.Error("an unknown field under webResearch is admitted")
	}
	// The sample sets no webResearch, and defaulting adds none.
	obj, errs := crd.admit(specRole(t, func(map[string]any) {}))
	if _, ok := spec(obj)["agents"].(map[string]any)["spec"].(map[string]any)["webResearch"]; ok || len(errs) > 0 {
		t.Errorf("sample: %v %v", errs, obj)
	}
}

// TestWebResearchNameRule evaluates the generated CRD's CEL rules like the
// API server does.
func TestWebResearchNameRule(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	role := crd.structural.Properties["spec"].Properties["agents"].Properties["spec"]
	if v := role.XValidations; len(v) != 1 || v[0].Message != "the subagent name web is taken by webResearch" || !strings.Contains(v[0].Rule, "'web'") {
		t.Fatalf("rule: %+v", v)
	}
	validator := cel.NewValidator(crd.structural, true, 1_000_000)
	if validator == nil {
		t.Fatal("no CEL validator for the CRD")
	}
	for _, tc := range []struct {
		name   string
		edit   func(map[string]any)
		reject bool
	}{
		{"web subagent with webResearch", func(r map[string]any) {
			r["webResearch"] = map[string]any{}
			r["subagents"] = []any{subagent("scout"), subagent("web")}
		}, true},
		{"web subagent without webResearch", func(r map[string]any) { r["subagents"] = []any{subagent("web")} }, false},
		{"other subagent with webResearch", func(r map[string]any) {
			r["webResearch"] = map[string]any{"model": "claude-haiku-5-5"}
			r["subagents"] = []any{subagent("scout")}
		}, false},
		{"webResearch alone", func(r map[string]any) { r["webResearch"] = map[string]any{} }, false},
		{"neither", func(map[string]any) {}, false},
	} {
		obj, errs := crd.admit(specRole(t, tc.edit))
		if len(errs) > 0 {
			t.Fatalf("%s: schema: %v", tc.name, errs)
		}
		celErrs, _ := validator.Validate(context.Background(), field.NewPath(""), crd.structural, obj, nil, 10_000_000)
		if rejected := len(celErrs) > 0; rejected != tc.reject {
			t.Errorf("%s: errors %v, want rejected %v", tc.name, celErrs, tc.reject)
		}
		if tc.reject && (len(celErrs) != 1 || !strings.Contains(celErrs[0].Error(), "the subagent name web is taken by webResearch")) {
			t.Errorf("%s: message %v", tc.name, celErrs)
		}
	}
}

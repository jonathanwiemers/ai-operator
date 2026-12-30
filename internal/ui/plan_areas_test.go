package ui

import (
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/planarea"
)

const shopAreas = shopPlans + "/areas"

func TestPlanAreas(t *testing.T) {
	env, fake, _ := uploadEnv(t, "leads", true)
	get := func() (int, PlanAreasView) {
		t.Helper()
		var v PlanAreasView
		code := env.get(t, shopAreas, &v)
		return code, v
	}

	// A good file: its areas in file order.
	fake.FileContents = map[string][]byte{planarea.File: []byte(
		"areas:\n  - name: Desk plans\n    description: New plan.\n    paths: [web/src/views/PlanNew.vue]\n  - name: Docs\n")}
	code, v := get()
	want := PlanAreasView{File: planarea.File, Found: true, Problems: []planarea.Problem{}, Areas: []aiv1.PlanArea{
		{Name: "Desk plans", Description: "New plan.", Paths: []string{"web/src/views/PlanNew.vue"}}, {Name: "Docs"}}}
	if code != http.StatusOK || !reflect.DeepEqual(v, want) {
		t.Errorf("good file: %d %+v", code, v)
	}
	if !reflect.DeepEqual(fake.RawFileReads, []string{planarea.File}) {
		t.Errorf("reads: %v", fake.RawFileReads)
	}

	// Each request reads the file again: no cache.
	// A broken entry is left out and the others stay.
	fake.FileContents[planarea.File] = []byte("areas:\n  - name: Docs\n  - paths: [app]\n  - name: Web\n")
	if code, v := get(); code != http.StatusOK || !v.Found || v.Warning != "" ||
		!reflect.DeepEqual(v.Areas, []aiv1.PlanArea{{Name: "Docs"}, {Name: "Web"}}) ||
		!reflect.DeepEqual(v.Problems, []planarea.Problem{{Entry: 2, Message: "name is empty", Effect: planarea.EffectLeftOut}}) {
		t.Errorf("one broken entry: %d %+v", code, v)
	}
	// Nobody can read the file: no areas, and why.
	fake.FileContents[planarea.File] = []byte("areas:\n  - name: [Docs\n")
	if code, out := env.getJSON(t, shopAreas); code != http.StatusOK || out["found"] != true ||
		!reflect.DeepEqual(out["areas"], []any{}) || !reflect.DeepEqual(out["problems"], []any{}) ||
		!strings.HasPrefix(fmt.Sprint(out["warning"]), "yaml: line ") {
		t.Errorf("unreadable file: %d %v", code, out)
	}
	fake.FileContents[planarea.File] = []byte(strings.Repeat("#", planarea.MaxBytes+1))
	if code, v := get(); code != http.StatusOK || !v.Found || len(v.Areas) != 0 || v.Warning != "the file is larger than 64 KiB" {
		t.Errorf("large file: %d %+v", code, v)
	}

	// No file: found false, areas [] rather than null.
	fake.FileContents = nil
	if code, out := env.getJSON(t, shopAreas); code != http.StatusOK || out["found"] != false ||
		!reflect.DeepEqual(out["areas"], []any{}) || !reflect.DeepEqual(out["problems"], []any{}) ||
		out["file"] != planarea.File || out["warning"] != nil {
		t.Errorf("no file: %d %v", code, out)
	}

	// Other 404s are a missing file too; only a hidden project is not.
	fake.RawFileError = &gitlab.Error{StatusCode: http.StatusNotFound, Body: `{"message":"404 File Not Found"}`}
	if code, v := get(); code != http.StatusOK || v.Found {
		t.Errorf("404 file: %d %+v", code, v)
	}
	fake.RawFileError = &gitlab.Error{StatusCode: http.StatusNotFound, Body: `{"message":"404 Project Not Found"}`}
	if code, out := env.getJSON(t, shopAreas); code != http.StatusForbidden ||
		out["error"] != "GitLab does not show this project to your account, so the areas file could not be read" {
		t.Errorf("hidden project: %d %v", code, out)
	}

	for _, c := range []struct {
		gitlab, want int
	}{
		{http.StatusForbidden, http.StatusForbidden},
		{http.StatusInternalServerError, http.StatusBadGateway},
		{http.StatusUnauthorized, http.StatusConflict},
	} {
		fake.RawFileError = &gitlab.Error{StatusCode: c.gitlab, Method: "GET", Path: "repository/files/…/raw"}
		code, out := env.getJSON(t, shopAreas)
		if code != c.want {
			t.Errorf("GitLab %d: %d %v, want %d", c.gitlab, code, out, c.want)
		}
		// A rejected token goes through gitlabRejected: connect again.
		if c.gitlab == http.StatusUnauthorized && out["login"] != pathGitLabLogin {
			t.Errorf("a rejected token asks to connect again: %v", out)
		}
	}
}

// One description over 200 characters emptied the whole list. Now the 16
// areas are offered, and the shortened one starts a plan as it was sent.
func TestPlanAreasLongDescription(t *testing.T) {
	env, fake, _ := uploadEnv(t, "leads", true)
	b, err := os.ReadFile("../planarea/testdata/areas-long-description.yaml")
	if err != nil {
		t.Fatal(err)
	}
	fake.FileContents = map[string][]byte{planarea.File: b}
	code, out := env.getJSON(t, shopAreas)
	areas, _ := out["areas"].([]any)
	if code != http.StatusOK || len(areas) != 16 || out["warning"] != nil {
		t.Fatalf("areas: %d, %d areas, warning %v; want 16", code, len(areas), out["warning"])
	}
	want := []any{map[string]any{"entry": 12.0, "name": "Loading dock",
		"message": "description is longer than 200 characters", "effect": "shortened"}}
	if !reflect.DeepEqual(out["problems"], want) {
		t.Errorf("problems = %v, want %v", out["problems"], want)
	}
	code, plan := planCreateEnv(t, "leads").postJSON(t, shopPlans, map[string]any{"message": "plan", "area": areas[11]})
	if code != http.StatusCreated || !reflect.DeepEqual(plan["area"], areas[11]) {
		t.Errorf("start a plan: %d %v", code, plan)
	}
}

func TestPlanAreasNeedsSteerAndGitLab(t *testing.T) {
	viewer, fake, _ := uploadEnv(t, "viewers", true)
	if code, out := viewer.getJSON(t, shopAreas); code != http.StatusForbidden || out["error"] != "only the project's owners change its plans" {
		t.Errorf("viewer: %d %v", code, out)
	}
	if len(fake.RawFileReads) != 0 {
		t.Errorf("the viewer read %v", fake.RawFileReads)
	}
	owner, _, _ := uploadEnv(t, "leads", false)
	if code, out := owner.getJSON(t, shopAreas); code != http.StatusConflict || out["error"] != "connect your GitLab account first" {
		t.Errorf("not connected: %d %v", code, out)
	}
}

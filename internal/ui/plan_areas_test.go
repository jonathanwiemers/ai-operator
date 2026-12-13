package ui

import (
	"net/http"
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
	want := PlanAreasView{File: planarea.File, Found: true, Areas: []aiv1.PlanArea{
		{Name: "Desk plans", Description: "New plan.", Paths: []string{"web/src/views/PlanNew.vue"}}, {Name: "Docs"}}}
	if code != http.StatusOK || !reflect.DeepEqual(v, want) {
		t.Errorf("good file: %d %+v", code, v)
	}
	if !reflect.DeepEqual(fake.RawFileReads, []string{planarea.File}) {
		t.Errorf("reads: %v", fake.RawFileReads)
	}

	// Each request reads the file again: no cache.
	fake.FileContents[planarea.File] = []byte("areas:\n  - name: Docs\n  - name: docs\n")
	if code, v := get(); code != http.StatusOK || !v.Found || v.Areas == nil || len(v.Areas) != 0 ||
		v.Warning != `areas[1].name "docs" repeats areas[0]` {
		t.Errorf("broken file: %d %+v", code, v)
	}
	fake.FileContents[planarea.File] = []byte(strings.Repeat("#", planarea.MaxBytes+1))
	if code, v := get(); code != http.StatusOK || !v.Found || len(v.Areas) != 0 || v.Warning != "the file is larger than 64 KiB" {
		t.Errorf("large file: %d %+v", code, v)
	}

	// No file: found false, areas [] rather than null.
	fake.FileContents = nil
	if code, out := env.getJSON(t, shopAreas); code != http.StatusOK || out["found"] != false ||
		!reflect.DeepEqual(out["areas"], []any{}) || out["file"] != planarea.File || out["warning"] != nil {
		t.Errorf("no file: %d %v", code, out)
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

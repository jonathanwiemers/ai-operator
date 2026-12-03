package v1alpha1

import (
	"strings"
	"testing"
)

func TestDependencyUpdatesHelpers(t *testing.T) {
	if got := (DependencyUpdatesSpec{}).Prefix(); got != "renovate/" {
		t.Errorf("Prefix = %q", got)
	}
	if got := (DependencyUpdatesSpec{BranchPrefix: "deps/"}).Prefix(); got != "deps/" {
		t.Errorf("Prefix = %q", got)
	}
	if got := (DependencyUpdatesSpec{}).Budget(); got != "1.00" {
		t.Errorf("Budget = %q", got)
	}
	if got := (DependencyUpdatesSpec{MaxAssessmentUSD: "2"}).Budget(); got != "2" {
		t.Errorf("Budget = %q", got)
	}
	off := AgentProjectSpec{}.WithDefaults().DependencyUpdates
	if off.BranchPrefix != "" || off.MaxAssessmentUSD != "" {
		t.Errorf("disabled got defaults: %+v", off)
	}
	on := AgentProjectSpec{DependencyUpdates: DependencyUpdatesSpec{Enabled: true}}.WithDefaults().DependencyUpdates
	if on.BranchPrefix != "renovate/" || on.MaxAssessmentUSD != "1.00" {
		t.Errorf("enabled defaults: %+v", on)
	}
}

func TestDependencyUpdatesMatches(t *testing.T) {
	bot := DependencyUpdatesSpec{Authors: []string{"renovate-bot"}}
	for name, tc := range map[string]struct {
		spec           DependencyUpdatesSpec
		branch, author string
		want           bool
	}{
		"prefix match":         {DependencyUpdatesSpec{}, "renovate/zod-4.x", "anyone", true},
		"no prefix match":      {DependencyUpdatesSpec{}, "feature/x", "renovate-bot", false},
		"custom prefix":        {DependencyUpdatesSpec{BranchPrefix: "deps/"}, "renovate/x", "a", false},
		"author, other case":   {bot, "renovate/x", "Renovate-Bot", true},
		"author, other user":   {bot, "renovate/x", "alice", false},
		"author, wrong branch": {bot, "main", "renovate-bot", false},
	} {
		if got := tc.spec.Matches(tc.branch, tc.author); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestDependencyUpdatesSchema(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	project := func(du map[string]any) map[string]any {
		return map[string]any{"spec": map[string]any{"dependencyUpdates": du}}
	}
	obj, errs := crd.admit(project(map[string]any{}))
	if strings.Contains(strings.Join(errs, "\n"), "dependencyUpdates") {
		t.Fatalf("empty dependencyUpdates rejected: %v", errs)
	}
	du, _ := spec(obj)["dependencyUpdates"].(map[string]any)
	if du["branchPrefix"] != "renovate/" || du["maxAssessmentUSD"] != "1.00" {
		t.Errorf("defaults: %v", du)
	}
	_, errs = crd.admit(project(map[string]any{"authors": []any{"renovate-bot", "a.b_c-1"}}))
	if strings.Contains(strings.Join(errs, "\n"), "dependencyUpdates") {
		t.Errorf("valid authors rejected: %v", errs)
	}
	for _, bad := range []string{"", "@renovate", "a b"} {
		_, errs := crd.admit(project(map[string]any{"authors": []any{bad}}))
		if !strings.Contains(strings.Join(errs, "\n"), "authors") {
			t.Errorf("author %q admitted: %v", bad, errs)
		}
	}
	_, errs = crd.admit(project(map[string]any{"maxAssessmentUSD": "abc"}))
	if !strings.Contains(strings.Join(errs, "\n"), "maxAssessmentUSD") {
		t.Errorf("bad budget admitted: %v", errs)
	}
}

func TestDependenciesTaskSchema(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	obj := map[string]any{
		"spec": map[string]any{"projectRef": "shop", "type": "Dependencies"},
		"status": map[string]any{"dependencies": map[string]any{"entries": []any{
			map[string]any{"mr": int64(4), "state": "assessed", "verdict": "sameBehaviour"},
		}}},
	}
	_, errs := crd.admit(obj)
	for _, e := range errs {
		if strings.Contains(e, "spec.type") || strings.Contains(e, "dependencies") {
			t.Errorf("Dependencies task rejected: %v", e)
		}
	}
	obj["status"].(map[string]any)["dependencies"].(map[string]any)["entries"].([]any)[0].(map[string]any)["verdict"] = "fine"
	if _, errs := crd.admit(obj); !strings.Contains(strings.Join(errs, "\n"), "verdict") {
		t.Errorf("bad verdict admitted: %v", errs)
	}
}

func TestDependencyHandoverSchema(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	entry := func(extra map[string]any) map[string]any {
		e := map[string]any{"mr": int64(4), "state": "assessed"}
		for k, v := range extra {
			e[k] = v
		}
		return map[string]any{
			"spec":   map[string]any{"projectRef": "shop", "type": "Dependencies"},
			"status": map[string]any{"dependencies": map[string]any{"entries": []any{e}}},
		}
	}
	if _, errs := crd.admit(entry(nil)); strings.Contains(strings.Join(errs, "\n"), "handover") {
		t.Errorf("entry without hand-over fields rejected: %v", errs)
	}
	for _, h := range []string{"queued", "merged", "waiting", "closed", "superseded"} {
		if _, errs := crd.admit(entry(map[string]any{"handover": h})); strings.Contains(strings.Join(errs, "\n"), "handover") {
			t.Errorf("handover %q rejected: %v", h, errs)
		}
	}
	if _, errs := crd.admit(entry(map[string]any{"handover": "foo"})); !strings.Contains(strings.Join(errs, "\n"), "handover") {
		t.Errorf("handover foo admitted: %v", errs)
	}
}

func TestDependencyUpdateRefSchema(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	bump := map[string]any{"name": "a", "from": "1", "to": "2"}
	task := func(sha string, bumps int) map[string]any {
		var bs []any
		for range bumps {
			bs = append(bs, bump)
		}
		return map[string]any{"spec": map[string]any{
			"projectRef": "shop", "type": "Implement",
			"dependencyUpdate": map[string]any{
				"mr": int64(4), "sourceBranch": "renovate/x", "baseSHA": sha,
				"verdict": "harmless", "extraBumps": bs,
			},
		}}
	}
	good := strings.Repeat("a", 40)
	if _, errs := crd.admit(task(good, 3)); strings.Contains(strings.Join(errs, "\n"), "dependencyUpdate") {
		t.Errorf("valid ref rejected: %v", errs)
	}
	for _, bad := range []string{"abc", strings.Repeat("A", 40), strings.Repeat("a", 41)} {
		if _, errs := crd.admit(task(bad, 0)); !strings.Contains(strings.Join(errs, "\n"), "baseSHA") {
			t.Errorf("baseSHA %q admitted: %v", bad, errs)
		}
	}
	if _, errs := crd.admit(task(good, 4)); !strings.Contains(strings.Join(errs, "\n"), "extraBumps") {
		t.Errorf("4 extraBumps admitted: %v", errs)
	}
}

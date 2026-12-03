package controller

import (
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

const renovateDormant = "no milestone with the spec marker, ready issue, Renovate merge request or task"

// A dormant project whose only work is a Renovate merge request gets its
// child in one discovery; a fork's and a developer's do not wake theirs.
func TestProjectSetReconcileRenovateWakes(t *testing.T) {
	e := newSetEnv(t, func(s *aiv1.AgentProjectSet) {
		s.Spec.Template = setTemplate(map[string]any{
			"dependencyUpdates": map[string]any{"enabled": true, "authors": []string{"renovate-bot"}},
		})
	})
	e.disc.disc = &gitlab.GroupDiscovery{
		Projects: []gitlab.DiscoveredProject{{FullPath: "jo.wiemers/bloop"}, {FullPath: "jo.wiemers/fork"}, {FullPath: "jo.wiemers/dev"}},
		MergeRequests: []gitlab.DiscoveredMR{
			{Project: "jo.wiemers/bloop", SourceProject: "jo.wiemers/bloop", SourceBranch: "renovate/zod-4.x", Author: "Renovate-Bot"},
			{Project: "jo.wiemers/fork", SourceProject: "someone/fork", SourceBranch: "renovate/x", Author: "renovate-bot"},
			{Project: "jo.wiemers/dev", SourceProject: "jo.wiemers/dev", SourceBranch: "renovate/try-x", Author: "dev"},
		},
	}
	e.reconcile()
	if !e.disc.mrs {
		t.Errorf("merge requests not requested with dependencyUpdates in the template")
	}
	kids := e.children()
	if len(kids) != 1 || kids[0].Spec.GitLab.Project != "jo.wiemers/bloop" {
		t.Fatalf("children = %+v, want bloop only", kids)
	}
	set := e.set()
	for _, path := range []string{"jo.wiemers/fork", "jo.wiemers/dev"} {
		if got := setEntry(set, path); got.State != aiv1.ProjectSetDormant || got.Reason != renovateDormant {
			t.Errorf("%s = %s %q, want dormant %q", path, got.State, got.Reason, renovateDormant)
		}
	}
}

// With dependencyUpdates off, a matching merge request is no work and the
// dormant reason stays as it was.
func TestProjectSetPlanRenovateOff(t *testing.T) {
	plan := planProjectSet(projectSetInput{
		Set: planSet(), Now: planNow,
		Discovery: &gitlab.GroupDiscovery{
			Projects:      []gitlab.DiscoveredProject{{FullPath: "jo.wiemers/bloop"}},
			MergeRequests: []gitlab.DiscoveredMR{{Project: "jo.wiemers/bloop", SourceProject: "jo.wiemers/bloop", SourceBranch: "renovate/x"}},
		},
	})
	if e := plan.Entries[0]; e.State != aiv1.ProjectSetDormant || e.Reason != "no milestone with the spec marker, ready issue or task" {
		t.Errorf("entry = %s %q", e.State, e.Reason)
	}
}

// Each project matches with its resulting spec: an entry's own authors win
// over the template's, and an entry can turn the feature on alone.
func TestDependencyWork(t *testing.T) {
	tmpl := aiv1.AgentProjectSpec{DependencyUpdates: aiv1.DependencyUpdatesSpec{Enabled: true, Authors: []string{"renovate-bot"}}}
	named := map[string]aiv1.AgentProjectSpec{
		"jo.wiemers/own":  {DependencyUpdates: aiv1.DependencyUpdatesSpec{Enabled: true, Authors: []string{"deps-bot"}}},
		"jo.wiemers/off":  {},
		"jo.wiemers/deps": {DependencyUpdates: aiv1.DependencyUpdatesSpec{Enabled: true, BranchPrefix: "deps/"}},
	}
	mr := func(project, branch, author string) gitlab.DiscoveredMR {
		return gitlab.DiscoveredMR{Project: project, SourceProject: project, SourceBranch: branch, Author: author}
	}
	got := dependencyWork([]gitlab.DiscoveredMR{
		mr("jo.wiemers/a", "renovate/x", "renovate-bot"),
		mr("jo.wiemers/b", "renovate/x", "dev"),
		mr("jo.wiemers/Own", "renovate/x", "deps-bot"),
		mr("jo.wiemers/own2", "renovate/x", "deps-bot"),
		mr("jo.wiemers/off", "renovate/x", "renovate-bot"),
		mr("jo.wiemers/deps", "deps/y", "anyone"),
		mr("jo.wiemers/c", "feature/x", "renovate-bot"),
		{Project: "jo.wiemers/d", SourceBranch: "renovate/x", Author: "renovate-bot"},
	}, tmpl, named)
	want := map[string]bool{"jo.wiemers/a": true, "jo.wiemers/own": true, "jo.wiemers/deps": true}
	if len(got) != len(want) {
		t.Errorf("work = %v, want %v", got, want)
	}
	for p := range want {
		if !got[p] {
			t.Errorf("work = %v, want %v", got, want)
		}
	}
	if dependencyUpdatesOn(aiv1.AgentProjectSpec{}, named) != true || dependencyUpdatesOn(aiv1.AgentProjectSpec{}, nil) {
		t.Errorf("dependencyUpdatesOn")
	}
}

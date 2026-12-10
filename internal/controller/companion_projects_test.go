package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

// countingAPI counts GetProject calls and can fail them.
type countingAPI struct {
	gitlab.API
	calls int
	err   error
}

func (c *countingAPI) GetProject(ctx context.Context, project string) (*gitlab.Project, error) {
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	return c.API.GetProject(ctx, project)
}

// stubDiscoverer serves fixed projects per group and records the calls.
type stubDiscoverer struct {
	groups map[string][]gitlab.DiscoveredProject
	calls  []string
	err    error
}

func (s *stubDiscoverer) DiscoverGroup(_ context.Context, group string, opts gitlab.DiscoverOptions) (*gitlab.GroupDiscovery, error) {
	s.calls = append(s.calls, group)
	if opts.ReadyLabel != "" || opts.MergeRequests {
		return nil, fmt.Errorf("asked for more than projects: %+v", opts)
	}
	if s.err != nil {
		return nil, s.err
	}
	ps, ok := s.groups[group]
	if !ok {
		return nil, &gitlab.Error{StatusCode: 404, Body: "group not found"}
	}
	return &gitlab.GroupDiscovery{Projects: ps}, nil
}

var companionNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func cpAgo(d time.Duration) time.Time { return companionNow.Add(-d) }

// companionFixture: home grp/home; grp has active, older, archived, nested
// and never-listed projects; other/app exists, other/gone does not.
func companionFixture(t *testing.T) (*AgentProjectReconciler, *countingAPI, *stubDiscoverer, *aiv1.AgentProject, aiv1.AgentProjectSpec) {
	t.Helper()
	home := gitlabfake.New()
	home.Project.PathWithNamespace = "grp/home"
	fake := gitlabfake.NewProjects(home)
	app := fake.Add("other/app")
	at := cpAgo(30 * time.Minute)
	app.Project.LastActivityAt = &at
	gl := &countingAPI{API: fake}
	d := &stubDiscoverer{groups: map[string][]gitlab.DiscoveredProject{
		"grp": {
			{FullPath: "grp/home", LastActivityAt: cpAgo(time.Minute)},
			{FullPath: "grp/old", LastActivityAt: cpAgo(48 * time.Hour)},
			{FullPath: "grp/Sub/New", LastActivityAt: cpAgo(time.Hour)},
			{FullPath: "grp/archived", Archived: true, LastActivityAt: cpAgo(time.Minute)},
			{FullPath: "grp/secrets", LastActivityAt: cpAgo(time.Minute)},
		},
	}}
	r := &AgentProjectReconciler{
		Now:              func() time.Time { return companionNow },
		CrossRepoAllowed: []string{"grp/**", "other/app", "other/gone", "**", " "},
		CrossRepoNever:   []string{"grp/secrets"},
	}
	project := &aiv1.AgentProject{}
	spec := aiv1.AgentProjectSpec{}
	spec.GitLab.Project = "grp/home"
	return r, gl, d, project, spec
}

func TestCompanionProjectsExactAndGlob(t *testing.T) {
	r, gl, d, project, spec := companionFixture(t)
	r.refreshCompanionProjects(context.Background(), gl, d, project, spec)
	want := []string{"other/app", "grp/sub/new", "grp/old"}
	if got := project.Status.CompanionProjects; !slices.Equal(got, want) {
		t.Errorf("companionProjects = %v, want %v", got, want)
	}
	if at := project.Status.CompanionProjectsAt; at == nil || !at.Time.Equal(companionNow) {
		t.Errorf("companionProjectsAt = %v, want now", at)
	}
	// One listing per entry: other/app and other/gone read, grp listed, ** skipped.
	if gl.calls != 2 || !slices.Equal(d.calls, []string{"grp"}) {
		t.Errorf("GetProject calls %d, listings %v", gl.calls, d.calls)
	}
}

func TestCompanionProjectsNoCallWithin15Minutes(t *testing.T) {
	r, gl, d, project, spec := companionFixture(t)
	prev := metav1.NewTime(cpAgo(14 * time.Minute))
	project.Status.CompanionProjects, project.Status.CompanionProjectsAt = []string{"x/y"}, &prev
	r.refreshCompanionProjects(context.Background(), gl, d, project, spec)
	if gl.calls != 0 || len(d.calls) != 0 || !slices.Equal(project.Status.CompanionProjects, []string{"x/y"}) {
		t.Errorf("within 15 minutes: %d reads, listings %v, list %v", gl.calls, d.calls, project.Status.CompanionProjects)
	}
	stale := metav1.NewTime(cpAgo(15 * time.Minute))
	project.Status.CompanionProjectsAt = &stale
	r.refreshCompanionProjects(context.Background(), gl, d, project, spec)
	if gl.calls == 0 || slices.Contains(project.Status.CompanionProjects, "x/y") {
		t.Errorf("after 15 minutes: %d reads, list %v", gl.calls, project.Status.CompanionProjects)
	}
}

func TestCompanionProjectsEmptyAllowListClears(t *testing.T) {
	r, gl, d, project, spec := companionFixture(t)
	r.CrossRepoAllowed = []string{"", " / "}
	prev := metav1.NewTime(cpAgo(time.Minute))
	project.Status.CompanionProjects, project.Status.CompanionProjectsAt = []string{"x/y"}, &prev
	r.refreshCompanionProjects(context.Background(), gl, d, project, spec)
	if project.Status.CompanionProjects != nil || project.Status.CompanionProjectsAt != nil || gl.calls != 0 || len(d.calls) != 0 {
		t.Errorf("status %+v, %d reads, listings %v", project.Status, gl.calls, d.calls)
	}
}

func TestCompanionProjectsErrorKeepsList(t *testing.T) {
	for name, fail := range map[string]func(*countingAPI, *stubDiscoverer){
		"GetProject": func(gl *countingAPI, _ *stubDiscoverer) { gl.err = errors.New("boom") },
		"DiscoverGroup": func(_ *countingAPI, d *stubDiscoverer) {
			d.err = &gitlab.Error{StatusCode: 502, Body: "bad gateway"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, gl, d, project, spec := companionFixture(t)
			fail(gl, d)
			prev := metav1.NewTime(cpAgo(time.Hour))
			project.Status.CompanionProjects, project.Status.CompanionProjectsAt = []string{"x/y"}, &prev
			r.refreshCompanionProjects(context.Background(), gl, d, project, spec)
			if !slices.Equal(project.Status.CompanionProjects, []string{"x/y"}) || !project.Status.CompanionProjectsAt.Equal(&prev) {
				t.Errorf("status after error: %v at %v", project.Status.CompanionProjects, project.Status.CompanionProjectsAt)
			}
		})
	}
}

func TestCompanionProjectsCapAndSort(t *testing.T) {
	r, gl, d, project, spec := companionFixture(t)
	r.CrossRepoAllowed = []string{"big/*"}
	var ps []gitlab.DiscoveredProject
	for i := range 250 {
		// Pairs share an activity time, so the path breaks the tie.
		ps = append(ps, gitlab.DiscoveredProject{FullPath: fmt.Sprintf("big/p%03d", i), LastActivityAt: cpAgo(time.Duration(i/2) * time.Minute)})
	}
	ps = append(ps, gitlab.DiscoveredProject{FullPath: "big/sub/deep", LastActivityAt: companionNow})
	d.groups["big"] = ps
	r.refreshCompanionProjects(context.Background(), gl, d, project, spec)
	got := project.Status.CompanionProjects
	if len(got) != aiv1.MaxCompanionProjects {
		t.Fatalf("%d entries, want %d", len(got), aiv1.MaxCompanionProjects)
	}
	if got[0] != "big/p000" || got[1] != "big/p001" || got[199] != "big/p199" || slices.Contains(got, "big/sub/deep") {
		t.Errorf("order: first %v, last %v, deep in list %v", got[:2], got[199], slices.Contains(got, "big/sub/deep"))
	}
}

func TestCompanionProjectsWithoutDiscovererSkipsGlobs(t *testing.T) {
	r, gl, _, project, spec := companionFixture(t)
	r.refreshCompanionProjects(context.Background(), gl, nil, project, spec)
	if got := project.Status.CompanionProjects; !slices.Equal(got, []string{"other/app"}) {
		t.Errorf("companionProjects = %v, want [other/app]", got)
	}
}

func TestGlobGroup(t *testing.T) {
	for glob, want := range map[string]string{"grp/**": "grp", "a/b/dev*/x": "a/b", "**": "", "*/app": "", "a/b": "a/b"} {
		if got := globGroup(glob); got != want {
			t.Errorf("globGroup(%q) = %q, want %q", glob, got, want)
		}
	}
}

func TestCompanionProjectsForbiddenLeftOut(t *testing.T) {
	r, gl, d, project, spec := companionFixture(t)
	r.CrossRepoAllowed = []string{"other/app", "hidden/**"}
	d.groups = nil
	d.err = &gitlab.Error{StatusCode: 403, Body: "forbidden"}
	r.refreshCompanionProjects(context.Background(), gl, d, project, spec)
	if got := project.Status.CompanionProjects; !slices.Equal(got, []string{"other/app"}) || project.Status.CompanionProjectsAt == nil {
		t.Errorf("companionProjects = %v at %v, want [other/app] refreshed", got, project.Status.CompanionProjectsAt)
	}
}

package gitlab_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

const (
	home      = "group/app"
	infra     = "group/infra/cluster"
	docs      = "group/docs"
	secrets   = "group/secrets"
	unrelated = "other/thing"
)

// never is the cluster's never-list: the secrets project.
var never = []string{secrets}

// guardLists are the home project, spelled as a spec may, and the cluster's
// allow-list: every project below group, secrets among them by name.
func guardLists() (string, []string) {
	return "Group/App", []string{"group/**", secrets}
}

// guardFake is a fake GitLab with the home project, the companions and an
// unrelated project, each with merge request 1 ready to merge.
func guardFake() *gitlabfake.Projects {
	def := gitlabfake.New()
	all := gitlabfake.NewProjects(def)
	for _, f := range []*gitlabfake.Fake{def, all.Add(infra), all.Add(docs), all.Add(secrets), all.Add(unrelated)} {
		f.MRs[1] = &gitlab.MergeRequest{IID: 1, State: "opened", SHA: "s1", DetailedMergeStatus: "mergeable", SourceBranch: "agent/1-x"}
	}
	return all
}

func project(t *testing.T, all *gitlabfake.Projects, path string) *gitlabfake.Fake {
	t.Helper()
	if strings.EqualFold(path, home) {
		return all.Default
	}
	return all.Add(path) // already registered: the same Fake
}

// recorder is a logger that keeps every line.
func recorder() (logr.Logger, *[]string) {
	var lines []string
	return funcr.New(func(prefix, args string) { lines = append(lines, args) }, funcr.Options{}), &lines
}

func TestPolicyFollowsClusterLists(t *testing.T) {
	h, allowed := guardLists()
	p := gitlab.NewPolicy(h, allowed, never)
	if p.Home() != home {
		t.Fatalf("home %q", p.Home())
	}
	for _, c := range []string{infra, "Group/Docs/", "group/new/app"} {
		if tp, ok := p.Target(c); !ok || !tp.AutoMerge {
			t.Fatalf("%s: %+v %v", c, tp, ok)
		}
	}
	// Never a companion, even when the allow-list names it; nor the home
	// project or a project the allow-list does not match.
	for _, c := range []string{secrets, home, unrelated, ""} {
		if _, ok := p.Target(c); ok {
			t.Fatalf("%q is a target", c)
		}
	}
	if p.Targets() != nil {
		t.Fatalf("an unnarrowed policy lists targets: %v", p.Targets())
	}
	// The never-list is the cluster's: without it the project is allowed.
	if _, ok := gitlab.NewPolicy(h, allowed, nil).Target(secrets); !ok {
		t.Fatalf("without a never-list the allowed project is no target")
	}
	// Without the cluster's allow-list there are no targets at all.
	if off := gitlab.NewPolicy(h, nil, never); off.Home() != home {
		t.Fatalf("home %q", off.Home())
	} else if _, ok := off.Target(infra); ok {
		t.Fatal("feature off, but infra is a target")
	}
}

func TestPolicyForCompanions(t *testing.T) {
	h, allowed := guardLists()
	p := gitlab.NewPolicy(h, allowed, never)
	for _, tc := range []struct {
		name      string
		c         *aiv1.CompanionSpec
		target    string
		autoMerge bool
	}{
		{"no companion", nil, "", false},
		{"auto-merge", &aiv1.CompanionSpec{Project: "Group/Infra/Cluster", AutoMerge: true}, infra, true},
		{"without auto-merge", &aiv1.CompanionSpec{Project: infra}, infra, false},
		{"never-listed project", &aiv1.CompanionSpec{Project: secrets, AutoMerge: true}, "", false},
		{"home project", &aiv1.CompanionSpec{Project: home, AutoMerge: true}, "", false},
		{"not allowed", &aiv1.CompanionSpec{Project: unrelated, AutoMerge: true}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := p.ForCompanions(companionList(tc.c))
			if got.Home() != home {
				t.Fatalf("home %q", got.Home())
			}
			targets := got.Targets()
			if tc.target == "" {
				if len(targets) != 0 {
					t.Fatalf("targets %v", targets)
				}
				return
			}
			if tp, ok := got.Target(tc.target); len(targets) != 1 || !ok || tp.AutoMerge != tc.autoMerge {
				t.Fatalf("targets %v, %s: %+v", targets, tc.target, tp)
			}
			// Another allowed project is no target of the narrowed policy.
			if _, ok := got.Target(docs); ok {
				t.Fatal("docs is a target of the narrowed policy")
			}
		})
	}
}

func TestGuard(t *testing.T) {
	ctx := context.Background()
	type call func(api gitlab.API, project string) error
	merge := func(api gitlab.API, project string) error {
		_, err := api.MergeMergeRequest(ctx, project, 1, gitlab.MergeOptions{SHA: "s1"})
		return err
	}
	deleteBranch := func(branch string) call {
		return func(api gitlab.API, project string) error { return api.DeleteBranch(ctx, project, branch) }
	}
	merged := func(f *gitlabfake.Fake) bool { return len(f.Merged) > 0 }
	deleted := func(f *gitlabfake.Fake) bool { return len(f.DeletedBranches) > 0 }
	for _, tc := range []struct {
		name    string
		project string
		call    call
		did     func(*gitlabfake.Fake) bool
		allowed bool
		// defaultBranch, if set, is the project's default branch.
		defaultBranch string
	}{
		{name: "home merge", project: home, call: merge, did: merged, allowed: true},
		{name: "home merge, other case", project: "GROUP/app", call: merge, did: merged, allowed: true},
		{name: "allowed project merge", project: infra, call: merge, did: merged, allowed: true},
		{name: "allowed project merge (mergeSwitches decides)", project: docs, call: merge, did: merged, allowed: true},
		{name: "never-listed merge", project: secrets, call: merge, did: merged},
		{name: "unknown project merge", project: unrelated, call: merge, did: merged},
		{name: "delete default branch main", project: home, call: deleteBranch("main"), did: deleted},
		{name: "delete an agent default branch", project: infra, call: deleteBranch("agent/main"), did: deleted, defaultBranch: "agent/main"},
		{name: "delete agent prefix only", project: home, call: deleteBranch("agent/"), did: deleted},
		{name: "delete agent branch with ..", project: home, call: deleteBranch("agent/../main"), did: deleted},
		{name: "delete agent branch in unknown project", project: unrelated, call: deleteBranch("agent/x"), did: deleted},
		{name: "delete agent branch in target", project: infra, call: deleteBranch("agent/x"), did: deleted, allowed: true},
		{name: "delete agent branch at home", project: home, call: deleteBranch("agent/42-x"), did: deleted, allowed: true},
		{name: "create MR in target", project: docs, allowed: true, call: func(api gitlab.API, p string) error {
			_, err := api.CreateMergeRequest(ctx, p, gitlab.CreateMergeRequestOptions{SourceBranch: "agent/1-x", TargetBranch: "main", Title: "T"})
			return err
		}, did: func(f *gitlabfake.Fake) bool { return len(f.MRs) > 1 }},
		{name: "create MR in unknown project", project: unrelated, call: func(api gitlab.API, p string) error {
			_, err := api.CreateMergeRequest(ctx, p, gitlab.CreateMergeRequestOptions{SourceBranch: "agent/1-x", TargetBranch: "main", Title: "T"})
			return err
		}, did: func(f *gitlabfake.Fake) bool { return len(f.MRs) > 1 }},
		{name: "update MR in unknown project", project: unrelated, call: func(api gitlab.API, p string) error {
			_, err := api.UpdateMergeRequest(ctx, p, 1, gitlab.UpdateMergeRequestOptions{Title: "x"})
			return err
		}, did: func(f *gitlabfake.Fake) bool { return f.MRs[1].Title == "x" }},
		{name: "update MR in allowed project", project: docs, allowed: true, call: func(api gitlab.API, p string) error {
			_, err := api.UpdateMergeRequest(ctx, p, 1, gitlab.UpdateMergeRequestOptions{Title: "x"})
			return err
		}, did: func(f *gitlabfake.Fake) bool { return f.MRs[1].Title == "x" }},
		{name: "rebase in unknown project", project: unrelated, call: func(api gitlab.API, p string) error {
			return api.RebaseMergeRequest(ctx, p, 1)
		}, did: func(f *gitlabfake.Fake) bool { return len(f.Rebased) > 0 }},
		{name: "rebase in target", project: docs, allowed: true, call: func(api gitlab.API, p string) error {
			return api.RebaseMergeRequest(ctx, p, 1)
		}, did: func(f *gitlabfake.Fake) bool { return len(f.Rebased) > 0 }},
		{name: "pipeline in never-listed project", project: secrets, call: func(api gitlab.API, p string) error {
			_, err := api.CreatePipeline(ctx, p, "agent/1-x", gitlab.PipelineVariable{Key: "AGENT_RELEASE", Value: "true"})
			return err
		}, did: func(f *gitlabfake.Fake) bool { return len(f.BranchPipelines) > 0 }},
		{name: "pipeline at home", project: home, allowed: true, call: func(api gitlab.API, p string) error {
			_, err := api.CreatePipeline(ctx, p, "agent/1-x", gitlab.PipelineVariable{Key: "AGENT_RELEASE", Value: "true"})
			return err
		}, did: func(f *gitlabfake.Fake) bool { return len(f.BranchPipelines) > 0 }},
		{name: "retry pipeline in unknown project", project: unrelated, call: func(api gitlab.API, p string) error {
			_, err := api.RetryPipeline(ctx, p, 1)
			return err
		}, did: func(f *gitlabfake.Fake) bool { return len(f.Retried) > 0 }},
		{name: "release in never-listed project", project: secrets, call: func(api gitlab.API, p string) error {
			return api.CreateRelease(ctx, p, "2026.11.1", "main", "notes")
		}, did: func(f *gitlabfake.Fake) bool { return len(f.Releases) > 0 }},
		{name: "release at home", project: home, allowed: true, call: func(api gitlab.API, p string) error {
			return api.CreateRelease(ctx, p, "2026.11.1", "main", "notes")
		}, did: func(f *gitlabfake.Fake) bool { return len(f.Releases) > 0 }},
		{name: "MR pipeline in unknown project", project: unrelated, call: func(api gitlab.API, p string) error {
			return api.CreateMergeRequestPipeline(ctx, p, 1)
		}, did: func(f *gitlabfake.Fake) bool { return len(f.MRPipelines) > 0 }},
		{name: "MR pipeline in target", project: infra, allowed: true, call: func(api gitlab.API, p string) error {
			return api.CreateMergeRequestPipeline(ctx, p, 1)
		}, did: func(f *gitlabfake.Fake) bool { return len(f.MRPipelines) > 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			all := guardFake()
			inner := all.Default // the default project has ID 1
			if tc.project != "1" {
				inner = project(t, all, tc.project)
			}
			if tc.defaultBranch != "" {
				inner.Project.DefaultBranch = tc.defaultBranch
			}
			h, allowed := guardLists()
			log, lines := recorder()
			err := tc.call(gitlab.Guard(all, gitlab.NewPolicy(h, allowed, never), log), tc.project)
			var ge *gitlab.GuardError
			if tc.allowed {
				if err != nil || !tc.did(inner) || len(*lines) != 0 {
					t.Fatalf("want allowed: err %v, did %v, log %q", err, tc.did(inner), *lines)
				}
				return
			}
			if !errors.As(err, &ge) || gitlab.IsTransient(err) {
				t.Fatalf("want a non-transient *GuardError, got %v", err)
			}
			if tc.did(inner) {
				t.Fatalf("the refused call reached GitLab")
			}
			if ge.Project != tc.project || ge.Op == "" || ge.Reason == "" {
				t.Fatalf("error %+v", ge)
			}
			if len(*lines) != 1 || !strings.Contains((*lines)[0], `"project"="`+tc.project+`"`) ||
				!strings.Contains((*lines)[0], `"op"=`) || !strings.Contains((*lines)[0], `"reason"=`) {
				t.Fatalf("want one log line with project, op and reason, got %q", *lines)
			}
		})
	}
}

// A policy narrowed to a task's companion creates and merges merge requests
// only there, merges only with the task's autoMerge, and still refuses a
// never-listed companion and any other allowed project. The runner builds
// it from the companion alone (NewPolicy(home, [companion], nil)).
func TestGuardWithCompanionPolicy(t *testing.T) {
	ctx := context.Background()
	h, allowed := guardLists()
	create := func(api gitlab.API, p string) error {
		_, err := api.CreateMergeRequest(ctx, p, gitlab.CreateMergeRequestOptions{SourceBranch: "agent/1-x", TargetBranch: "main", Title: "T"})
		return err
	}
	merge := func(api gitlab.API, p string) error {
		_, err := api.MergeMergeRequest(ctx, p, 1, gitlab.MergeOptions{SHA: "s1"})
		return err
	}
	for _, tc := range []struct {
		name    string
		c       *aiv1.CompanionSpec
		project string
		create  bool // the MR create passes
		merge   bool // the merge passes
	}{
		{"companion with autoMerge", &aiv1.CompanionSpec{Project: infra, AutoMerge: true}, infra, true, true},
		{"companion without autoMerge", &aiv1.CompanionSpec{Project: infra}, infra, true, false},
		{"never-listed companion", &aiv1.CompanionSpec{Project: secrets, AutoMerge: true}, secrets, false, false},
		{"another allowed project", &aiv1.CompanionSpec{Project: docs, AutoMerge: true}, infra, false, false},
		{"no companion", nil, infra, false, false},
		{"home", &aiv1.CompanionSpec{Project: infra}, home, true, true},
	} {
		for _, runner := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/runner=%v", tc.name, runner), func(t *testing.T) {
				p := gitlab.NewPolicy(h, allowed, never)
				if runner && tc.c != nil {
					p = gitlab.NewPolicy(h, []string{tc.c.Project}, nil)
				}
				if runner && tc.c != nil && tc.c.Project == secrets {
					t.Skip("the operator never writes a never-listed companion")
				}
				all := guardFake()
				inner := project(t, all, tc.project)
				api := gitlab.Guard(all, p.ForCompanions(companionList(tc.c)), logr.Discard())
				for _, step := range []struct {
					name string
					call func(gitlab.API, string) error
					want bool
				}{{"create", create, tc.create}, {"merge", merge, tc.merge}} {
					err := step.call(api, tc.project)
					var ge *gitlab.GuardError
					if step.want != (err == nil) || !step.want && !errors.As(err, &ge) {
						t.Errorf("%s in %s: err %v", step.name, tc.project, err)
					}
				}
				if !tc.merge && len(inner.Merged) != 0 {
					t.Errorf("merged %v", inner.Merged)
				}
			})
		}
	}
}

// companionList is c as the list ForCompanions takes, nil for nil.
func companionList(c *aiv1.CompanionSpec) []aiv1.CompanionSpec {
	if c == nil {
		return nil
	}
	return []aiv1.CompanionSpec{*c}
}

// A policy narrowed to two companions allows merge request writes in both,
// merges only where that entry's autoMerge is set, and refuses any other
// project, allowed or not. The runner builds it from the companions alone.
func TestGuardWithSeveralCompanions(t *testing.T) {
	ctx := context.Background()
	h, _ := guardLists()
	cs := []aiv1.CompanionSpec{{Project: infra, AutoMerge: true}, {Project: docs}}
	p := gitlab.NewPolicy(h, []string{infra, docs}, nil).ForCompanions(cs)
	if got := p.Targets(); !slices.Equal(got, []string{docs, infra}) {
		t.Fatalf("targets %v", got)
	}
	all := guardFake()
	api := gitlab.Guard(all, p, logr.Discard())
	for _, tc := range []struct {
		project       string
		create, merge bool
	}{{infra, true, true}, {docs, true, false}, {unrelated, false, false}} {
		_, err := api.CreateMergeRequest(ctx, tc.project, gitlab.CreateMergeRequestOptions{SourceBranch: "agent/1-x", TargetBranch: "main", Title: "T"})
		if tc.create != (err == nil) {
			t.Errorf("create in %s: %v", tc.project, err)
		}
		_, err = api.MergeMergeRequest(ctx, tc.project, 1, gitlab.MergeOptions{SHA: "s1"})
		var ge *gitlab.GuardError
		if tc.merge != (err == nil) || !tc.merge && !errors.As(err, &ge) {
			t.Errorf("merge in %s: %v", tc.project, err)
		}
	}
	// A project listed twice merges only when every entry allows it.
	twice := gitlab.NewPolicy(h, []string{infra}, nil).ForCompanions([]aiv1.CompanionSpec{{Project: infra, AutoMerge: true}, {Project: "Group/Infra/Cluster"}})
	if tp, ok := twice.Target(infra); !ok || tp.AutoMerge {
		t.Fatalf("twice: %+v %v", tp, ok)
	}
}

// Reads, issue and note writes in other projects pass: links and comments
// there are wanted.
func TestGuardPassesReadsAndNotes(t *testing.T) {
	ctx := context.Background()
	all := guardFake()
	other := all.Add(unrelated)
	other.AddIssue(5, "Elsewhere")
	h, allowed := guardLists()
	log, lines := recorder()
	api := gitlab.Guard(all, gitlab.NewPolicy(h, allowed, never), log)
	if _, err := api.GetMergeRequest(ctx, unrelated, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := api.CreateIssueNote(ctx, unrelated, 5, "hello"); err != nil {
		t.Fatal(err)
	}
	if len(other.IssueNotes[5]) != 1 || len(*lines) != 0 {
		t.Fatalf("notes %v, log %q", other.IssueNotes[5], *lines)
	}
}

// Guard keeps the inner client's request counts.
func TestGuardKeepsStats(t *testing.T) {
	h, allowed := guardLists()
	api := gitlab.Guard(gitlab.New("https://gitlab.example", "t"), gitlab.NewPolicy(h, allowed, never), logr.Discard())
	if _, ok := api.(interface{ Stats() gitlab.Stats }); !ok {
		t.Fatal("Stats is lost")
	}
	if _, ok := gitlab.Guard(gitlabfake.New(), gitlab.NewPolicy(h, allowed, never), logr.Discard()).(interface{ Stats() gitlab.Stats }); ok {
		t.Fatal("a client without Stats must not get one")
	}
}

func TestIsAgentBranch(t *testing.T) {
	for b, want := range map[string]bool{
		"agent/42-x": true, "agent/group-app-7-y": true, "agent/a/b": true,
		"main": false, "agent/": false, "agent": false, "release/x": false, "refs/heads/agent/x": false,
		"agent/../main": false, "agent/x:main": false, "agent/*": false, "agent/x.lock": false,
		"agent/.x": false, "agent//x": false, "agent/x/": false, "agent/x@{1}": false,
	} {
		if got := gitlab.IsAgentBranch(b); got != want {
			t.Errorf("IsAgentBranch(%q) = %v, want %v", b, got, want)
		}
	}
}

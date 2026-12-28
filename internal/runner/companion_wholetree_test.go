package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/pathspec"
)

// TestCheckCompanionWholeTree: a companion without paths may change any
// file, and the fixed guard refuses exactly what it refuses with paths.
func TestCheckCompanionWholeTree(t *testing.T) {
	paths, err := pathspec.Compile(companionPatterns(nil))
	if err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("a", int(companionMaxBytes)+1)
	for _, tc := range []struct {
		name         string
		change       func(c *companionRepo) string
		path, reason string
		netDiff      bool
	}{
		{name: "anywhere", change: func(c *companionRepo) string {
			c.write("src/app.go", "package app\n")
			c.write("README.md", "infra, changed\n")
			c.commit("anywhere")
			gitCmd(c.t, c.work, "rm", "--quiet", "docs/old.md")
			c.commit("delete")
			return ""
		}},
		{name: "rename", change: func(c *companionRepo) string {
			gitCmd(c.t, c.work, "mv", "docs/old.md", "notes.md")
			c.commit("rename")
			return ""
		}},
		{name: ".gitlab-ci.yml", path: ".gitlab-ci.yml", reason: "CI configuration", change: func(c *companionRepo) string {
			c.write(".gitlab-ci.yml", "stages: []\n")
			return c.commit("ci")
		}},
		{name: ".gitlab directory", path: ".gitlab/x", reason: "CI configuration", change: func(c *companionRepo) string {
			c.write(".gitlab/x", "x\n")
			return c.commit("ci")
		}},
		{name: ".gitmodules", path: ".gitmodules", reason: ".gitmodules", change: func(c *companionRepo) string {
			c.write(".gitmodules", "[submodule \"x\"]\n")
			return c.commit("modules")
		}},
		{name: "symlink", path: "link", reason: "adds a symlink", change: func(c *companionRepo) string {
			if err := os.Symlink("/etc/passwd", filepath.Join(c.work, "link")); err != nil {
				c.t.Fatal(err)
			}
			return c.commit("link")
		}},
		{name: "submodule", path: "sub", reason: "adds a submodule", change: func(c *companionRepo) string {
			gitCmd(c.t, c.work, "update-index", "--add", "--cacheinfo", "160000,"+c.baseCommit+",sub")
			gitCmd(c.t, c.work, "commit", "--quiet", "-m", "submodule")
			return gitCmd(c.t, c.work, "rev-parse", "HEAD")
		}},
		{name: "merge commit", reason: "merge commit", change: func(c *companionRepo) string {
			gitCmd(c.t, c.work, "checkout", "--quiet", "-b", "side", "main")
			c.write("side.go", "package side\n")
			c.commit("side")
			gitCmd(c.t, c.work, "checkout", "--quiet", "agent/x")
			c.write("main.go", "package main\n")
			c.commit("work")
			gitCmd(c.t, c.work, "merge", "--quiet", "--no-ff", "-m", "merge side", "side")
			return gitCmd(c.t, c.work, "rev-parse", "HEAD")
		}},
		{name: "size cap", reason: "more than the cap of 1048576 bytes", netDiff: true, change: func(c *companionRepo) string {
			c.write("dump.bin", big)
			c.commit("dump")
			return ""
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCompanionRepo(t)
			commit := tc.change(c)
			err := c.mirror.CheckCompanion(context.Background(), "main", c.head(), paths, companionMaxBytes)
			if tc.reason == "" {
				if err != nil {
					t.Fatalf("must pass: %v", err)
				}
				return
			}
			v, ok := AsCompanionViolation(err)
			if !ok {
				t.Fatalf("expected a *CompanionViolation, got %v", err)
			}
			if v.Path != tc.path || !strings.Contains(v.Reason, tc.reason) {
				t.Fatalf("violation %q / %q, want %q / %q", v.Path, v.Reason, tc.path, tc.reason)
			}
			if !tc.netDiff && v.Commit != commit {
				t.Fatalf("violation names commit %q, want %q", v.Commit, commit)
			}
			if tc.path != "" && !strings.Contains(v.Error(), tc.path) {
				t.Fatalf("message %q does not name the path", v.Error())
			}
		})
	}
}

// TestCompanionPatterns: paths pass through as they are; only an empty
// list becomes the whole tree.
func TestCompanionPatterns(t *testing.T) {
	if got := companionPatterns([]string{"clusters/"}); len(got) != 1 || got[0] != "clusters/" {
		t.Fatalf("paths changed: %v", got)
	}
	for _, empty := range [][]string{nil, {}} {
		if got := companionPatterns(empty); len(got) != 1 || got[0] != companionWholeTree {
			t.Fatalf("%v: %v", empty, got)
		}
	}
}

// setCompanionPaths sets the task's spec.companions[].paths.
func setCompanionPaths(t *testing.T, e *companionEnv, paths []string) {
	t.Helper()
	ctx := context.Background()
	var task aiv1.AgentTask
	if err := e.k8s.Get(ctx, types.NamespacedName{Namespace: "agents", Name: e.task.Name}, &task); err != nil {
		t.Fatal(err)
	}
	task.Spec.Companions[0].Paths = paths
	if err := e.k8s.Update(ctx, &task); err != nil {
		t.Fatal(err)
	}
}

// TestImplementWholeTreeCompanion: a run whose companion has no paths
// pushes a change anywhere in the companion tree, and still fails before
// any push on the fixed guard.
func TestImplementWholeTreeCompanion(t *testing.T) {
	t.Run("anywhere", func(t *testing.T) {
		e := newCompanionEnv(t)
		setCompanionPaths(t, e, nil)
		companionDir := CompanionDir(filepath.Join(e.tmp, "agent"), "group-infra")
		rec := &recordedEngine{next: &companionEngine{dir: companionDir, edit: func(dir string) {
			_ = os.MkdirAll(filepath.Join(dir, "src"), 0o755)
			_ = os.WriteFile(filepath.Join(dir, "src", "app.go"), []byte("package app\n"), 0o644)
			_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("infra\n"), 0o644)
		}}}
		r := newTestRunner(t, e.tmp, e.k8s, e.gl, rec, e.task.Name)
		r.CompanionToken = "companion-token"
		if ran, err := r.Step(context.Background()); err != nil || !ran {
			t.Fatalf("ran=%v err=%v", ran, err)
		}
		var checked bool
		for _, s := range r.run.steps {
			if s.failed {
				t.Fatalf("step %q failed: %s", s.name, s.result)
			}
			if s.name == "check companion" {
				checked = true
				if !strings.HasSuffix(s.result, "is within the guard") {
					t.Errorf("check result %q", s.result)
				}
			}
		}
		if !checked {
			t.Fatal("the companion was not checked")
		}
		files := gitCmd(t, e.tmp, "--git-dir", e.infraOrigin, "ls-tree", "-r", "--name-only", companionBranch)
		if !strings.Contains(files, "src/app.go") || !strings.Contains(files, "README.md") {
			t.Fatalf("companion remote branch files:\n%s", files)
		}
		calls := implementCalls(rec)
		if len(calls) == 0 || !strings.Contains(calls[0].Prompt, "Allowed paths: "+companionWholeTreeText+".") {
			t.Fatalf("the prompt must describe the whole tree")
		}
	})
	t.Run("ci config", func(t *testing.T) {
		e := newCompanionEnv(t)
		setCompanionPaths(t, e, nil)
		companionDir := CompanionDir(filepath.Join(e.tmp, "agent"), "group-infra")
		r := newTestRunner(t, e.tmp, e.k8s, e.gl, &companionEngine{dir: companionDir, edit: func(dir string) {
			_ = os.WriteFile(filepath.Join(dir, ".gitlab-ci.yml"), []byte("stages: []\n"), 0o644)
		}}, e.task.Name)
		r.CompanionToken = "companion-token"
		infraBefore := remoteHeads(t, e.tmp, e.infraOrigin)
		if _, err := r.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		var task aiv1.AgentTask
		_ = e.k8s.Get(context.Background(), types.NamespacedName{Namespace: "agents", Name: e.task.Name}, &task)
		if task.Status.Run.LastResult != aiv1.RunResultFailed || task.Status.Run.PushedSHA != "" {
			t.Fatalf("the run must fail before any push: %q %q", task.Status.Run.LastResult, task.Status.Run.PushedSHA)
		}
		if after := remoteHeads(t, e.tmp, e.infraOrigin); after != infraBefore {
			t.Fatalf("the companion remote changed:\n%s\n---\n%s", infraBefore, after)
		}
		if !strings.Contains(task.Status.Run.Summary, ".gitlab-ci.yml") {
			t.Fatalf("the failure must name the path: %s", task.Status.Run.Summary)
		}
	})
}

// TestCompanionPromptPaths pins the paths part of the implementer's
// companion section: unchanged with paths, the whole tree without.
func TestCompanionPromptPaths(t *testing.T) {
	c := &companionTree{spec: aiv1.CompanionSpec{Project: "group/infra", Paths: []string{"clusters/app/", "apps/*.yaml"}, Branch: "agent/x"}, slug: "group-infra"}
	withPaths := "Allowed paths (gitignore-style): `clusters/app/`, `apps/*.yaml`\n\n" +
		"Change only files under these paths. A change outside them, to CI configuration (`.gitlab-ci.yml`, `.gitlab/`), " +
		"or one that adds a symlink or a submodule fails the run, and neither repository is pushed.\n\n" +
		"The companion's merge request lands only after"
	if got := companionPrompt([]*companionTree{c}); !strings.Contains(got, withPaths) {
		t.Fatalf("the section with paths changed:\n%s", got)
	}
	c.spec.Paths = nil
	whole := "Allowed paths: the whole repository except `.gitlab-ci.yml`, `.gitlab/`, `.gitmodules`, symlinks and submodules.\n\n" +
		"A change to CI configuration (`.gitlab-ci.yml`, `.gitlab/`) or `.gitmodules`, one that adds a symlink or a submodule, " +
		"a merge commit, or more than 1 MiB of new files fails the run, and neither repository is pushed.\n\n" +
		"The companion's merge request lands only after"
	got := companionPrompt([]*companionTree{c})
	if !strings.Contains(got, whole) || strings.Contains(got, "Change only files under these paths") {
		t.Fatalf("the whole-tree section:\n%s", got)
	}
}

// TestReviewPromptWholeTreeCompanion: the companion tree header names the
// whole tree instead of an empty list.
func TestReviewPromptWholeTreeCompanion(t *testing.T) {
	var with, without strings.Builder
	in := companionInput("+home\n", "+infra\n")
	buildTreesReviewPrompt(&with, in, defaultInlineDiff)
	if !strings.Contains(with.String(), "## Tree: companion (group/infra, allowed paths: `clusters/app/`, `apps/*.yaml`; lands after") {
		t.Fatalf("header with paths changed:\n%s", with.String())
	}
	in.companions[0].paths = nil
	buildTreesReviewPrompt(&without, in, defaultInlineDiff)
	want := "## Tree: companion (group/infra, allowed paths: the whole repository except `.gitlab-ci.yml`, `.gitlab/`, `.gitmodules`, symlinks and submodules; lands after the home change is released)\n\n"
	if !strings.Contains(without.String(), want) {
		t.Fatalf("whole-tree header:\n%s", without.String())
	}
}

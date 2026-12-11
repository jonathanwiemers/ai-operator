package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

// Two companions: group/infra (paths clusters/app/) and group/docs (the
// whole tree), in that label order. The agent session still gets only the
// first checkout (--add-dir), so the test engine edits both checkouts
// directly.

// twoCompanionEnv is a companionEnv with a second companion, group/docs.
type twoCompanionEnv struct {
	*companionEnv
	docsOrigin string
}

func newTwoCompanionEnv(t *testing.T) *twoCompanionEnv {
	t.Helper()
	e := newCompanionEnv(t)
	origin, seed := filepath.Join(e.tmp, "docs.git"), filepath.Join(e.tmp, "docs-seed")
	gitCmd(t, e.tmp, "init", "--bare", "--initial-branch=main", origin)
	gitCmd(t, e.tmp, "clone", origin, seed)
	_ = os.WriteFile(filepath.Join(seed, "README.md"), []byte("docs\n"), 0o644)
	gitCmd(t, seed, "add", ".")
	gitCmd(t, seed, "commit", "-m", "docs init")
	gitCmd(t, seed, "push", "origin", "HEAD:main")
	e.gl.Add("group/docs").Project.HTTPURLToRepo = origin
	e.configure(t, func(*aiv1.AgentProjectSpec) {}, func(s *aiv1.AgentTaskSpec) {
		s.Companions = []aiv1.CompanionSpec{*s.Companion, {Project: "group/docs", Branch: companionBranch}}
		s.Companion = nil
	})
	return &twoCompanionEnv{companionEnv: e, docsOrigin: origin}
}

func (e *twoCompanionEnv) docs() *gitlabfake.Fake { return e.gl.Add("group/docs") }

// docsDir is the agent's checkout of group/docs.
func (e *twoCompanionEnv) docsDir() string {
	return CompanionDir(filepath.Join(e.tmp, "agent"), "group-docs")
}

// twoEdits edits the infra checkout with infra (nil leaves it) and the
// docs checkout with docs (nil leaves it), on every implementer call.
func (e *twoCompanionEnv) twoEdits(infra, docs func(dir string)) func(string) {
	return func(dir string) {
		if infra != nil {
			infra(dir)
		}
		if docs != nil {
			docs(e.docsDir())
		}
	}
}

func docsEdit(dir string) {
	_ = os.WriteFile(filepath.Join(dir, "paypal.md"), []byte("# PayPal\n"), 0o644)
}

func (e *twoCompanionEnv) run(t *testing.T, edit func(string)) *Runner {
	t.Helper()
	r, _ := e.companionRunner(t, edit)
	if ran, err := r.Step(context.Background()); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
	return r
}

// TestImplementTwoCompanionsPushBoth: both trees change, so both are
// checked and pushed after the home branch, each gets its draft merge
// request and status.run.companions entry, and the home merge request one
// Companion: line each, in label order.
func TestImplementTwoCompanionsPushBoth(t *testing.T) {
	e := newTwoCompanionEnv(t)
	r := e.run(t, e.twoEdits(companionEdits(), docsEdit))
	if failed := failedRunSteps(r); len(failed) > 0 {
		t.Fatalf("failed steps %v:\n%s", failed, e.taskStatus(t).Summary)
	}
	steps := stepNames(r.run)
	var checks, pushes int
	for _, s := range steps {
		switch s {
		case "check companion":
			checks++
		case "push companion":
			pushes++
		}
	}
	if checks != 2 || pushes != 2 || slices.Index(steps, "push companion") < slices.Index(steps, "push") {
		t.Fatalf("both trees are checked, then pushed after home: %v", steps)
	}
	if files := gitCmd(t, e.tmp, "--git-dir", e.docsOrigin, "ls-tree", "-r", "--name-only", companionBranch); !strings.Contains(files, "paypal.md") {
		t.Fatalf("docs branch files:\n%s", files)
	}
	title := "Draft: " + companionTitle("Add PayPal button", "group/app", 42)
	for _, f := range []*gitlabfake.Fake{e.infra(), e.docs()} {
		if len(f.MRs) != 1 || f.MRs[1].Title != title || !f.MRs[1].Draft {
			t.Fatalf("one draft merge request titled %q each: %+v", title, f.MRs)
		}
		if !strings.Contains(f.MRs[1].Description, landsAfterLink("group/app", 1)) {
			t.Fatalf("no Lands after line:\n%s", f.MRs[1].Description)
		}
	}
	desc := e.implementEnv.gl.MRs[1].Description
	i, j := strings.Index(desc, "Companion: group/infra!1"), strings.Index(desc, "Companion: group/docs!1")
	if i < 0 || j < i {
		t.Fatalf("two Companion lines in label order:\n%s", desc)
	}
	st := e.taskStatus(t)
	if st.Companion != nil || len(st.Companions) != 2 || st.CompanionRun("group/infra").MRIID != 1 || st.CompanionRun("group/docs").MRIID != 1 {
		t.Fatalf("two status.run.companions entries: %+v", st.Companions)
	}
	if want := aiv1.ReviewHeads(st.PushedSHA, st.CompanionRun("group/docs").PushedSHA, st.CompanionRun("group/infra").PushedSHA); st.ReviewKey() != want {
		t.Fatalf("review key %q, want %q", st.ReviewKey(), want)
	}
}

// TestImplementTwoCompanionsViolationPushesNothing: the second tree
// touches .gitlab-ci.yml, so the run fails and none of the three trees is
// pushed.
func TestImplementTwoCompanionsViolationPushesNothing(t *testing.T) {
	e := newTwoCompanionEnv(t)
	infraBefore, docsBefore := remoteHeads(t, e.tmp, e.infraOrigin), remoteHeads(t, e.tmp, e.docsOrigin)
	e.run(t, e.twoEdits(companionEdits(), func(dir string) {
		_ = os.WriteFile(filepath.Join(dir, ".gitlab-ci.yml"), []byte("stages: []\n"), 0o644)
	}))
	st := e.taskStatus(t)
	if st.LastResult != aiv1.RunResultFailed || st.PushedSHA != "" {
		t.Fatalf("the run must fail before any push: %q %q", st.LastResult, st.PushedSHA)
	}
	if remoteHeads(t, e.tmp, e.infraOrigin) != infraBefore || remoteHeads(t, e.tmp, e.docsOrigin) != docsBefore {
		t.Fatal("a companion remote changed")
	}
	if !strings.Contains(st.Summary, "group/docs") || !strings.Contains(st.Summary, ".gitlab-ci.yml") {
		t.Fatalf("the failure must name the project and the path: %s", st.Summary)
	}
	if len(e.infra().MRs) != 0 || len(e.docs().MRs) != 0 || len(st.CompanionList()) != 0 {
		t.Fatalf("no companion merge request or record: %d %d %+v", len(e.infra().MRs), len(e.docs().MRs), st.Companions)
	}
}

// TestImplementTwoCompanionsUnchangedTreeIsLeftAlone: a companion without
// a change in the run gets no branch and no merge request.
func TestImplementTwoCompanionsUnchangedTreeIsLeftAlone(t *testing.T) {
	e := newTwoCompanionEnv(t)
	docsBefore := remoteHeads(t, e.tmp, e.docsOrigin)
	r := e.run(t, e.twoEdits(companionEdits(), nil))
	if failed := failedRunSteps(r); len(failed) > 0 {
		t.Fatalf("failed steps %v:\n%s", failed, e.taskStatus(t).Summary)
	}
	if remoteHeads(t, e.tmp, e.docsOrigin) != docsBefore || len(e.docs().MRs) != 0 {
		t.Fatalf("the unchanged docs tree got a branch or a merge request: %+v", e.docs().MRs)
	}
	if len(e.infra().MRs) != 1 {
		t.Fatalf("the changed infra tree gets its merge request: %+v", e.infra().MRs)
	}
	st := e.taskStatus(t)
	if len(st.Companions) != 1 || st.CompanionRun("group/infra") == nil {
		t.Fatalf("one status.run.companions entry: %+v", st.Companions)
	}
	desc := e.implementEnv.gl.MRs[1].Description
	if strings.Count(desc, "Companion: ") != 1 || !strings.Contains(desc, "Companion: group/infra!1") {
		t.Fatalf("one Companion line:\n%s", desc)
	}
}

// TestImplementTwoCompanionsRevertClosesOnlyItsMergeRequest: a later run
// reverts the docs change; only the docs merge request is closed and only
// its record and line go.
func TestImplementTwoCompanionsRevertClosesOnlyItsMergeRequest(t *testing.T) {
	e := newTwoCompanionEnv(t)
	r, engine := e.companionRunner(t, e.twoEdits(companionEdits(), docsEdit))
	if ran, err := r.Step(context.Background()); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
	if len(e.infra().MRs) != 1 || len(e.docs().MRs) != 1 {
		t.Fatalf("the first run opens both merge requests: %d %d", len(e.infra().MRs), len(e.docs().MRs))
	}

	engine.edit = e.twoEdits(nil, func(dir string) { _ = os.Remove(filepath.Join(dir, "paypal.md")) })
	e.rerun(t, r)
	if failed := failedRunSteps(r); len(failed) > 0 {
		t.Fatalf("failed steps %v:\n%s", failed, e.taskStatus(t).Summary)
	}
	if e.docs().MRs[1].State != "closed" || !slices.Equal(e.docs().DeletedBranches, []string{companionBranch}) {
		t.Fatalf("the docs merge request is closed and its branch deleted: %s %v", e.docs().MRs[1].State, e.docs().DeletedBranches)
	}
	if e.infra().MRs[1].State != "opened" || len(e.infra().DeletedBranches) != 0 {
		t.Fatalf("the infra merge request stays: %s %v", e.infra().MRs[1].State, e.infra().DeletedBranches)
	}
	st := e.taskStatus(t)
	if len(st.Companions) != 1 || st.CompanionRun("group/infra") == nil {
		t.Fatalf("only the docs record is removed: %+v", st.Companions)
	}
	desc := e.implementEnv.gl.MRs[1].Description
	if !strings.Contains(desc, "Companion: group/infra!1") || strings.Contains(desc, "group/docs") {
		t.Fatalf("only the docs line goes:\n%s", desc)
	}
}

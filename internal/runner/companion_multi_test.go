package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

// Two companions: group/infra (paths clusters/app/) and group/docs (the
// whole tree), in that label order. The test engine edits both checkouts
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

// TestImplementTwoCompanionsSession: the implementer's calls name both
// companions, so claude gets both checkouts (--add-dir) next to home, and
// the prompt has one companion section per tree in label order.
func TestImplementTwoCompanionsSession(t *testing.T) {
	e := newTwoCompanionEnv(t)
	_, engine := e.companionRunner(t, e.twoEdits(companionEdits(), docsEdit))
	rec := &recordedEngine{next: engine}
	r := newTestRunner(t, e.tmp, e.k8s, e.gl, rec, e.task.Name)
	r.CompanionToken = "companion-token"
	if ran, err := r.Step(context.Background()); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
	calls := implementCalls(rec)
	if len(calls) == 0 {
		t.Fatal("no implementer call")
	}
	dirs := []string{CompanionDir(filepath.Join(e.tmp, "agent"), "group-infra"), e.docsDir()}
	for i, c := range calls {
		if !slices.Equal(c.Companions, []string{"group-infra", "group-docs"}) || !slices.Equal(c.AddDirs, dirs) {
			t.Errorf("call %d: companions %v, add dirs %v", i, c.Companions, c.AddDirs)
		}
	}
	p := calls[0].Prompt
	i, j := strings.Index(p, "### Companion `group/infra`"), strings.Index(p, "### Companion `group/docs`")
	if !strings.HasPrefix(p, "## Companion repositories\n\nThis issue also changes the companion repositories `group/infra`, `group/docs`") ||
		i < 0 || j < i || strings.Count(p, "### Companion `") != 2 {
		t.Fatalf("two companion sections in label order:\n%s", p)
	}
	for _, want := range []string{"Its checkout is `/workspace/repos/group-docs`", "Allowed paths (gitignore-style): `clusters/app/`", "Allowed paths: " + companionWholeTreeText} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
}

// TestCIFixRunOfTheSecondCompanion: a CI fix of group/docs's pipeline
// reads its jobs in group/docs, names its checkout, and pushes only the
// docs tree; home and group/infra keep their heads.
func TestCIFixRunOfTheSecondCompanion(t *testing.T) {
	e := newTwoCompanionEnv(t)
	engine := &companionEngine{dir: CompanionDir(filepath.Join(e.tmp, "agent"), "group-infra"), edit: e.twoEdits(companionEdits(), docsEdit)}
	r := newTestRunner(t, e.tmp, e.k8s, e.gl, &companionFixEngine{companionEngine: engine}, e.task.Name)
	r.CompanionToken = "companion-token"
	ctx := context.Background()
	if ran, err := r.Step(ctx); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
	first := e.taskStatus(t)
	docsRun, infraRun := first.CompanionRun("group/docs"), first.CompanionRun("group/infra")
	if first.PushedSHA == "" || docsRun == nil || infraRun == nil {
		t.Fatalf("the first run pushes all three trees: %+v", first)
	}
	docs := e.docs()
	pid := docs.AddPipeline(docsRun.PushedSHA, companionBranch, "failed", gitlab.Job{Name: "markdownlint", Stage: "lint", Status: "failed"})
	for _, j := range docs.Jobs[pid] {
		docs.Traces[j.ID] = "paypal.md:1 MD041 first line should be a top-level heading"
	}
	var task aiv1.AgentTask
	if err := e.k8s.Get(ctx, client.ObjectKey{Namespace: "agents", Name: e.task.Name}, &task); err != nil {
		t.Fatal(err)
	}
	orig := task.DeepCopy()
	task.Spec.RunRequest++
	task.Spec.Source.CIFixPipelineID, task.Spec.Source.CIFixProject = pid, "group/docs"
	if err := e.k8s.Patch(ctx, &task, client.MergeFrom(orig)); err != nil {
		t.Fatal(err)
	}
	engine.calls = nil
	engine.dir = e.docsDir()
	engine.edit = func(dir string) {
		_ = os.WriteFile(filepath.Join(dir, "paypal.md"), []byte("# PayPal\n\nFixed.\n"), 0o644)
	}
	if ran, err := r.Step(ctx); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
	if failed := failedRunSteps(r); len(failed) > 0 {
		t.Fatalf("failed steps %v", failed)
	}
	var prompt string
	for _, c := range engine.calls {
		if !c.ReadOnly && c.JSONSchema != describeSchema {
			prompt = c.Prompt
			break
		}
	}
	for _, want := range []string{"The companion repository's pipeline failed (group/docs, pipeline", "checkout /workspace/repos/group-docs", "Job `markdownlint`", "MD041"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("CI prompt misses %q:\n%s", want, prompt)
		}
	}
	run := e.taskStatus(t)
	if run.PushedSHA != first.PushedSHA || run.CompanionRun("group/infra").PushedSHA != infraRun.PushedSHA || run.CompanionRun("group/docs").PushedSHA == docsRun.PushedSHA {
		t.Fatalf("the fix pushes the docs tree only: %+v", run)
	}
	if run.CIRound != 1 || run.CIFixedPipelineID != pid {
		t.Fatalf("the docs fix counts a shared round: %+v", run)
	}
}

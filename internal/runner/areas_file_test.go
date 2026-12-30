package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/planarea"
)

// seedAreas pushes an areas file with this body to main of a seed checkout.
func seedAreas(t *testing.T, seed, body string) {
	t.Helper()
	writeAreas(t, seed, body)
	gitCmd(t, seed, "add", ".")
	gitCmd(t, seed, "commit", "-m", "areas")
	gitCmd(t, seed, "push", "origin", "HEAD:main")
}

// writeAreas writes the areas file of a checkout.
func writeAreas(t *testing.T, dir, body string) {
	t.Helper()
	f := filepath.Join(dir, filepath.FromSlash(planarea.File))
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const goodAreas = "areas:\n  - name: Checkout\n    description: Cart and payment.\n"

// The implementer is told the limits when the default branch has the file,
// and gets the same prompt as before without it.
func TestImplementerKnowsTheAreasRules(t *testing.T) {
	for _, has := range []bool{true, false} {
		e := newImplementEnv(t)
		if has {
			seedAreas(t, e.seed, goodAreas)
		}
		engine := &scriptedEngine{}
		r := newTestRunner(t, e.tmp, e.k8s, e.gl, engine, e.task.Name)
		if ran, err := r.Step(context.Background()); err != nil || !ran {
			t.Fatalf("ran=%v err=%v", ran, err)
		}
		c := engine.calls[0]
		if got := strings.Count(c.SystemPrompt, planarea.Rules); got != map[bool]int{true: 1}[has] || strings.Contains(c.Prompt, planarea.Rules) {
			t.Errorf("file %v: the system prompt has the rules %d times:\n%s", has, got, c.SystemPrompt)
		}
		if !has && strings.Contains(c.SystemPrompt+c.Prompt, "areas") {
			t.Errorf("without the file the prompt mentions areas:\n%s\n%s", c.SystemPrompt, c.Prompt)
		}
	}
}

// A companion with the file gets the limits in its own section, with one and
// with two companions.
func TestCompanionSectionHasTheAreasRules(t *testing.T) {
	one := newCompanionEnv(t)
	seedAreas(t, one.infraSeed, goodAreas)
	r, engine := one.companionRunner(t, nil)
	if _, err := r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := engine.calls[0]
	section, _, _ := strings.Cut(c.Prompt, "The companion's merge request lands only after")
	if strings.Count(section, planarea.Rules) != 1 || strings.Contains(c.SystemPrompt, planarea.Rules) {
		t.Errorf("one companion: %s", c.Prompt)
	}

	two := newTwoCompanionEnv(t)
	seedAreas(t, two.infraSeed, goodAreas)
	r = two.run(t, two.twoEdits(nil, nil))
	if len(r.companions) != 2 {
		t.Fatalf("%d companions", len(r.companions))
	}
	prompt := companionPrompt(r.companions)
	_, infra, _ := strings.Cut(prompt, "### Companion `group/infra`")
	infra, _, _ = strings.Cut(infra, "### Companion")
	if strings.Count(prompt, planarea.Rules) != 1 || !strings.Contains(infra, planarea.Rules) {
		t.Errorf("two companions: %s", prompt)
	}
}

// longAreas breaks one rule: its description has 201 characters.
var longAreas = "areas:\n  - name: Checkout\n    description: " + strings.Repeat("ä", 201) + "\n"

const longFinding = "Checkout (entry 1): description is longer than 200 characters"

// areasEngine writes one areas file per implementer call into dir ("": the
// call's checkout): the first in the implementer's call, the next ones in its
// fix rounds. "" deletes the file. Its reviewers find nothing.
type areasEngine struct {
	dir     string
	bodies  []string
	calls   []Invocation // the implementer's
	reviews int
}

func (e *areasEngine) Run(_ context.Context, inv Invocation) (*Result, error) {
	if inv.JSONSchema == describeSchema {
		return &Result{Structured: []byte(`{"why":"w","what":"w","how":"h","verification":"v"}`)}, nil
	}
	if inv.ReadOnly {
		e.reviews++
		return &Result{Structured: []byte(`{"summary":"fine"}`)}, nil
	}
	n := len(e.calls)
	e.calls = append(e.calls, inv)
	if n < len(e.bodies) {
		dir := e.dir
		if dir == "" {
			dir = inv.Dir
		}
		f := filepath.Join(dir, filepath.FromSlash(planarea.File))
		if e.bodies[n] == "" {
			_ = os.Remove(f)
		} else {
			_ = os.MkdirAll(filepath.Dir(f), 0o755)
			_ = os.WriteFile(f, []byte(e.bodies[n]), 0o644)
		}
	}
	_ = os.WriteFile(filepath.Join(inv.Dir, "work.go"), []byte("package app // "+strings.Repeat("x", n+1)+"\n"), 0o644)
	return &Result{SessionID: "sess-impl", Structured: []byte(`{"status":"done","summary":"Did it.","commitMessage":"Do it","handoff":"h"}`)}, nil
}

// throughPush runs a run's phases up to the push.
func throughPush(t *testing.T, e *implementEnv, engine Engine, change func(*implementRun)) *implementRun {
	t.Helper()
	run := phaseRun(t, e, engine)
	change(run)
	phases(t, run, append(upToPrompt(run), run.implement, run.concludeMerge, run.reviewLoop, run.push)...)
	return run
}

func noReviewers(run *implementRun) { run.spec.Agents.Review.Reviewers = nil }

// An implementer that breaks the file gets it back in a fix round, with and
// without reviewers.
func TestAreasFileIsFixed(t *testing.T) {
	for name, change := range map[string]func(*implementRun){"reviewers": func(*implementRun) {}, "no reviewers": noReviewers} {
		t.Run(name, func(t *testing.T) {
			e := newImplementEnv(t)
			engine := &areasEngine{bodies: []string{longAreas, goodAreas}}
			run := throughPush(t, e, engine, change)
			if len(engine.calls) != 2 || len(run.remaining) != 0 || run.out.AreaFindings != 0 || run.out.BlockingFindings != 0 {
				t.Fatalf("%d calls, remaining %+v, out %+v", len(engine.calls), run.remaining, run.out)
			}
			fix := engine.calls[1].Prompt
			if !strings.Contains(fix, longFinding) || !strings.Contains(fix, "repository group/app") ||
				!strings.Contains(fix, "Fix every one of them") || strings.Count(fix, planarea.Rules) != 1 {
				t.Errorf("fix prompt: %s", fix)
			}
			if reviewed := name == "reviewers"; run.out.Reviewed != reviewed || (engine.reviews > 0) != reviewed || (run.out.ReviewedSHA != "") != reviewed {
				t.Errorf("reviews %d, out %+v", engine.reviews, run.out)
			}
			if e.gl.MRs[1].Draft {
				t.Error("the repaired change must be ready")
			}
		})
	}
}

// Still broken after the last round: the merge request stays a draft, the
// report names the entry and the rule, and the status holds the merge.
func TestBrokenAreasFileHoldsTheMerge(t *testing.T) {
	e := newImplementEnv(t)
	zero := int32(0)
	e.configure(t, func(s *aiv1.AgentProjectSpec) { s.Agents.Review.MaxIterations = &zero }, func(*aiv1.AgentTaskSpec) {})
	engine := &areasEngine{bodies: []string{longAreas}}
	r := newTestRunner(t, e.tmp, e.k8s, e.gl, engine, e.task.Name)
	if _, err := r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _, err := r.load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st := task.Status.Run; !e.gl.MRs[1].Draft || len(engine.calls) != 1 || st.BlockingFindings != 1 || len(st.ReviewFindings) != 0 {
		t.Errorf("draft %v, %d calls, status %+v", e.gl.MRs[1].Draft, len(engine.calls), st)
	}
	if notes := (&companionEnv{implementEnv: e}).allNotes(); !strings.Contains(notes, longFinding) {
		t.Errorf("the report lacks the finding:\n%s", notes)
	}
}

// The same without reviewers: no head counts as reviewed, and a later run
// that repairs the file clears the count and makes the merge request ready.
func TestBrokenAreasFileWithoutReviewers(t *testing.T) {
	e := newImplementEnv(t)
	zero := int32(0)
	settings := func(run *implementRun) {
		noReviewers(run)
		run.spec.Agents.Review.MaxIterations = &zero
	}
	var st aiv1.RunStatus
	run := throughPush(t, e, &areasEngine{bodies: []string{longAreas}}, settings)
	run.out.reviewStatus(&st)
	if !e.gl.MRs[1].Draft || run.out.PushedSHA == "" || st.BlockingFindings != 1 || st.ReviewedSHA != "" {
		t.Errorf("draft %v, out %+v, status %+v", e.gl.MRs[1].Draft, run.out, st)
	}
	if report := renderReport(run.answer, run.remaining, nil, ""); !strings.Contains(report, longFinding) {
		t.Errorf("the report lacks the finding:\n%s", report)
	}
	run = throughPush(t, e, &areasEngine{bodies: []string{goodAreas}}, settings)
	run.out.reviewStatus(&st)
	if e.gl.MRs[1].Draft || st.BlockingFindings != 0 || st.ReviewedSHA != "" {
		t.Errorf("after the repair: draft %v, out %+v, status %+v", e.gl.MRs[1].Draft, run.out, st)
	}
}

// A CI fix run without autopilot skips the reviewers, not the check.
func TestCIFixRunChecksTheAreasFile(t *testing.T) {
	e := newImplementEnv(t)
	engine := &areasEngine{bodies: []string{longAreas}}
	run := phaseRun(t, e, engine)
	zero := int32(0)
	run.spec.Agents.Review.MaxIterations = &zero
	phases(t, run, append(upToPrompt(run), run.implement, run.concludeMerge)...)
	run.ciFix = true
	if err := run.reviewLoop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if out := run.out; engine.reviews != 0 || out.Reviewed || !out.AreasChecked || !out.ReviewSkipped || out.AreaFindings != 1 || len(run.remaining) != 1 {
		t.Errorf("%d reviews, out %+v, remaining %+v", engine.reviews, out, run.remaining)
	}
	// It raises the last review's count and never lowers it.
	for before, want := range map[int32]int32{0: 1, 3: 3} {
		st := aiv1.RunStatus{BlockingFindings: before, ReviewedSHA: "abc", ReviewErrors: 2}
		run.out.reviewStatus(&st)
		if st.BlockingFindings != want || st.ReviewedSHA != "abc" || st.ReviewErrors != 2 {
			t.Errorf("%d findings before: %+v", before, st)
		}
	}
}

// Only a file this branch adds or edits is checked.
func TestUnchangedOrDeletedAreasFile(t *testing.T) {
	for name, bodies := range map[string][]string{"unchanged": nil, "deleted": {""}} {
		t.Run(name, func(t *testing.T) {
			e := newImplementEnv(t)
			seedAreas(t, e.seed, longAreas)
			engine := &areasEngine{bodies: bodies}
			run := throughPush(t, e, engine, noReviewers)
			if len(engine.calls) != 1 || len(run.remaining) != 0 || slices.Contains(stepNames(run.r.run), "check areas file") || e.gl.MRs[1].Draft {
				t.Errorf("%d calls, remaining %+v, steps %v", len(engine.calls), run.remaining, stepNames(run.r.run))
			}
		})
	}
}

// Nobody can read the file: one finding with the reason.
func TestUnreadableAreasFile(t *testing.T) {
	for body, want := range map[string]string{
		"areas: x\n": "the file: areas is not a list",
		"areas: []\n#" + strings.Repeat("x", planarea.MaxBytes): "the file: the file is larger than 64 KiB",
	} {
		e := newImplementEnv(t)
		run := throughPush(t, e, &areasEngine{bodies: []string{body, body, body}}, noReviewers)
		if len(run.remaining) != 1 || run.remaining[0].Title != want || !e.gl.MRs[1].Draft {
			t.Errorf("remaining %+v, want %q", run.remaining, want)
		}
	}
}

// A companion's file is checked in its own mirror, and with findings in both
// repositories the fix prompt has the rules once.
func TestCompanionAreasFileIsChecked(t *testing.T) {
	e := newCompanionEnv(t)
	setCompanionPaths(t, e, nil)
	engine := &areasEngine{dir: companionDir(filepath.Join(e.tmp, "agent"), "group-infra"), bodies: []string{longAreas, goodAreas}}
	r := newTestRunner(t, e.tmp, e.k8s, e.gl, engine, e.task.Name)
	r.CompanionToken = "companion-token"
	if _, err := r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(engine.calls) != 2 || !strings.Contains(engine.calls[1].Prompt, "repository group/infra") || !strings.Contains(engine.calls[1].Prompt, longFinding) {
		t.Fatalf("%d calls", len(engine.calls))
	}
	if st := e.taskStatus(t); st.BlockingFindings != 0 || e.implementEnv.gl.MRs[1].Draft {
		t.Errorf("status %+v", st)
	}
	both := buildFixPrompt(append(areaFindings("group/app", []planarea.Problem{{Message: "a"}}), areaFindings("group/infra", []planarea.Problem{{Message: "b"}})...))
	if strings.Count(both, planarea.Rules) != 1 {
		t.Errorf("fix prompt: %s", both)
	}
}

// A mirror that cannot be read fails the run.
func TestAreasCheckThatCannotRunFails(t *testing.T) {
	e := newImplementEnv(t)
	run := phaseRun(t, e, &areasEngine{bodies: []string{longAreas}})
	noReviewers(run)
	phases(t, run, append(upToPrompt(run), run.implement, run.concludeMerge)...)
	gitCmd(t, e.tmp, "--git-dir", run.r.Mirror.Dir, "update-ref", "-d", "refs/remotes/origin/main")
	if err := run.reviewLoop(context.Background()); err == nil || !strings.Contains(err.Error(), "checking the areas file of group/app") {
		t.Fatalf("err = %v", err)
	}
	if got := failedSteps(run); !slices.Equal(got, []string{"check areas file"}) {
		t.Errorf("failed steps %v", got)
	}
}

func TestAreaFindingsAreBounded(t *testing.T) {
	got := areaFindings("group/app", make([]planarea.Problem, 60))
	if len(got) != maxAreaFindings || got[49].Title != "11 more broken rules" || !got[0].Blocking() {
		t.Errorf("%d findings, last %+v", len(got), got[len(got)-1])
	}
	if got := areaFindings("group/app", make([]planarea.Problem, 50)); len(got) != 50 || got[49].Title != "the file: " {
		t.Errorf("%d findings, last %+v", len(got), got[len(got)-1])
	}
}

package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// fixEngine is an implementer that fixes a dependency update: it writes
// lines production lines to fix.go, as many to a test, a doc and a
// generated file, and answers with dep. It records the implement schemas.
type fixEngine struct {
	lines   int
	dep     *DependencyAnswer
	schemas []string
}

func (f *fixEngine) Run(_ context.Context, inv Invocation) (*Result, error) {
	var v any = ReviewAnswer{Summary: "fine"}
	switch {
	case inv.JSONSchema == describeSchema:
		v = DescribeAnswer{Why: "w", What: "w", How: "h", Verification: "v"}
	case !inv.ReadOnly:
		f.schemas = append(f.schemas, inv.JSONSchema)
		body := "package app\n" + strings.Repeat("var _ = 1\n", f.lines-1)
		for _, p := range []string{"fix.go", "fix_test.go", "docs/fix.md", "zz_generated.fix.go"} {
			_ = os.MkdirAll(filepath.Dir(filepath.Join(inv.Dir, p)), 0o755)
			_ = os.WriteFile(filepath.Join(inv.Dir, p), []byte(body), 0o644)
		}
		v = ImplementAnswer{Status: "done", Summary: "Fixed.", CommitMessage: "Fix for zod 4", Handoff: "done", Dependency: f.dep}
	}
	b, _ := json.Marshal(v)
	return &Result{SessionID: "sess-fix", Structured: b}, nil
}

// Each hold cause of a dependency fix moves the issue to needs-input with
// cause dependencyHold and the reason in status.run.dependency and on the
// MR; a fix within all limits goes to review with its report.
func TestDependencyFixHold(t *testing.T) {
	for _, c := range []struct {
		name   string
		lines  int
		dep    *DependencyAnswer
		reason string
	}{
		{"within limits", 5, &DependencyAnswer{Bumped: []string{"@Types/node"}}, ""},
		{"lines", 8, &DependencyAnswer{}, "the fix is bigger than 6 lines"},
		{"behaviour", 2, &DependencyAnswer{BehaviourChanged: true}, "the fix would change behaviour"},
		{"unlisted bump", 2, &DependencyAnswer{Bumped: []string{"lodash"}}, "the fix needs more extra bumps than allowed (1), lodash was not in the assessment"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newImplementEnv(t)
			sha := renovateHead(t, e)
			e.configure(t, func(p *aiv1.AgentProjectSpec) {
				p.CI.Disabled = true
				lines := int32(6)
				p.HouseRules = &aiv1.HouseRulesSpec{MaxMRLines: &lines}
			}, func(s *aiv1.AgentTaskSpec) {
				dependencyTask(sha)(s)
				s.DependencyUpdate.ExtraBumps = []aiv1.ExtraBump{{Name: "@types/node", From: "20", To: "22"}}
			})
			engine := &fixEngine{lines: c.lines, dep: c.dep}
			r := newTestRunner(t, e.tmp, e.k8s, e.gl, engine, e.task.Name)
			if _, err := r.Step(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(engine.schemas) == 0 || !strings.Contains(engine.schemas[0], `"required": ["dependency", "status", `) {
				t.Fatalf("a dependency run requires the dependency report: %v", engine.schemas)
			}
			run := e.status(t)
			rep := run.Dependency
			if rep == nil || rep.OwnLines != int32(c.lines) || rep.HoldReason != c.reason || rep.BehaviourChanged != c.dep.BehaviourChanged {
				t.Fatalf("the report counts only fix.go's %d lines, reason %q: %+v", c.lines, c.reason, rep)
			}
			if c.reason == "" {
				if got := e.gl.Labels(42); !slices.Equal(got, []string{"agent::review"}) || run.NeedsInputCause != "" || !slices.Equal(rep.Bumped, []string{"@Types/node"}) {
					t.Fatalf("a fix within the limits goes to review: %v, %+v", got, run)
				}
				return
			}
			if got := e.gl.Labels(42); !slices.Equal(got, []string{"agent::needs-input"}) || run.NeedsInputCause != aiv1.NeedsInputDependencyHold {
				t.Fatalf("a held fix is in needs-input with cause dependencyHold: %v, %+v", got, run)
			}
			notes := e.gl.MRNotes[1]
			if report := notes[len(notes)-1].Body; !strings.Contains(report, "Held for an owner: "+c.reason+".") {
				t.Fatalf("the MR report states the reason:\n%s", report)
			}
		})
	}
}

// A run without a dependency update keeps the schema and reports nothing.
func TestNonDependencyRunHasNoReport(t *testing.T) {
	e := newImplementEnv(t)
	e.configure(t, func(p *aiv1.AgentProjectSpec) { p.CI.Disabled = true }, func(*aiv1.AgentTaskSpec) {})
	engine := &fixEngine{lines: 400}
	r := newTestRunner(t, e.tmp, e.k8s, e.gl, engine, e.task.Name)
	if _, err := r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(engine.schemas, func(s string) bool { return strings.Contains(s, `"dependency"`) }) {
		t.Fatal("other runs keep today's schema")
	}
	if run := e.status(t); run.Dependency != nil || run.NeedsInputCause != "" {
		t.Fatalf("no dependency report: %+v", run)
	}
}

func TestDependencyHoldReason(t *testing.T) {
	dep := &aiv1.DependencyUpdateRef{ExtraBumps: []aiv1.ExtraBump{{Name: "a"}, {Name: "b"}, {Name: "c"}}}
	for _, c := range []struct {
		rep  aiv1.DependencyRunReport
		max  int
		want string
	}{
		{aiv1.DependencyRunReport{OwnLines: 400, Bumped: []string{"a", "b", "c"}}, 300, "the fix is bigger than 300 lines"},
		{aiv1.DependencyRunReport{OwnLines: 400}, 0, ""},
		{aiv1.DependencyRunReport{Bumped: []string{"a", "b", "c", "d"}}, 300, "the fix needs more extra bumps than allowed (4), d was not in the assessment"},
		{aiv1.DependencyRunReport{Bumped: []string{"A", " b", "c"}}, 300, ""},
		{aiv1.DependencyRunReport{OwnLines: 301, BehaviourChanged: true, Bumped: []string{"x"}}, 300,
			"the fix is bigger than 300 lines; the fix would change behaviour; the fix needs more extra bumps than allowed (1), x was not in the assessment"},
	} {
		if got := holdReason(&c.rep, dep, c.max); got != c.want {
			t.Errorf("%+v (cap %d): %q, want %q", c.rep, c.max, got, c.want)
		}
	}
}

// The numstat counting keeps production files only: tests, docs and
// generated files do not count, a rename counts under its new path and a
// binary file counts nothing.
func TestProductionLines(t *testing.T) {
	numstat := strings.Join([]string{
		"3\t1\tmain.go", "10\t0\tmain_test.go", "7\t2\tdocs/a.md", "50\t50\tgo.sum", "-\t-\tlogo.png",
		"2\t2\t", "old/x.go", "new/x.go", "4\t0\t", "pkg/a.go", "docs/a.md", "",
	}, "\x00")
	if got := productionLines(numstat); got != 3+1+2+2 {
		t.Fatalf("production lines %d, want 8", got)
	}
	if productionLines("") != 0 {
		t.Fatal("an empty diff counts nothing")
	}
}

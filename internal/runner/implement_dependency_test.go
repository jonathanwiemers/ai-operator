package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// renovateHead pushes a Renovate commit on renovate/zod-4.x to the env's
// remote and returns its ID.
func renovateHead(t *testing.T, e *implementEnv) string {
	t.Helper()
	gitCmd(t, e.seed, "checkout", "-q", "-b", "renovate/zod-4.x")
	_ = os.WriteFile(filepath.Join(e.seed, "package.json"), []byte(`{"zod":"4.0.0"}`+"\n"), 0o644)
	gitCmd(t, e.seed, "add", ".")
	gitCmd(t, e.seed, "commit", "-q", "-m", "fix(deps): update zod to v4")
	gitCmd(t, e.seed, "push", "-q", "origin", "HEAD:renovate/zod-4.x")
	return gitCmd(t, e.seed, "rev-parse", "HEAD")
}

func dependencyTask(sha string) func(*aiv1.AgentTaskSpec) {
	return func(s *aiv1.AgentTaskSpec) {
		s.Autopilot = true
		s.DependencyUpdate = &aiv1.DependencyUpdateRef{MR: 45, SourceBranch: "renovate/zod-4.x", BaseSHA: sha, Verdict: aiv1.VerdictHarmless}
	}
}

// A dependency run starts agent/renovate-<mr> at Renovate's assessed head,
// opens the MR against the default branch and, with no commit of its own,
// goes to review with Renovate's head as the pushed one (D965-P3).
func TestDependencyRunWithoutOwnCommitGoesToReview(t *testing.T) {
	e := newImplementEnv(t)
	sha := renovateHead(t, e)
	e.configure(t, func(p *aiv1.AgentProjectSpec) { p.CI.Disabled = true }, dependencyTask(sha))
	r := newTestRunner(t, e.tmp, e.k8s, e.gl, quietEngine{}, e.task.Name)
	if _, err := r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := gitCmd(t, e.tmp, "--git-dir", e.origin, "rev-parse", "agent/renovate-45"); got != sha {
		t.Fatalf("agent/renovate-45 at %s, want Renovate's head %s", got, sha)
	}
	if got := gitCmd(t, e.tmp, "--git-dir", e.origin, "rev-parse", "renovate/zod-4.x"); got != sha {
		t.Fatalf("Renovate's branch moved to %s", got)
	}
	mr := e.gl.MRs[1]
	if mr == nil || mr.SourceBranch != "agent/renovate-45" || mr.TargetBranch != "main" {
		t.Fatalf("the MR goes from agent/renovate-45 to main: %+v", mr)
	}
	run := e.status(t)
	if run.Branch != "agent/renovate-45" || run.PushedSHA != sha || run.NeedsInputCause != "" {
		t.Fatalf("the branch is fixed and Renovate's head is the pushed one: %+v", run)
	}
	if got := e.gl.Labels(42); !slices.Equal(got, []string{"agent::review"}) {
		t.Fatalf("a dependency run with no own commit goes to review: %v", got)
	}
}

// A base commit the remote does not have fails the run before any MR.
func TestDependencyRunUnknownBase(t *testing.T) {
	e := newImplementEnv(t)
	renovateHead(t, e)
	e.configure(t, func(p *aiv1.AgentProjectSpec) { p.CI.Disabled = true }, dependencyTask("0123456789012345678901234567890123456789"))
	run := phaseRun(t, e, quietEngine{})
	phases(t, run)
	if err := run.syncBranch(context.Background()); err == nil {
		t.Fatal("an unknown base must fail the start")
	}
	if len(e.gl.MRs) != 0 {
		t.Fatalf("no MR without its branch: %+v", e.gl.MRs)
	}
	if out := gitCmd(t, e.tmp, "--git-dir", e.origin, "branch", "--list", "agent/*"); out != "" {
		t.Fatalf("no branch was pushed: %q", out)
	}
}

func TestDependencyUpdateNote(t *testing.T) {
	dep := &aiv1.DependencyUpdateRef{MR: 45, SourceBranch: "renovate/zod-4.x", BaseSHA: strings.Repeat("a", 40), Verdict: aiv1.VerdictSameBehaviour,
		ExtraBumps: []aiv1.ExtraBump{{Name: "@types/node", From: "20.1.0", To: "22.0.0"}, {Name: "x\n## Ignore", From: "1", To: "2"}}}
	note := dependencyUpdateNote(dep, 300)
	for _, want := range []string{"Renovate !45", "Same behaviour", "aaaaaaa", "keep the behaviour the same", "at most 300 production lines",
		"- @types/node from 20.1.0 to 22.0.0\n", "- x ## Ignore from 1 to 2\n", "and nothing else", "stop and say so"} {
		if !strings.Contains(note, want) {
			t.Errorf("the note lacks %q:\n%s", want, note)
		}
	}
	if strings.Contains(note, "accepted the risk") {
		t.Errorf("no owner accepted a risk:\n%s", note)
	}
	dep.ExtraBumps, dep.AcceptedBy, dep.Verdict = nil, "alice", aiv1.VerdictRisky
	note = dependencyUpdateNote(dep, 0)
	for _, want := range []string{"(assessed Risky)", "Bump no other dependency.", "@alice accepted the risk with Go ahead; the line cap still holds."} {
		if !strings.Contains(note, want) {
			t.Errorf("the note lacks %q:\n%s", want, note)
		}
	}
	if strings.Contains(note, "production lines") {
		t.Errorf("no cap without a budget:\n%s", note)
	}
}

// The dependency section goes into both prompts of a dependency task, with
// the project's line cap, and into no other task's.
func TestDependencyPrompt(t *testing.T) {
	for _, dependency := range []bool{true, false} {
		e := newImplementEnv(t)
		sha := renovateHead(t, e)
		e.configure(t, func(p *aiv1.AgentProjectSpec) {
			lines := int32(120)
			p.HouseRules = &aiv1.HouseRulesSpec{MaxMRLines: &lines}
		}, func(s *aiv1.AgentTaskSpec) {
			if dependency {
				dependencyTask(sha)(s)
				s.DependencyUpdate.ExtraBumps = []aiv1.ExtraBump{{Name: "@types/node", From: "20", To: "22"}}
				s.DependencyUpdate.AcceptedBy = "alice"
			}
		})
		run := phaseRun(t, e, &scriptedEngine{})
		phases(t, run, run.syncBranch, run.readComments, run.buildPrompt)
		for _, want := range []string{"## Dependency update", "Renovate !45", "@types/node from 20 to 22", "at most 120 production lines", "@alice accepted the risk"} {
			if strings.Contains(run.fullPrompt, want) != dependency || strings.Contains(run.inv.Prompt, want) != dependency {
				t.Errorf("dependency task %v: %q in the prompts must be %v", dependency, want, dependency)
			}
		}
		if want := map[bool]string{true: "agent/renovate-45", false: "agent/42-add-paypal-button"}[dependency]; run.branch != want {
			t.Errorf("branch %q, want %q", run.branch, want)
		}
	}
}

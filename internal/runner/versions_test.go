package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/go-logr/logr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

var versionRE = regexp.MustCompile(`^[0-9a-f]{12}$`)

func TestPromptVersion(t *testing.T) {
	version := func(system string) string {
		// Also a call that ended without a result has its version.
		return agentCall(aiv1.EngineClaude, Invocation{SystemPrompt: system}, nil, time.Now(), time.Now()).PromptVersion
	}
	plain := version(withInstructions(bugbotSystemPrompt, ""))
	if !versionRE.MatchString(plain) || version(bugbotSystemPrompt) != plain {
		t.Errorf("version %q, want 12 hex characters, the same for the same prompt", plain)
	}
	a, b := version(withInstructions(bugbotSystemPrompt, "Use tabs.")), version(withInstructions(bugbotSystemPrompt, "Use spaces."))
	if a == plain || b == plain || a == b {
		t.Errorf("versions %q, %q, %q: other instructions should give another", plain, a, b)
	}
	if got := version(""); got != "" {
		t.Errorf("no system prompt: %q, want none", got)
	}
	// SHA-256 of "abc" starts with ba7816bf8f01.
	if got := version("abc"); got != "ba7816bf8f01" {
		t.Errorf("version of abc is %q", got)
	}
}

func TestGuideVersion(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	local := &LocalAgent{Workspace: &Workspace{Dir: dir}, Exchange: filepath.Join(t.TempDir(), "exchange")}
	client := serveAgent(t, &AgentServer{Agent: local})
	check := func(what, want string) {
		t.Helper()
		for name, a := range map[string]Agent{"local": local, "client": client} {
			if got, err := a.GuideVersion(ctx); err != nil || got != want {
				t.Errorf("%s (%s): %q, %v; want %q", what, name, got, err, want)
			}
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func() {
		t.Helper()
		gitCmd(t, dir, "add", "-A")
		gitCmd(t, dir, "commit", "-m", "change")
	}

	check("no repository", "")
	gitCmd(t, dir, "init", "--initial-branch=main")
	write("CLAUDE.md", "rules\n\n")
	check("no commit", "")
	write("README.md", "app\n")
	gitCmd(t, dir, "add", "README.md")
	gitCmd(t, dir, "commit", "-m", "init")
	check("neither file committed", "")
	commit()
	check("only CLAUDE.md, with its trailing newlines", versionOf("rules\n\n\x00"))
	write("AGENTS.md", "agents\n")
	check("an uncommitted file", versionOf("rules\n\n\x00"))
	commit()
	check("both files", versionOf("rules\n\n\x00agents\n"))
	write("CLAUDE.md", "new rules\n")
	check("an uncommitted edit", versionOf("rules\n\n\x00agents\n"))
	commit()
	check("a committed edit", versionOf("new rules\n\x00agents\n"))
	if err := os.Remove(filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	commit()
	check("only AGENTS.md", versionOf("\x00agents\n"))

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, a := range []Agent{local, client} {
		if got := guideVersion(canceled, a, logr.Discard()); got != "" {
			t.Errorf("a canceled read: %q, want none", got)
		}
	}
}

// Every call of a run has both versions, the guide's from the repository.
func TestRunRecordsVersions(t *testing.T) {
	e := newLimitEnv(t, &scriptedEngine{})
	seed := filepath.Join(e.tmp, "seed")
	if err := os.WriteFile(filepath.Join(seed, "CLAUDE.md"), []byte("rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, seed, "add", ".")
	gitCmd(t, seed, "commit", "-m", "guide")
	gitCmd(t, seed, "push", "origin", "HEAD:main")
	if !e.step() {
		t.Fatal("the run should happen")
	}
	calls := e.task().Status.Run.Calls
	if len(calls) != 7 {
		t.Fatalf("%d calls, want 7", len(calls))
	}
	// Per kind: a stepwise run's fix calls leave out the note on steps.
	seen := map[string]string{}
	for i, c := range calls {
		if c.GuideVersion != versionOf("rules\n\x00") || !versionRE.MatchString(c.PromptVersion) {
			t.Errorf("call %d (%s): prompt %q, guide %q", i, c.Role, c.PromptVersion, c.GuideVersion)
		}
		key := c.Kind + "/" + c.Role
		if v, ok := seen[key]; ok && v != c.PromptVersion {
			t.Errorf("%s has the prompt versions %q and %q, want one", key, v, c.PromptVersion)
		}
		seen[key] = c.PromptVersion
	}
}

// guideAgent answers GuideVersion itself.
type guideAgent struct {
	Agent
	version string
	err     error
}

func (a guideAgent) GuideVersion(context.Context) (string, error) { return a.version, a.err }

func TestPlanTurnRecordsVersions(t *testing.T) {
	e := newPlanEnv(t, planAnswer("s", "Ok.", ""))
	e.run.Agent = guideAgent{Agent: e.run.Agent, version: "guide-plan"}
	calls := e.turn(t, 10, "show the version").Status.Calls
	if len(calls) != 1 || calls[0].GuideVersion != "guide-plan" || !versionRE.MatchString(calls[0].PromptVersion) {
		t.Fatalf("the turn's call should have both versions: %+v", calls)
	}
}

func TestFailedGuideVersionDoesNotFailTheCall(t *testing.T) {
	e := newLimitEnv(t, &scriptedEngine{})
	e.r.Agent = guideAgent{Agent: e.r.Agent, err: errors.New("agent guide-version: 404 Not Found")}
	if !e.step() {
		t.Fatal("the run should happen")
	}
	run := e.task().Status.Run
	if run.LastResult != aiv1.RunResultSucceeded || len(run.Calls) != 7 {
		t.Fatalf("result %s (%s), %d calls", run.LastResult, run.Summary, len(run.Calls))
	}
	for _, c := range run.Calls {
		if c.GuideVersion != "" || c.PromptVersion == "" {
			t.Errorf("%s: prompt %q, guide %q; want only the prompt's", c.Kind, c.PromptVersion, c.GuideVersion)
		}
	}
}

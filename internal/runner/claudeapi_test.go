package runner

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func hasVar(env []string, key string) bool {
	return slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, key+"=") })
}

// Each Claude run gets exactly one Claude credential; cursor's env keeps
// what it is given.
func TestClaudeEnvKeepsOneCredential(t *testing.T) {
	in := []string{"PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=oauth", "ANTHROPIC_API_KEY=key", "CURSOR_API_KEY=cur"}
	inv := Invocation{Env: []string{"BASH_MAX_OUTPUT_LENGTH=100"}}
	for _, tc := range []struct {
		engine     aiv1.Engine
		keep, drop string
	}{
		{"", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY"},
		{aiv1.EngineClaude, "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY"},
		{aiv1.EngineClaudeAPI, "ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"},
	} {
		env, err := (&ClaudeCLI{Engine: tc.engine, Env: in}).env(inv)
		if err != nil {
			t.Fatalf("%q: %v", tc.engine, err)
		}
		if !hasVar(env, tc.keep) || hasVar(env, tc.drop) || !hasVar(env, "CURSOR_API_KEY") || !hasVar(env, "BASH_MAX_OUTPUT_LENGTH") {
			t.Errorf("%q: env %v, want %s and not %s", tc.engine, env, tc.keep, tc.drop)
		}
	}
	if !slices.Equal(in, []string{"PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=oauth", "ANTHROPIC_API_KEY=key", "CURSOR_API_KEY=cur"}) {
		t.Errorf("the shared env was changed: %v", in)
	}
	// The real CLI process gets it too, one-shot and as a session, and
	// waits for its subagents in both.
	dir := t.TempDir()
	bin := fakeEnvClaude(t, dir)
	for _, engine := range []aiv1.Engine{aiv1.EngineClaude, aiv1.EngineClaudeAPI} {
		c := &ClaudeCLI{Binary: bin, Engine: engine, Env: in}
		want := map[aiv1.Engine]string{aiv1.EngineClaude: "oauth||1", aiv1.EngineClaudeAPI: "|key|1"}[engine]
		res, err := c.Run(context.Background(), Invocation{Dir: dir, Prompt: "hi"})
		if err != nil {
			t.Fatalf("%s: %v", engine, err)
		}
		if res.Text != want {
			t.Errorf("%s: the CLI saw %q, want %q", engine, res.Text, want)
		}
		sess, err := c.StartSession(context.Background(), Invocation{Dir: dir})
		if err != nil {
			t.Fatalf("%s session: %v", engine, err)
		}
		res, err = sess.Prompt(context.Background(), "hi", nil)
		_ = sess.Close()
		if err != nil {
			t.Fatalf("%s session: %v", engine, err)
		}
		if res.Text != want {
			t.Errorf("%s session: the CLI saw %q, want %q", engine, res.Text, want)
		}
	}
	// A cursor call keeps its background tasks.
	res, err := (&CursorCLI{Binary: bin, Env: in}).Run(context.Background(), Invocation{Dir: dir, Prompt: "hi"})
	if err != nil || res.Text != "oauth|key|" {
		t.Errorf("cursor saw %+v (%v), want no %s", res, err, disableBackgroundTasks)
	}
}

// An explicit CLAUDE_CODE_DISABLE_BACKGROUND_TASKS is kept, once.
func TestClaudeEnvKeepsBackgroundTasksSetting(t *testing.T) {
	for _, tc := range []struct{ shared, call []string }{
		{[]string{disableBackgroundTasks + "=0"}, nil},
		{nil, []string{disableBackgroundTasks + "=0"}},
	} {
		env, err := (&ClaudeCLI{Env: tc.shared}).env(Invocation{Env: tc.call})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(env, []string{disableBackgroundTasks + "=0"}) {
			t.Errorf("env %v, want only the preset value", env)
		}
	}
}

// fakeEnvClaude is a claude that answers its first prompt with its two
// Claude credentials and the background-task switch,
// "<oauth token>|<api key>|<switch>".
func fakeEnvClaude(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "claude")
	script := `#!/bin/sh
IFS= read -r _ || true
printf '{"type":"result","subtype":"success","is_error":false,"result":"%s|%s|%s","session_id":"s1","total_cost_usd":0.01}\n' "$CLAUDE_CODE_OAUTH_TOKEN" "$ANTHROPIC_API_KEY" "$CLAUDE_CODE_DISABLE_BACKGROUND_TASKS"
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil { // #nosec G306 -- a test's fake binary
		t.Fatal(err)
	}
	return bin
}

// A claude-api call without the key fails before the CLI starts, as an
// hour's usage limit of claude-api, one-shot and as a session.
func TestClaudeAPIWithoutKeyIsALimit(t *testing.T) {
	c := &ClaudeCLI{Binary: "/nonexistent/claude", Engine: aiv1.EngineClaudeAPI, Env: []string{"CLAUDE_CODE_OAUTH_TOKEN=oauth", "ANTHROPIC_API_KEY="}}
	before := time.Now()
	_, runErr := c.Run(context.Background(), Invocation{Prompt: "hi"})
	_, sessErr := c.StartSession(context.Background(), Invocation{})
	for name, err := range map[string]error{"run": runErr, "session": sessErr} {
		lim, ok := AsUsageLimit(err)
		if !ok || lim.Engine != aiv1.EngineClaudeAPI || lim.Message != "ANTHROPIC_API_KEY is not set" ||
			lim.ResetAt.Before(before.Add(missingKeyRetry)) || lim.ResetAt.After(time.Now().Add(missingKeyRetry)) {
			t.Errorf("%s: %v, want a claude-api limit for 1h", name, err)
		}
	}
	// The limit crosses the agent server as text and keeps its reset.
	reset := time.Date(2026, 12, 2, 13, 0, 0, 0, time.UTC)
	wire := (&UsageLimitError{Engine: aiv1.EngineClaudeAPI, ResetAt: reset, Message: "ANTHROPIC_API_KEY is not set"}).Error()
	lim, ok := AsUsageLimit(classifyLimit(aiv1.EngineClaudeAPI, remoteErr(wire), nil))
	if !ok || !lim.ResetAt.Equal(reset) || !strings.Contains(lim.Message, "ANTHROPIC_API_KEY is not set") {
		t.Errorf("classified %+v, want the reset %s", lim, reset)
	}
}

// A reviewer on claude-api without a key runs on its cursor fallback, and
// the limit names claude-api.
func TestClaudeAPIWithoutKeyReviewRunsOnTheFallback(t *testing.T) {
	rec := &recordedEngine{next: &scriptedEngine{}}
	e := newLimitEnv(t, rec)
	tmp := e.tmp
	e.r.Agent = serveAgent(t, &AgentServer{Agent: &LocalAgent{
		Workspace:  &Workspace{Dir: filepath.Join(tmp, "agent", "repo"), AuthorName: "AI Operator", AuthorEmail: "ai@example.com"},
		Workspaces: filepath.Join(tmp, "agent"),
		Engines: map[aiv1.Engine]Engine{aiv1.EngineClaude: rec, aiv1.EngineCursor: rec,
			aiv1.EngineClaudeAPI: &ClaudeCLI{Binary: "/nonexistent/claude", Engine: aiv1.EngineClaudeAPI}},
		Exchange: e.r.Exchange,
	}})
	ctx := context.Background()
	var project aiv1.AgentProject
	if err := e.k8s.Get(ctx, types.NamespacedName{Namespace: "agents", Name: "shop"}, &project); err != nil {
		t.Fatal(err)
	}
	project.Spec.Agents.Review.RoleSpec = aiv1.RoleSpec{Engine: aiv1.EngineClaudeAPI, Model: "claude-sonnet-5-5", Effort: "medium",
		Fallback: &aiv1.RoleFallback{Engine: aiv1.EngineCursor, Model: "auto"}}
	project.Spec.Agents.Models = append(aiv1.DefaultModels(), aiv1.ModelOption{Engine: aiv1.EngineCursor, Model: "auto"})
	if err := e.k8s.Update(ctx, &project); err != nil {
		t.Fatal(err)
	}
	if !e.step() {
		t.Fatal("the run must not be deferred: the reviewers have a fallback")
	}
	run := e.task().Status.Run
	if run.LastResult == aiv1.RunResultDeferred || run.DeferredUntil != nil {
		t.Fatalf("expected a finished run, got %+v", run)
	}
	for _, reviewer := range []string{"bugbot", "security"} {
		if models := rec.models(reviewer); len(models) == 0 || models[len(models)-1] != "auto" {
			t.Errorf("%s must review on cursor/auto, ran %v", reviewer, models)
		}
	}
	if l := run.UsageLimits; len(l) != 1 || l[0].Engine != aiv1.EngineClaudeAPI || !strings.Contains(l[0].Message, "ANTHROPIC_API_KEY is not set") {
		t.Fatalf("the task must publish claude-api's limit, got %+v", l)
	}
}

// A claude-api call is recorded like a claude call, under its own engine.
func TestAgentCallClaudeAPI(t *testing.T) {
	start := time.Now()
	res := &Result{CostUSD: 0.42, CallUsage: &CallUsage{BaseContextTokens: 9000, ToolResults: map[string]aiv1.ToolResultUsage{"Read": {Calls: 2}},
		Models: []ModelUsage{{Model: "claude-sonnet-5-5", InputTokens: 10, OutputTokens: 5, CostUSD: 0.42}}}}
	c := agentCall(aiv1.EngineClaudeAPI, Invocation{Kind: aiv1.CallKindReview}, res, start, start)
	want := agentCall(aiv1.EngineClaude, Invocation{Kind: aiv1.CallKindReview}, res, start, start)
	want.Engine = aiv1.EngineClaudeAPI
	if c.Engine != aiv1.EngineClaudeAPI || c.CostUSD != "0.4200" || c.CostSource != aiv1.CostReported || c.BaseContextTokens != 9000 ||
		len(c.ToolResults) != 1 || len(c.Models) != 1 || c.Models[0].CostUSD != "0.4200" {
		t.Errorf("claude-api call %+v", c)
	}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("claude-api call %+v differs from the claude one %+v", c, want)
	}
}

func TestClassifyCreditBalanceLimit(t *testing.T) {
	for _, msg := range []string{
		"Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits.",
		"Credit balance too low · Add funds: https://console.anthropic.com/settings/billing",
	} {
		lim, ok := AsUsageLimit(classifyLimit(aiv1.EngineClaudeAPI, remoteErr(msg), nil))
		if !ok || lim.Engine != aiv1.EngineClaudeAPI || !lim.Credit || !lim.ResetAt.IsZero() {
			t.Errorf("%q: %+v, want a credit limit of claude-api without a reset", msg, lim)
		}
	}
	if lim, _ := AsUsageLimit(classifyLimit(aiv1.EngineClaude, remoteErr("429 Too Many Requests"), nil)); lim == nil || lim.Credit {
		t.Errorf("a rate limit is not a credit limit: %+v", lim)
	}
}

// A credit limit resets on the next credit reset day when the project has a
// credit for the engine, and backs off otherwise.
func TestCreditLimitReset(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	msg := remoteErr("Credit balance too low · Add funds")
	for name, tc := range map[string]struct {
		credits []aiv1.EngineCreditSpec
		want    time.Time
	}{
		"credit":    {[]aiv1.EngineCreditSpec{{Engine: aiv1.EngineClaudeAPI, USD: "100", ResetDay: 1}}, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
		"reset day": {[]aiv1.EngineCreditSpec{{Engine: aiv1.EngineClaudeAPI, USD: "100", ResetDay: 15}}, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)},
		"other":     {[]aiv1.EngineCreditSpec{{Engine: aiv1.EngineClaude, USD: "100", ResetDay: 1}}, time.Time{}},
		"none":      {nil, time.Time{}},
	} {
		r := &Runner{Now: func() time.Time { return now }}
		r.projectSpec.Agents.Credits = tc.credits
		lim, ok := AsUsageLimit(r.classifyLimit(aiv1.EngineClaudeAPI, msg, nil))
		if !ok || !lim.ResetAt.Equal(tc.want) {
			t.Errorf("%s: %+v, want reset %v", name, lim, tc.want)
		}
	}
}

// creditEngine answers every call with the API's empty-credit message.
type creditEngine struct{}

func (creditEngine) Run(context.Context, Invocation) (*Result, error) {
	return nil, remoteErr("Your credit balance is too low to access the Anthropic API.")
}

// A reviewer on claude-api runs on its cursor fallback when the API says the
// credit is used up.
func TestCreditBalanceReviewRunsOnTheFallback(t *testing.T) {
	rec := &recordedEngine{next: &scriptedEngine{}}
	e := newLimitEnv(t, rec)
	tmp := e.tmp
	e.r.Agent = serveAgent(t, &AgentServer{Agent: &LocalAgent{
		Workspace:  &Workspace{Dir: filepath.Join(tmp, "agent", "repo"), AuthorName: "AI Operator", AuthorEmail: "ai@example.com"},
		Workspaces: filepath.Join(tmp, "agent"),
		Engines: map[aiv1.Engine]Engine{aiv1.EngineClaude: rec, aiv1.EngineCursor: rec,
			aiv1.EngineClaudeAPI: creditEngine{}},
		Exchange: e.r.Exchange,
	}})
	ctx := context.Background()
	var project aiv1.AgentProject
	if err := e.k8s.Get(ctx, types.NamespacedName{Namespace: "agents", Name: "shop"}, &project); err != nil {
		t.Fatal(err)
	}
	project.Spec.Agents.Review.RoleSpec = aiv1.RoleSpec{Engine: aiv1.EngineClaudeAPI, Model: "claude-sonnet-5-5", Effort: "medium",
		Fallback: &aiv1.RoleFallback{Engine: aiv1.EngineCursor, Model: "auto"}}
	project.Spec.Agents.Models = append(aiv1.DefaultModels(), aiv1.ModelOption{Engine: aiv1.EngineCursor, Model: "auto"})
	if err := e.k8s.Update(ctx, &project); err != nil {
		t.Fatal(err)
	}
	if !e.step() {
		t.Fatal("the run must not be deferred: the reviewers have a fallback")
	}
	for _, reviewer := range []string{"bugbot", "security"} {
		if models := rec.models(reviewer); len(models) == 0 || models[len(models)-1] != "auto" {
			t.Errorf("%s must review on cursor/auto, ran %v", reviewer, models)
		}
	}
	if l := e.task().Status.Run.UsageLimits; len(l) != 1 || l[0].Engine != aiv1.EngineClaudeAPI {
		t.Fatalf("the task must publish claude-api's limit, got %+v", l)
	}
}

package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

const testVibeSession = "123e4567-e89b-12d3-a456-426614174000"

func fakeVibe(t *testing.T, outcome string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "vibe")
	argsPath := filepath.Join(dir, "args")
	script := `#!/bin/sh
printf '%s\n' "$@" > "$FAKE_VIBE_ARGS"
out=
format=text
prompt=
while [ "$#" -gt 0 ]; do
  case "$1" in
    --output-dir) out=$2; shift 2 ;;
    --output) format=$2; shift 2 ;;
    --prompt-file) prompt=$2; shift 2 ;;
    *) shift ;;
  esac
done
cp "$prompt" "$FAKE_VIBE_PROMPT"
printf '%s\n' "$VIBE_HOME" > "$FAKE_VIBE_HOME"
cp "$VIBE_HOME/config.toml" "$FAKE_VIBE_CONFIG"
mkdir -p "$out"
cat > "$out/export.json" <<EOF
{"outcome":"` + outcome + `","session_id":"` + testVibeSession + `","usage":{"input_tokens":11,"output_tokens":7,"cached_input_tokens":3,"total_tokens":18},"cost_usd":0.25,"steps":2,"started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:02Z","exit_code":0}
EOF
if [ "$FAKE_VIBE_JSON" = 1 ]; then
  echo '{"ok":true}'
elif [ "$format" = streaming ]; then
  echo '{"role":"assistant","generationStatus":"completed","content":[{"type":"text","text":"streamed answer"}]}'
elif [ "$format" = json ]; then
  echo '[{"role":"assistant","content":[{"type":"text","text":"json answer"}]}]'
else
  echo 'text answer'
fi
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, argsPath
}

func vibeTestEnv(argsPath string) []string {
	return []string{
		"PATH=/usr/bin:/bin",
		"FAKE_VIBE_ARGS=" + argsPath,
		"FAKE_VIBE_PROMPT=" + filepath.Join(filepath.Dir(argsPath), "prompt"),
		"FAKE_VIBE_HOME=" + filepath.Join(filepath.Dir(argsPath), "home"),
		"FAKE_VIBE_CONFIG=" + filepath.Join(filepath.Dir(argsPath), "config"),
		"AI_OIDC_BROKER_URL=http://broker",
		"AI_OIDC_PROJECT=project-a",
		"AI_OIDC_POD_CREDENTIAL=pod-credential",
		"AI_OIDC_ORGANIZATION_ID=org",
		"AI_OIDC_WORKSPACE_ID=workspace",
	}
}

func TestVibeCLIRunsProgrammaticModeAndMapsExport(t *testing.T) {
	bin, argsPath := fakeVibe(t, "finished")
	home := t.TempDir()
	cli := &VibeCLI{Binary: bin, Env: vibeTestEnv(argsPath), HomeDir: home, PromptDir: t.TempDir()}
	inv := Invocation{
		Dir: t.TempDir(), Prompt: "do the task", SystemPrompt: "role instructions", Model: "large",
		Effort: "high", MaxBudgetUSD: "2.50", MaxTokens: 1000, MaxTurns: 4, TimeLimitSeconds: 30,
		AllowedTools: []string{"Read", "Grep"}, DisallowedTools: []string{"Bash"},
		SessionID: testVibeSession, JSONSchema: `{"type":"object"}`,
		VibeModels: []aiv1.VibeModel{{Alias: "large", Name: "mistral-large-4-0"}},
	}
	res, err := cli.Run(context.Background(), inv)
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "text answer" || res.SessionID != testVibeSession || res.CostUSD != 0.25 || !res.CostReported || res.IsError {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.CallUsage == nil || res.CallUsage.InputTokens != 11 || res.CallUsage.OutputTokens != 7 || res.CallUsage.CacheReadTokens != 3 || res.CallUsage.Turns != 2 || res.CallUsage.DurationMS != 2000 {
		t.Fatalf("unexpected usage: %+v", res.CallUsage)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--prompt-file", "--system-prompt-file", "--output-dir", "--session-id", testVibeSession,
		"--model", "large", "--thinking", "high", "--max-price", "2.50", "--max-tokens", "1000",
		"--max-turns", "4", "--time-limit", "30", "--approval-policy", "auto-approve",
		"--enabled-tools", "read_file", "--enabled-tools", "grep", "--disabled-tools", "bash",
	} {
		if !strings.Contains(string(args), want) {
			t.Errorf("argv does not contain %q:\n%s", want, args)
		}
	}
	prompt, err := os.ReadFile(filepath.Join(filepath.Dir(argsPath), "prompt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(prompt), "do the task") || !strings.Contains(string(prompt), "JSON schema") {
		t.Fatalf("prompt file = %q", prompt)
	}
	config, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`backend = "mistral"`, `api_base = "https://api.mistral.ai/v1"`, `credential_command = ["ai-runner", "vibe-oidc-token"]`,
		`x-external-organization-id`, `x-external-workspace-id`, `name = "mistral-large-4-0"`,
		`alias = "large"`, `enable_builtin_models = false`, `[session_logging]`, `save_dir = `,
	} {
		if !strings.Contains(string(config), want) {
			t.Errorf("config does not contain %q:\n%s", want, config)
		}
	}
	if strings.Contains(string(config), `"org"`) || strings.Contains(string(config), `"workspace"`) || strings.Contains(string(config), "pod-credential") {
		t.Fatalf("config contains credential or tenant material:\n%s", config)
	}
}

func TestVibeCLIIsolatesBashPolicyConfigAndKeepsSessionDir(t *testing.T) {
	bin, argsPath := fakeVibe(t, "finished")
	baseHome := t.TempDir()
	cli := &VibeCLI{Binary: bin, Env: vibeTestEnv(argsPath), HomeDir: baseHome, PromptDir: t.TempDir()}
	_, err := cli.Run(context.Background(), Invocation{
		Dir: t.TempDir(), Prompt: "review", ReadOnly: true, AllowedTools: readOnlyTools,
	})
	if err != nil {
		t.Fatal(err)
	}
	runHomeBytes, err := os.ReadFile(filepath.Join(filepath.Dir(argsPath), "home"))
	if err != nil {
		t.Fatal(err)
	}
	runHome := strings.TrimSpace(string(runHomeBytes))
	if runHome == baseHome || runHome == "" {
		t.Fatalf("VIBE_HOME = %q, base = %q", runHome, baseHome)
	}
	config, err := os.ReadFile(filepath.Join(filepath.Dir(argsPath), "config"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"[tools.bash]", "[session_logging]", `save_dir = "` + filepath.Join(baseHome, "logs", "session") + `"`,
	} {
		if !strings.Contains(string(config), want) {
			t.Errorf("isolated config does not contain %q:\n%s", want, config)
		}
	}
}

func TestVibeCLIResumeOmitsNewSessionModelAndThinking(t *testing.T) {
	bin, argsPath := fakeVibe(t, "finished")
	cli := &VibeCLI{Binary: bin, Env: vibeTestEnv(argsPath), HomeDir: t.TempDir(), PromptDir: t.TempDir()}
	_, err := cli.Run(context.Background(), Invocation{Dir: t.TempDir(), Prompt: "continue", Resume: testVibeSession, Model: "large", Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "--resume") || strings.Contains(string(args), "--model") || strings.Contains(string(args), "--thinking") {
		t.Fatalf("resume argv = %s", args)
	}
}

func TestVibeCLIParsesStreamingAndReportsOutcomeErrors(t *testing.T) {
	bin, argsPath := fakeVibe(t, "price_limit")
	cli := &VibeCLI{Binary: bin, Env: vibeTestEnv(argsPath), HomeDir: t.TempDir(), PromptDir: t.TempDir()}
	res, err := cli.Run(context.Background(), Invocation{Dir: t.TempDir(), Prompt: "go", Output: "streaming"})
	if err == nil || !strings.Contains(err.Error(), "price_limit") {
		t.Fatalf("error = %v", err)
	}
	if res == nil || res.Text != "streamed answer" || !res.IsError || res.Subtype != "price_limit" {
		t.Fatalf("result = %+v", res)
	}
}

func TestVibeCLIStructuredOutputAndValidation(t *testing.T) {
	bin, argsPath := fakeVibe(t, "finished")
	env := append(vibeTestEnv(argsPath), "FAKE_VIBE_JSON=1")
	cli := &VibeCLI{Binary: bin, Env: env, HomeDir: t.TempDir(), PromptDir: t.TempDir()}
	res, err := cli.Run(context.Background(), Invocation{Dir: t.TempDir(), Prompt: "go", JSONSchema: `{"type":"object"}`})
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Structured) != `{"ok":true}` {
		t.Fatalf("structured output = %s", res.Structured)
	}
	for _, effort := range []string{"off", "low", "medium", "high", "xhigh", "max"} {
		args, err := (&VibeCLI{}).vibeArgs(Invocation{Effort: effort}, "prompt", "", "export")
		if err != nil || !strings.Contains(strings.Join(args, " "), "--thinking "+effort) {
			t.Fatalf("Vibe effort %q args = %v, err = %v", effort, args, err)
		}
	}
	missingTenant := &VibeCLI{Binary: bin, Env: []string{
		"AI_OIDC_BROKER_URL=http://broker", "AI_OIDC_PROJECT=project-a", "AI_OIDC_POD_CREDENTIAL=credential",
	}, HomeDir: t.TempDir(), PromptDir: t.TempDir()}
	if _, err := missingTenant.Run(context.Background(), Invocation{Dir: t.TempDir(), Prompt: "go"}); err == nil || !strings.Contains(err.Error(), "AI_OIDC_ORGANIZATION_ID") {
		t.Fatalf("missing tenant error = %v", err)
	}
}

func TestVibeOutputUsesLastAssistantAnswer(t *testing.T) {
	jsonOutput := []byte(`[{"role":"assistant","content":[{"type":"text","text":"old"}]},{"role":"assistant","content":[{"type":"text","text":"new"}]}]`)
	if text, err := vibeOutputText(jsonOutput, "json"); err != nil || text != "new" {
		t.Fatalf("JSON text = %q, err = %v", text, err)
	}
	stream := []byte("{\"role\":\"assistant\",\"content\":[{\"type\":\"text\",\"text\":\"old\"}]}\n{\"role\":\"assistant\",\"content\":[{\"type\":\"text\",\"text\":\"new\"}]}\n")
	if text, err := vibeOutputText(stream, "streaming"); err != nil || text != "new" {
		t.Fatalf("streaming text = %q, err = %v", text, err)
	}
}

func TestNoPersistenceIsClaudeOnly(t *testing.T) {
	for _, tc := range []struct {
		engine aiv1.Engine
		want   bool
	}{{aiv1.EngineClaude, true}, {aiv1.EngineClaudeAPI, true}, {aiv1.EngineCursor, false}, {aiv1.EngineVibe, false}} {
		if got := withNoPersistence(Invocation{NoPersistence: true}, tc.engine).NoPersistence; got != tc.want {
			t.Errorf("%s NoPersistence = %v, want %v", tc.engine, got, tc.want)
		}
	}
}

func TestVibeEnvironmentKeepsHelperStateInPrivateHome(t *testing.T) {
	home := t.TempDir()
	cli := &VibeCLI{Env: append(vibeTestEnv(filepath.Join(t.TempDir(), "args")), "AI_OIDC_HELPER_STATE=/shared"), HomeDir: home}
	_, env, err := cli.vibeEnvironment(Invocation{})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".ai-operator", "oidc-token.sha256")
	if got := envValue(env, "AI_OIDC_HELPER_STATE"); got != want {
		t.Fatalf("helper state = %q, want %q", got, want)
	}
}

func TestVibeCLIHeadlessApprovalPolicyDefaults(t *testing.T) {
	cli := &VibeCLI{}
	for _, tc := range []struct {
		name string
		inv  Invocation
		want string
	}{
		{name: "non-read-only default", inv: Invocation{}, want: "auto-approve"},
		{name: "read-only default", inv: Invocation{ReadOnly: true}, want: "ask"},
		{name: "explicit policy", inv: Invocation{ApprovalPolicy: "accept-edits"}, want: "accept-edits"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, err := cli.vibeArgs(tc.inv, "prompt", "", "export")
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(args, " "); !strings.Contains(got, "--approval-policy "+tc.want) {
				t.Fatalf("argv = %s, want approval policy %q", got, tc.want)
			}
		})
	}
}

func TestVibeCLIRejectsUnsupportedInvocationFields(t *testing.T) {
	cli := &VibeCLI{Env: vibeTestEnv(filepath.Join(t.TempDir(), "args"))}
	if _, err := cli.Run(context.Background(), Invocation{Dir: t.TempDir(), NoPersistence: true}); err == nil {
		t.Fatal("NoPersistence was silently accepted")
	}
	if _, err := cli.Run(context.Background(), Invocation{Dir: t.TempDir(), ReadOnly: true, ApprovalPolicy: "auto-approve"}); err == nil {
		t.Fatal("read-only auto-approve was accepted")
	}
}

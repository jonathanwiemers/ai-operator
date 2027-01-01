package runner

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestVibeToolPolicyReviewIsReadOnly(t *testing.T) {
	policy, err := translateVibeTools(Invocation{ReadOnly: true, AllowedTools: readOnlyTools})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"read_file", "grep", "bash"}; !slices.Equal(policy.enabled, want) {
		t.Fatalf("enabled = %v, want %v", policy.enabled, want)
	}
	if want := []string{"git log", "git show", "git diff", "ls"}; !slices.Equal(policy.bashAllow, want) {
		t.Fatalf("bash allowlist = %v, want %v", policy.bashAllow, want)
	}
	if !policy.bashConfig {
		t.Fatal("read-only bash policy was not written")
	}
	for _, tool := range []string{"write_file", "edit", "todo"} {
		if slices.Contains(policy.enabled, tool) {
			t.Errorf("read-only review enabled %s", tool)
		}
	}
}

func TestVibeToolPolicyImplementerMapsNamesAndKeepsCommandDenial(t *testing.T) {
	policy, err := translateVibeTools(Invocation{
		AllowedTools: implementTools, DisallowedTools: implementDenied,
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"read_file", "edit", "write_file", "grep", "bash", "todo"}; !slices.Equal(policy.enabled, want) {
		t.Fatalf("enabled = %v, want %v", policy.enabled, want)
	}
	if len(policy.disabled) != 0 {
		t.Fatalf("command-scoped denial disabled whole tools: %v", policy.disabled)
	}
	if want := []string{"git push"}; !slices.Equal(policy.bashDeny, want) {
		t.Fatalf("bash denylist = %v, want %v", policy.bashDeny, want)
	}
	if !policy.bashConfig {
		t.Fatal("implementer bash denial was not written")
	}
}

func TestVibeToolPolicyImplicitBashKeepsCommandDenial(t *testing.T) {
	policy, err := translateVibeTools(Invocation{DisallowedTools: implementDenied})
	if err != nil {
		t.Fatal(err)
	}
	if len(policy.enabled) != 0 {
		t.Fatalf("implicit tool set was narrowed unexpectedly: %v", policy.enabled)
	}
	if !policy.bashConfig || !slices.Contains(policy.bashDeny, "git push") {
		t.Fatalf("implicit bash denial = %+v", policy)
	}
}

func TestVibeToolPolicyRejectsUnrepresentableRules(t *testing.T) {
	for _, tc := range []struct {
		name string
		inv  Invocation
	}{
		{name: "read only write", inv: Invocation{ReadOnly: true, AllowedTools: []string{"Read", "Write"}}},
		{name: "read only unrestricted bash", inv: Invocation{ReadOnly: true, AllowedTools: []string{"Read", "Bash"}}},
		{name: "read only mutating command", inv: Invocation{ReadOnly: true, AllowedTools: []string{"Read", "Bash(git push:*)"}}},
		{name: "non read only command scope", inv: Invocation{AllowedTools: []string{"Bash(go test:*)"}}},
		{name: "non read only glob without bash", inv: Invocation{AllowedTools: []string{"Glob"}}},
		{name: "unsupported tool", inv: Invocation{AllowedTools: []string{"NotebookEdit"}}},
		{name: "malformed bash rule", inv: Invocation{AllowedTools: []string{"Bash(*)"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := translateVibeTools(tc.inv); err == nil {
				t.Fatal("expected a translation error")
			}
		})
	}
}

func TestVibeToolPolicyWritesBashConfigWithoutDisablingShell(t *testing.T) {
	policy, err := translateVibeTools(Invocation{
		AllowedTools: implementTools, DisallowedTools: implementDenied,
	})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	policy.writeConfig(&b)
	config := b.String()
	for _, want := range []string{
		"[tools.bash]", `"git push"`, `"gdb"`, `"bash -i"`,
	} {
		if !strings.Contains(config, want) {
			t.Errorf("bash config does not contain %q:\n%s", want, config)
		}
	}
	if strings.Contains(config, "allowlist") {
		t.Fatalf("unrestricted implementer bash gained an allowlist restriction:\n%s", config)
	}
}

func TestVibeArgsUseVibeToolNamesForReview(t *testing.T) {
	args, err := (&VibeCLI{}).vibeArgs(Invocation{
		ReadOnly: true, AllowedTools: readOnlyTools,
	}, "prompt", "", "export")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--approval-policy ask", "--enabled-tools read_file", "--enabled-tools grep", "--enabled-tools bash",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("argv does not contain %q: %s", want, joined)
		}
	}
	for _, unwanted := range []string{"--enabled-tools Read", "--enabled-tools Glob", "Bash(git"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("argv contains untranslated rule %q: %s", unwanted, joined)
		}
	}
}

func TestVibeToolPolicyDefaultReadOnlyAndNativeNames(t *testing.T) {
	defaultPolicy, err := translateVibeTools(Invocation{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	explicitPolicy, err := translateVibeTools(Invocation{ReadOnly: true, AllowedTools: readOnlyTools})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(defaultPolicy.enabled, explicitPolicy.enabled) || !slices.Equal(defaultPolicy.bashAllow, explicitPolicy.bashAllow) {
		t.Fatalf("default read-only policy = %+v, explicit = %+v", defaultPolicy, explicitPolicy)
	}
	native, err := translateVibeTools(Invocation{
		ReadOnly: true, AllowedTools: []string{"read_file", "grep", "Bash(git diff:*)"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"read_file", "grep", "bash"}; !slices.Equal(native.enabled, want) {
		t.Fatalf("native names enabled = %v, want %v", native.enabled, want)
	}
}

func TestVibeToolPolicyDisabledToolWins(t *testing.T) {
	policy, err := translateVibeTools(Invocation{
		ReadOnly: true, AllowedTools: readOnlyTools, DisallowedTools: []string{"Grep", "UnknownFutureTool"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(policy.enabled, "grep") || !slices.Contains(policy.disabled, "grep") {
		t.Fatalf("grep overlap was not reconciled: %+v", policy)
	}
}

func TestVibeToolPolicyRejectsCompoundCommandRule(t *testing.T) {
	if _, ok, err := parseVibeBashRule("Bash(git push,git pull:*)"); !ok || err == nil {
		t.Fatalf("compound command rule was not rejected: ok=%v err=%v", ok, err)
	}
}

func TestVibeHomeIsolationKeepsHelperStateAndSessions(t *testing.T) {
	base := t.TempDir()
	env := vibeTestEnv(filepath.Join(t.TempDir(), "args"))
	env = setEnvValue(env, "AI_OIDC_HELPER_STATE", filepath.Join(base, ".ai-operator", "oidc-token.sha256"))
	cli := &VibeCLI{}
	reviewHome, reviewEnv, cleanupReview, err := cli.isolateVibeHome(base, env, Invocation{ReadOnly: true, AllowedTools: readOnlyTools})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupReview()
	if reviewHome == base || envValue(reviewEnv, "VIBE_HOME") != reviewHome {
		t.Fatalf("review home was not isolated: %q", reviewHome)
	}
	if want := filepath.Join(base, ".ai-operator", "oidc-token.sha256"); envValue(reviewEnv, "AI_OIDC_HELPER_STATE") != want {
		t.Fatalf("helper state = %q, want %q", envValue(reviewEnv, "AI_OIDC_HELPER_STATE"), want)
	}
	implementHome, _, cleanupImplement, err := cli.isolateVibeHome(base, env, Invocation{AllowedTools: implementTools, DisallowedTools: implementDenied})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupImplement()
	if implementHome == reviewHome {
		t.Fatal("concurrent invocations share a bash-policy home")
	}
	plainHome, _, cleanupPlain, err := cli.isolateVibeHome(base, env, Invocation{AllowedTools: []string{"Read"}})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupPlain()
	if plainHome != base {
		t.Fatalf("call without a custom bash policy was unnecessarily isolated: %q", plainHome)
	}
}

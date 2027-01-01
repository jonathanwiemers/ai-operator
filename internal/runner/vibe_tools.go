package runner

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Vibe 3.2.10 publishes its built-in tools with snake-case names. The runner's
// tool lists use the engine-neutral Claude names, so translate them at the
// Vibe boundary instead of passing rules that Vibe will never match.
var vibeToolNames = map[string]string{
	"Read":       "read_file",
	"Write":      "write_file",
	"Edit":       "edit",
	"Grep":       "grep",
	"TodoWrite":  "todo",
	"Bash":       "bash",
	"read_file":  "read_file",
	"write_file": "write_file",
	"edit":       "edit",
	"grep":       "grep",
	"todo":       "todo",
	"bash":       "bash",
}

// Vibe's Bash allowlist and denylist are command prefixes, not Claude's
// Bash(command:*) tool rules. This is the POSIX default denylist from Vibe
// 3.2.10's bash.py::_get_default_denylist (POSIX). The agent image pins this
// version; update this list with that pin. Keep it when adding a command
// denial; assigning denylist replaces the built-in list rather than extending it.
var vibeBashDefaultDenylist = []string{
	"gdb", "pdb", "passwd", "nano", "vim", "vi", "emacs",
	"bash -i", "sh -i", "zsh -i", "fish -i", "dash -i", "screen", "tmux",
}

// These are the read-only command prefixes used by the runner's read-only
// roles. Vibe's shell guardrails still require approval for dangerous options
// such as git diff --output; headless ask denies those prompts. In particular,
// do not allow find: its -exec and -delete options are not a safe Glob substitute.
var vibeReadOnlyBashCommands = []string{
	"git log", "git show", "git diff", "git status", "git ls-files",
	"ls", "cat", "wc", "grep",
}

var vibeBashCommandPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./@+ -]*$`)

type vibeToolPolicy struct {
	enabled  []string
	disabled []string

	// bashAllow is written only for read-only calls. For other calls, an
	// unrestricted Bash rule retains Vibe's normal allowlist. Command-scoped
	// non-read-only allowances are rejected because auto-approve would otherwise
	// be able to broaden them.
	bashAllow  []string
	bashDeny   []string
	bashConfig bool
}

// translateVibeTools converts engine-neutral tool rules to Vibe 3.2.10 tool
// names and bash command policy. It deliberately rejects rules that cannot be
// represented without broadening access.
func translateVibeTools(inv Invocation) (vibeToolPolicy, error) {
	policy := vibeToolPolicy{}
	allowed := inv.AllowedTools
	if inv.ReadOnly && len(allowed) == 0 {
		allowed = slices.Clone(readOnlyTools)
	}

	fullBash := false
	bashRequested := false
	globRequested := false
	var commandAllow []string
	for _, tool := range allowed {
		command, ok, err := parseVibeBashRule(tool)
		if err != nil {
			return policy, err
		}
		if ok {
			if inv.ReadOnly && !vibeReadOnlyBashCommand(command) {
				return policy, fmt.Errorf("tool %q is not read-only for Vibe", tool)
			}
			bashRequested = true
			commandAllow = appendUnique(commandAllow, command)
			continue
		}

		mapped, known := vibeToolNames[tool]
		if tool == "Glob" {
			globRequested = true
			bashRequested = true
			continue
		}
		if !known {
			return policy, fmt.Errorf("unsupported Vibe tool %q", tool)
		}
		if inv.ReadOnly && mapped != "read_file" && mapped != "grep" {
			return policy, fmt.Errorf("tool %q is not read-only for Vibe", tool)
		}
		if mapped == "bash" {
			if inv.ReadOnly {
				return policy, fmt.Errorf("unrestricted Bash is not read-only for Vibe")
			}
			fullBash = true
			bashRequested = true
		}
		policy.enabled = appendUnique(policy.enabled, mapped)
	}

	if globRequested && inv.ReadOnly {
		// Vibe 3.2.10 has no separate Glob built-in. ls -R is the read-only
		// shell equivalent; unlike find it has no command-execution option.
		commandAllow = appendUnique(commandAllow, "ls")
	}
	if !inv.ReadOnly && len(inv.AllowedTools) > 0 && bashRequested && !fullBash {
		return policy, fmt.Errorf("Vibe non-read-only command-scoped tools require unrestricted Bash")
	}
	if !inv.ReadOnly && globRequested && len(inv.AllowedTools) > 0 && !fullBash {
		return policy, fmt.Errorf("Vibe Glob requires unrestricted Bash for non-read-only calls")
	}

	if bashRequested && (inv.ReadOnly || fullBash || len(inv.AllowedTools) == 0) {
		policy.enabled = appendUnique(policy.enabled, "bash")
	}
	if inv.ReadOnly {
		policy.bashAllow = make([]string, len(commandAllow))
		copy(policy.bashAllow, commandAllow)
	}

	disabledBash := false
	for _, tool := range inv.DisallowedTools {
		command, ok, err := parseVibeBashRule(tool)
		if err != nil {
			return policy, err
		}
		if ok {
			policy.bashDeny = appendUnique(policy.bashDeny, command)
			continue
		}
		if tool == "Glob" {
			if globRequested {
				return policy, fmt.Errorf("cannot represent a separate Glob denial through Vibe bash")
			}
			continue
		}
		mapped, known := vibeToolNames[tool]
		if !known {
			// A denial for a tool Vibe does not provide is already a no-op.
			// Keep it from making an otherwise valid call unavailable.
			continue
		}
		policy.disabled = appendUnique(policy.disabled, mapped)
		if mapped == "bash" {
			disabledBash = true
		}
	}

	// Vibe applies disabled tools after enabled tools. Remove the overlap here
	// as well so argv and generated policy have one unambiguous winner.
	for _, tool := range policy.disabled {
		policy.enabled = slices.DeleteFunc(policy.enabled, func(candidate string) bool { return candidate == tool })
	}
	bashActive := slices.Contains(policy.enabled, "bash") ||
		(!inv.ReadOnly && len(inv.AllowedTools) == 0 && !disabledBash)
	if disabledBash {
		policy.enabled = slices.DeleteFunc(policy.enabled, func(tool string) bool { return tool == "bash" })
		policy.bashAllow = nil
		policy.bashDeny = nil
		bashActive = false
	}
	if !bashActive {
		policy.bashAllow = nil
		policy.bashDeny = nil
	}
	policy.bashConfig = bashActive && (inv.ReadOnly || len(policy.bashDeny) > 0)
	return policy, nil
}

// parseVibeBashRule recognizes Bash(command:*) and returns the command prefix
// Vibe expects in its bash allowlist or denylist.
func parseVibeBashRule(tool string) (command string, ok bool, err error) {
	if !strings.HasPrefix(tool, "Bash(") {
		return "", false, nil
	}
	if !strings.HasSuffix(tool, ":*)") {
		return "", true, fmt.Errorf("invalid Vibe bash rule %q: want Bash(command:*)", tool)
	}
	command = strings.TrimSuffix(strings.TrimPrefix(tool, "Bash("), ":*)")
	if command == "" || strings.TrimSpace(command) != command || !vibeBashCommandPattern.MatchString(command) {
		return "", true, fmt.Errorf("invalid Vibe bash command %q", command)
	}
	return command, true, nil
}

func vibeReadOnlyBashCommand(command string) bool {
	for _, prefix := range vibeReadOnlyBashCommands {
		if command == prefix || strings.HasPrefix(command, prefix+" ") {
			return true
		}
	}
	return false
}

func appendUnique(values []string, value string) []string {
	if !slices.Contains(values, value) {
		return append(values, value)
	}
	return values
}

// writeConfig adds only the bash policy that cannot be expressed by
// --enabled-tools. Provider and model configuration remains in vibe.go.
func (p vibeToolPolicy) writeConfig(b *strings.Builder) {
	if !p.bashConfig {
		return
	}
	b.WriteString("\n[tools.bash]\n")
	if p.bashAllow != nil {
		writeVibeTOMLArray(b, "allowlist", p.bashAllow)
	}
	if len(p.bashDeny) > 0 {
		deny := append(slices.Clone(vibeBashDefaultDenylist), p.bashDeny...)
		writeVibeTOMLArray(b, "denylist", deny)
	}
}

func writeVibeTOMLArray(b *strings.Builder, key string, values []string) {
	b.WriteString(key)
	b.WriteString(" = [")
	for i, value := range values {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(strconv.Quote(value))
	}
	b.WriteString("]\n")
}

package runner

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Values from outside the runner (branch names from GitLab and CRDs, models
// and efforts from labels and CRDs, session IDs from engine output) end up in
// the argv of git and the engine CLIs. These checks keep them operands: a
// value that could be read as an option, a ref expression or a refspec is
// refused before any process starts (lean-codebase spec, R12).

// checkBranch refuses a branch name git check-ref-format --branch would
// refuse, and any name that starts with "-", so it can never be read as an
// option, a revision range, a refspec or a path out of refs/heads/.
func checkBranch(name string) error {
	if why := branchProblem(name); why != "" {
		return fmt.Errorf("branch name %q is not allowed: %s", name, why)
	}
	return nil
}

func branchProblem(name string) string {
	switch {
	case name == "":
		return "it is empty"
	case len(name) > 255:
		return "it is longer than 255 bytes"
	case strings.HasPrefix(name, "-"):
		return "it starts with -"
	case name == "@" || strings.Contains(name, "@{"):
		return "it is @ or contains @{"
	case strings.Contains(name, ".."), strings.Contains(name, "//"):
		return "it contains .. or //"
	case strings.HasPrefix(name, "/"), strings.HasSuffix(name, "/"), strings.HasSuffix(name, "."):
		return "it starts or ends with / or ends with ."
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(" ~^:?*[\\", r) {
			return fmt.Sprintf("it contains %q", r)
		}
	}
	for seg := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(seg, ".") || strings.HasSuffix(seg, ".lock") {
			return "a component starts with . or ends with .lock"
		}
	}
	return ""
}

// checkBranches is checkBranch for each name.
func checkBranches(names ...string) error {
	for _, n := range names {
		if err := checkBranch(n); err != nil {
			return err
		}
	}
	return nil
}

// engineValue is what a model, an effort or a session ID may look like: no
// leading "-", no whitespace, no shell or quoting characters. It admits names
// such as "opus", "claude-opus-5-6", "sonnet[1m]",
// "us.anthropic.claude-x-v1:0" and UUIDs.
var engineValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+\[\]-]{0,199}$`)

// mcpName is what the name of an MCP server may look like. Without "_" its
// tools' prefix mcp__<name>__ is never ambiguous.
var mcpName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// checkEngineArgs refuses an invocation whose model, effort, session ID, MCP
// server or tool lists would not reach the engine as the value of their flag:
// claude's --resume takes an optional value, so "--resume -x" would make -x
// a flag.
func checkEngineArgs(inv Invocation) error {
	for _, v := range [][2]string{{"model", inv.Model}, {"effort", inv.Effort}, {"session ID", inv.Resume}} {
		if v[1] != "" && !engineValue.MatchString(v[1]) {
			return fmt.Errorf("%s %q is not allowed: it must start with a letter or digit and hold no spaces", v[0], v[1])
		}
	}
	if m := inv.MCP; m != nil {
		if !mcpName.MatchString(m.Name) {
			return fmt.Errorf("MCP server name %q is not allowed: it must match %s", m.Name, mcpName)
		}
		if m.ConfigPath == "" || strings.HasPrefix(m.ConfigPath, "-") {
			return fmt.Errorf("MCP configuration path %q is not allowed", m.ConfigPath)
		}
		if err := checkMCPTools(inv); err != nil {
			return err
		}
	}
	for _, tool := range slices.Concat(inv.AllowedTools, inv.DisallowedTools) {
		if strings.HasPrefix(tool, "-") {
			return fmt.Errorf("tool %q is not allowed: it starts with -", tool)
		}
	}
	return nil
}

// checkMCPTools accepts the two shapes of a call with an MCP server: nothing
// but the server (and web search), or the server beside read-only built-in
// tools.
func checkMCPTools(inv Invocation) error {
	switch {
	case !inv.MCP.KeepTools && len(inv.AllowedTools) > 0:
		return errors.New("an MCP call has no built-in tools unless it keeps them")
	case !inv.MCP.KeepTools:
		return nil
	case !inv.ReadOnly || inv.WebSearch || len(inv.AllowedTools) == 0:
		return errors.New("an MCP call that keeps its tools must be read-only, name them and have no web search")
	}
	if tool := notReadOnly(inv.AllowedTools); tool != "" {
		return fmt.Errorf("tool %q is not allowed beside an MCP server: only %s are", tool, strings.Join(readOnlyTools, ", "))
	}
	return nil
}

// notReadOnly is the first of tools that is not one of readOnlyTools, or "".
func notReadOnly(tools []string) string {
	for _, tool := range tools {
		if !slices.Contains(readOnlyTools, tool) {
			return tool
		}
	}
	return ""
}

// promptOperand keeps a prompt given as the last argument (cursor-agent's)
// from being read as an option: one starting with "-" gets a leading space.
func promptOperand(prompt string) string {
	if strings.HasPrefix(prompt, "-") {
		return " " + prompt
	}
	return prompt
}

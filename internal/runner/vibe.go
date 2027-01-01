package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

const (
	vibeDefaultAPIBase = "https://api.mistral.ai/v1"
	vibeMaxPromptBytes = 1 << 20
)

var (
	vibeUUID  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	vibeAlias = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
)

// VibeCLI runs Mistral Vibe's one-shot programmatic mode. Authentication is
// provided by the ai-runner vibe-oidc-token credential_command in config.toml;
// no interactive sign-in or long-lived token is stored in the agent container.
type VibeCLI struct {
	// Binary defaults to "vibe".
	Binary string
	// Env is the scrubbed agent-container environment.
	Env []string
	// PromptDir is the parent for per-invocation prompt and export directories.
	PromptDir string
	// HomeDir is the pod-private VIBE_HOME. Empty uses VIBE_HOME from Env, or
	// a fixed directory below the pod's temporary directory.
	HomeDir string
}

type vibeExport struct {
	Outcome    string `json:"outcome"`
	StopReason string `json:"stop_reason"`
	Error      *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
	SessionID *string `json:"session_id"`
	Usage     *struct {
		InputTokens       int64 `json:"input_tokens"`
		OutputTokens      int64 `json:"output_tokens"`
		CachedInputTokens int64 `json:"cached_input_tokens"`
		TotalTokens       int64 `json:"total_tokens"`
	} `json:"usage"`
	CostUSD   *float64 `json:"cost_usd"`
	Steps     *int64   `json:"steps"`
	StartedAt string   `json:"started_at"`
	EndedAt   string   `json:"ended_at"`
	ExitCode  int      `json:"exit_code"`
}

// Run executes one headless Vibe invocation and translates its export into the
// engine-neutral result. Vibe does not implement the long-lived Session
// interface in this release.
func (c *VibeCLI) Run(ctx context.Context, inv Invocation) (*Result, error) {
	if err := checkVibeInvocation(inv); err != nil {
		return nil, err
	}
	home, env, err := c.vibeEnvironment(inv)
	if err != nil {
		return nil, err
	}
	sessionHome := home
	runHome, runEnv, cleanup, err := c.isolateVibeHome(home, env, inv)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	home, env = runHome, runEnv
	if err := c.writeConfig(home, inv, filepath.Join(sessionHome, "logs", "session")); err != nil {
		return nil, err
	}
	work, err := c.vibeWorkDir(inv)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	promptPath, systemPath, err := c.vibePromptFiles(work, inv)
	if err != nil {
		return nil, err
	}
	exportDir := filepath.Join(work, "export")
	args, err := c.vibeArgs(inv, promptPath, systemPath, exportDir)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, orDefault(c.Binary, "vibe"), args...) // #nosec G204 G702 -- fixed Vibe argv; values are files or checked operands
	cmd.Dir = inv.Dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader("")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	rc, _ := ctx.Value(runningKey{}).(*runningCall)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("vibe failed: %w", err)
	}
	rc.started(cmd.Process, nil)
	runErr := cmd.Wait()
	export, exportErr := readVibeExport(filepath.Join(exportDir, "export.json"))
	if exportErr != nil {
		return nil, exportErr
	}
	res, parseErr := parseVibeResult(stdout.Bytes(), inv.Output, export)
	if parseErr != nil {
		if runErr != nil {
			return nil, vibeProcessError(runErr, stderr.Bytes(), env)
		}
		return nil, parseErr
	}
	if inv.JSONSchema != "" && res != nil {
		res.Structured = vibeStructuredOutput(res.Text)
	}
	if session, stopped := rc.stopped(); stopped {
		res.Stopped = true
		res.IsError = false
		if res.SessionID == "" {
			res.SessionID = session
		}
		return res, nil
	}
	if export != nil && export.Outcome != "" && export.Outcome != "finished" {
		res.IsError = true
		return res, vibeOutcomeError(export, runErr, stderr.Bytes(), env)
	}
	if runErr != nil {
		return res, vibeProcessError(runErr, stderr.Bytes(), env)
	}
	return res, nil
}

func checkVibeInvocation(inv Invocation) error {
	if err := checkEngineArgs(inv); err != nil {
		return err
	}
	if inv.MCP != nil || inv.WebSearch || inv.WebResearch != nil || inv.Agents != "" || inv.Settings != "" || inv.StreamInput || inv.NoPersistence {
		return errors.New("this invocation field is not supported by the one-shot Vibe engine")
	}
	if len(inv.AddDirs) > 0 || len(inv.Companions) > 0 {
		return errors.New("Vibe companions and additional directories are not supported in MR 2")
	}
	if inv.BashMaxOutputChars != 0 {
		return errors.New("bashMaxOutputChars is not supported by Vibe")
	}
	if inv.SessionID != "" && inv.Resume != "" {
		return errors.New("session ID and resume are mutually exclusive")
	}
	for _, id := range []string{inv.SessionID, inv.Resume} {
		if id != "" && !vibeUUID.MatchString(id) {
			return fmt.Errorf("Vibe session ID %q is not a UUID", id)
		}
	}
	if inv.Output != "" && !slices.Contains([]string{"text", "json", "streaming"}, inv.Output) {
		return fmt.Errorf("unsupported Vibe output format %q", inv.Output)
	}
	if inv.ApprovalPolicy != "" && !slices.Contains([]string{"ask", "accept-edits", "smart-approve", "auto-approve"}, inv.ApprovalPolicy) {
		return fmt.Errorf("unsupported Vibe approval policy %q", inv.ApprovalPolicy)
	}
	if inv.ReadOnly && inv.ApprovalPolicy != "" && inv.ApprovalPolicy != "ask" {
		return errors.New("read-only Vibe calls require approval policy ask")
	}
	if inv.MaxTokens < 0 || inv.MaxTurns < 0 || inv.TimeLimitSeconds < 0 {
		return errors.New("Vibe limits cannot be negative")
	}
	for _, model := range inv.VibeModels {
		if !vibeAlias.MatchString(model.Alias) || model.Name == "" {
			return errors.New("invalid Vibe model alias or name")
		}
	}
	if _, err := translateVibeTools(inv); err != nil {
		return err
	}
	return nil
}

func (c *VibeCLI) vibeEnvironment(inv Invocation) (string, []string, error) {
	home := c.HomeDir
	if home == "" {
		home = envValue(append(slices.Clip(c.Env), inv.Env...), "VIBE_HOME")
	}
	if home == "" {
		home = filepath.Join(os.TempDir(), "ai-operator-vibe-home")
	}
	env := setEnvValue(append(slices.Clip(c.Env), inv.Env...), "VIBE_HOME", home)
	// The helper state belongs to this pod-private home, never to a path a
	// project can choose through agents.env.
	env = setEnvValue(env, "AI_OIDC_HELPER_STATE", filepath.Join(home, ".ai-operator", "oidc-token.sha256"))
	// Vibe's credential cache is process-wide. A unique run ID lets the
	// helper distinguish a new one-shot process from a cache invalidation
	// caused by a provider refusal in this process.
	env = setEnvValue(env, "AI_VIBE_RUN_ID", uuid.NewString())
	for _, name := range []string{"AI_OIDC_BROKER_URL", "AI_OIDC_PROJECT", "AI_OIDC_POD_CREDENTIAL", "AI_OIDC_ORGANIZATION_ID", "AI_OIDC_WORKSPACE_ID"} {
		if envValue(env, name) == "" {
			return "", nil, fmt.Errorf("%s is required for the Vibe OIDC helper", name)
		}
	}
	return home, env, nil
}

// isolateVibeHome gives an invocation with its own bash policy a private
// VIBE_HOME. The base home remains the owner of session logs and OIDC helper
// state, so concurrent calls cannot overwrite each other's tool policy and
// resume still finds the same sessions.
func (c *VibeCLI) isolateVibeHome(home string, env []string, inv Invocation) (string, []string, func(), error) {
	tools, err := translateVibeTools(inv)
	if err != nil {
		return "", nil, nil, err
	}
	if !tools.bashConfig {
		return home, env, func() {}, nil
	}
	if err := os.MkdirAll(home, 0o700); err != nil { // #nosec G301 G703 -- pod-private VIBE_HOME
		return "", nil, nil, err
	}
	runHome, err := os.MkdirTemp(home, ".run-") // #nosec G304 -- pod-private per-invocation home
	if err != nil {
		return "", nil, nil, err
	}
	env = setEnvValue(env, "VIBE_HOME", runHome)
	return runHome, env, func() { _ = os.RemoveAll(runHome) }, nil
}

func (c *VibeCLI) vibeWorkDir(inv Invocation) (string, error) {
	root := c.PromptDir
	if root == "" {
		root = filepath.Join(filepath.Dir(inv.Dir), ".ai-operator", "prompts")
	}
	if err := os.MkdirAll(root, 0o700); err != nil { // #nosec G301 G703 -- per-pod prompt directory
		return "", err
	}
	return os.MkdirTemp(root, "vibe-")
}

func (c *VibeCLI) vibePromptFiles(work string, inv Invocation) (promptPath, systemPath string, err error) {
	prompt := inv.Prompt
	if inv.ReadOnly {
		prompt = "You are read-only for this task: do not modify any files or run commands that change them.\n\n" + prompt
	}
	if inv.JSONSchema != "" {
		prompt += fmt.Sprintf("\n\nWhen you are done, reply with only a JSON object (no prose, no code fence) that matches this JSON schema:\n%s\n", inv.JSONSchema)
	}
	if len(prompt) > vibeMaxPromptBytes || len(inv.SystemPrompt) > vibeMaxPromptBytes {
		return "", "", errors.New("Vibe prompt and system prompt files are limited to 1 MiB")
	}
	promptPath = filepath.Join(work, "prompt.md")
	if err := os.WriteFile(promptPath, []byte(prompt), 0o600); err != nil {
		return "", "", err
	}
	if inv.SystemPrompt != "" {
		systemPath = filepath.Join(work, "system.md")
		if err := os.WriteFile(systemPath, []byte(inv.SystemPrompt), 0o600); err != nil {
			return "", "", err
		}
	}
	return promptPath, systemPath, nil
}

func (c *VibeCLI) vibeArgs(inv Invocation, promptPath, systemPath, exportDir string) ([]string, error) {
	output := inv.Output
	if output == "" {
		output = "text"
	}
	args := []string{"--prompt-file", promptPath, "--output", output, "--output-dir", exportDir}
	if systemPath != "" {
		args = append(args, "--system-prompt-file", systemPath)
	}
	if inv.SessionID != "" {
		args = append(args, "--session-id", inv.SessionID)
	}
	if inv.Resume != "" {
		args = append(args, "--resume", inv.Resume)
	}
	// Vibe rejects model and thinking changes on resume. The session already
	// has them, so omit them rather than making every resumed call fail.
	if inv.Resume == "" {
		if inv.Model != "" {
			args = append(args, "--model", inv.Model)
		}
		if inv.Effort != "" {
			thinking := map[string]string{"off": "off", "low": "low", "medium": "medium", "high": "high", "xhigh": "xhigh", "max": "max"}[inv.Effort]
			if thinking == "" {
				return nil, fmt.Errorf("unsupported Vibe effort %q: use off, low, medium, high, xhigh or max", inv.Effort)
			}
			args = append(args, "--thinking", thinking)
		}
	}
	if inv.MaxBudgetUSD != "" {
		args = append(args, "--max-price", inv.MaxBudgetUSD)
	}
	if inv.MaxTokens > 0 {
		args = append(args, "--max-tokens", strconv.Itoa(inv.MaxTokens))
	}
	if inv.MaxTurns > 0 {
		args = append(args, "--max-turns", strconv.Itoa(inv.MaxTurns))
	}
	if inv.TimeLimitSeconds > 0 {
		args = append(args, "--time-limit", strconv.Itoa(inv.TimeLimitSeconds))
	}
	policy := inv.ApprovalPolicy
	if policy == "" {
		if inv.ReadOnly {
			policy = "ask"
		} else {
			// Headless Vibe automatically denies approval prompts. accept-edits
			// still prompts for shell commands, so non-read-only one-shot calls
			// need auto-approve to make progress without an interactive user.
			policy = "auto-approve"
		}
	}
	args = append(args, "--approval-policy", policy)
	tools, err := translateVibeTools(inv)
	if err != nil {
		return nil, err
	}
	for _, tool := range tools.enabled {
		args = append(args, "--enabled-tools", tool)
	}
	for _, tool := range tools.disabled {
		args = append(args, "--disabled-tools", tool)
	}
	return args, nil
}

func (c *VibeCLI) writeConfig(home string, inv Invocation, sessionDir string) error {
	if err := os.MkdirAll(home, 0o700); err != nil { // #nosec G301 G703 -- pod-private VIBE_HOME
		return err
	}
	tools, err := translateVibeTools(inv)
	if err != nil {
		return err
	}
	models := inv.VibeModels
	var b strings.Builder
	if len(models) > 0 {
		b.WriteString("enable_builtin_models = false\n")
		b.WriteString("active_model = ")
		b.WriteString(strconv.Quote(models[0].Alias))
		b.WriteString("\n")
	}
	b.WriteString("\n[[providers]]\n")
	b.WriteString("name = \"mistral\"\n")
	b.WriteString("api_base = \"")
	b.WriteString(vibeDefaultAPIBase)
	b.WriteString("\"\n")
	b.WriteString("backend = \"mistral\"\n")
	b.WriteString("api_key_env_var = \"\"\n")
	b.WriteString("credential_command = [\"ai-runner\", \"vibe-oidc-token\"]\n")
	b.WriteString("env_http_headers = { \"x-external-organization-id\" = \"AI_OIDC_ORGANIZATION_ID\", \"x-external-workspace-id\" = \"AI_OIDC_WORKSPACE_ID\" }\n")
	for _, model := range models {
		b.WriteString("\n[[models]]\n")
		b.WriteString("name = ")
		b.WriteString(strconv.Quote(model.Name))
		b.WriteString("\n")
		b.WriteString("provider = \"mistral\"\n")
		b.WriteString("alias = ")
		b.WriteString(strconv.Quote(model.Alias))
		b.WriteString("\n")
	}
	// A per-invocation VIBE_HOME must not relocate the session journal:
	// --resume and --session-id continue to use the pod-private base home.
	b.WriteString("\n[session_logging]\nsave_dir = ")
	b.WriteString(strconv.Quote(sessionDir))
	b.WriteString("\n")
	tools.writeConfig(&b)
	path := filepath.Join(home, "config.toml")
	file, err := os.CreateTemp(home, ".config-*.toml") // #nosec G304 -- pod-private VIBE_HOME
	if err != nil {
		return fmt.Errorf("create Vibe provider configuration: %w", err)
	}
	name := file.Name()
	defer os.Remove(name)
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return fmt.Errorf("secure Vibe provider configuration: %w", err)
	}
	if _, err := io.WriteString(file, b.String()); err != nil {
		file.Close()
		return fmt.Errorf("write Vibe provider configuration: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close Vibe provider configuration: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("replace Vibe provider configuration: %w", err)
	}
	return nil
}

func readVibeExport(path string) (*vibeExport, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- fixed per-invocation export path
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var export vibeExport
	if err := json.Unmarshal(data, &export); err != nil {
		return nil, fmt.Errorf("parse Vibe export: %w", err)
	}
	return &export, nil
}

func parseVibeResult(output []byte, format string, export *vibeExport) (*Result, error) {
	if format == "" {
		format = "text"
	}
	text, err := vibeOutputText(output, format)
	if err != nil {
		return nil, err
	}
	res := &Result{Text: text}
	if export == nil {
		return res, nil
	}
	if export.SessionID != nil {
		res.SessionID = *export.SessionID
	}
	if export.CostUSD != nil {
		res.CostUSD, res.CostReported = *export.CostUSD, true
	}
	res.Subtype = export.Outcome
	res.IsError = export.Outcome != "" && export.Outcome != "finished"
	res.Stopped = export.Outcome == "terminated" || export.Outcome == "aborted"
	if export.Error != nil && export.Error.Code != "" {
		res.Errors = []string{export.Error.Code}
	} else if res.IsError {
		res.Errors = []string{export.Outcome}
	}
	if export.Usage != nil || export.Steps != nil || export.StartedAt != "" || export.EndedAt != "" {
		usage := &CallUsage{}
		if export.Usage != nil {
			usage.InputTokens = export.Usage.InputTokens
			usage.OutputTokens = export.Usage.OutputTokens
			usage.CacheReadTokens = export.Usage.CachedInputTokens
		}
		if export.Steps != nil {
			switch {
			case *export.Steps <= 0:
				usage.Turns = 0
			case *export.Steps > 1<<31-1:
				usage.Turns = 1<<31 - 1
			default:
				usage.Turns = int32(*export.Steps)
			}
		}
		if start, err := time.Parse(time.RFC3339Nano, export.StartedAt); err == nil {
			if end, err := time.Parse(time.RFC3339Nano, export.EndedAt); err == nil && end.After(start) {
				usage.DurationMS = end.Sub(start).Milliseconds()
			}
		}
		res.CallUsage = usage
	}
	return res, nil
}

func vibeStructuredOutput(text string) json.RawMessage {
	text = strings.TrimSpace(text)
	if i := strings.Index(text, "```json"); i >= 0 {
		text = text[i+len("```json"):]
		if j := strings.LastIndex(text, "```"); j >= 0 {
			text = text[:j]
		}
	}
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return nil
	}
	var raw json.RawMessage
	if err := json.Unmarshal([]byte(text[start:end+1]), &raw); err != nil {
		return nil
	}
	return raw
}

func vibeOutputText(output []byte, format string) (string, error) {
	trimmed := strings.TrimSpace(string(output))
	if trimmed == "" {
		return "", nil
	}
	switch format {
	case "text":
		return trimmed, nil
	case "json":
		var value any
		if err := json.Unmarshal(output, &value); err != nil {
			return "", fmt.Errorf("parse Vibe JSON output: %w", err)
		}
		return vibeAssistantText(value), nil
	case "streaming":
		last := ""
		for line := range strings.SplitSeq(trimmed, "\n") {
			var entry any
			if err := json.Unmarshal([]byte(line), &entry); err != nil {
				return "", fmt.Errorf("parse Vibe streaming output: %w", err)
			}
			if text := vibeAssistantText(entry); text != "" {
				last = text
			}
		}
		return last, nil
	default:
		return "", fmt.Errorf("unsupported Vibe output format %q", format)
	}
}

// vibeAssistantText extracts assistant text from Vibe history entries. It
// accepts both message entries and content-block arrays used by the journal.
func vibeAssistantText(value any) string {
	switch node := value.(type) {
	case []any:
		last := ""
		for _, item := range node {
			if text := vibeAssistantText(item); text != "" {
				last = text
			}
		}
		return last
	case map[string]any:
		if role, _ := node["role"].(string); role == "assistant" {
			if text := vibeTextValue(node["text"]); text != "" {
				return text
			}
			if text := vibeTextValue(node["content"]); text != "" {
				return text
			}
		}
		for _, key := range []string{"message", "entry", "delta"} {
			if child, ok := node[key]; ok {
				if text := vibeAssistantText(child); text != "" {
					return text
				}
			}
		}
	}
	return ""
}

func vibeTextValue(value any) string {
	switch node := value.(type) {
	case string:
		return node
	case []any:
		var texts []string
		for _, item := range node {
			if block, ok := item.(map[string]any); ok && block["type"] == "text" {
				if text, _ := block["text"].(string); text != "" {
					texts = append(texts, text)
				}
			}
		}
		return strings.Join(texts, "\n\n")
	case map[string]any:
		if text, _ := node["text"].(string); text != "" {
			return text
		}
	}
	return ""
}

func vibeOutcomeError(export *vibeExport, runErr error, _ []byte, _ []string) error {
	message := export.Outcome
	if export.Error != nil && export.Error.Code != "" {
		message += ": " + export.Error.Code
	}
	if runErr != nil {
		message += "; " + runErr.Error()
	}
	return errors.New(message)
}

func vibeProcessError(runErr error, _ []byte, _ []string) error {
	// Vibe and its provider can include credentials in stderr or error
	// messages. Return only the process status; the export's stable error code
	// is used for provider failures instead of raw response text.
	return errors.New(runErr.Error())
}

func withVibeModels(inv Invocation, spec aiv1.AgentProjectSpec) Invocation {
	if spec.Agents.Vibe != nil {
		inv.VibeModels = slices.Clone(spec.Agents.Vibe.Models)
	}
	return inv
}

func envValue(env []string, name string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if key, value, ok := strings.Cut(env[i], "="); ok && key == name {
			return value
		}
	}
	return ""
}

func setEnvValue(env []string, name, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if key, _, ok := strings.Cut(entry, "="); ok && key == name {
			continue
		}
		out = append(out, entry)
	}
	return append(out, name+"="+value)
}

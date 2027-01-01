package runner

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/readgate"
	"github.com/jonathanwiemers/ai-operator/internal/streamjson"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// Invocation is one headless call of an agent CLI. It is engine neutral; each
// engine maps the fields it supports onto its own flags.
type Invocation struct {
	// Dir is the working directory (the repository checkout). It is set by
	// the agent side, never by the runner.
	Dir string
	// Companions are the project slugs of the companion checkouts the call
	// may work on too (implement runs with companions), in label order. The
	// runner sends only the slugs; the agent side validates each and turns
	// them into AddDirs, one per checkout.
	Companions []string `json:"companions,omitempty"`
	// AddDirs are more directories the engine may work in, claude's
	// --add-dir (claude only). Set by the agent side, like Dir; it never
	// crosses the socket.
	AddDirs []string `json:"-"`
	// Prompt is the task for this turn. It may be large (diffs, threads).
	Prompt string
	// SystemPrompt carries the role instructions. Keep it stable between
	// runs: for claude it is part of the cached prompt prefix.
	SystemPrompt string
	Model        string
	// Vibe-only one-shot controls. Empty values use Vibe's defaults.
	SessionID        string
	Output           string
	ApprovalPolicy   string
	MaxTokens        int
	MaxTurns         int
	TimeLimitSeconds int
	// VibeModels is the project's non-secret alias-to-model mapping. It is
	// sent over the existing agent socket, not through environment variables.
	VibeModels []aiv1.VibeModel `json:"vibeModels,omitempty"`
	// Effort maps to Vibe thinking and Claude effort; MaxBudgetUSD maps to
	// Vibe's price limit and Claude's budget.
	Effort       string
	MaxBudgetUSD string
	// AllowedTools / DisallowedTools use engine-neutral names; each engine
	// translates them to its own tool and permission syntax.
	AllowedTools    []string
	DisallowedTools []string
	// MCP gives the call one MCP server and nothing else: no built-in tools,
	// no other server (claude only). AllowedTools must be empty then, unless
	// the server keeps them (MCPServer.KeepTools).
	MCP *MCPServer `json:"mcp,omitempty"`
	// WebSearch adds the built-in WebSearch, and only that, to a call with
	// MCP; without MCP it does nothing.
	WebSearch bool `json:"webSearch,omitempty"`
	// ReadOnly marks roles that must not modify the work tree (reviewers,
	// planner). Engines without fine-grained tool control use it to withhold
	// write/command permissions; the runner also resets the work tree after
	// read-only roles.
	ReadOnly bool
	// JSONSchema requests structured output matching the schema.
	JSONSchema string
	// Agents is the role's subagents as claude's --agents JSON (claude
	// only, see withSubagents).
	Agents string
	// Settings is claude's --settings JSON, the hooks of the read gate and
	// the step-size gate (claude only, see withReadGate and withStepGate).
	Settings string
	// StepGateMaxLines turns on the step-size gate (agents.implement or the
	// profile's maxStepLines) for a stepwise implement call; 0 is off. The
	// runner turns it into Settings; it never crosses the socket.
	StepGateMaxLines int `json:"-"`
	// WebResearch is spec.agents.spec.webResearch, set by the spec run and
	// applied by withWebResearch (Agents, AllowedTools, SystemPrompt). It is
	// never passed to the engine itself and never crosses the socket.
	WebResearch *aiv1.WebResearch `json:"-"`
	// Resume continues an earlier session of the same engine, which keeps
	// the context (and for claude the prompt cache) instead of re-sending
	// the whole issue thread on follow-up runs.
	Resume string
	// NoPersistence skips writing a session to disk (one-shot reviewers).
	NoPersistence bool
	// StreamInput (claude only) writes the prompt as the first stream-json
	// user message and keeps stdin open until the result line, so the agent
	// container can write more messages into the running call
	// (LocalAgent.Message). The runner sets it for claude implementer calls.
	StreamInput bool `json:"streamInput,omitempty"`
	// Role names the agent for the logs: implement, spec, bugbot,
	// security, describe.
	Role string
	// LogPrompt makes the agent server log the system prompt and the prompt
	// (agents.logPrompts).
	LogPrompt bool
	// PerRunToolchains names the toolchain directories of this run, set when
	// the branch changes a pin file. The runner sends only the name; the
	// agent side validates it and turns it into Env.
	PerRunToolchains string `json:"perRunToolchains,omitempty"`
	// CountLines asks the agent side to measure the uncommitted diff of the
	// home tree when the engine returns (CallUsage.LinesAdded/Deleted). The
	// runner sets it for implementer calls.
	CountLines bool `json:"countLines,omitempty"`
	// BashMaxOutputChars is the role's bashMaxOutputChars; the agent side
	// sets BASH_MAX_OUTPUT_LENGTH from it for claude. 0 leaves it unset.
	BashMaxOutputChars int32 `json:"bashMaxOutputChars,omitempty"`
	// Env overrides variables of the engine's environment. It is set by the
	// agent side and never crosses the socket.
	Env []string `json:"-"`
	// Kind is what the call is for (aiv1.CallKind*), for status.run.calls;
	// FallbackFrom is the limited engine a fallback call stands in for.
	// Neither crosses the socket.
	Kind         string      `json:"-"`
	FallbackFrom aiv1.Engine `json:"-"`
	// GuideVersion is the version of the repository's CLAUDE.md and
	// AGENTS.md the call starts on (guideVersion), for status.run.calls. It
	// never crosses the socket.
	GuideVersion string `json:"-"`
}

// MCPServer is the MCP server of a call (Invocation.MCP).
type MCPServer struct {
	// Name of the server; its tools are mcp__<name>__<tool>.
	Name string
	// ConfigPath is the claude MCP configuration (mcpConfig), a file in
	// the exchange directory. It holds the server's bearer token.
	ConfigPath string
	// KeepTools gives the call its AllowedTools beside the server and no other
	// built-in tool. They must all be read-only (checkEngineArgs).
	KeepTools bool `json:",omitempty"`
	// Note tells the model about the server, at the end of the system prompt
	// (withMCP). It never crosses the socket.
	Note string `json:"-"`
	// token is the bearer token in ConfigPath, read by the agent side
	// (LocalAgent.Run) to keep it out of everything the call returns. It
	// never crosses the socket.
	token string
}

// Result is the parsed outcome of an invocation.
type Result struct {
	SessionID string
	// CostUSD as reported by the engine (0 if unknown). With a subscription
	// this is the notional API price, useful to compare roles and tasks.
	CostUSD float64
	// CostReported is whether a cursor call's CostUSD is the engine's own
	// figure (an ACP usage_update cost in USD); claude always reports one.
	CostReported bool
	IsError      bool
	// Subtype is claude's result subtype: "success", or why the call ended,
	// e.g. "error_max_budget_usd"; Errors are the messages that came with it.
	Subtype string
	Errors  []string
	// Stopped: the call was stopped (Agent.Stop) before it answered; the
	// result is partial, with the session ID seen so far.
	Stopped    bool
	Text       string
	Structured json.RawMessage
	// Usage is the engine's last report on its usage windows during the
	// call (claude's rate_limit_event); nil if it sent none.
	Usage *aiv1.EngineUsage
	// CallUsage is the call's token usage; nil if the engine reported none.
	CallUsage *CallUsage
	// Engine and Model ran the call (set by the runner); FallbackFrom is the
	// limited engine a fallback stood in for.
	Engine       aiv1.Engine `json:"-"`
	Model        string      `json:"-"`
	FallbackFrom aiv1.Engine `json:"-"`
}

// Limits of the recorded web calls.
const (
	maxWebCalls    = 100
	maxWebQueryLen = 200
	maxWebURLLen   = 2048
)

// WebCall is one WebSearch or WebFetch use seen in an engine stream.
type WebCall struct {
	// Tool is "WebSearch" or "WebFetch".
	Tool string
	// Query is a search's input.query, cut to 200 bytes.
	Query string
	// URL is a fetch's input.url; a fetch with a URL over 2048 bytes is not
	// recorded.
	URL string
	// Failed is set when the matching tool_result had is_error: true.
	Failed bool
	// Subagent is set when the tool_use line had parent_tool_use_id.
	Subagent bool
}

// CallUsage is what one engine call consumed, as the engine reported it.
type CallUsage struct {
	// InputTokens … CacheWriteTokens are the call's usage as reported
	// (claude: the main thread only); the row records tokens().
	InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int64
	Turns                                                        int32
	DurationMS                                                   int64
	// Models is the per-model split as reported (subagent models included),
	// sorted by name.
	Models []ModelUsage
	// SubagentCalls is how many subagents claude started (subagent_stats,
	// else the distinct parent_tool_use_ids of the stream).
	SubagentCalls int32
	// sinceLast is claude's model_usage_since_last_result, sorted by name:
	// non-nil (maybe empty) when the result carried it. ClaudeSession reads
	// it (perTurn); one-shot calls record Models.
	sinceLast []ModelUsage
	// ContextSeries is the context size (input + cache tokens) of each
	// main-thread assistant turn, thinned to maxContextPoints.
	ContextSeries []int64
	// SubagentTurns are indexes into ContextSeries: the main turns after
	// which a subagent ran, ascending, without duplicates.
	SubagentTurns []int32
	// ReadGateBlocks is how many tool calls the read gate denied: error
	// tool_results whose text contains readgate.Marker, in every thread.
	ReadGateBlocks int32
	// LinesAdded and LinesDeleted are the uncommitted diff an implementer
	// call left in the home tree (Workspace.UncommittedLines), measured by
	// the agent container when the engine returned.
	LinesAdded, LinesDeleted int64
	// StepGateNudges is how often the step-size gate nudged the call's
	// session during the call, read by the agent container from the gate's
	// state file (with the lines, see Invocation.CountLines).
	StepGateNudges int32
	// ToolResults is what each tool's results put into the context, by
	// tool name (see turnReader.countTools); nil without tool results.
	ToolResults map[string]aiv1.ToolResultUsage
	// WebCalls are the call's WebSearch and WebFetch uses in stream order,
	// at most maxWebCalls; nil without web tools.
	WebCalls []WebCall
	// BaseContextTokens is the first main-thread turn's context size, the
	// series' first point before thinning. agentCall keeps it only for a
	// call that started its session.
	BaseContextTokens int64
}

// ModelUsage is one model's share of a call.
type ModelUsage struct {
	Model                                                        string
	InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int64
	CostUSD                                                      float64
}

// tokens is what the call's row records: input, output, cache read and
// cache write on the basis of Models, so a call's tokens, its by-model split
// and every sum over them agree (decision 4 of
// docs/specs/honest-reporting.spec.md). claude's usage holds the main
// thread only, its modelUsage subagents and compaction too. Without a split
// (cursor) it is the call's own usage.
func (u *CallUsage) tokens() (in, out, cacheRead, cacheWrite int64) {
	if len(u.Models) == 0 {
		return u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens
	}
	for _, m := range u.Models {
		in, out = in+m.InputTokens, out+m.OutputTokens
		cacheRead, cacheWrite = cacheRead+m.CacheReadTokens, cacheWrite+m.CacheWriteTokens
	}
	return in, out, cacheRead, cacheWrite
}

// MainModel is the model with the most output tokens, for calls whose
// configured model matches no reported one; "" if the engine reported no
// split.
func (u *CallUsage) MainModel() string {
	if u == nil {
		return ""
	}
	main, most := "", int64(-1)
	for _, m := range u.Models {
		if m.OutputTokens > most {
			main, most = m.Model, m.OutputTokens
		}
	}
	return main
}

// Engine runs invocations. Implementations wrap one agent CLI.
type Engine interface {
	Run(ctx context.Context, inv Invocation) (*Result, error)
}

// Session is a long-lived conversation with one agent CLI process.
type Session interface {
	// Prompt sends one user turn and streams the agent's events to fn
	// until the turn ends. One turn at a time.
	Prompt(ctx context.Context, text string, fn func(Event)) (*Result, error)
	// Cancel stops the turn in progress; Prompt then returns its result.
	Cancel(ctx context.Context) error
	// ID is the engine's session ID (for --resume), set as soon as the CLI
	// reports it.
	ID() string
	Close() error
}

// SessionEngine opens long-lived sessions. Engines that only support one-shot
// Run do not implement it.
type SessionEngine interface {
	StartSession(ctx context.Context, inv Invocation) (Session, error)
}

// Event is one line of the engine's event stream.
type Event struct {
	Type    string // assistant, user, tool_call, result, system, rate_limit_event, ...
	Subtype string
	Line    json.RawMessage // the raw line
}

// ClaudeCLI runs the Claude Code CLI. Authentication comes from the
// environment: CLAUDE_CODE_OAUTH_TOKEN for engine claude (subscription),
// ANTHROPIC_API_KEY for claude-api.
type ClaudeCLI struct {
	// Binary defaults to "claude".
	Binary string
	// Engine is claude (the default) or claude-api: it picks the one Claude
	// credential the process gets (claudeEnv).
	Engine aiv1.Engine
	// Env of the process; callers strip credentials the model should not see.
	Env []string
}

// missingKeyRetry is how long a claude-api call without ANTHROPIC_API_KEY
// counts as limited: a key added later is picked up after it.
const missingKeyRetry = time.Hour

// disableBackgroundTasks makes every claude call wait for its subagents and
// shells: with background subagents (CLI 2.1.198 on), claude -p forces the
// structured answer before a subagent reports, and its notification starts
// another turn with another result
// (https://code.claude.com/docs/en/env-vars,
// https://github.com/anthropics/claude-code/issues/103157).
const disableBackgroundTasks = "CLAUDE_CODE_DISABLE_BACKGROUND_TASKS"

// env is the process environment with only the engine's Claude credential:
// claude drops ANTHROPIC_API_KEY (the CLI would prefer it over the
// subscription), claude-api drops CLAUDE_CODE_OAUTH_TOKEN. A claude-api
// call without a key fails as a usage limit, so the role's fallback runs.
// It sets disableBackgroundTasks to 1 unless the environment already sets it.
func (c *ClaudeCLI) env(inv Invocation) ([]string, error) {
	drop, need := "ANTHROPIC_API_KEY", ""
	if c.Engine == aiv1.EngineClaudeAPI {
		drop, need = "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY"
	}
	var env []string
	found, background := false, false
	for _, kv := range append(slices.Clip(c.Env), inv.Env...) {
		k, v, _ := strings.Cut(kv, "=")
		if k == drop {
			continue
		}
		if k == need {
			found = v != ""
		}
		background = background || k == disableBackgroundTasks
		env = append(env, kv)
	}
	if need != "" && !found {
		return nil, &UsageLimitError{Engine: c.Engine, ResetAt: time.Now().Add(missingKeyRetry), Message: need + " is not set"}
	}
	if !background {
		env = append(env, disableBackgroundTasks+"=1")
	}
	if inv.MCP != nil {
		env = append(env, mcpEnv...)
	}
	return env, nil
}

// schedulingTools are denied to claude: they keep the CLI alive after the answer.
var schedulingTools = []string{"ScheduleWakeup", "CronCreate", "CronDelete", "RemoteTrigger"}

// Args returns the command line for an invocation (without the binary).
func (c *ClaudeCLI) Args(inv Invocation) []string {
	// stream-json prints the session as it happens (thinking, messages,
	// tool calls), so it can be logged; the last line is the result.
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "acceptEdits"}
	if inv.Model != "" {
		args = append(args, "--model", inv.Model)
	}
	if inv.Effort != "" {
		args = append(args, "--effort", inv.Effort)
	}
	if inv.MaxBudgetUSD != "" {
		args = append(args, "--max-budget-usd", inv.MaxBudgetUSD)
	}
	if inv.SystemPrompt != "" {
		args = append(args, "--append-system-prompt", inv.SystemPrompt)
	}
	if m := inv.MCP; m != nil {
		builtin, allowed := "", "mcp__"+m.Name
		switch {
		case m.KeepTools:
			builtin, allowed = builtinTools(inv), strings.Join(inv.AllowedTools, ",")+","+allowed
		case inv.WebSearch:
			builtin, allowed = "WebSearch", allowed+",WebSearch"
		}
		args = append(args, "--strict-mcp-config", "--mcp-config", m.ConfigPath, "--tools", builtin, "--allowedTools", allowed)
	} else if len(inv.AllowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(inv.AllowedTools, ","))
	}
	more := slices.DeleteFunc(slices.Clone(schedulingTools), func(t string) bool { return slices.Contains(inv.DisallowedTools, t) })
	args = append(args, "--disallowedTools", strings.Join(append(slices.Clip(inv.DisallowedTools), more...), ","))
	if inv.JSONSchema != "" {
		args = append(args, "--json-schema", inv.JSONSchema)
	}
	if inv.Agents != "" {
		args = append(args, "--agents", inv.Agents)
	}
	if inv.Settings != "" {
		args = append(args, "--settings", inv.Settings)
	}
	for _, dir := range inv.AddDirs {
		args = append(args, "--add-dir", dir)
	}
	if inv.Resume != "" {
		args = append(args, "--resume", inv.Resume)
	}
	if inv.NoPersistence {
		args = append(args, "--no-session-persistence")
	}
	if inv.StreamInput {
		// The replays tell which written message claude took in.
		args = append(args, "--input-format", "stream-json", "--replay-user-messages")
	}
	return args
}

// builtinTools names the built-in tools inv.AllowedTools needs, for --tools:
// allowing a tool alone does not take the others away, and in acceptEdits mode
// the CLI would let the model edit files.
func builtinTools(inv Invocation) string {
	var names []string
	for _, rule := range inv.AllowedTools {
		if name, _, _ := strings.Cut(rule, "("); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if inv.Agents != "" {
		names = append(names, "Agent") // starts the role's subagents
	}
	return strings.Join(names, ",")
}

// Run executes the invocation. The prompt goes through stdin, so it is not
// subject to command line length limits. The result holds this call only
// (sinceLastResult): after --resume, modelUsage and total_cost_usd also
// carry the session's earlier calls.
func (c *ClaudeCLI) Run(ctx context.Context, inv Invocation) (*Result, error) {
	if err := checkEngineArgs(inv); err != nil {
		return nil, err
	}
	env, err := c.env(inv)
	if err != nil {
		return nil, err
	}
	res, err := runCLI(ctx, orDefault(c.Binary, "claude"), c.Args(inv), inv.Dir, env, inv.Prompt, inv.StreamInput, inv.MCP)
	if res != nil {
		sinceLastResult(res)
	}
	return res, err
}

// sinceLastResult makes res's models and cost what its process counted
// since its previous result (model_usage_since_last_result, cost the sum of
// its costUSD) and reports whether the result carried that field. Without
// it res stays as reported: modelUsage and total_cost_usd, which after
// --resume include the session's earlier calls (R5 of
// docs/specs/honest-reporting.spec.md). The row's tokens are the sum of
// these models (CallUsage.tokens), so both hold the same call.
func sinceLastResult(res *Result) bool {
	u := res.CallUsage
	if u == nil || u.sinceLast == nil {
		return false
	}
	u.Models, res.CostUSD = u.sinceLast, 0
	for _, m := range u.Models {
		res.CostUSD += m.CostUSD
	}
	return true
}

// addUsage adds n, the usage of a later result line of the same process, to u
// and returns the sum: modelUsage and subagent_stats count the whole process,
// the other figures add up. sinceLast is nil once a line lacks it.
func addUsage(u, n *CallUsage) *CallUsage {
	if u == nil || n == nil {
		return cmp.Or(n, u)
	}
	u.InputTokens, u.OutputTokens = u.InputTokens+n.InputTokens, u.OutputTokens+n.OutputTokens
	u.CacheReadTokens, u.CacheWriteTokens = u.CacheReadTokens+n.CacheReadTokens, u.CacheWriteTokens+n.CacheWriteTokens
	u.Turns, u.DurationMS = u.Turns+n.Turns, u.DurationMS+n.DurationMS
	u.Models, u.SubagentCalls = n.Models, n.SubagentCalls
	if u.sinceLast == nil || n.sinceLast == nil {
		u.sinceLast = nil
		return u
	}
	merged := map[string]modelFigures{}
	for _, m := range slices.Concat(u.sinceLast, n.sinceLast) {
		f := merged[m.Model]
		merged[m.Model] = modelFigures{InputTokens: f.InputTokens + m.InputTokens, OutputTokens: f.OutputTokens + m.OutputTokens,
			CacheReadInputTokens: f.CacheReadInputTokens + m.CacheReadTokens, CacheCreationInputTokens: f.CacheCreationInputTokens + m.CacheWriteTokens, CostUSD: f.CostUSD + m.CostUSD}
	}
	u.sinceLast = append([]ModelUsage{}, modelList(merged)...)
	return u
}

// CursorCLI runs the Cursor CLI (cursor-agent). Authentication comes from
// CURSOR_API_KEY in the environment.
//
// cursor-agent has no flags for a system prompt, tool allow-lists or JSON
// schemas, so those are folded into the prompt and the JSON answer is parsed
// from the text result.
type CursorCLI struct {
	// Binary defaults to "cursor-agent".
	Binary string
	Env    []string
	// PromptDir receives prompts that are too long for a command line
	// argument; defaults to <Dir>/../.ai-operator/prompts.
	PromptDir string
}

// maxArgPrompt stays well below Linux' 128 KiB limit for a single argument.
const maxArgPrompt = 96 << 10

// Args returns the command line for an invocation (without the binary).
func (c *CursorCLI) Args(inv Invocation, prompt string) []string {
	// stream-json prints the session as it happens (messages, tool calls;
	// cursor-agent keeps its thinking to itself in print mode), so it can be
	// logged; the last line is the result.
	// --trust: the checkout is a fresh workspace the CLI would ask about;
	// without it read-only runs (no --force) stop at "Workspace Trust
	// Required".
	args := []string{"-p", "--output-format", "stream-json", "--trust"}
	if !inv.ReadOnly {
		// Allow shell commands (build, tests) without interactive approval.
		args = append(args, "--force")
	}
	if inv.Model != "" {
		args = append(args, "--model", inv.Model)
	}
	if inv.Resume != "" {
		args = append(args, "--resume", inv.Resume)
	}
	return append(args, promptOperand(prompt))
}

// Prompt folds the role instructions and the output format into the prompt.
func (c *CursorCLI) Prompt(inv Invocation) string {
	var b strings.Builder
	if inv.SystemPrompt != "" && inv.Resume == "" {
		fmt.Fprintf(&b, "<instructions>\n%s\n</instructions>\n\n", inv.SystemPrompt)
	}
	if inv.ReadOnly {
		b.WriteString("You are read-only for this task: do not modify any files.\n\n")
	}
	b.WriteString(inv.Prompt)
	if inv.JSONSchema != "" {
		fmt.Fprintf(&b, "\n\nWhen you are done, reply with only a JSON object (no prose, no code fence) that matches this JSON schema:\n%s\n", inv.JSONSchema)
	}
	return b.String()
}

// Run executes the invocation.
func (c *CursorCLI) Run(ctx context.Context, inv Invocation) (*Result, error) {
	if inv.MCP != nil {
		return nil, errors.New("MCP servers need the claude engine")
	}
	if err := checkEngineArgs(inv); err != nil {
		return nil, err
	}
	prompt := c.Prompt(inv)
	if len(prompt) > maxArgPrompt {
		dir := c.PromptDir
		if dir == "" {
			dir = filepath.Join(filepath.Dir(inv.Dir), ".ai-operator", "prompts")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 G703 -- the runner's own prompt dir next to the workspace (or PromptDir from its config); the pod runs every container as uid/gid 1000
			return nil, err
		}
		f, err := os.CreateTemp(dir, "prompt-*.md")
		if err != nil {
			return nil, err
		}
		defer os.Remove(f.Name())
		if _, err := f.WriteString(prompt); err != nil {
			f.Close() // #nosec G104 -- cleanup on an error path; the write error is returned
			return nil, err
		}
		f.Close() // #nosec G104 -- the unbuffered write's error is checked above; closing a regular file loses no data
		prompt = fmt.Sprintf("Your full task is in the file %s. Read it completely and follow it exactly.", f.Name())
	}
	return runCLI(ctx, orDefault(c.Binary, "cursor-agent"), c.Args(inv, prompt), inv.Dir, append(slices.Clip(c.Env), inv.Env...), "", false, nil)
}

// turnReader consumes stream-json lines for one agent turn: held-message
// logging, rate_limit_event usage, claude's per-turn context sizes and
// subagents, and the result line.
type turnReader struct {
	log logr.Logger
	// status, if set, gets the agent's status text as it changes (see
	// streamStatus).
	status func(string)
	// tools, if set, follows the tool calls that run.
	tools  *engineTools
	held   [][]byte
	usage  *aiv1.EngineUsage
	result []byte
	// messages are the main-thread message ids seen; claude repeats a
	// message once per content block.
	messages map[string]bool
	series   []int64
	// subagents are the parent_tool_use_ids seen, one per subagent run.
	subagents map[string]bool
	subTurns  []int32
	// counted are the subagent message ids whose tokens were logged.
	counted map[string]bool
	// gateBlocks counts the read gate's denials (see readGateBlocks).
	gateBlocks int32
	// toolNames maps the tool_use ids seen to their tool's name, in every
	// thread; toolResults sums the results by name (see countTools).
	toolNames   map[string]string
	toolResults map[string]aiv1.ToolResultUsage
	// webCalls are the web tool uses in stream order, at most maxWebCalls;
	// webIdx maps a web tool_use id to its index in webCalls.
	webCalls []WebCall
	webIdx   map[string]int
	// answers are the inputs of the main thread's StructuredOutput calls
	// without a result yet; accepted is the last one claude accepted since
	// the last result line (see budgetAnswer).
	answers  map[string]json.RawMessage
	accepted json.RawMessage
	// prompt (trimmed) and replayed are set for a stream-input call (see
	// userTurn).
	prompt   string
	replayed func(string)
}

func (t *turnReader) flush() {
	if t.counted == nil {
		t.counted = map[string]bool{}
	}
	for _, h := range t.held {
		logEvent(t.log, h, t.counted)
	}
	t.held = nil
}

// consume handles one non-empty stream-json line. It reports whether the
// line was the turn's result.
func (t *turnReader) consume(line []byte) bool {
	isResult := t.read(line)
	// After read, which logs the messages held back before a tool's end.
	t.tools.line(t.log, line)
	return isResult
}

func (t *turnReader) read(line []byte) bool {
	switch ev := streamjson.ParseEvent(line); ev.Type {
	case "assistant":
		t.track(line)
		t.countTools(line, false)
		if t.status != nil {
			if s := streamStatus(line); s != "" {
				t.status(s)
			}
		}
		t.held = append(t.held, line)
		if streamjson.CallsTool(line) {
			// A claude message that calls a tool is no answer.
			t.flush()
		}
	case "tool_call", "user":
		if ev.Type == "user" {
			if text, ok := replayText(line); ok {
				// A message written on stdin, not a tool result.
				t.flush()
				t.userTurn(text)
				return false
			}
			t.track(line)
			t.gateBlocks += readGateBlocks(line)
			t.countTools(line, true)
		}
		t.flush()
		if ev.Type == "tool_call" && ev.Subtype == "started" {
			logEvent(t.log, line, nil)
		}
	case "rate_limit_event":
		if u := streamjson.UsageReading(line); u != nil {
			t.usage = u
		}
	case "result":
		if ev.IsError || ev.Subtype != "" && ev.Subtype != "success" {
			t.flush()
		} else if len(t.held) > 0 {
			t.log.Info("agent answers")
			t.held = nil
		}
		t.result = append([]byte(nil), line...)
		return true
	}
	return false
}

// track reads a claude assistant or user line: a main-thread assistant
// message adds its context size to the series, a line with a new
// parent_tool_use_id marks a subagent run after the last main turn. Lines
// without these fields (cursor) add nothing.
func (t *turnReader) track(line []byte) {
	var ev struct {
		ParentToolUseID string `json:"parent_tool_use_id"`
		Message         struct {
			ID    string `json:"id"`
			Usage *struct {
				InputTokens              int64 `json:"input_tokens"`
				CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
				CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &ev) != nil {
		return
	}
	if id := ev.ParentToolUseID; id != "" {
		if t.subagents[id] {
			return
		}
		if t.subagents == nil {
			t.subagents = map[string]bool{}
		}
		t.subagents[id] = true
		// #nosec G115 -- an index into the call's in-memory turn series, far below 2^31
		if turn := int32(len(t.series) - 1); turn >= 0 && !slices.Contains(t.subTurns, turn) {
			t.subTurns = append(t.subTurns, turn)
		}
		return
	}
	u, id := ev.Message.Usage, ev.Message.ID
	if u == nil || id == "" || t.messages[id] {
		return
	}
	if t.messages == nil {
		t.messages = map[string]bool{}
	}
	t.messages[id] = true
	t.series = append(t.series, u.InputTokens+u.CacheReadInputTokens+u.CacheCreationInputTokens)
}

// readGateBlocks counts the tool_result blocks of a claude user line that
// are errors whose text contains readgate.Marker. Claude wraps the hook's
// reason ("PreToolUse:Read hook error: …"), so the marker may be anywhere;
// a block's content is a string or a list of text blocks.
func readGateBlocks(line []byte) int32 {
	if !bytes.Contains(line, []byte(readgate.Marker)) {
		return 0
	}
	var ev struct {
		Message struct {
			Content []struct {
				Type    string          `json:"type"`
				IsError bool            `json:"is_error"`
				Content json.RawMessage `json:"content"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &ev) != nil {
		return 0
	}
	var n int32
	for _, b := range ev.Message.Content {
		if b.Type == "tool_result" && b.IsError && strings.Contains(toolResultText(b.Content), readgate.Marker) {
			n++
		}
	}
	return n
}

// countTools reads the tool blocks of a claude assistant or user line. A
// tool_use block maps its id to the tool's name; each tool_result block of
// a user line adds one call and the size of its text (toolResultText) to
// its tool's entry. In a subagent's thread (parent_tool_use_id) a result
// counts under the tool that started the subagent, so a subagent's reads
// add up with its own result. MCP tools keep their full name; a result
// whose tool_use was not seen counts under "unknown". Lines without tool
// blocks (cursor, text) add nothing.
func (t *turnReader) countTools(line []byte, user bool) {
	if !bytes.Contains(line, []byte(`"tool_use"`)) && !bytes.Contains(line, []byte(`"tool_result"`)) {
		return
	}
	var ev struct {
		ParentToolUseID string `json:"parent_tool_use_id"`
		Message         struct {
			Content []struct {
				Type      string          `json:"type"`
				ID        string          `json:"id"`
				Name      string          `json:"name"`
				ToolUseID string          `json:"tool_use_id"`
				Content   json.RawMessage `json:"content"`
				Input     json.RawMessage `json:"input"`
				IsError   bool            `json:"is_error"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &ev) != nil {
		return
	}
	for _, b := range ev.Message.Content {
		if in, ok := t.answers[b.ToolUseID]; ok && b.Type == "tool_result" {
			delete(t.answers, b.ToolUseID)
			if !b.IsError {
				t.accepted = in
			}
		}
		if b.Type == "tool_result" && b.IsError {
			if i, ok := t.webIdx[b.ToolUseID]; ok {
				t.webCalls[i].Failed = true
			}
		}
		switch {
		case b.Type == "tool_use" && b.ID != "":
			if t.toolNames == nil {
				t.toolNames = map[string]string{}
			}
			t.toolNames[b.ID] = b.Name
			if b.Name == structuredOutputTool && ev.ParentToolUseID == "" {
				if t.answers == nil {
					t.answers = map[string]json.RawMessage{}
				}
				t.answers[b.ID] = b.Input
			}
			if b.Name == "WebSearch" || b.Name == "WebFetch" {
				t.addWebCall(b.ID, b.Name, b.Input, ev.ParentToolUseID != "")
			}
		case b.Type == "tool_result" && user:
			id := b.ToolUseID
			if ev.ParentToolUseID != "" {
				id = ev.ParentToolUseID
			}
			name := t.toolNames[id]
			if name == "" {
				name = "unknown"
			}
			if t.toolResults == nil {
				t.toolResults = map[string]aiv1.ToolResultUsage{}
			}
			u := t.toolResults[name]
			u.Calls++
			u.Bytes += int64(len(toolResultText(b.Content)))
			t.toolResults[name] = u
		}
	}
}

// addWebCall records a web tool use, unless the cap is reached or a fetch's
// URL is too long.
func (t *turnReader) addWebCall(id, tool string, input json.RawMessage, subagent bool) {
	if len(t.webCalls) >= maxWebCalls {
		return
	}
	var in struct {
		Query string `json:"query"`
		URL   string `json:"url"`
	}
	_ = json.Unmarshal(input, &in)
	c := WebCall{Tool: tool, Subagent: subagent}
	if tool == "WebSearch" {
		c.Query = textutil.Cut(in.Query, maxWebQueryLen)
	} else {
		if len(in.URL) > maxWebURLLen {
			return
		}
		c.URL = in.URL
	}
	if t.webIdx == nil {
		t.webIdx = map[string]int{}
	}
	t.webIdx[id] = len(t.webCalls)
	t.webCalls = append(t.webCalls, c)
}

// toolResultText is the text of a tool_result's content: the string, or
// its text blocks joined by newlines.
func toolResultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	texts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// maxContextPoints caps CallUsage.ContextSeries.
const maxContextPoints = 500

// addCallUsage merges what the stream showed into the result's CallUsage.
func (t *turnReader) addCallUsage(res *Result) {
	if len(t.series) == 0 && len(t.subagents) == 0 && t.gateBlocks == 0 && len(t.toolResults) == 0 && len(t.webCalls) == 0 {
		return
	}
	if res.CallUsage == nil {
		res.CallUsage = &CallUsage{}
	}
	u := res.CallUsage
	if len(t.series) > 0 {
		u.BaseContextTokens = t.series[0]
	}
	u.ToolResults = maps.Clone(t.toolResults)
	u.WebCalls = slices.Clone(t.webCalls)
	u.ContextSeries, u.SubagentTurns = thinSeries(t.series, t.subTurns, maxContextPoints)
	if u.SubagentCalls == 0 {
		u.SubagentCalls = int32(len(t.subagents)) // #nosec G115 -- the size of the call's in-memory set of subagent IDs, far below 2^31
	}
	u.ReadGateBlocks = t.gateBlocks
}

// thinSeries keeps at most max evenly spaced points of series, always the
// first and the last, and maps turns (indexes into series) to the nearest
// kept index, without duplicates.
func thinSeries(series []int64, turns []int32, max int) ([]int64, []int32) {
	n := len(series)
	if n <= max || max < 2 {
		return series, turns
	}
	// Kept point k is series[round(k*(n-1)/(max-1))].
	kept := make([]int64, max)
	for k := range kept {
		kept[k] = series[(2*k*(n-1)+max-1)/(2*(max-1))]
	}
	var mapped []int32
	for _, i := range turns {
		k := int32((2*int(i)*(max-1) + n - 1) / (2 * (n - 1))) // #nosec G115 -- i < n, so k < max, the number of kept points
		if !slices.Contains(mapped, k) {
			mapped = append(mapped, k)
		}
	}
	return kept, mapped
}

// answerGrace is how long a CLI may keep running after its answer before
// runCLI ends it and uses the answer. A variable so tests can shorten it.
var answerGrace = 60 * time.Second

// runCLI runs an agent CLI. Its output is a line per event: each is logged
// (see logEvent); it keeps the answer and adds up the usage (addUsage).
// With streamInput, stdin goes in as the first stream-json user message,
// and stdin stays open for more (see liveInput) until the first result line.
// With mcp, a CLI that did not connect to the server is ended at its init
// line, and the server's token is taken out of the output before it is read.
func runCLI(ctx context.Context, bin string, args []string, dir string, env []string, stdin string, streamInput bool, mcp *MCPServer) (*Result, error) {
	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 G702 -- bin is "claude" or "cursor-agent" (only tests set Binary), no shell; model, effort, session ID and tools are checked first (checkEngineArgs, R12 of the lean-codebase spec)
	cmd.Dir = dir
	cmd.Env = env
	var in *liveInput
	rc, _ := ctx.Value(runningKey{}).(*runningCall)
	if streamInput {
		w, err := cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
		in = newLiveInput(w)
		defer in.close()
	} else {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	var answer, last *Result // the last success with structured output, the last result
	var usage *CallUsage
	tr := &turnReader{log: logr.FromContextOrDiscard(ctx), status: statusSink(ctx), tools: toolsOf(ctx)}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%s failed: %w", filepath.Base(bin), err)
	}
	tr.tools.cli(cmd.Process)
	if in != nil {
		rc.started(cmd.Process, in.close) // a stopped CLI takes no more input
	} else {
		rc.started(cmd.Process, nil)
	}
	if in != nil {
		in.start(ctx, tr, stdin)
	}
	var stopped atomic.Bool
	var grace *time.Timer
	rd := bufio.NewReader(pipe)
	for {
		line, err := rd.ReadBytes('\n')
		line = mcp.scrub(bytes.TrimSpace(line))
		if merr := mcp.checkInit(line); merr != nil {
			// claude would go on without the server: spend money, do nothing.
			_ = cmd.Process.Kill()
			_ = pipe.Close() // a grandchild may still hold the write end
			cmd.WaitDelay = time.Second
			_ = cmd.Wait()
			return nil, merr
		}
		isResult := len(line) > 0 && tr.consume(line)
		rc.line(line, isResult)
		if isResult {
			if in != nil {
				in.close() // the answer is in: the CLI may exit
			}
			if r, perr := parseTurnResult(line, tr); perr != nil {
				tr.log.Info("skipping an unreadable result line", "error", perr.Error())
			} else if last, usage = r, addUsage(usage, r.CallUsage); !r.IsError && r.Structured != nil {
				answer = r
				if grace == nil { // the CLI may wait for a wakeup it scheduled (#504)
					grace = time.AfterFunc(answerGrace, func() {
						stopped.Store(true)
						_ = cmd.Process.Kill()
						_ = pipe.Close() // a grandchild may still hold the write end
					})
				}
			}
		}
		if err != nil {
			break
		}
	}
	if grace != nil {
		grace.Stop()
	}
	killed := stopped.Load()
	if killed {
		tr.log.Info("agent kept running after it answered", "grace", answerGrace.String())
		cmd.WaitDelay = time.Second // a grandchild may still hold stderr
	}
	if _, stop := rc.stopped(); stop {
		cmd.WaitDelay = time.Second // so may a tool call the stop cut off
	}
	// No result: the stream ended early, the messages are no answer.
	tr.flush()
	runErr := cmd.Wait()
	if killed {
		runErr = nil // the kill's exit status, the answer stands
	}
	if answer != nil && !last.IsError { // an error after the answer fails the run
		answer.CostUSD, last = last.CostUSD, answer
	}
	if session, stop := rc.stopped(); stop && (last == nil || last.IsError) {
		return stoppedResult(last, usage, tr, session), nil
	}
	res, parseErr := last, error(nil)
	if res == nil {
		res, parseErr = parseResult(tr.result)
	} else {
		res.CallUsage = usage
	}
	if parseErr != nil {
		if runErr != nil {
			return nil, fmt.Errorf("%s failed: %w: %s", filepath.Base(bin), runErr, tail(string(mcp.scrub(stderr.Bytes())), 2000))
		}
		return nil, parseErr
	}
	res.Usage = tr.usage
	tr.addCallUsage(res)
	if res.IsError {
		return res, resultError(bin, res)
	}
	return res, nil
}

// parseResult parses the result event of `claude -p` and `cursor-agent -p`
// (the last line of stream-json, or the object of --output-format json);
// both share the session_id / is_error / result fields.
func parseResult(out []byte) (*Result, error) {
	var raw struct {
		SessionID string `json:"session_id"`
		Subtype   string `json:"subtype"`
		// Errors is decoded on its own: another shape must not
		// make the result unreadable.
		Errors           json.RawMessage `json:"errors"`
		TotalCostUSD     float64         `json:"total_cost_usd"`
		IsError          bool            `json:"is_error"`
		Result           string          `json:"result"`
		StructuredOutput json.RawMessage `json:"structured_output"`
		Usage            *struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
		ModelUsage map[string]modelFigures `json:"modelUsage"`
		// SinceLast (stream-json, @internal in the CLI) is what the process
		// counted since its previous result.
		SinceLast  map[string]modelFigures `json:"model_usage_since_last_result"`
		NumTurns   *int32                  `json:"num_turns"`
		DurationMS *int64                  `json:"duration_ms"`
		// SubagentStats has more (by_type, completed, failed, …); spawned
		// counts every subagent started, nested ones included.
		SubagentStats *struct {
			Spawned int32 `json:"spawned"`
		} `json:"subagent_stats"`
	}
	out = bytes.TrimSpace(out)
	if len(out) == 0 {
		return nil, errors.New("agent CLI produced no output")
	}
	// Be tolerant of log lines before the result object.
	if i := bytes.LastIndex(out, []byte("\n{")); i >= 0 && out[0] != '{' {
		out = out[i+1:]
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parsing agent CLI output: %w", err)
	}
	res := &Result{
		SessionID: raw.SessionID,
		CostUSD:   raw.TotalCostUSD,
		IsError:   raw.IsError,
		Subtype:   raw.Subtype,
		Text:      raw.Result,
	}
	_ = json.Unmarshal(raw.Errors, &res.Errors)
	if len(raw.StructuredOutput) > 0 && string(raw.StructuredOutput) != "null" {
		res.Structured = raw.StructuredOutput
	}
	if raw.Usage != nil || len(raw.ModelUsage) > 0 || raw.NumTurns != nil || raw.DurationMS != nil {
		u := &CallUsage{}
		if raw.Usage != nil {
			u.InputTokens, u.OutputTokens = raw.Usage.InputTokens, raw.Usage.OutputTokens
			u.CacheReadTokens, u.CacheWriteTokens = raw.Usage.CacheReadInputTokens, raw.Usage.CacheCreationInputTokens
		}
		if raw.NumTurns != nil {
			u.Turns = *raw.NumTurns
		}
		if raw.DurationMS != nil {
			u.DurationMS = *raw.DurationMS
		}
		if raw.SubagentStats != nil {
			u.SubagentCalls = raw.SubagentStats.Spawned
		}
		u.Models = modelList(raw.ModelUsage)
		if raw.SinceLast != nil {
			u.sinceLast = append([]ModelUsage{}, modelList(raw.SinceLast)...)
		}
		res.CallUsage = u
	}
	return res, nil
}

// modelFigures is one model's entry in claude's modelUsage.
type modelFigures struct {
	InputTokens              int64   `json:"inputTokens"`
	OutputTokens             int64   `json:"outputTokens"`
	CacheReadInputTokens     int64   `json:"cacheReadInputTokens"`
	CacheCreationInputTokens int64   `json:"cacheCreationInputTokens"`
	CostUSD                  float64 `json:"costUSD"`
}

// modelList is ms sorted by model name, nil if ms is empty.
func modelList(ms map[string]modelFigures) []ModelUsage {
	var out []ModelUsage
	for name, m := range ms {
		out = append(out, ModelUsage{
			Model:       name,
			InputTokens: m.InputTokens, OutputTokens: m.OutputTokens,
			CacheReadTokens: m.CacheReadInputTokens, CacheWriteTokens: m.CacheCreationInputTokens,
			CostUSD: m.CostUSD,
		})
	}
	slices.SortFunc(out, func(a, b ModelUsage) int { return strings.Compare(a.Model, b.Model) })
	return out
}

// Decode unmarshals the structured output into v. It falls back to the first
// JSON object in the text result, for engines without schema support. A
// result without one arrives from the agent container as null.
func (r *Result) Decode(v any) error {
	if len(r.Structured) > 0 && string(r.Structured) != "null" {
		return json.Unmarshal(r.Structured, v)
	}
	text := strings.TrimSpace(r.Text)
	if i := strings.Index(text, "```json"); i >= 0 {
		text = text[i+len("```json"):]
		// The last fence closes the block: string values (summaries, notes)
		// may contain code blocks of their own.
		if j := strings.LastIndex(text, "```"); j >= 0 {
			text = text[:j]
		}
	}
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return fmt.Errorf("no JSON object in agent result: %s", tail(r.Text, 500))
	}
	return json.Unmarshal([]byte(text[start:end+1]), v)
}

// vibeOIDCEnvAllowlist is the only AI_* environment passed to agent CLIs.
// It contains non-secret helper settings; the signing key, refresh token,
// encryption key and metrics token remain runner/broker-only.
var vibeOIDCEnvAllowlist = map[string]bool{
	"AI_OIDC_BROKER_URL":      true,
	"AI_OIDC_PROJECT":         true,
	"AI_OIDC_POD_CREDENTIAL":  true,
	"AI_OIDC_ORGANIZATION_ID": true,
	"AI_OIDC_WORKSPACE_ID":    true,
	"AI_OIDC_HELPER_STATE":    true,
}

// scrubEnv removes credentials that only the runner needs (the GitLab tokens
// GITLAB_TOKEN and GITLAB_COMPANION_TOKEN, Kubernetes service discovery)
// from the environment of the agent CLIs and the workspace's git.
// Engine credentials (CLAUDE_CODE_OAUTH_TOKEN, ANTHROPIC_API_KEY,
// CURSOR_API_KEY) stay, the CLIs need them; ClaudeCLI then keeps only its
// engine's Claude credential (ClaudeCLI.env). The Vibe helper receives only
// its explicit, non-secret OIDC settings.
func scrubEnv(env []string) []string {
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GITLAB_") && strings.HasSuffix(k, "TOKEN") || strings.HasPrefix(k, "KUBERNETES_") {
			continue
		}
		if strings.HasPrefix(k, "AI_") && !vibeOIDCEnvAllowlist[k] {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
}

// DefaultEnv is the scrubbed process environment.
func DefaultEnv() []string { return scrubEnv(os.Environ()) }

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

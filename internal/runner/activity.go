package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-logr/logr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// toolCall is a tool call the engine started and did not end yet.
type toolCall struct {
	id, tool, input string
	since           time.Time
	timeout         time.Duration // the call's own limit; 0: none
	// thread is the tool call whose subagent made this call, "" on the main
	// thread; message is claude's message id.
	thread, message string
	// waits: the call only waits for a subagent, so it does not count. It
	// lasts as long as the subagent works; the subagent's own calls count.
	waits bool
	// engine is the engine call it belongs to.
	engine *engineTools
}

// toolTracker keeps the tool calls that run in the engine calls in progress,
// for LocalAgent.Activity: one call, or several while reviewers work in
// parallel.
type toolTracker struct {
	mu       sync.Mutex
	now      func() time.Time // nil: time.Now
	engines  []*engineTools   // the engine calls in progress
	stop     func()           // ends the CPU sampler
	calls    []toolCall       // in the order they started
	progress time.Time
	cpu      cpuMeter // of the calls that run
	// The roots of /proc and the cgroup and the agent server's pid; empty:
	// the container's own.
	proc, cgroup string
	selfPID      int
}

// engineTools is one engine call's side of a toolTracker: what the engine
// reports to, through the context (toolsOf). nil ignores everything.
type engineTools struct {
	t      *toolTracker
	cliPID int // the engine's CLI; 0: not known. t.mu guards it.
}

type engineToolsKey struct{}

// toolsOf is where the engine call in ctx reports its tool calls, or nil.
func toolsOf(ctx context.Context) *engineTools {
	e, _ := ctx.Value(engineToolsKey{}).(*engineTools)
	return e
}

// begin starts tracking an engine call. The returned func ends it and forgets
// its tool calls.
func (t *toolTracker) begin(ctx context.Context) (context.Context, func()) {
	e := t.open()
	return context.WithValue(ctx, engineToolsKey{}, e), e.close
}

func (t *toolTracker) open() *engineTools {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := &engineTools{t: t}
	if len(t.engines) == 0 {
		var ctx context.Context
		ctx, t.stop = context.WithCancel(context.Background())
		go t.watch(ctx)
	}
	t.engines, t.progress = append(t.engines, e), t.clock()
	return e
}

func (e *engineTools) close() {
	t := e.t
	t.mu.Lock()
	defer t.mu.Unlock()
	t.engines = slices.DeleteFunc(t.engines, func(o *engineTools) bool { return o == e })
	t.calls = slices.DeleteFunc(t.calls, func(c toolCall) bool { return c.engine == e })
	if len(t.engines) == 0 {
		t.stop()
	}
}

func (t *toolTracker) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// alive notes a sign of progress.
func (e *engineTools) alive() {
	e.t.mu.Lock()
	defer e.t.mu.Unlock()
	e.t.progress = e.t.clock()
}

func (e *engineTools) start(c toolCall) {
	t := e.t
	t.mu.Lock()
	defer t.mu.Unlock()
	if c.id == "" || slices.ContainsFunc(t.calls, func(o toolCall) bool { return o.id == c.id }) {
		return
	}
	c.engine, c.since = e, t.clock()
	c.tool, c.input = textutil.Truncate(headLine(c.tool), 190), headLine(c.input)
	if len(t.calls) == 0 {
		t.cpu = cpuMeter{} // no samples were taken in between
	}
	t.calls, t.progress = append(t.calls, c), c.since
	t.sample()
}

// update replaces the input of a running call: ACP opens a call before its
// input is complete.
func (e *engineTools) update(id, input string) {
	if input == "" {
		return
	}
	t := e.t
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.calls {
		if t.calls[i].id == id {
			t.calls[i].input = headLine(input)
		}
	}
}

// end drops a call, with what its subagent left open, and logs how long it
// took.
func (e *engineTools) end(log logr.Logger, id string) {
	t := e.t
	t.mu.Lock()
	i := slices.IndexFunc(t.calls, func(c toolCall) bool { return c.id == id })
	if i < 0 {
		t.mu.Unlock()
		return
	}
	now, c := t.clock(), t.calls[i]
	t.progress = now
	t.calls = slices.Delete(t.calls, i, i+1)
	gone := map[string]bool{id: true}
	t.calls = slices.DeleteFunc(t.calls, func(o toolCall) bool {
		gone[o.id] = gone[o.thread] // a subagent's calls start after its own
		return gone[o.id]
	})
	for j := range t.calls {
		// Claude runs the calls of one message one after the other unless
		// they only read: a later one may have waited for this one.
		if o := &t.calls[j]; j >= i && c.message != "" && o.message == c.message && o.thread == c.thread {
			o.since = now
		}
	}
	t.mu.Unlock()
	log.Info("tool done", "tool", c.tool, "durationMs", now.Sub(c.since).Milliseconds())
}

// activity is what runs now: the oldest tool call that counts, or only the
// times while the model thinks. nil without an engine call.
func (t *toolTracker) activity() *aiv1.RunActivity {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.engines) == 0 {
		return nil
	}
	a := &aiv1.RunActivity{SampledAt: seconds(t.clock()), ProgressAt: seconds(t.progress)}
	var c *toolCall
	for i := range t.calls {
		if o := &t.calls[i]; !o.waits && (c == nil || o.since.Before(c.since)) {
			c = o
		}
	}
	if c != nil {
		a.Tool, a.Input, a.Since = c.tool, c.input, seconds(c.since)
		a.TimeoutSeconds = int64(math.Ceil(c.timeout.Seconds()))
		from := t.clock().Add(-aiv1.ActivityCPUWindow)
		if c.since.After(from) {
			from = c.since
		}
		if used, ok := t.cpu.since(from); ok {
			s := int64(used / time.Second)
			a.CPUSeconds = &s
		}
		a.MemoryBytes, a.MemoryLimitBytes = memory(orDefault(t.cgroup, "/sys/fs/cgroup"))
	}
	return a
}

// Activity is what the engine call in progress does; nil when none runs.
func (a *LocalAgent) Activity(context.Context) (*aiv1.RunActivity, error) {
	return a.tools.activity(), nil
}

// seconds is t as the API server keeps it, so that a time from here equals
// the same one read back.
func seconds(t time.Time) *metav1.Time { return &metav1.Time{Time: t.Truncate(time.Second)} }

func headLine(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(first)
}

// line reads the tool calls that a stream-json line of claude or cursor-agent
// starts or ends. Every line is a sign of progress.
func (e *engineTools) line(log logr.Logger, line []byte) {
	if e == nil {
		return
	}
	e.alive()
	if !bytes.Contains(line, []byte(`"tool_`)) {
		return
	}
	var ev struct {
		Type            string `json:"type"`
		Subtype         string `json:"subtype"`
		ParentToolUseID string `json:"parent_tool_use_id"`
		Message         struct {
			ID      string          `json:"id"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		CallID   string                     `json:"call_id"`
		ToolCall map[string]json.RawMessage `json:"tool_call"`
	}
	if json.Unmarshal(line, &ev) != nil {
		return
	}
	switch {
	case ev.Type == "tool_call" && ev.Subtype == "started":
		for kind, raw := range ev.ToolCall {
			if kind != "function" && !strings.HasSuffix(kind, "ToolCall") {
				continue // about the call, no tool (see logEvent)
			}
			name, input := cursorTool(kind, raw)
			var c struct {
				Args json.RawMessage `json:"args"`
			}
			_ = json.Unmarshal(raw, &c)
			e.start(toolCall{id: ev.CallID, tool: name, input: input, timeout: toolTimeout(name, c.Args), waits: name == "task"})
		}
	case ev.Type == "tool_call" && ev.Subtype == "completed":
		e.end(log, ev.CallID)
	case ev.Type == "assistant" || ev.Type == "user":
		var blocks []struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			ToolUseID string          `json:"tool_use_id"`
			Input     json.RawMessage `json:"input"`
		}
		if json.Unmarshal(ev.Message.Content, &blocks) != nil {
			return
		}
		for _, b := range blocks {
			switch {
			case b.Type == "tool_use" && b.Name != "StructuredOutput": // the answer, no tool (see logEvent)
				e.start(toolCall{id: b.ID, tool: b.Name, input: toolInput(b.Name, b.Input), timeout: toolTimeout(b.Name, b.Input),
					thread: ev.ParentToolUseID, message: ev.Message.ID, waits: b.Name == "Task" || b.Name == "Agent"})
			case b.Type == "tool_result":
				e.end(log, b.ToolUseID)
			}
		}
	}
}

// toolTimeout is the limit a command brings along: claude's Bash and
// cursor's shell both take a timeout in milliseconds. Other tools have none
// that is known to be a limit.
func toolTimeout(tool string, raw json.RawMessage) time.Duration {
	if tool != "Bash" && tool != "shell" {
		return 0
	}
	var in struct {
		Timeout float64 `json:"timeout"`
	}
	if json.Unmarshal(raw, &in) != nil || in.Timeout <= 0 {
		return 0
	}
	return time.Duration(min(in.Timeout, 24*60*60*1000)) * time.Millisecond
}

// acp reads the tool calls of an ACP session: tool_call opens one,
// tool_call_update with a final status ends it.
func (e *engineTools) acp(log logr.Logger, upd acpUpdate) {
	if e == nil {
		return
	}
	e.alive()
	if upd.Kind != "tool_call" && upd.Kind != "tool_call_update" {
		return
	}
	var u struct {
		ID       string `json:"toolCallId"`
		Status   string `json:"status"`
		RawInput struct {
			ToolName string `json:"_toolName"`
		} `json:"rawInput"`
	}
	_ = json.Unmarshal(upd.Update, &u)
	title, kind, rawIn := acpToolFields(upd.Update)
	input := toolInput("", rawIn)
	switch {
	case u.Status == "completed" || u.Status == "failed" || u.Status == "cancelled":
		e.end(log, u.ID)
	case upd.Kind == "tool_call_update":
		e.update(u.ID, input)
	default:
		// The title quotes the command, so the kind ("execute") is the name.
		if kind == "" {
			kind = title
		}
		if input == "" {
			input = title
		}
		e.start(toolCall{id: u.ID, tool: kind, input: input, waits: u.RawInput.ToolName == "task"})
	}
}

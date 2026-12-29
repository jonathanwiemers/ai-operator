package runner

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// activityClock is a tracker with a clock the test moves and the lines it
// logs.
type activityClock struct {
	*toolTracker
	eng  *engineTools
	at   time.Time
	logs []string
}

func newActivityClock(t *testing.T) *activityClock {
	c := &activityClock{toolTracker: &toolTracker{}, at: time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)}
	c.now = func() time.Time { return c.at }
	c.eng = c.open()
	t.Cleanup(c.eng.close)
	return c
}

func (c *activityClock) log() logr.Logger {
	return funcr.New(func(_, args string) { c.logs = append(c.logs, args) }, funcr.Options{Verbosity: 9})
}

func (c *activityClock) done() (n int) {
	for _, l := range c.logs {
		if strings.Contains(l, `"msg"="tool done"`) {
			n++
		}
	}
	return n
}

// want checks the running tool ("" : the model thinks) and its age.
func (c *activityClock) want(t *testing.T, tool, input string, age time.Duration) *aiv1.RunActivity {
	t.Helper()
	a := c.activity()
	if a == nil || a.SampledAt == nil || a.ProgressAt == nil || a.Tool != tool || a.Input != input || a.InTool() != (tool != "") {
		t.Fatalf("activity: %+v, want tool %q input %q", a, tool, input)
	}
	if tool != "" && c.at.Sub(a.Since.Time) != age {
		t.Fatalf("%s runs for %s, want %s", tool, c.at.Sub(a.Since.Time), age)
	}
	return a
}

func fixtureLines(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func claudeUse(id, message, parent, tool, input string) string {
	return `{"type":"assistant","parent_tool_use_id":"` + parent + `","message":{"id":"` + message +
		`","content":[{"type":"tool_use","id":"` + id + `","name":"` + tool + `","input":` + input + `}]}}`
}

func claudeResult(id, parent string) string {
	return `{"type":"user","parent_tool_use_id":"` + parent + `","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"x"}]}}`
}

func TestActivityClaude(t *testing.T) {
	c := newActivityClock(t)
	tr := &turnReader{log: c.log(), tools: c.eng}
	feed := func(line string) { tr.consume([]byte(line)) }

	c.want(t, "", "", 0)
	feed(claudeUse("t1", "m1", "", "Bash", `{"command":"go test ./...\nrm x","timeout":600000}`))
	c.at = c.at.Add(6 * time.Minute)
	if a := c.want(t, "Bash", "go test ./... …", 6*time.Minute); a.TimeoutSeconds != 600 || c.at.Sub(a.ProgressAt.Time) != 6*time.Minute {
		t.Fatalf("limit and last progress: %+v", a)
	}
	feed(claudeResult("t1", ""))
	c.want(t, "", "", 0)
	if c.done() != 1 || !strings.Contains(c.logs[len(c.logs)-1], `"tool"="Bash" "durationMs"=360000`) {
		t.Fatalf("tool done must be logged once with the duration: %q", c.logs)
	}

	// The oldest of two parallel calls counts. The later one of the same
	// message may have waited for it, so it counts from its end.
	feed(claudeUse("t2", "m2", "", "Bash", `{"command":"make a"}`))
	c.at = c.at.Add(time.Minute)
	feed(claudeUse("t3", "m2", "", "Bash", `{"command":"make b"}`))
	c.at = c.at.Add(9 * time.Minute)
	if a := c.want(t, "Bash", "make a", 10*time.Minute); a.TimeoutSeconds != 0 {
		t.Fatalf("a call without a limit has none: %+v", a)
	}
	feed(claudeResult("t2", ""))
	c.at = c.at.Add(2 * time.Minute)
	c.want(t, "Bash", "make b", 2*time.Minute)
	feed(claudeResult("t3", ""))

	// The structured answer is no tool.
	feed(claudeUse("t4", "m3", "", "StructuredOutput", `{"summary":"x"}`))
	c.want(t, "", "", 0)
	feed(claudeResult("t4", ""))
	if c.done() != 3 {
		t.Fatalf("tool done: %d lines, want 3: %q", c.done(), c.logs)
	}
}

func TestActivitySubagentCallDoesNotCount(t *testing.T) {
	c := newActivityClock(t)
	tr := &turnReader{log: c.log(), tools: c.eng}
	tr.consume([]byte(claudeUse("task", "m1", "", "Agent", `{"description":"look"}`)))
	for range 4 {
		tr.consume([]byte(claudeUse("in", "s1", "task", "Grep", `{"pattern":"x"}`)))
		c.at = c.at.Add(10 * time.Minute)
		c.want(t, "Grep", "x", 10*time.Minute)
		tr.consume([]byte(claudeResult("in", "task")))
		c.want(t, "", "", 0)
	}
	// What a subagent left open ends with it.
	tr.consume([]byte(claudeUse("open", "s2", "task", "Bash", `{"command":"sleep 1"}`)))
	tr.consume([]byte(claudeResult("task", "")))
	c.want(t, "", "", 0)
}

func TestActivityCursorStream(t *testing.T) {
	c := newActivityClock(t)
	tr := &turnReader{log: c.log(), tools: c.eng}
	lines := fixtureLines(t, "cursor-stream-tools.jsonl")
	step := func(i int) { tr.consume([]byte(lines[i])); c.at = c.at.Add(time.Minute) }
	step(0)
	if a := c.want(t, "shell", "go test ./... …", time.Minute); a.TimeoutSeconds != 600 {
		t.Fatalf("limit: %+v", a)
	}
	step(1)
	step(2)
	c.want(t, "shell", "go test ./... …", 3*time.Minute)
	step(3)
	c.want(t, "", "", 0)
	step(4) // the task waits for its subagent
	c.want(t, "", "", 0)
	if c.done() != 2 {
		t.Fatalf("tool done: %q", c.logs)
	}
}

func TestActivityCursorACP(t *testing.T) {
	c := newActivityClock(t)
	tr := &acpTurnLog{log: c.log(), tools: c.eng}
	feed := func(kind, update string) { tr.consume(acpUpdate{Kind: kind, Update: []byte(update)}) }
	feed("tool_call", `{"toolCallId":"a","title":"Terminal","kind":"execute","status":"pending","rawInput":{}}`)
	feed("tool_call_update", `{"toolCallId":"a","title":"`+"`make`"+`","rawInput":{"command":"make"}}`)
	feed("tool_call", `{"toolCallId":"b","title":"Task: look","kind":"other","status":"pending","rawInput":{"_toolName":"task","description":"look"}}`)
	c.at = c.at.Add(time.Minute)
	c.want(t, "execute", "make", time.Minute)
	feed("tool_call_update", `{"toolCallId":"a","status":"in_progress"}`)
	c.want(t, "execute", "make", time.Minute)
	feed("tool_call_update", `{"toolCallId":"a","status":"failed"}`)
	c.want(t, "", "", 0)
	if c.done() != 1 {
		t.Fatalf("tool done: %q", c.logs)
	}
}

// activityEngine opens a tool call that never ends.
type activityEngine struct {
	a   *LocalAgent
	mid *aiv1.RunActivity
	// hold, if set, runs while the tool call is open.
	hold func()
}

func (e *activityEngine) Run(ctx context.Context, _ Invocation) (*Result, error) {
	toolsOf(ctx).line(logr.Discard(), []byte(claudeUse("t1", "m1", "", "Bash", `{"command":"sleep inf"}`)))
	e.mid = e.a.tools.activity()
	if e.hold != nil {
		e.hold()
	}
	return nil, context.Canceled
}

func TestActivityClearedWhenTheEngineCallEnds(t *testing.T) {
	a := &LocalAgent{Workspace: &Workspace{Dir: t.TempDir()}}
	eng := &activityEngine{a: a}
	a.Engines = map[aiv1.Engine]Engine{aiv1.EngineClaude: eng}
	if got := a.tools.activity(); got != nil {
		t.Fatalf("no engine call yet: %+v", got)
	}
	_, _ = a.Run(context.Background(), aiv1.EngineClaude, Invocation{})
	if !eng.mid.InTool() || eng.mid.Input != "sleep inf" {
		t.Fatalf("during the call: %+v", eng.mid)
	}
	if got := a.tools.activity(); got != nil {
		t.Fatalf("after a failed call: %+v", got)
	}
}

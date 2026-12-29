package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// fakeProc is a /proc of its own. Times are in clock ticks of 10 ms.
type fakeProc struct {
	t    *testing.T
	root string
}

// set writes a process: own is its utime+stime, waited the time of children
// it waited for.
func (p fakeProc) set(pid, ppid, own, waited int, args ...string) {
	p.t.Helper()
	dir := filepath.Join(p.root, fmt.Sprint(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		p.t.Fatal(err)
	}
	// A name with a space and a parenthesis: fields count from the last ")".
	stat := fmt.Sprintf("%d (a) b (c) S %d 1 1 0 -1 0 0 0 0 0 %d %d %d %d 20 0 1 0", pid, ppid, own-own/2, own/2, waited-waited/2, waited/2)
	for name, s := range map[string]string{"stat": stat, "cmdline": strings.Join(args, "\x00") + "\x00"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			p.t.Fatal(err)
		}
	}
}

func (p fakeProc) gone(pid int) { _ = os.RemoveAll(filepath.Join(p.root, fmt.Sprint(pid))) }

func (c *activityClock) cpuSeconds(t *testing.T) int64 {
	t.Helper()
	a := c.activity()
	if a == nil || a.CPUSeconds == nil {
		t.Fatalf("no CPU time: %+v", a)
	}
	return *a.CPUSeconds
}

func TestActivityCPUTime(t *testing.T) {
	c, proc := newActivityClock(t), fakeProc{t, t.TempDir()}
	c.proc, c.selfPID, c.eng.cliPID = proc.root, 1, 40
	later := func(d time.Duration) { c.at = c.at.Add(d); c.sample() }

	proc.set(1, 0, 90000, 90000, "ai-runner", "agent-server")
	proc.set(40, 1, 90000, 90000, "claude", "-p")
	proc.set(41, 40, 90000, 0, "node", "index.js", "worker-server")
	proc.set(50, 1, 700, 0, "a build in the background")
	c.eng.start(toolCall{id: "t1", tool: "Bash", input: "make"})
	if got := c.cpuSeconds(t); got != 0 {
		t.Fatalf("CPU time from before the call counts: %d s", got)
	}

	// The agent server, the CLI and its helper do not count.
	proc.set(1, 0, 95000, 95000, "ai-runner")
	proc.set(40, 1, 95000, 95000, "claude", "-p")
	proc.set(41, 40, 95000, 0, "node", "index.js", "worker-server")
	started := c.at
	later(10 * time.Second)
	if got := c.cpuSeconds(t); got != 0 || !c.activity().ProgressAt.Time.Equal(started) {
		t.Fatalf("the CLI's own time counts: %d s, progress %v", got, c.activity().ProgressAt)
	}

	// A process in the background does.
	proc.set(50, 1, 900, 0, "build")
	later(10 * time.Second)
	if got := c.cpuSeconds(t); got != 2 || !c.activity().ProgressAt.Time.Equal(c.at) {
		t.Fatalf("background build: %d s, want 2; progress %v", got, c.activity().ProgressAt)
	}

	// Short-lived children count through the shell that waited for them.
	proc.set(60, 40, 0, 0, "bash")
	proc.set(61, 60, 300, 0, "cc")
	later(10 * time.Second)
	proc.gone(61)
	proc.set(60, 40, 0, 300, "bash")
	later(10 * time.Second)
	if got := c.cpuSeconds(t); got != 5 {
		t.Fatalf("a child's time must count once: %d s, want 5", got)
	}

	// A process that ends takes its time along: the figure stays.
	proc.gone(60)
	later(10 * time.Second)
	if got := c.cpuSeconds(t); got != 5 {
		t.Fatalf("after a process ended: %d s, want 5", got)
	}
	proc.set(50, 1, 1000, 0, "build")
	later(10 * time.Second)
	if got := c.cpuSeconds(t); got != 6 {
		t.Fatalf("goes on from there: %d s, want 6", got)
	}

	// Only the last 5 minutes count, and too little is no progress.
	for range 30 {
		later(10 * time.Second)
	}
	last := c.activity().ProgressAt.Time
	proc.set(50, 1, 1009, 0, "build")
	later(10 * time.Second)
	if got := c.cpuSeconds(t); got != 0 || !c.activity().ProgressAt.Time.Equal(last) || len(c.cpu.samples) > 32 {
		t.Fatalf("5 idle minutes later: %d s, progress %v, %d samples", got, c.activity().ProgressAt, len(c.cpu.samples))
	}
}

func TestActivityNotMeasured(t *testing.T) {
	c := newActivityClock(t)
	c.proc, c.cgroup, c.eng.cliPID = filepath.Join(t.TempDir(), "none"), t.TempDir(), 40
	c.eng.start(toolCall{id: "t1", tool: "Bash", input: "make"})
	if a := c.activity(); a.CPUSeconds != nil || a.MemoryBytes != 0 || a.MemoryLimitBytes != 0 {
		t.Fatalf("missing files leave the fields empty: %+v", a)
	}
	for name, s := range map[string]string{"memory.current": "1048576\n", "memory.max": "max\n"} {
		if err := os.WriteFile(filepath.Join(c.cgroup, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if a := c.activity(); a.MemoryBytes != 1<<20 || a.MemoryLimitBytes != 0 {
		t.Fatalf("max is no limit: %+v", a)
	}
	if err := os.WriteFile(filepath.Join(c.cgroup, "memory.max"), []byte("4294967296\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if a := c.activity(); a.MemoryLimitBytes != 4<<30 {
		t.Fatalf("memory limit: %+v", a)
	}
}

// The runner asks every 30 seconds: a log line each time would end the
// silence the stall check looks for.
func TestActivityRPCLogsNothingAndRedacts(t *testing.T) {
	const secret = `hunter2-"quoted"-secret`
	var logs []string
	log := funcr.New(func(_, args string) { logs = append(logs, args) }, funcr.Options{Verbosity: 99})
	local := &LocalAgent{Workspace: &Workspace{Dir: t.TempDir()}, Exchange: t.TempDir()}
	client := serveAgent(t, &AgentServer{Agent: local, Log: log, Secrets: []string{secret}})
	ctx := context.Background()

	if a, err := client.Activity(ctx); a != nil || err != nil {
		t.Fatalf("no engine call: %+v, %v", a, err)
	}
	eng := local.tools.open()
	defer eng.close()
	if a, err := client.Activity(ctx); err != nil || a == nil || a.InTool() || a.ProgressAt == nil {
		t.Fatalf("thinking: %+v, %v", a, err)
	}
	eng.start(toolCall{id: "t1", tool: "Bash", input: "curl -H " + secret + " x"})
	before := len(logs)
	a, err := client.Activity(ctx)
	if err != nil || a.Input != "curl -H [redacted] x" {
		t.Fatalf("activity: %+v, %v", a, err)
	}
	if len(logs) != before {
		t.Fatalf("the activity call must log nothing: %q", logs[before:])
	}
	if same, _ := client.Activity(ctx); !same.SameCall(a) {
		t.Fatal("the same call must be recognised after the way over JSON")
	}
}

// The meter runs on this container's own /proc: the CLI is a real process.
func TestActivityFindsTheRealCLI(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("no /proc")
	}
	cli := filepath.Join(t.TempDir(), "claude")
	// The CLI stays until its input ends: one that exits after the prompt can
	// be gone before the test sees its tool call.
	script := "#!/bin/sh\necho '" + claudeUse("t1", "m1", "", "Bash", `{"command":"make"}`) + "'\nwhile read -r x; do :; done\n"
	if err := os.WriteFile(cli, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	local := &LocalAgent{Workspace: &Workspace{Dir: t.TempDir()},
		Engines: map[aiv1.Engine]Engine{aiv1.EngineClaude: &ClaudeCLI{Binary: cli, Env: os.Environ()}}}
	ctx, cancel := context.WithCancel(logr.NewContext(context.Background(), logr.Discard()))
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = local.Run(ctx, aiv1.EngineClaude, Invocation{StreamInput: true})
	}()
	defer func() { cancel(); <-done }()
	for {
		if a, _ := local.Activity(ctx); a.InTool() {
			if a.CPUSeconds == nil {
				t.Fatalf("no CPU time although the CLI runs: %+v", a)
			}
			return
		}
		select {
		case <-done:
			t.Fatal("the call ended before its tool call showed up")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

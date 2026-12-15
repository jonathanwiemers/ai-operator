package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// setUsageCap sets the project's usage cap: five_hour at percent, cap 80,
// until until.
func (e *limitEnv) setUsageCap(percent int32, until time.Time) {
	e.t.Helper()
	var project aiv1.AgentProject
	if err := e.k8s.Get(context.Background(), client.ObjectKey{Namespace: "agents", Name: "shop"}, &project); err != nil {
		e.t.Fatal(err)
	}
	project.Status.UsageCap = &aiv1.UsageCap{Engine: aiv1.EngineClaude, Window: "five_hour", Percent: percent,
		CapPercent: 80, Until: metav1.Time{Time: until}}
	if err := e.k8s.Status().Update(context.Background(), &project); err != nil {
		e.t.Fatal(err)
	}
}

func TestUsageCapHoldsPendingRun(t *testing.T) {
	engine := &scriptedEngine{}
	e := newLimitEnv(t, engine)
	until := e.now.Add(2 * time.Hour)
	e.setUsageCap(82, until)
	if e.step() {
		t.Fatal("a held run must not run")
	}
	if len(engine.calls) != 0 {
		t.Fatalf("no engine may be invoked, got %d calls", len(engine.calls))
	}
	if len(e.gl.IssueNotes[42]) != 0 {
		t.Fatalf("a hold posts no GitLab note: %v", e.gl.IssueNotes[42])
	}
	task := e.task()
	run := task.Status.Run
	if run.DeferredUntil == nil || !run.DeferredUntil.Time.Equal(until) || run.BlockReason != aiv1.BlockQuota ||
		run.LastResult != aiv1.RunResultDeferred || run.Deferrals != 0 || len(run.UsageLimits) != 0 || !task.RunPending() {
		t.Fatalf("expected a hold without a limit or deferral: %+v", run)
	}
	if want := "Waiting: claude five_hour at 82 % (usage cap 80 %) until 2026-10-16 14:00 UTC"; run.Summary != want {
		t.Fatalf("summary %q, want %q", run.Summary, want)
	}
}

func TestUsageCapRestartsInterruptedRun(t *testing.T) {
	engine := &scriptedEngine{}
	e := newLimitEnv(t, engine)
	e.setUsageCap(82, e.now.Add(2*time.Hour))
	e.interrupt()
	if !e.step() || len(engine.calls) == 0 {
		t.Fatal("an interrupted run restarts despite the cap")
	}
}

// capRaisingEngine plays the scripted run and, on its first call, makes a
// newer reading put the project over the cap.
type capRaisingEngine struct {
	*scriptedEngine
	e    *limitEnv
	done bool
}

func (c *capRaisingEngine) Run(ctx context.Context, inv Invocation) (*Result, error) {
	if !c.done {
		c.done = true
		c.e.setUsageCap(90, c.e.now.Add(2*time.Hour))
	}
	return c.scriptedEngine.Run(ctx, inv)
}

func TestUsageCapLeavesStartedRunAlone(t *testing.T) {
	engine := &capRaisingEngine{scriptedEngine: &scriptedEngine{}}
	e := newLimitEnv(t, engine)
	engine.e = e
	if !e.step() {
		t.Fatal("a run below the cap starts")
	}
	reviews := 0
	for _, inv := range engine.calls {
		if inv.ReadOnly {
			reviews++
		}
	}
	run := e.task().Status.Run
	if reviews == 0 || run.LastResult == aiv1.RunResultDeferred || run.DeferredUntil != nil ||
		strings.HasPrefix(run.Summary, "Waiting:") {
		t.Fatalf("the run finishes its steps: %d reviews, %+v", reviews, run)
	}
}

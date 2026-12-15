package controller

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// capReset is the five_hour reset of the readings in these tests.
var capReset = t0.Add(2 * time.Hour)

// setUsageCap sets (or, with nil, clears) the project's usage cap.
func (e *taskEnv) setUsageCap(c *aiv1.UsageCap) {
	e.t.Helper()
	var project aiv1.AgentProject
	if err := e.c.Get(e.ctx, types.NamespacedName{Namespace: ns, Name: "shop"}, &project); err != nil {
		e.t.Fatal(err)
	}
	orig := project.DeepCopy()
	project.Status.UsageCap = c
	if err := e.c.Status().Patch(e.ctx, &project, client.MergeFrom(orig)); err != nil {
		e.t.Fatal(err)
	}
}

func fiveHourCap() *aiv1.UsageCap {
	return &aiv1.UsageCap{Engine: aiv1.EngineClaude, Window: "five_hour", Percent: 82, CapPercent: 80,
		Until: metav1.NewTime(capReset)}
}

func TestUsageCapHoldsImplementRun(t *testing.T) {
	e := newTaskEnv(t, newImplTask("x", 1))
	e.setUsageCap(fiveHourCap())

	res := e.reconcile("x")
	var pod corev1.Pod
	if e.exists(&pod, "x") {
		t.Fatal("a held run must not get a pod")
	}
	got := e.task("x").Status
	const want = "claude five_hour at 82 % (usage cap 80 %); starts at 2026-10-01T14:00:00Z"
	if got.Phase != aiv1.TaskPhaseWaiting || got.Message != want {
		t.Fatalf("phase %s, %q", got.Phase, got.Message)
	}
	if d := got.Run.DeferredUntil; d == nil || !d.Time.Equal(capReset) || got.Run.BlockReason != aiv1.BlockQuota {
		t.Fatalf("deferredUntil %v, blockReason %q", d, got.Run.BlockReason)
	}
	if _, limited := got.Run.DeferringLimit(); limited || len(got.Run.UsageLimits) != 0 || got.Run.Deferrals != 0 {
		t.Fatalf("a hold records no limit and no deferral: %+v", got.Run)
	}
	if res.RequeueAfter != capReset.Sub(t0)+time.Second {
		t.Fatalf("should requeue at until, got %v", res.RequeueAfter)
	}

	// A held task does not take the only run slot: y, whose run was
	// interrupted and is not held, gets it.
	y := newImplTask("y", 2)
	y.Status.Run.ObservedRunRequest, y.Status.Run.ActiveRunRequest = 1, 2
	if err := e.c.Create(e.ctx, y); err != nil {
		t.Fatal(err)
	}
	e.reconcile("y")
	if got := e.task("y").Status.Phase; got != aiv1.TaskPhaseRunning {
		t.Fatalf("y should take the slot, phase %s", got)
	}
	if q, err := e.r.queueCheck(e.ctx, e.task("y"), 20); err != nil || q.running != 0 || len(q.ahead) != 0 {
		t.Fatalf("the held x is neither running nor ahead: %+v, %v", q, err)
	}

	// After until, with the cap cleared by the project sync, the run starts.
	e.finishRun("y")
	e.reconcile("y")
	e.setUsageCap(nil)
	e.now = capReset.Add(time.Second)
	e.reconcile("x")
	if got := e.task("x").Status.Phase; got != aiv1.TaskPhaseRunning || !e.exists(&pod, "x") {
		t.Fatalf("the run starts after until, phase %s", got)
	}
}

func TestUsageCapLetsChatThrough(t *testing.T) {
	task := newImplTask("x", 1)
	task.Spec.Source.ChatMessages = []aiv1.ChatMessage{{ID: 1, Kind: "message", Text: "why?", Author: "owner"}}
	e := newTaskEnv(t, task)
	e.setUsageCap(fiveHourCap())

	e.reconcile("x")
	var pod corev1.Pod
	if !e.exists(&pod, "x") {
		t.Fatal("a chat turn gets a pod while the run is held")
	}
	if d := e.task("x").Status.Run.DeferredUntil; d == nil || !d.Time.Equal(capReset) {
		t.Fatalf("the run itself stays held: %v", d)
	}
}

func TestUsageCapReleasedWhenRaised(t *testing.T) {
	e := newTaskEnv(t, newImplTask("x", 1))
	e.setUsageCap(fiveHourCap())
	e.reconcile("x")
	var pod corev1.Pod
	if e.exists(&pod, "x") {
		t.Fatal("held")
	}
	// The owner raises the cap: the next sync clears usageCap.
	e.setUsageCap(nil)
	e.now = t0.Add(time.Minute)
	e.reconcile("x")
	got := e.task("x").Status
	if got.Run.DeferredUntil != nil || got.Phase != aiv1.TaskPhaseRunning || !e.exists(&pod, "x") {
		t.Fatalf("released before until: phase %s, deferredUntil %v", got.Phase, got.Run.DeferredUntil)
	}
}

func TestUsageCapKeepsLaterHardLimit(t *testing.T) {
	until := capReset.Add(time.Hour)
	e := newTaskEnv(t, deferredTask("x", until))
	e.setUsageCap(fiveHourCap())
	e.reconcile("x")
	got := e.task("x").Status
	if d := got.Run.DeferredUntil; !d.Time.Equal(until) || got.Run.Deferrals != 1 {
		t.Fatalf("the later hard limit stays: %v, deferrals %d", d, got.Run.Deferrals)
	}
	if got.Message != "claude usage limit; retrying at "+until.Format(time.RFC3339) {
		t.Fatalf("message %q", got.Message)
	}
	// Without the cap, a hard limit is not released early.
	e.setUsageCap(nil)
	e.reconcile("x")
	if d := e.task("x").Status.Run.DeferredUntil; d == nil || !d.Time.Equal(until) {
		t.Fatalf("hard limit kept: %v", d)
	}
}

func TestUsageCapRestartsInterruptedRun(t *testing.T) {
	task := newImplTask("x", 2)
	task.Status.Run.ObservedRunRequest = 1
	task.Status.Run.ActiveRunRequest = 2
	e := newTaskEnv(t, task)
	e.setUsageCap(fiveHourCap())
	e.reconcile("x")
	var pod corev1.Pod
	if !e.exists(&pod, "x") || e.task("x").Status.Run.DeferredUntil != nil {
		t.Fatal("an interrupted run restarts despite the cap")
	}
}

func TestUsageCapPilot(t *testing.T) {
	events := newImplTask("events", 1)
	events.Spec.Type = aiv1.TaskTypeCoordinate
	events.Spec.Source.PilotEvents = []aiv1.PilotEvent{{Key: "k", Text: "failed", Request: 1}}
	msg := newImplTask("msg", 1)
	msg.Spec.Type = aiv1.TaskTypeCoordinate
	msg.Spec.Source.PilotMessages = []aiv1.PilotMessage{{NoteID: 1, Author: "owner", Body: "status?", Request: 1}}
	e := newTaskEnv(t, events, msg)
	e.setUsageCap(fiveHourCap())

	e.reconcile("events")
	e.reconcile("msg")
	var pod corev1.Pod
	if e.exists(&pod, "events") || e.task("events").Status.Phase != aiv1.TaskPhaseWaiting {
		t.Fatal("a pilot run for events only waits")
	}
	if !e.exists(&pod, "msg") {
		t.Fatal("a pilot run that answers an owner gets a pod")
	}
}

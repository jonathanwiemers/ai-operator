package controller

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// runs writes what the runner reports: a command since at with a limit in
// minutes (0: none), "" for a model that thinks.
func (e *taskEnv) runs(command string, at time.Time, limit int64) {
	e.t.Helper()
	a := &aiv1.RunActivity{SampledAt: &metav1.Time{Time: e.now}, ProgressAt: &metav1.Time{Time: e.now}}
	if command != "" {
		a.Tool, a.Input, a.Since, a.TimeoutSeconds = "Bash", command, &metav1.Time{Time: at}, limit*60
	}
	e.patchRunStatus(func(s *aiv1.RunStatus) { s.Activity = a })
}

func (e *taskEnv) patchRunStatus(mutate func(*aiv1.RunStatus)) {
	e.t.Helper()
	task := e.task("x")
	orig := task.DeepCopy()
	mutate(&task.Status.Run)
	if err := e.c.Status().Patch(e.ctx, task, client.MergeFrom(orig)); err != nil {
		e.t.Fatal(err)
	}
}

func isOverdue(c *metav1.Condition) bool {
	return c != nil && c.Status == metav1.ConditionTrue && c.Reason == aiv1.StallReasonOverdue
}

func TestOverdueTable(t *testing.T) {
	for name, tc := range map[string]struct {
		limit   int64
		age     time.Duration
		want    bool
		requeue time.Duration // 0: not checked
	}{
		"#1343: 6 minutes raise nothing": {10, 6 * time.Minute, false, 0},
		"14 minutes are fine":            {0, 14 * time.Minute, false, time.Minute},
		"16 minutes are overdue":         {0, 16 * time.Minute, true, 0},
		"exactly 15 minutes":             {10, 15 * time.Minute, true, 0},
		"limit of 20: 24 are fine":       {20, 24*time.Minute + 30*time.Second, false, 30 * time.Second},
		"limit of 20: 25 are overdue":    {20, 25 * time.Minute, true, 0},
		"limit of 2: 14 are fine":        {2, 14 * time.Minute, false, 0},
		"limit of 2: 15 are overdue":     {2, 15 * time.Minute, true, 0},
	} {
		t.Run(name, func(t *testing.T) {
			e, logs := newRunningTask(t, corev1.PodRunning)
			e.now = t0.Add(tc.age)
			e.runs("make", t0, tc.limit)
			res := e.reconcile("x")
			if got := e.stalled(); isOverdue(got) != tc.want {
				t.Fatalf("condition %+v, want overdue %v", got, tc.want)
			}
			if tc.requeue > 0 && res.RequeueAfter != tc.requeue {
				t.Fatalf("looks again in %v, want %v", res.RequeueAfter, tc.requeue)
			}
			if logs.calls != 0 {
				t.Fatalf("must read no log, got %d reads", logs.calls)
			}
		})
	}
}

func TestOverdueStaysUntilTheCallEnds(t *testing.T) {
	e, logs := newRunningTask(t, corev1.PodRunning)
	logs.last[AgentContainer] = t0
	e.now = t0.Add(16 * time.Minute)
	e.runs("make", t0, 10)
	e.reconcile("x")
	c := e.stalled()
	if !isOverdue(c) || c.Message != "one command for 16m (limit 10m): Bash make" || !c.LastTransitionTime.Time.Equal(e.now) {
		t.Fatalf("condition %+v", c)
	}
	if got := testutil.ToFloat64(taskStalled.WithLabelValues(e.task("x").Namespace, "x", aiv1.StallReasonOverdue)); got != 1 {
		t.Fatalf("ai_operator_task_stalled{reason=Overdue} = %v", got)
	}
	start := c.LastTransitionTime

	// Past stallAfter the log is silent as well, or has a new line: the
	// regular check changes nothing.
	for _, line := range []time.Time{t0, t0.Add(39 * time.Minute)} {
		logs.last[AgentContainer] = line
		e.now = e.now.Add(12 * time.Minute)
		e.reconcile("x")
		if c := e.stalled(); !isOverdue(c) || !c.LastTransitionTime.Equal(&start) {
			t.Fatalf("the regular check must keep Overdue and its start: %+v", c)
		}
	}

	// A different overdue call is a new stall.
	next := e.now.Add(time.Minute)
	e.now = next.Add(15 * time.Minute)
	e.runs("make test", next, 0)
	e.reconcile("x")
	if c := e.stalled(); !isOverdue(c) || !c.LastTransitionTime.Time.Equal(e.now) || c.Message != "one command for 15m: Bash make test" {
		t.Fatalf("a new stall with its own start: %+v", c)
	}

	// The call ends: the model thinks, or the engine call is over.
	e.runs("", time.Time{}, 0)
	logs.last[AgentContainer] = e.now
	e.reconcile("x")
	if c := e.stalled(); c == nil || c.Status != metav1.ConditionFalse || c.Reason != aiv1.StallReasonActive {
		t.Fatalf("after the call: %+v", c)
	}
	if taskStalled.DeleteLabelValues(e.task("x").Namespace, "x", aiv1.StallReasonOverdue) {
		t.Fatal("the metric must be cleared")
	}
}

func TestOverdueClearsWithTheActivity(t *testing.T) {
	e, _ := newRunningTask(t, corev1.PodRunning)
	e.now = t0.Add(16 * time.Minute)
	e.runs("make", t0, 0)
	e.reconcile("x")
	e.patchRunStatus(func(s *aiv1.RunStatus) { s.Activity = nil })
	e.reconcile("x")
	if c := e.stalled(); c == nil || c.Status != metav1.ConditionFalse {
		t.Fatalf("no engine call runs any more: %+v", c)
	}
}

// Silent runs keep their 30 minutes: without an activity, with a model that
// thinks, and with a command whose own limit is longer.
func TestSilentStaysAsItWas(t *testing.T) {
	for name, set := range map[string]func(e *taskEnv){
		"no activity": func(*taskEnv) {},
		"thinking":    func(e *taskEnv) { e.runs("", time.Time{}, 0) },
		"long limit":  func(e *taskEnv) { e.runs("make", t0, 60) },
	} {
		t.Run(name, func(t *testing.T) {
			e, logs := newRunningTask(t, corev1.PodRunning)
			logs.last[AgentContainer] = t0
			set(e)
			e.now = t0.Add(29 * time.Minute)
			e.reconcile("x")
			if c := e.stalled(); c != nil {
				t.Fatalf("29 minutes: %+v", c)
			}
			e.now = t0.Add(31 * time.Minute)
			e.reconcile("x")
			c := e.stalled()
			if c == nil || c.Status != metav1.ConditionTrue || c.Reason != aiv1.StallReasonSilent {
				t.Fatalf("31 minutes: %+v", c)
			}
			if name != "long limit" {
				return
			}
			e.now = t0.Add(65 * time.Minute)
			e.reconcile("x")
			if c := e.stalled(); !isOverdue(c) || !c.LastTransitionTime.Time.Equal(e.now) {
				t.Fatalf("overdue is a new stall: %+v", c)
			}
		})
	}
}

// A stuck pod keeps its own reason, whatever the last activity says.
func TestStuckPodIsNotOverdue(t *testing.T) {
	e, _ := newRunningTask(t, corev1.PodPending)
	e.runs("make", t0, 0)
	e.now = t0.Add(20 * time.Minute)
	e.reconcile("x")
	if c := e.stalled(); c != nil {
		t.Fatalf("a pending pod runs no command: %+v", c)
	}
	e.now = t0.Add(45 * time.Minute)
	e.reconcile("x")
	if c := e.stalled(); c == nil || c.Reason != aiv1.StallReasonPodPending {
		t.Fatalf("pending: %+v", c)
	}

	e, _ = newRunningTask(t, corev1.PodRunning)
	var pod corev1.Pod
	e.exists(&pod, "x")
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: AgentContainer,
		State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}}
	if err := e.c.Status().Update(e.ctx, &pod); err != nil {
		t.Fatal(err)
	}
	e.runs("make", t0, 0)
	e.now = t0.Add(45 * time.Minute)
	e.reconcile("x")
	if c := e.stalled(); c == nil || c.Reason != aiv1.StallReasonCrashLoop {
		t.Fatalf("crash loop: %+v", c)
	}
}

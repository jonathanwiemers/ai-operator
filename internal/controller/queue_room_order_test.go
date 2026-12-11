package controller

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	ctrl "sigs.k8s.io/controller-runtime/pkg/reconcile"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// orderProject is a project of its own namespace (named like it) whose agent
// pods request mem, plus 128Mi for the runner.
func orderProject(name, mem string, maxRuns int32) *aiv1.AgentProject {
	p := testProject()
	p.Name, p.Namespace, p.UID = name, name, types.UID("uid-"+name)
	p.Spec.MaxConcurrentRuns = maxRuns
	p.Spec.Agents.Resources = corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse(mem)},
		Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("8Gi")},
	}
	return p
}

// orderTask is a task of the project in its namespace, Queued since
// queuedAt after t0 (negative: Pending, not queued yet).
func orderTask(project, name string, iid int64, queuedAt time.Duration) *aiv1.AgentTask {
	t := queueTask(name, 0, iid, "")
	t.Namespace, t.UID = project, types.UID("uid-"+project+"-"+name)
	t.Spec.ProjectRef = project
	t.Labels[LabelProject] = project
	if queuedAt >= 0 {
		t.Status.Phase = aiv1.TaskPhaseQueued
		t.Status.QueuedAt = &metav1.Time{Time: t0.Add(queuedAt)}
	}
	return t
}

// newOrderEnv holds the projects bloop (3Gi pods) and ai-operator (1Gi
// pods), both with a cap of 2, plus objs. funcs, if set, wrap the client.
func newOrderEnv(t *testing.T, funcs *interceptor.Funcs, objs ...client.Object) *taskEnv {
	s := testScheme(t)
	all := append([]client.Object{orderProject("bloop", "3Gi", 2), orderProject("ai-operator", "1Gi", 2)}, objs...)
	var c client.Client = fake.NewClientBuilder().WithScheme(s).WithObjects(all...).
		WithStatusSubresource(&aiv1.AgentProject{}, &aiv1.AgentTask{}).
		WithIndex(&corev1.Pod{}, podNodeNameField, indexPodNodeName).
		Build()
	if funcs != nil {
		c = interceptor.NewClient(c.(client.WithWatch), *funcs)
	}
	e := &taskEnv{t: t, c: c, now: t0.Add(time.Hour), ctx: context.Background()}
	e.r = &AgentTaskReconciler{Client: c, Scheme: s, Now: func() time.Time { return e.now }, NodeFit: true}
	return e
}

func (e *taskEnv) reconcileIn(namespace, name string) *aiv1.AgentTask {
	e.t.Helper()
	key := types.NamespacedName{Namespace: namespace, Name: name}
	if _, err := e.r.Reconcile(e.ctx, ctrl.Request{NamespacedName: key}); err != nil {
		e.t.Fatal(err)
	}
	var task aiv1.AgentTask
	if err := e.c.Get(e.ctx, key, &task); err != nil {
		e.t.Fatal(err)
	}
	return &task
}

func (e *taskEnv) startedIn(namespace, name string) bool {
	e.t.Helper()
	var pod corev1.Pod
	return e.c.Get(e.ctx, types.NamespacedName{Namespace: namespace, Name: name}, &pod) == nil
}

// wantBehind checks that the task waits for room and names who it waits behind.
func (e *taskEnv) wantBehind(task *aiv1.AgentTask, msg string) {
	e.t.Helper()
	if e.startedIn(task.Namespace, task.Name) || task.Status.Phase != aiv1.TaskPhaseQueued || task.Status.Message != msg {
		e.t.Fatalf("%s/%s: pod %v, phase %s, message %q, want %q", task.Namespace, task.Name,
			e.startedIn(task.Namespace, task.Name), task.Status.Phase, task.Status.Message, msg)
	}
}

// The mbp node has room for one bloop pod (3Gi + 128Mi) at a time.
func roomForOne() *corev1.Node { return roomNode("mbp", "4Gi") }

func TestRoomOrderOlderTaskOfAnotherProjectFirst(t *testing.T) {
	// bloop queued at 10:00, ai-operator at 10:05; ai-operator reconciles first.
	e := newOrderEnv(t, nil, roomForOne(), orderTask("bloop", "b1", 12, 0), orderTask("ai-operator", "a1", 7, 5*time.Minute))
	e.wantBehind(e.reconcileIn("ai-operator", "a1"),
		"waiting for room on mbp (needs 1.1Gi memory, 4Gi free), behind bloop #12")
	e.reconcileIn("bloop", "b1")
	if !e.startedIn("bloop", "b1") {
		t.Fatal("the older bloop task must start")
	}
}

func TestRoomOrderNewerTaskDoesNotBlock(t *testing.T) {
	e := newOrderEnv(t, nil, roomForOne(), orderTask("bloop", "b1", 12, 5*time.Minute), orderTask("ai-operator", "a1", 7, 0))
	e.reconcileIn("ai-operator", "a1")
	if !e.startedIn("ai-operator", "a1") {
		t.Fatal("the older ai-operator task must start")
	}
}

func TestRoomOrderUrgentFirst(t *testing.T) {
	urgent := orderTask("bloop", "b1", 12, 5*time.Minute)
	urgent.Spec.QueueLane = aiv1.QueueLaneUrgent
	e := newOrderEnv(t, nil, roomForOne(), urgent, orderTask("ai-operator", "a1", 7, 0))
	e.wantBehind(e.reconcileIn("ai-operator", "a1"),
		"waiting for room on mbp (needs 1.1Gi memory, 4Gi free), behind bloop #12")
}

func TestRoomOrderReviewOnlyFirst(t *testing.T) {
	review := orderTask("bloop", "b1", 12, 5*time.Minute)
	review.Spec.Source.ReviewFor, review.Status.Run.PushedSHA = "sha", "sha"
	e := newOrderEnv(t, nil, roomForOne(), review, orderTask("ai-operator", "a1", 7, 0))
	e.wantBehind(e.reconcileIn("ai-operator", "a1"),
		"waiting for room on mbp (needs 1.1Gi memory, 4Gi free), behind bloop #12")
}

func TestRoomOrderTaskNotQueuedYetCountsAsNow(t *testing.T) {
	// a1 reconciles for the first time: it counts as queued now, after b1.
	e := newOrderEnv(t, nil, roomForOne(), orderTask("bloop", "b1", 12, 0), orderTask("ai-operator", "a1", 7, -1))
	e.wantBehind(e.reconcileIn("ai-operator", "a1"),
		"waiting for room on mbp (needs 1.1Gi memory, 4Gi free), behind bloop #12")
}

func TestRoomOrderProjectCapLimitsCandidates(t *testing.T) {
	// bloop runs one task with cap 2: only b1 is its candidate, b2 waits for
	// its own project and blocks nobody. The node has room for one more
	// bloop pod beside the running one, and for the ai-operator pod after b1.
	running := orderTask("bloop", "run", 1, -1)
	running.Status.Phase = aiv1.TaskPhaseRunning
	node := roomNode("mbp", "9Gi")
	e := newOrderEnv(t, nil, node, ciPod("mbp", "3Gi"), running,
		orderTask("bloop", "b1", 12, 0), orderTask("bloop", "b2", 13, time.Minute), orderTask("ai-operator", "a1", 7, 2*time.Minute))
	e.reconcileIn("ai-operator", "a1")
	if !e.startedIn("ai-operator", "a1") {
		t.Fatal("a1 must start: bloop's cap leaves b2 out")
	}
}

func TestRoomOrderOtherNodeDoesNotBlock(t *testing.T) {
	t.Run("node selector", func(t *testing.T) {
		e := newOrderEnv(t, nil, roomForOne(), orderTask("bloop", "b1", 12, 0), orderTask("ai-operator", "a1", 7, time.Minute))
		var gpu aiv1.AgentProject
		if err := e.c.Get(e.ctx, types.NamespacedName{Namespace: "bloop", Name: "bloop"}, &gpu); err != nil {
			t.Fatal(err)
		}
		gpu.Spec.Agents.NodeSelector = map[string]string{"pool": "gpu"}
		if err := e.c.Update(e.ctx, &gpu); err != nil {
			t.Fatal(err)
		}
		e.reconcileIn("ai-operator", "a1")
		if !e.startedIn("ai-operator", "a1") {
			t.Fatal("a1 must start: b1 may not run on mbp")
		}
	})
	t.Run("workspace node", func(t *testing.T) {
		b1 := orderTask("bloop", "b1", 12, 0)
		pvc := buildWorkspaceClaim(b1, orderProject("bloop", "3Gi", 2).Spec.WithDefaults())
		pvc.Annotations = map[string]string{selectedNodeAnnotation: "other"}
		e := newOrderEnv(t, nil, roomForOne(), roomNode("other", "1Gi"), pvc, b1, orderTask("ai-operator", "a1", 7, time.Minute))
		e.reconcileIn("ai-operator", "a1")
		if !e.startedIn("ai-operator", "a1") {
			t.Fatal("a1 must start: b1's workspace is on another node")
		}
	})
	t.Run("room left on another node", func(t *testing.T) {
		e := newOrderEnv(t, nil, roomForOne(), roomNode("big", "3Gi"),
			orderTask("bloop", "b1", 12, 0), orderTask("ai-operator", "a1", 7, time.Minute))
		e.reconcileIn("ai-operator", "a1")
		if !e.startedIn("ai-operator", "a1") {
			t.Fatal("a1 must start on big: b1 can only ever fit mbp")
		}
	})
}

func TestRoomOrderSmallTaskDoesNotStarveLargeOne(t *testing.T) {
	// 3Gi free: the older bloop task (3.1Gi) does not fit yet, the newer
	// ai-operator task (1.1Gi) would. It waits, so bloop gets the room first.
	e := newOrderEnv(t, nil, roomNode("mbp", "6Gi"), ciPod("mbp", "3Gi"),
		orderTask("bloop", "b1", 12, 0), orderTask("ai-operator", "a1", 7, time.Minute))
	e.wantBehind(e.reconcileIn("ai-operator", "a1"),
		"waiting for room on mbp (needs 1.1Gi memory, 3Gi free), behind bloop #12")
	b1 := e.reconcileIn("bloop", "b1")
	if e.startedIn("bloop", "b1") || !strings.HasPrefix(b1.Status.Message, "waiting for room on mbp (needs 3.1Gi memory, 3Gi free)") {
		t.Fatalf("b1 must wait for room: %q", b1.Status.Message)
	}
}

func TestRoomOrderPilotIsNoCandidate(t *testing.T) {
	pilot := orderTask("bloop", "p1", 12, 0)
	pilot.Spec.Type = aiv1.TaskTypeCoordinate
	e := newOrderEnv(t, nil, roomForOne(), pilot, orderTask("ai-operator", "a1", 7, time.Minute))
	e.reconcileIn("ai-operator", "a1")
	if !e.startedIn("ai-operator", "a1") {
		t.Fatal("a queued pilot blocks nobody")
	}
}

func TestRoomOrderFailingTaskListFallsBack(t *testing.T) {
	funcs := &interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		o := (&client.ListOptions{}).ApplyOptions(opts)
		if _, ok := list.(*aiv1.AgentTaskList); ok && o.Namespace == "" {
			return errors.New("forbidden")
		}
		return c.List(ctx, list, opts...)
	}}
	e := newOrderEnv(t, funcs, roomForOne(), orderTask("bloop", "b1", 12, 0), orderTask("ai-operator", "a1", 7, time.Minute))
	e.reconcileIn("ai-operator", "a1")
	if !e.startedIn("ai-operator", "a1") || !e.r.roomFallbackLogged.Load() {
		t.Fatal("a failed task list lets the task start and is logged")
	}
}

func TestRoomOrderMetrics(t *testing.T) {
	const node = "metrics-mbp"
	refusals := func() float64 { return testutil.ToFloat64(fitRefusals.WithLabelValues(node)) }
	before := refusals()
	e := newOrderEnv(t, nil, roomNode(node, "4Gi"), orderTask("bloop", "b1", 12, 0), orderTask("ai-operator", "a1", 7, time.Minute))
	e.reconcileIn("ai-operator", "a1")
	e.reconcileIn("ai-operator", "a1")
	if v, _ := roomGauge(t, node); v != 1 {
		t.Fatalf("gauge = %v, want 1", v)
	}
	if got := refusals() - before; got != 2 {
		t.Fatalf("refusals rose by %v, want 2", got)
	}
	// b1 goes away: a1 starts and leaves the gauge.
	if err := e.c.Delete(e.ctx, e.taskIn("bloop", "b1")); err != nil {
		t.Fatal(err)
	}
	e.reconcileIn("ai-operator", "a1")
	if _, ok := roomGauge(t, node); !e.startedIn("ai-operator", "a1") || ok {
		t.Fatal("a1 must start and leave the gauge")
	}

	// A deleted task leaves the gauge.
	e = newOrderEnv(t, nil, roomNode(node, "4Gi"), orderTask("bloop", "b1", 12, 0), orderTask("ai-operator", "a1", 7, time.Minute))
	e.reconcileIn("ai-operator", "a1")
	if err := e.c.Delete(e.ctx, e.taskIn("ai-operator", "a1")); err != nil {
		t.Fatal(err)
	}
	key := types.NamespacedName{Namespace: "ai-operator", Name: "a1"}
	if _, err := e.r.Reconcile(e.ctx, ctrl.Request{NamespacedName: key}); err != nil {
		t.Fatal(err)
	}
	if _, ok := roomGauge(t, node); ok {
		t.Fatal("a deleted task must leave the gauge")
	}
}

func (e *taskEnv) taskIn(namespace, name string) *aiv1.AgentTask {
	e.t.Helper()
	var task aiv1.AgentTask
	if err := e.c.Get(e.ctx, types.NamespacedName{Namespace: namespace, Name: name}, &task); err != nil {
		e.t.Fatal(err)
	}
	return &task
}

func TestRoomOrderSiblingBehindByQueueLessDoesNotBlock(t *testing.T) {
	// Cap 1 in bloop: b-new has the older milestone and passes the project
	// queue; b-old was queued earlier but ranks behind it in the project. If
	// b-old held room, neither could ever start.
	newer := orderTask("bloop", "b-new", 3, 10*time.Minute)
	newer.Spec.Milestone = &aiv1.MilestoneRef{IID: 3}
	older := orderTask("bloop", "b-old", 5, 0)
	older.Spec.Milestone = &aiv1.MilestoneRef{IID: 5}
	e := newOrderEnv(t, nil, roomForOne(), newer, older)
	var p aiv1.AgentProject
	if err := e.c.Get(e.ctx, types.NamespacedName{Namespace: "bloop", Name: "bloop"}, &p); err != nil {
		t.Fatal(err)
	}
	p.Spec.MaxConcurrentRuns = 1
	if err := e.c.Update(e.ctx, &p); err != nil {
		t.Fatal(err)
	}
	e.reconcileIn("bloop", "b-new")
	if !e.startedIn("bloop", "b-new") {
		t.Fatalf("b-new must start: %q", e.taskIn("bloop", "b-new").Status.Message)
	}
}

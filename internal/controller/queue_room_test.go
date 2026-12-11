package controller

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// newRoomEnv is newTaskEnv with nodes, the pod index and the fit check on;
// funcs, if set, wrap the client.
func newRoomEnv(t *testing.T, funcs *interceptor.Funcs, objs ...client.Object) *taskEnv {
	s := testScheme(t)
	project := testProject()
	project.Spec.MaxConcurrentRuns = 1
	var c client.Client = fake.NewClientBuilder().WithScheme(s).
		WithObjects(append([]client.Object{project}, objs...)...).
		WithStatusSubresource(&aiv1.AgentProject{}, &aiv1.AgentTask{}).
		WithIndex(&corev1.Pod{}, podNodeNameField, indexPodNodeName).
		Build()
	if funcs != nil {
		c = interceptor.NewClient(c.(client.WithWatch), *funcs)
	}
	e := &taskEnv{t: t, c: c, now: t0, ctx: context.Background()}
	e.r = &AgentTaskReconciler{Client: c, Scheme: s, Now: func() time.Time { return e.now }, NodeFit: true}
	return e
}

func roomNode(name, mem string) *corev1.Node {
	n := fitNode(name, "16", mem)
	return &n
}

// ciPod is a bound pod of another namespace that is no agent pod.
func ciPod(node, mem string) *corev1.Pod {
	p := fitPod("ci-job", node, "100m", mem)
	p.Namespace = "gitlab-runner"
	p.Status.Phase = corev1.PodRunning
	return &p
}

func (e *taskEnv) wantQueuedForRoom(name, prefix string) {
	e.t.Helper()
	task := e.task(name)
	if e.hasPod(name) || task.Status.Phase != aiv1.TaskPhaseQueued || !strings.HasPrefix(task.Status.Message, prefix) || task.Status.QueuedAt == nil {
		e.t.Fatalf("%s: pod %v, phase %s, message %q, queuedAt %v", name, e.hasPod(name), task.Status.Phase, task.Status.Message, task.Status.QueuedAt)
	}
}

func TestRoomPodThatFitsStarts(t *testing.T) {
	e := newRoomEnv(t, nil, roomNode("mbp", "16Gi"), queueTask("m6", 6, 60, ""))
	e.reconcile("m6")
	if !e.hasPod("m6") || e.task("m6").Status.QueuedAt != nil {
		t.Fatal("m6 must start")
	}
}

func TestRoomCIPodFillsNodeAndTaskQueuesUntilItEnds(t *testing.T) {
	ci := ciPod("mbp", "16Gi")
	e := newRoomEnv(t, nil, roomNode("mbp", "16Gi"), ci, queueTask("m6", 6, 60, ""))
	if res := e.reconcile("m6"); res.RequeueAfter != queueRetry {
		t.Fatalf("requeue %v", res.RequeueAfter)
	}
	e.wantQueuedForRoom("m6", "waiting for room on mbp (needs ")
	// The CI job ends: the next retry starts the task.
	ci.Status.Phase = corev1.PodSucceeded
	if err := e.c.Status().Update(e.ctx, ci); err != nil {
		t.Fatal(err)
	}
	e.reconcile("m6")
	if !e.hasPod("m6") {
		t.Fatalf("m6 must start once the CI pod is done: %q", e.task("m6").Status.Message)
	}
}

// unboundAgentPod is a Pending agent pod without a node, controlled by
// owner (nil: no owner reference).
func unboundAgentPod(owner *aiv1.AgentTask) *corev1.Pod {
	p := fitPod("other-pod", "", "100m", "16Gi")
	p.Labels = map[string]string{"app.kubernetes.io/name": "ai-agent", "app.kubernetes.io/managed-by": "ai-operator"}
	p.Status.Phase = corev1.PodPending
	if owner != nil {
		p.Name = owner.Name
		p.OwnerReferences = []metav1.OwnerReference{{APIVersion: aiv1.GroupVersion.String(), Kind: "AgentTask",
			Name: owner.Name, UID: owner.UID, Controller: ptr.To(true)}}
	}
	return &p
}

func TestRoomUnboundAgentPodCounts(t *testing.T) {
	other := queueTask("other", 7, 70, aiv1.TaskPhaseIdle)
	e := newRoomEnv(t, nil, roomNode("mbp", "16Gi"), other, unboundAgentPod(other), queueTask("m6", 6, 60, ""))
	e.reconcile("m6")
	e.wantQueuedForRoom("m6", "waiting for room on mbp")
}

func TestRoomForgedUnboundPodIsIgnored(t *testing.T) {
	stranger := queueTask("gone", 7, 70, "")
	wrongUID := queueTask("other", 7, 70, "")
	wrongUID.UID = "uid-of-a-deleted-task"
	for name, pod := range map[string]*corev1.Pod{
		"labels only":     unboundAgentPod(nil),
		"missing owner":   unboundAgentPod(stranger),
		"owner UID wrong": unboundAgentPod(wrongUID),
		"other pod name":  renamed(unboundAgentPod(queueTask("other", 7, 70, ""))),
	} {
		e := newRoomEnv(t, nil, roomNode("mbp", "16Gi"), queueTask("other", 7, 70, ""), pod, queueTask("m6", 6, 60, ""))
		e.reconcile("m6")
		if !e.hasPod("m6") {
			t.Errorf("%s: m6 must start, a forged pod uses no room: %q", name, e.task("m6").Status.Message)
		}
	}
}

func TestRoomWorkspaceNodeOnly(t *testing.T) {
	task := queueTask("m6", 6, 60, "")
	pvc := buildWorkspaceClaim(task, testProject().Spec.WithDefaults())
	pvc.Annotations = map[string]string{selectedNodeAnnotation: "mbp"}
	// big has room, but the workspace lives on the full mbp.
	e := newRoomEnv(t, nil, roomNode("mbp", "16Gi"), ciPod("mbp", "16Gi"), roomNode("big", "256Gi"), pvc, task)
	e.reconcile("m6")
	e.wantQueuedForRoom("m6", "waiting for room on mbp")
}

func TestRoomWithoutSelectorChecksEverySchedulableNode(t *testing.T) {
	cordoned := roomNode("idle", "256Gi")
	cordoned.Spec.Unschedulable = true
	e := newRoomEnv(t, nil, roomNode("mbp", "16Gi"), ciPod("mbp", "16Gi"), cordoned, roomNode("big", "64Gi"), queueTask("m6", 6, 60, ""))
	e.reconcile("m6")
	if !e.hasPod("m6") {
		t.Fatal("m6 must start: big has room")
	}

	e = newRoomEnv(t, nil, roomNode("mbp", "16Gi"), ciPod("mbp", "16Gi"), cordoned, queueTask("m7", 6, 70, ""))
	e.reconcile("m7")
	e.wantQueuedForRoom("m7", "waiting for room on mbp")
}

func TestRoomProjectCapComesFirst(t *testing.T) {
	e := newRoomEnv(t, nil, roomNode("mbp", "16Gi"), ciPod("mbp", "16Gi"), holder(), queueTask("m6", 6, 60, ""))
	e.reconcile("m6")
	e.wantQueuedForRoom("m6", "waiting for capacity (1/1 runs in flight)")
}

func TestRoomCheckOffStartsTask(t *testing.T) {
	e := newRoomEnv(t, nil, roomNode("mbp", "16Gi"), ciPod("mbp", "16Gi"), queueTask("m6", 6, 60, ""))
	e.r.NodeFit = false
	e.reconcile("m6")
	if !e.hasPod("m6") {
		t.Fatal("without the nodes permission the task starts")
	}
}

func TestRoomFailingNodeListFallsBack(t *testing.T) {
	funcs := &interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		if _, ok := list.(*corev1.NodeList); ok {
			return errors.New("forbidden")
		}
		return c.List(ctx, list, opts...)
	}}
	e := newRoomEnv(t, funcs, roomNode("mbp", "16Gi"), ciPod("mbp", "16Gi"), queueTask("m6", 6, 60, ""))
	e.reconcile("m6")
	if !e.hasPod("m6") || !e.r.roomFallbackLogged.Load() {
		t.Fatal("a failed node list lets the task start and is logged")
	}
}

func TestRoomPilotSkipsCheck(t *testing.T) {
	pilot := queueTask("pilot", 6, 5, "")
	pilot.Spec.Type = aiv1.TaskTypeCoordinate
	e := newRoomEnv(t, nil, roomNode("mbp", "16Gi"), ciPod("mbp", "16Gi"), pilot)
	e.reconcile("pilot")
	if !e.hasPod("pilot") {
		t.Fatal("a pilot never waits for room")
	}
}

func TestRoomRunThatLostItsPodKeepsItsSlotWhileWaiting(t *testing.T) {
	lost := queueTask("m9", 9, 90, aiv1.TaskPhaseRunning)
	lost.Status.Run.ActiveRunRequest = lost.Spec.RunRequest
	e := newRoomEnv(t, nil, roomNode("mbp", "16Gi"), ciPod("mbp", "16Gi"), lost, queueTask("m6", 6, 60, aiv1.TaskPhaseQueued))
	e.reconcile("m9")
	task := e.task("m9")
	if e.hasPod("m9") || task.Status.Phase != aiv1.TaskPhaseRunning || !strings.HasPrefix(task.Status.Message, "waiting for room on mbp") {
		t.Fatalf("m9 must stay Running and wait for room: phase %s, message %q", task.Status.Phase, task.Status.Message)
	}
	// The better-ranked queued task does not take the lost run's slot.
	e.reconcile("m6")
	if got := e.task("m6").Status.Message; e.hasPod("m6") || !strings.HasPrefix(got, "waiting for capacity (1/1 runs in flight)") {
		t.Fatalf("m6 must wait for the slot, message %q", got)
	}
}

// renamed gives the pod another name than its owner task: a copy of a real
// agent pod's owner reference.
func renamed(p *corev1.Pod) *corev1.Pod {
	p.Name = "copy-" + p.Name
	return p
}

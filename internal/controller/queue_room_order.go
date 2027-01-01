package controller

import (
	"context"
	"maps"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

// roomClaim is a queued task of some project that its project would admit
// and that ranks ahead of the task being checked (aiv1.RoomLess).
type roomClaim struct {
	task *aiv1.AgentTask
	// pod is the pod the task would start.
	pod *corev1.Pod
	// workspaceNode is the node its workspace is bound to, if any.
	workspaceNode string
}

// waitsFor reports whether the claim wants room on the node: the node is
// eligible for its pod, large enough to ever hold it, and holds its
// workspace, if it has one yet.
func (c roomClaim) waitsFor(n *corev1.Node) bool {
	return nodeEligible(c.pod, n) && fits(podRequests(c.pod), n.Status.Allocatable) &&
		(c.workspaceNode == "" || c.workspaceNode == n.Name)
}

// behindClaims decides a pod that fits node (with free room) before the
// claims are counted. Each claim holds its requests on every node it waits
// for; the pod is blocked when no node has room for it after them. The
// message then names the first claim on node that leaves too little room.
func behindClaims(pod *corev1.Pod, nodes []corev1.Node, podsByNode map[string][]corev1.Pod, claims []roomClaim,
	node string, free corev1.ResourceList) (string, bool) {
	reserved := map[string][]corev1.Pod{}
	var onNode []roomClaim
	for i := range nodes {
		n := &nodes[i]
		reserved[n.Name] = slices.Clip(podsByNode[n.Name])
		for _, c := range claims {
			if c.waitsFor(n) {
				reserved[n.Name] = append(reserved[n.Name], *c.pod)
				if n.Name == node {
					onNode = append(onNode, c)
				}
			}
		}
	}
	if _, _, ok := nodeFit(pod, nodes, reserved); ok {
		return "", false
	}
	need, left := podRequests(pod), maps.Clone(free)
	for _, c := range onNode {
		for name, q := range podRequests(c.pod) {
			l := left[name].DeepCopy()
			l.Sub(q)
			left[name] = l
		}
		if !fits(need, left) {
			return roomMessage(node, need, free, left) + ", behind " + c.task.Spec.ProjectRef + " " + describeTask(c.task), true
		}
	}
	// Unreachable: node fits before the claims and not after them.
	return roomMessage(node, need, free, left), true
}

// betterCandidates are the tasks of all projects that compete for room ahead
// of the task, best first: each project's candidates, the queued tasks its
// cap would admit in QueueLess order (as admit decides), that rank ahead of
// the task by RoomLess. The task counts as queued now if it is not yet.
func (r *AgentTaskReconciler) betterCandidates(ctx context.Context, task *aiv1.AgentTask, now time.Time) ([]roomClaim, error) {
	self := task
	if self.Status.QueuedAt == nil {
		self = task.DeepCopy()
		self.Status.QueuedAt = &metav1.Time{Time: now}
	}
	var all aiv1.AgentTaskList
	if err := r.List(ctx, &all); err != nil {
		return nil, err
	}
	groups := map[types.NamespacedName][]aiv1.AgentTask{}
	for _, t := range all.Items {
		if t.Spec.ProjectRef != "" {
			key := types.NamespacedName{Namespace: t.Namespace, Name: t.Spec.ProjectRef}
			groups[key] = append(groups[key], t)
		}
	}
	var claims []roomClaim
	for key, tasks := range groups {
		var project aiv1.AgentProject
		if err := r.Get(ctx, key, &project); apierrors.IsNotFound(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		spec := r.projectSpec(&project)
		// The task itself is neither a candidate nor counted as running, as
		// in queueCheck.
		mine := &aiv1.AgentTask{}
		if key.Namespace == task.Namespace {
			mine = task
		}
		var queued []*aiv1.AgentTask
		for i := range tasks {
			t := &tasks[i]
			if t.Name != mine.Name && t.Status.Phase == aiv1.TaskPhaseQueued && t.Spec.Type != aiv1.TaskTypeCoordinate &&
				wantsSlot(t, now, spec.Lifecycle.MaxRunsPerTask) {
				queued = append(queued, t)
			}
		}
		slices.SortFunc(queued, queueCmp(aiv1.QueueLess))
		slots := max(int(spec.MaxConcurrentRuns)-runningTasks(tasks, mine), 0)
		// The task passed admit, so it is in its project's top slots: its
		// siblings get the others. A sibling QueueLess puts behind it is no
		// candidate, else each would wait for the other forever.
		if key.Namespace == task.Namespace && key.Name == task.Spec.ProjectRef {
			slots = max(slots-1, 0)
		}
		for _, t := range queued[:min(slots, len(queued))] {
			if !aiv1.RoomLess(t, self) {
				continue
			}
			var claim corev1.PersistentVolumeClaim
			err := r.Get(ctx, types.NamespacedName{Namespace: t.Namespace, Name: naming.Workspace(t.Name)}, &claim)
			if client.IgnoreNotFound(err) != nil {
				return nil, err
			}
			pod := buildPodWithBroker(t, spec, r.DeskURL, r.crossRepoLists(), r.AgentLanguage, projectGitIdentity(&project), r.PilotRead, r.Broker)
			if err := brokerPodError(pod); err != nil {
				return nil, err
			}
			claims = append(claims, roomClaim{task: t, workspaceNode: claim.Annotations[selectedNodeAnnotation], pod: pod})
		}
	}
	byRoom := queueCmp(aiv1.RoomLess)
	slices.SortFunc(claims, func(a, b roomClaim) int { return byRoom(a.task, b.task) })
	return claims, nil
}

// queueCmp turns a task order into a sort function.
func queueCmp(less func(a, b *aiv1.AgentTask) bool) func(a, b *aiv1.AgentTask) int {
	return func(a, b *aiv1.AgentTask) int {
		switch {
		case less(a, b):
			return -1
		case less(b, a):
			return 1
		}
		return 0
	}
}

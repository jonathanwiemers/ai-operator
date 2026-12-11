package controller

import (
	"context"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// selectedNodeAnnotation is set by the scheduler on a WaitForFirstConsumer
// claim: the workspace lives on that node from then on.
const selectedNodeAnnotation = "volume.kubernetes.io/selected-node"

// roomReadTimeout bounds the cache reads of one fit check.
const roomReadTimeout = 10 * time.Second

// roomCheck reports whether the task's new pod fits a node it may run on,
// and the queue message and node if it does not. Better-ranked candidates
// of every project (betterCandidates) hold their room first, so a small task
// cannot take what a larger one ahead of it waits for. Without the nodes
// permission (NodeFit off) or when a read fails, it lets the pod start: the
// project cap alone applies then, as before the check existed.
func (r *AgentTaskReconciler) roomCheck(ctx context.Context, task *aiv1.AgentTask, pvc *corev1.PersistentVolumeClaim, pod *corev1.Pod) (ok bool, msg, node string) {
	if !r.NodeFit {
		return true, "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, roomReadTimeout)
	defer cancel()
	nodes, podsByNode, err := r.roomData(ctx, pvc)
	var better []roomClaim
	if err == nil {
		better, err = r.betterCandidates(ctx, task, r.now())
	}
	if err != nil {
		if !r.roomFallbackLogged.Swap(true) {
			log.FromContext(ctx).Error(err, "node fit check off: cannot read nodes, pods or tasks, project caps only")
		}
		return true, "", ""
	}
	node, free, ok := nodeFit(pod, nodes, podsByNode)
	if !ok {
		return false, roomMessage(node, podRequests(pod), free, free), node
	}
	if msg, blocked := behindClaims(pod, nodes, podsByNode, better, node, free); blocked {
		return false, msg, node
	}
	return true, "", ""
}

// roomData reads the candidate nodes (only the workspace's node once it has
// one) and the pods that use room on each: the pods bound to it, and the
// operator's agent pods the scheduler has not placed yet, on every node they
// may go to.
func (r *AgentTaskReconciler) roomData(ctx context.Context, pvc *corev1.PersistentVolumeClaim) ([]corev1.Node, map[string][]corev1.Pod, error) {
	var nodeList corev1.NodeList
	if err := r.List(ctx, &nodeList); err != nil {
		return nil, nil, err
	}
	nodes := nodeList.Items
	if pvc != nil && pvc.Annotations[selectedNodeAnnotation] != "" {
		want := pvc.Annotations[selectedNodeAnnotation]
		nodes = nil
		for _, n := range nodeList.Items {
			if n.Name == want {
				nodes = append(nodes, n)
			}
		}
	}
	var unbound corev1.PodList
	if err := r.List(ctx, &unbound, client.MatchingFields{podNodeNameField: ""},
		client.MatchingLabels{"app.kubernetes.io/name": "ai-agent", "app.kubernetes.io/managed-by": "ai-operator"}); err != nil {
		return nil, nil, err
	}
	// Labels and owner references can be copied by anyone who may create
	// pods: an unbound pod counts only if its controller is an AgentTask
	// that exists and the pod has the task's name, as buildPod names it. A
	// namespace holds one pod of that name, so a copy cannot add room.
	owned := map[types.UID]bool{}
	for i := range unbound.Items {
		p := &unbound.Items[i]
		ref := metav1.GetControllerOf(p)
		if ref == nil || ref.Kind != "AgentTask" || ref.APIVersion != aiv1.GroupVersion.String() || ref.Name != p.Name {
			continue
		}
		var owner aiv1.AgentTask
		err := r.Get(ctx, types.NamespacedName{Namespace: p.Namespace, Name: ref.Name}, &owner)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		owned[p.UID] = owner.UID == ref.UID
	}
	podsByNode := map[string][]corev1.Pod{}
	for i := range nodes {
		n := &nodes[i]
		var pods corev1.PodList
		if err := r.List(ctx, &pods, client.MatchingFields{podNodeNameField: n.Name}); err != nil {
			return nil, nil, err
		}
		podsByNode[n.Name] = pods.Items
		for j := range unbound.Items {
			if p := &unbound.Items[j]; owned[p.UID] && nodeEligible(p, n) {
				podsByNode[n.Name] = append(podsByNode[n.Name], *p)
			}
		}
	}
	return nodes, podsByNode, nil
}

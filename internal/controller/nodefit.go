package controller

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-logr/logr"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The fit check compares CPU and memory the way the scheduler does: a pod's
// requests against a node's allocatable minus the requests of the pods
// already bound to it.

// podNodeNameField indexes pods by spec.nodeName; unbound pods are indexed
// under "".
const podNodeNameField = "spec.nodeName"

// fitResources are the resources the fit check compares.
var fitResources = []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory}

func indexPodNodeName(obj client.Object) []string {
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return nil
	}
	return []string{pod.Spec.NodeName}
}

// podRequests is the pod's effective CPU and memory request: the larger of
// the sum of its containers and its largest init container, plus its
// overhead. A container without a request but with a limit requests its
// limit, as the API server defaults it: a pod built here, not yet created,
// is counted as the scheduler will see it.
func podRequests(pod *corev1.Pod) corev1.ResourceList {
	out := corev1.ResourceList{}
	for _, name := range fitResources {
		var sum resource.Quantity
		for i := range pod.Spec.Containers {
			if q, ok := containerRequest(&pod.Spec.Containers[i], name); ok {
				sum.Add(q)
			}
		}
		for i := range pod.Spec.InitContainers {
			if q, ok := containerRequest(&pod.Spec.InitContainers[i], name); ok && q.Cmp(sum) > 0 {
				sum = q.DeepCopy()
			}
		}
		if q, ok := pod.Spec.Overhead[name]; ok {
			sum.Add(q)
		}
		out[name] = sum
	}
	return out
}

// containerRequest is the container's request for the resource, or its
// limit when it sets no request.
func containerRequest(c *corev1.Container, name corev1.ResourceName) (resource.Quantity, bool) {
	if q, ok := c.Resources.Requests[name]; ok {
		return q, true
	}
	q, ok := c.Resources.Limits[name]
	return q, ok
}

// nodeEligible reports whether the pod may run on the node at all: the node
// matches its nodeSelector, its NoSchedule/NoExecute taints are tolerated,
// and it is Ready and not cordoned.
func nodeEligible(pod *corev1.Pod, node *corev1.Node) bool {
	if node.Spec.Unschedulable {
		return false
	}
	if !labels.SelectorFromSet(pod.Spec.NodeSelector).Matches(labels.Set(node.Labels)) {
		return false
	}
	ready := false
	for _, c := range node.Status.Conditions {
		if c.Type == corev1.NodeReady {
			ready = c.Status == corev1.ConditionTrue
		}
	}
	if !ready {
		return false
	}
	for i := range node.Spec.Taints {
		taint := &node.Spec.Taints[i]
		if taint.Effect != corev1.TaintEffectNoSchedule && taint.Effect != corev1.TaintEffectNoExecute {
			continue
		}
		tolerated := false
		for j := range pod.Spec.Tolerations {
			if pod.Spec.Tolerations[j].ToleratesTaint(logr.Discard(), taint, false) {
				tolerated = true
				break
			}
		}
		if !tolerated {
			return false
		}
	}
	return true
}

// nodeFree is the node's allocatable CPU and memory minus the requests of
// its pods that have not finished. It can be negative.
func nodeFree(node *corev1.Node, pods []corev1.Pod) corev1.ResourceList {
	free := corev1.ResourceList{}
	for _, name := range fitResources {
		free[name] = node.Status.Allocatable[name].DeepCopy()
	}
	for i := range pods {
		p := &pods[i]
		if p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
			continue
		}
		for name, q := range podRequests(p) {
			f := free[name]
			f.Sub(q)
			free[name] = f
		}
	}
	return free
}

// fits reports whether need fits into free for every compared resource.
func fits(need, free corev1.ResourceList) bool {
	for _, name := range fitResources {
		if n, f := need[name], free[name]; n.Cmp(f) > 0 {
			return false
		}
	}
	return true
}

// nodeFit finds a node with room for the pod. Of several that fit, it names
// the one with the most free memory (ties by name); the scheduler still
// places the pod. When none fits, it returns the eligible node with the most
// free memory and ok=false; with no eligible node, "" and nil.
func nodeFit(pod *corev1.Pod, nodes []corev1.Node, podsByNode map[string][]corev1.Pod) (node string, free corev1.ResourceList, ok bool) {
	need := podRequests(pod)
	for i := range nodes {
		n := &nodes[i]
		if !nodeEligible(pod, n) {
			continue
		}
		f := nodeFree(n, podsByNode[n.Name])
		nf := fits(need, f)
		better := node == "" || nf && !ok
		if !better && nf == ok {
			c := f.Memory().Cmp(*free.Memory())
			better = c > 0 || c == 0 && n.Name < node
		}
		if better {
			node, free, ok = n.Name, f, nf
		}
	}
	return node, free, ok
}

// roomMessage is the queue message of a task whose pod fits no node: it
// shows the node's free room for each resource where need exceeds left,
// which is free minus the room better-ranked tasks wait for.
func roomMessage(node string, need, free, left corev1.ResourceList) string {
	if node == "" {
		return "waiting for a node that matches agents.nodeSelector and tolerations"
	}
	var parts []string
	if n, f := need[corev1.ResourceMemory], free[corev1.ResourceMemory]; n.Cmp(left[corev1.ResourceMemory]) > 0 {
		parts = append(parts, fmt.Sprintf("needs %s memory, %s free", gibibytes(n), gibibytes(f)))
	}
	if n, f := need[corev1.ResourceCPU], free[corev1.ResourceCPU]; n.Cmp(left[corev1.ResourceCPU]) > 0 {
		parts = append(parts, fmt.Sprintf("needs %dm cpu, %dm free", n.MilliValue(), max(f.MilliValue(), 0)))
	}
	return fmt.Sprintf("waiting for room on %s (%s)", node, strings.Join(parts, "; "))
}

// gibibytes writes a memory amount in Gi with at most one decimal; negative
// amounts (an overcommitted node) are written as 0Gi.
func gibibytes(q resource.Quantity) string {
	gi := max(q.AsApproximateFloat64(), 0) / (1 << 30)
	return strings.TrimSuffix(strconv.FormatFloat(gi, 'f', 1, 64), ".0") + "Gi"
}

// NodeAccess reports whether the operator may list and watch nodes, which
// the fit check reads from the cache. It asks the API server with
// SelfSubjectAccessReviews, which every authenticated user may create.
func NodeAccess(ctx context.Context, c client.Client) (bool, error) {
	for _, verb := range []string{"list", "watch"} {
		review := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &authorizationv1.ResourceAttributes{Verb: verb, Resource: "nodes"},
		}}
		if err := c.Create(ctx, review); err != nil {
			return false, err
		}
		if !review.Status.Allowed {
			return false, nil
		}
	}
	return true, nil
}

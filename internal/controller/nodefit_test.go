package controller

import (
	"context"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func res(cpu, mem string) corev1.ResourceList {
	return corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu), corev1.ResourceMemory: resource.MustParse(mem)}
}

func fitNode(name, cpu, mem string) corev1.Node {
	return corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{"kubernetes.io/arch": "amd64"}},
		Status: corev1.NodeStatus{
			Allocatable: res(cpu, mem),
			Conditions:  []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
		},
	}
}

// fitPod is a pod with one container requesting cpu and mem, bound to node.
func fitPod(name, node, cpu, mem string) corev1.Pod {
	return corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec: corev1.PodSpec{NodeName: node, Containers: []corev1.Container{
			{Name: "c", Resources: corev1.ResourceRequirements{Requests: res(cpu, mem)}},
		}},
	}
}

func TestPodRequests(t *testing.T) {
	p := fitPod("p", "", "500m", "1Gi")
	p.Spec.Containers = append(p.Spec.Containers, corev1.Container{Name: "d", Resources: corev1.ResourceRequirements{Requests: res("100m", "512Mi")}})
	p.Spec.InitContainers = []corev1.Container{{Name: "init", Resources: corev1.ResourceRequirements{Requests: res("200m", "2Gi")}}}
	got := podRequests(&p)
	// CPU: sum 600m beats init 200m; memory: init 2Gi beats sum 1.5Gi.
	if got.Cpu().MilliValue() != 600 || got.Memory().Cmp(resource.MustParse("2Gi")) != 0 {
		t.Fatalf("requests %v", got)
	}
	p.Spec.Overhead = res("50m", "128Mi")
	got = podRequests(&p)
	if got.Cpu().MilliValue() != 650 || got.Memory().Cmp(resource.MustParse("2176Mi")) != 0 {
		t.Fatalf("requests with overhead %v", got)
	}
}

func TestPodRequestsDefaultsMissingRequestToLimit(t *testing.T) {
	p := fitPod("p", "", "500m", "1Gi")
	// The agent container sets only a memory limit: the API server makes it
	// the request too.
	p.Spec.Containers = append(p.Spec.Containers, corev1.Container{Name: "agent",
		Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("4Gi")}}})
	p.Spec.InitContainers = []corev1.Container{{Name: "init",
		Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")}}}}
	got := podRequests(&p)
	if got.Cpu().MilliValue() != 2000 || got.Memory().Cmp(resource.MustParse("5Gi")) != 0 {
		t.Fatalf("requests %v, want cpu 2 and memory 5Gi", got)
	}
}

func TestNodeEligible(t *testing.T) {
	pod := fitPod("p", "", "1", "1Gi")
	pod.Spec.NodeSelector = map[string]string{"kubernetes.io/arch": "amd64"}
	pod.Spec.Tolerations = []corev1.Toleration{{Key: "agents", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule}}
	cases := map[string]struct {
		edit func(*corev1.Node)
		want bool
	}{
		"plain":              {func(*corev1.Node) {}, true},
		"selector mismatch":  {func(n *corev1.Node) { n.Labels["kubernetes.io/arch"] = "arm64" }, false},
		"cordoned":           {func(n *corev1.Node) { n.Spec.Unschedulable = true }, false},
		"not ready":          {func(n *corev1.Node) { n.Status.Conditions[0].Status = corev1.ConditionFalse }, false},
		"no ready condition": {func(n *corev1.Node) { n.Status.Conditions = nil }, false},
		"tolerated taint": {func(n *corev1.Node) {
			n.Spec.Taints = []corev1.Taint{{Key: "agents", Effect: corev1.TaintEffectNoSchedule}}
		}, true},
		"untolerated taint": {func(n *corev1.Node) {
			n.Spec.Taints = []corev1.Taint{{Key: "gpu", Effect: corev1.TaintEffectNoSchedule}}
		}, false},
		"NoExecute taint": {func(n *corev1.Node) {
			n.Spec.Taints = []corev1.Taint{{Key: "gpu", Effect: corev1.TaintEffectNoExecute}}
		}, false},
		"PreferNoSchedule ok": {func(n *corev1.Node) {
			n.Spec.Taints = []corev1.Taint{{Key: "gpu", Effect: corev1.TaintEffectPreferNoSchedule}}
		}, true},
	}
	for name, tc := range cases {
		n := fitNode("mbp", "4", "16Gi")
		tc.edit(&n)
		if got := nodeEligible(&pod, &n); got != tc.want {
			t.Errorf("%s: eligible %v, want %v", name, got, tc.want)
		}
	}
}

func TestNodeFit(t *testing.T) {
	pod := fitPod("new", "", "500m", "3Gi")
	done := fitPod("done", "mbp", "4", "16Gi")
	done.Status.Phase = corev1.PodSucceeded
	failed := fitPod("failed", "mbp", "4", "16Gi")
	failed.Status.Phase = corev1.PodFailed
	cordoned := fitNode("big", "64", "256Gi")
	cordoned.Spec.Unschedulable = true
	cases := []struct {
		name     string
		nodes    []corev1.Node
		pods     map[string][]corev1.Pod
		wantNode string
		wantOK   bool
		wantMsg  string
	}{
		{name: "empty node fits", nodes: []corev1.Node{fitNode("mbp", "4", "16Gi")}, wantNode: "mbp", wantOK: true},
		{name: "full node", nodes: []corev1.Node{fitNode("mbp", "4", "16Gi")},
			pods:     map[string][]corev1.Pod{"mbp": {fitPod("a", "mbp", "1", "14Gi")}},
			wantNode: "mbp", wantMsg: "waiting for room on mbp (needs 3Gi memory, 2Gi free)"},
		{name: "finished pods ignored", nodes: []corev1.Node{fitNode("mbp", "4", "16Gi")},
			pods: map[string][]corev1.Pod{"mbp": {done, failed}}, wantNode: "mbp", wantOK: true},
		{name: "cpu short, memory fits", nodes: []corev1.Node{fitNode("mbp", "2", "16Gi")},
			pods:     map[string][]corev1.Pod{"mbp": {fitPod("a", "mbp", "1700m", "1Gi")}},
			wantNode: "mbp", wantMsg: "waiting for room on mbp (needs 500m cpu, 300m free)"},
		{name: "both short", nodes: []corev1.Node{fitNode("mbp", "2", "4Gi")},
			pods:     map[string][]corev1.Pod{"mbp": {fitPod("a", "mbp", "1700m", "2867Mi")}},
			wantNode: "mbp", wantMsg: "waiting for room on mbp (needs 3Gi memory, 1.2Gi free; needs 500m cpu, 300m free)"},
		{name: "most free memory wins", nodes: []corev1.Node{fitNode("a", "4", "8Gi"), fitNode("b", "4", "16Gi"), fitNode("c", "4", "16Gi")},
			wantNode: "b", wantOK: true},
		{name: "fitting node beats a roomier full one", nodes: []corev1.Node{fitNode("a", "4", "8Gi"), fitNode("b", "1", "64Gi")},
			pods:     map[string][]corev1.Pod{"b": {fitPod("x", "b", "1", "1Gi")}},
			wantNode: "a", wantOK: true},
		{name: "none fits names the roomiest", nodes: []corev1.Node{fitNode("a", "4", "4Gi"), fitNode("b", "4", "4608Mi")},
			pods:     map[string][]corev1.Pod{"a": {fitPod("x", "a", "1", "2Gi")}, "b": {fitPod("y", "b", "1", "3Gi")}},
			wantNode: "a", wantMsg: "waiting for room on a (needs 3Gi memory, 2Gi free)"},
		{name: "no eligible node", nodes: []corev1.Node{cordoned},
			wantMsg: "waiting for a node that matches agents.nodeSelector and tolerations"},
	}
	for _, tc := range cases {
		node, free, ok := nodeFit(&pod, tc.nodes, tc.pods)
		if node != tc.wantNode || ok != tc.wantOK {
			t.Errorf("%s: node %q ok %v, want %q %v", tc.name, node, ok, tc.wantNode, tc.wantOK)
			continue
		}
		if !ok {
			if msg := roomMessage(node, podRequests(&pod), free, free); msg != tc.wantMsg {
				t.Errorf("%s: message %q, want %q", tc.name, msg, tc.wantMsg)
			}
		}
	}
}

func TestRoomMessageClampsOvercommittedNode(t *testing.T) {
	if got := roomMessage("mbp", res("1", "3Gi"), res("-1", "-1Gi"), res("-1", "-1Gi")); got != "waiting for room on mbp (needs 3Gi memory, 0Gi free; needs 1000m cpu, 0m free)" {
		t.Fatal(got)
	}
}

func TestIndexPodNodeName(t *testing.T) {
	p := fitPod("p", "mbp", "1", "1Gi")
	if got := indexPodNodeName(&p); len(got) != 1 || got[0] != "mbp" {
		t.Fatalf("index %v", got)
	}
	unbound := fitPod("u", "", "1", "1Gi")
	if got := indexPodNodeName(&unbound); len(got) != 1 || got[0] != "" {
		t.Fatalf("unbound index %v", got)
	}
	if got := indexPodNodeName(&corev1.Node{}); got != nil {
		t.Fatalf("non-pod index %v", got)
	}
}

func TestNodeAccess(t *testing.T) {
	review := func(deny string) client.Client {
		return interceptor.NewClient(fake.NewClientBuilder().Build(), interceptor.Funcs{
			Create: func(_ context.Context, _ client.WithWatch, obj client.Object, _ ...client.CreateOption) error {
				r := obj.(*authorizationv1.SelfSubjectAccessReview)
				r.Status.Allowed = r.Spec.ResourceAttributes.Verb != deny
				return nil
			},
		})
	}
	if ok, err := NodeAccess(context.Background(), review("")); !ok || err != nil {
		t.Fatalf("all allowed: %v %v", ok, err)
	}
	if ok, err := NodeAccess(context.Background(), review("watch")); ok || err != nil {
		t.Fatalf("watch denied: %v %v", ok, err)
	}
}

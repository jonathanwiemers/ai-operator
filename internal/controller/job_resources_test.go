package controller

import (
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

func newJob(name, client string) *aiv1.AgentJob {
	return &aiv1.AgentJob{
		Name: name, Namespace: ns, UID: types.UID("uid-" + name), CreationTimestamp: metav1.NewTime(t0),
		Spec: aiv1.AgentJobSpec{ProjectRef: "shop", Client: client, Prompt: "design a postcard", Model: "sonnet",
			TimeoutSeconds: 600, MaxCostUSD: "0.50",
			MCP: aiv1.JobMCPServer{Name: "cards", URL: "https://cards.example/mcp",
				TokenSecretRef: corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "mcp"}, Key: "token"}}},
	}
}

func TestJobPod(t *testing.T) {
	spec := testProject().Spec.WithDefaults()
	spec.Agents.CacheClaimName = "cache"
	spec.Agents.LogLevel = aiv1.LogLevelDebug
	job := newJob("card-1", "paintbox")
	pod := buildJobPod(job, spec)

	runner, agent := container(pod, RunnerContainer), container(pod, AgentContainer)
	if runner == nil || agent == nil || len(pod.Spec.Containers) != 2 || len(pod.Spec.InitContainers) != 0 {
		t.Fatalf("containers %+v", pod.Spec.Containers)
	}
	if !reflect.DeepEqual(runner.Command, []string{"ai-runner", "job"}) || len(runner.EnvFrom) != 0 {
		t.Errorf("runner command %v, envFrom %v", runner.Command, runner.EnvFrom)
	}
	env := envOf(runner)
	for name, want := range map[string]string{"AI_JOB_NAME": "card-1", "AI_STATE_DIR": RunnerMountPath,
		"AI_EXCHANGE": ExchangeMountPath, "AI_AGENT_SOCKET": AgentSocket, "HOME": RunnerMountPath, "AI_LOG_LEVEL": "debug"} {
		if env[name].Value != want {
			t.Errorf("runner %s = %q, want %q", name, env[name].Value, want)
		}
	}
	if f := env["AI_JOB_NAMESPACE"].ValueFrom; f == nil || f.FieldRef == nil || f.FieldRef.FieldPath != "metadata.namespace" {
		t.Errorf("namespace %+v", env["AI_JOB_NAMESPACE"])
	}
	if v := env["AI_JOB_MCP_TOKEN"]; v.Value != "" || v.ValueFrom == nil ||
		!reflect.DeepEqual(v.ValueFrom.SecretKeyRef, &job.Spec.MCP.TokenSecretRef) {
		t.Errorf("the MCP token must be a secret reference: %+v", v)
	}
	if len(env) != 8 {
		t.Errorf("runner env %v", runner.Env)
	}
	for _, c := range pod.Spec.Containers {
		for _, e := range c.Env {
			for _, p := range []string{"GITLAB_", "AI_RESEARCH_", "CURSOR"} {
				if strings.HasPrefix(e.Name, p) {
					t.Errorf("%s has %s", c.Name, e.Name)
				}
			}
			if c.Name == AgentContainer && (e.ValueFrom != nil || e.Name == "AI_AGENT_LANGUAGE" || strings.HasPrefix(e.Name, "AI_JOB_")) {
				t.Errorf("agent env %+v", e)
			}
		}
	}
	if len(agent.EnvFrom) != 1 || agent.EnvFrom[0].SecretRef.Name != "agent-creds" {
		t.Errorf("agent envFrom %+v", agent.EnvFrom)
	}

	for _, v := range pod.Spec.Volumes {
		if v.EmptyDir == nil && v.Name != "kube-api-access" {
			t.Errorf("volume %s is no emptyDir", v.Name)
		}
	}
	for _, m := range agent.VolumeMounts {
		if m.Name == "kube-api-access" || m.Name == "runner" {
			t.Errorf("the agent mounts %s", m.Name)
		}
	}
	if d := pod.Spec.ActiveDeadlineSeconds; d == nil || *d != 720 || pod.Spec.RestartPolicy != corev1.RestartPolicyNever {
		t.Errorf("deadline %v, restart policy %s", d, pod.Spec.RestartPolicy)
	}
	want := map[string]string{"app.kubernetes.io/name": "ai-agent", "app.kubernetes.io/managed-by": "ai-operator",
		LabelProject: "shop", aiv1.LabelJob: "card-1", aiv1.LabelJobClient: "paintbox"}
	if pod.Name != naming.JobPod("card-1") || pod.Namespace != ns || !reflect.DeepEqual(pod.Labels, want) {
		t.Errorf("pod %s/%s, labels %v", pod.Namespace, pod.Name, pod.Labels)
	}
}

package controller

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

// jobLabels are the labels of a job's pod. The name label makes the agent
// NetworkPolicy apply.
func jobLabels(job *aiv1.AgentJob) map[string]string {
	return map[string]string{
		"app.kubernetes.io/name":       "ai-agent",
		"app.kubernetes.io/managed-by": "ai-operator",
		LabelProject:                   job.Spec.ProjectRef,
		aiv1.LabelJob:                  naming.LabelValue(job.Name),
		aiv1.LabelJobClient:            job.Spec.Client,
	}
}

// buildJobPod returns the pod of a job. It is laid out like a research pod,
// without the database login:
//
//   - runner: "ai-runner job" with the service account token and the token of
//     the app's MCP server, which reads the job, calls the agent and reports
//     in the job's status.
//   - agent: "ai-runner agent-server" with the agent CLI credentials only. It
//     gets no language rule: the app decides what its agent writes.
func buildJobPod(job *aiv1.AgentJob, spec aiv1.AgentProjectSpec) *corev1.Pod {
	return buildJobPodWithBroker(job, spec, PodBroker{})
}

func buildJobPodWithBroker(job *aiv1.AgentJob, spec aiv1.AgentProjectSpec, broker PodBroker) *corev1.Pod {
	return singleRunPod(singleRun{
		project: spec.GitLab.Project,
		meta:    metav1.ObjectMeta{Name: naming.JobPod(job.Name), Namespace: job.Namespace, Labels: jobLabels(job)},
		command: []string{"ai-runner", "job"},
		own: []corev1.EnvVar{
			{Name: "AI_JOB_NAME", Value: job.Name},
			namespaceEnv("AI_JOB_NAMESPACE"),
			{Name: "AI_JOB_MCP_TOKEN", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: job.Spec.MCP.TokenSecretRef.DeepCopy()}},
		},
		timeout: job.Timeout(),
	}, spec.Agents, broker)
}

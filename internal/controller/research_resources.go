package controller

import (
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/research"
)

// researchDeadlineSlack is how much longer than its timeout the pod of a
// research run or a job may live, for the runner to record the outcome.
const researchDeadlineSlack = 2 * time.Minute

// researchLabels selects the pods of a research. The research label lets the
// chart's research NetworkPolicy reach the database from these pods only.
func researchLabels(r *aiv1.AgentResearch) map[string]string {
	return map[string]string{
		"app.kubernetes.io/name":       "ai-agent",
		"app.kubernetes.io/managed-by": "ai-operator",
		LabelProject:                   r.Spec.ProjectRef,
		aiv1.LabelResearch:             naming.LabelValue(r.Name),
	}
}

// buildResearchPod returns the pod of one research run. Like a task's pod it
// has a runner and an agent container, but no git, no GitLab token and no
// workspace: its volumes are emptyDirs, and it ends with the run.
//
//   - runner: "ai-runner research" with the service account token and the
//     project's database writer login, which reads the research, calls the
//     agent and writes the result to the database.
//   - agent: "ai-runner agent-server" with the agent CLI credentials only.
func buildResearchPod(r *aiv1.AgentResearch, spec aiv1.AgentProjectSpec, runID string, db research.DatabaseConfig, language string) *corev1.Pod {
	return buildResearchPodWithBroker(r, spec, runID, db, language, PodBroker{})
}

func buildResearchPodWithBroker(r *aiv1.AgentResearch, spec aiv1.AgentProjectSpec, runID string, db research.DatabaseConfig, language string, broker PodBroker) *corev1.Pod {
	// The controller checked the writer login before.
	login := spec.Research.WriterSecret.WithDefaults()
	secretKey := func(key string) *corev1.EnvVarSource {
		return &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
			Name: login.Name, Key: key,
		}}
	}
	return singleRunPod(singleRun{
		project: spec.GitLab.Project,
		meta: metav1.ObjectMeta{
			Name:      naming.ResearchPod(r.Name, runID),
			Namespace: r.Namespace,
			Labels:    researchLabels(r),
		},
		command: []string{"ai-runner", "research"},
		own: []corev1.EnvVar{
			{Name: "AI_RESEARCH_NAME", Value: r.Name},
			namespaceEnv("AI_RESEARCH_NAMESPACE"),
			{Name: "AI_RESEARCH_RUN_ID", Value: runID},
		},
		extra: []corev1.EnvVar{
			{Name: "AI_RESEARCH_DB_HOST", Value: db.Host},
			{Name: "AI_RESEARCH_DB_PORT", Value: strconv.Itoa(db.Port)},
			{Name: "AI_RESEARCH_DB_NAME", Value: db.Name},
			{Name: "AI_RESEARCH_DB_SSLMODE", Value: db.SSLMode},
			{Name: "AI_RESEARCH_DB_USER", ValueFrom: secretKey(login.UsernameKey)},
			{Name: "AI_RESEARCH_DB_PASSWORD", ValueFrom: secretKey(login.PasswordKey)},
		},
		timeout:  r.Spec.Timeout(),
		language: language,
	}, spec.Agents, broker)
}

// singleRun is what differs between the pods of a research run and a job.
type singleRun struct {
	meta metav1.ObjectMeta
	// project is the GitLab project used for the agent-only broker grant.
	project string
	// command of the runner container.
	command []string
	// own and extra are the runner's environment before and after the
	// variables both kinds of pod have.
	own, extra []corev1.EnvVar
	// timeout of the run; the pod may live researchDeadlineSlack longer.
	timeout time.Duration
	// language the agent writes in; empty sets no rule.
	language string
}

// singleRunPod is the layout of a pod that ends with its one run: a runner
// and an agent container on emptyDirs, without git, GitLab token, workspace
// PVC or caches.
func singleRunPod(run singleRun, agents aiv1.AgentsSpec, broker PodBroker) *corev1.Pod {
	broker = broker.forAgents(agents)
	runnerEnv := append(run.own, []corev1.EnvVar{
		{Name: "AI_STATE_DIR", Value: RunnerMountPath},
		{Name: "AI_EXCHANGE", Value: ExchangeMountPath},
		{Name: "AI_AGENT_SOCKET", Value: AgentSocket},
		{Name: "HOME", Value: RunnerMountPath},
	}...)
	runnerEnv = append(runnerEnv, run.extra...)
	runnerEnv = append(runnerEnv, logLevelEnv(agents)...)
	runnerMounts := []corev1.VolumeMount{
		{Name: "runner", MountPath: RunnerMountPath},
		{Name: "exchange", MountPath: ExchangeMountPath},
		{Name: "runner-tmp", MountPath: "/tmp"},
		{Name: "kube-api-access", MountPath: ServiceAccountMountPath, ReadOnly: true},
	}
	agentMounts := []corev1.VolumeMount{
		{Name: "workspace", MountPath: WorkspaceMountPath},
		{Name: "exchange", MountPath: ExchangeMountPath},
		{Name: "agent-tmp", MountPath: "/tmp"},
	}
	emptyDir := func(name string) corev1.Volume {
		return corev1.Volume{Name: name, EmptyDir: &corev1.EmptyDirVolumeSource{}}
	}

	podSpec := agentPodSpec(agents)
	podSpec.RestartPolicy = corev1.RestartPolicyNever
	podSpec.ActiveDeadlineSeconds = new(int64((run.timeout + researchDeadlineSlack).Seconds()))
	podSpec.Volumes = []corev1.Volume{
		emptyDir("runner"), emptyDir("workspace"), emptyDir("exchange"),
		emptyDir("runner-tmp"), emptyDir("agent-tmp"),
		serviceAccountTokenVolume(),
	}
	brokerEnv := broker.agentEnv(run.project, run.meta.Namespace, run.meta.Name)
	if broker.enabled() {
		if run.meta.Annotations == nil {
			run.meta.Annotations = map[string]string{}
		}
		if brokerEnv == nil {
			run.meta.Annotations[AnnotationOIDCBrokerError] = "credential_issue_failed"
		} else {
			run.meta.Annotations[AnnotationOIDCBroker] = broker.annotation(run.project)
		}
	}
	agentEnvironment := overrideEnv(agentEnv(agents, run.language), brokerEnv)
	podSpec.Containers = []corev1.Container{
		runnerContainer(agents, run.command, runnerEnv, runnerMounts),
		agentContainer(agents, agentEnvironment, agentMounts, *agents.Resources.DeepCopy()),
	}
	return &corev1.Pod{ObjectMeta: run.meta, Spec: podSpec}
}

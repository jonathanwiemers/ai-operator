package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

const (
	// WorkspaceMountPath is the agent's part of the workspace PVC: the
	// checkout, the agent's HOME (including CLI sessions, so runs can be
	// resumed) and per-task caches.
	WorkspaceMountPath = "/workspace"
	// CacheMountPath holds dependency caches shared by all tasks.
	CacheMountPath = "/cache"
	// AgentUID is the user the agent runs as.
	AgentUID = 1000
)

func taskLabels(task *aiv1.AgentTask) map[string]string {
	return map[string]string{
		"app.kubernetes.io/name":       "ai-agent",
		"app.kubernetes.io/managed-by": "ai-operator",
		LabelProject:                   task.Spec.ProjectRef,
		LabelTask:                      task.Name,
		LabelType:                      task.Labels[LabelType],
	}
}

// buildWorkspaceClaim returns the per-task workspace PVC.
func buildWorkspaceClaim(task *aiv1.AgentTask, spec aiv1.AgentProjectSpec) *corev1.PersistentVolumeClaim {
	return &corev1.PersistentVolumeClaim{
		Name:      naming.Workspace(task.Name),
		Namespace: task.Namespace,
		Labels:    taskLabels(task),
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: spec.Agents.StorageClassName,
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: spec.Agents.WorkspaceSize},
			},
		},
	}
}

// Container and volume layout of an agent pod.
const (
	// RunnerContainer holds the GitLab token and the Kubernetes token.
	RunnerContainer = "runner"
	// AgentContainer runs the agent CLIs with only their own credentials.
	AgentContainer = "agent"

	// RunnerMountPath is the runner's private part of the workspace PVC:
	// the git mirror and runner state.
	RunnerMountPath = "/runner"
	// ExchangeMountPath is shared by both containers: the agent server's
	// socket and git bundles in transit.
	ExchangeMountPath = "/exchange"
	// AgentSocket is where the agent server listens.
	AgentSocket = ExchangeMountPath + "/agent.sock"
	// ServiceAccountMountPath is where client-go expects the token.
	ServiceAccountMountPath = "/var/run/secrets/kubernetes.io/serviceaccount"
)

// defaultRunnerResources is used when agents.runnerResources is not set. The
// runner only talks to GitLab and Kubernetes and moves git bundles.
var defaultRunnerResources = corev1.ResourceRequirements{
	Requests: corev1.ResourceList{
		corev1.ResourceCPU:    resource.MustParse("50m"),
		corev1.ResourceMemory: resource.MustParse("128Mi"),
	},
	Limits: corev1.ResourceList{
		corev1.ResourceMemory: resource.MustParse("1Gi"),
	},
}

// buildPod returns the long-running pod of a task. It has two containers that
// share the task's PVC through different sub-paths:
//
//   - runner: ai-runner with the GitLab token and the only mount of the
//     service account token. It owns the git mirror and talks to GitLab.
//   - agent: "ai-runner agent-server" with the agent CLI credentials. It owns
//     the checkout the model works in and runs the agent CLIs on request.
//
// Containers of a pod do not share a process namespace, so the model cannot
// read the runner's environment either.
// cr is the cluster's companion gate: a task's companion gets the home token
// as GITLAB_COMPANION_TOKEN in the runner container only while cr grants its
// project, and the runner gets the lists for the planner (crossRepoLists.env).
// read decides whether a pilot's pod gets the service account that may read
// the cluster, and its runner container the readable namespaces.
func buildPod(task *aiv1.AgentTask, spec aiv1.AgentProjectSpec, deskURL string, cr crossRepoLists, language string, id gitIdentity, read PilotClusterRead) *corev1.Pod {
	return buildPodWithBroker(task, spec, deskURL, cr, language, id, read, PodBroker{})
}

func buildPodWithBroker(task *aiv1.AgentTask, spec aiv1.AgentProjectSpec, deskURL string, cr crossRepoLists, language string, id gitIdentity, read PilotClusterRead, broker PodBroker) *corev1.Pod {
	own := []corev1.EnvVar{{Name: "AI_TASK_NAME", Value: task.Name}, namespaceEnv("AI_TASK_NAMESPACE")}
	extra := append(cr.env(), read.env(task, spec)...)
	annotations := map[string]string{}
	if ref, project := companionToken(task, spec, cr); ref != nil {
		// The runner only: the agent container never holds a GitLab token.
		extra = append(extra, corev1.EnvVar{Name: "GITLAB_COMPANION_TOKEN", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: ref}})
		annotations[AnnotationCompanion] = project
	}
	meta := metav1.ObjectMeta{Name: task.Name, Namespace: task.Namespace, Labels: taskLabels(task), Annotations: annotations}
	pod := workspacePod(meta, spec, deskURL, language, id, []string{"ai-runner"}, own, extra, agentResources(task, spec), broker)
	pod.Spec.ServiceAccountName = read.account(task, spec)
	return pod
}

// gitIdentity is the git author and committer of a pod's commits, from the
// project status (botGitName, botGitEmail).
type gitIdentity struct {
	Name, Email string
}

// projectGitIdentity is the identity the poll resolved for project; empty
// before the first successful poll.
func projectGitIdentity(project *aiv1.AgentProject) gitIdentity {
	return gitIdentity{Name: project.Status.BotGitName, Email: project.Status.BotGitEmail}
}

// env is the AI_GIT_AUTHOR_* vars the runner binary reads in both
// containers, or none unless both values are
// set: a half identity would mix the bot with the runner's default.
func (id gitIdentity) env() []corev1.EnvVar {
	if id.Name == "" || id.Email == "" {
		return nil
	}
	return []corev1.EnvVar{{Name: "AI_GIT_AUTHOR_NAME", Value: id.Name}, {Name: "AI_GIT_AUTHOR_EMAIL", Value: id.Email}}
}

// namespaceEnv is the env var name set to the pod's namespace.
func namespaceEnv(name string) corev1.EnvVar {
	return corev1.EnvVar{Name: name, ValueFrom: &corev1.EnvVarSource{
		FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.namespace"},
	}}
}

// workspacePod is the layout task and plan pods share (see buildPod): pod
// meta.Name on the PVC naming.Workspace(meta.Name), the runner running
// command with own first in its environment and extra after the log level,
// the agent container with agentRes. meta.Annotations must not be nil.
func workspacePod(meta metav1.ObjectMeta, spec aiv1.AgentProjectSpec, deskURL, language string, id gitIdentity, command []string, own, extra []corev1.EnvVar, agentRes corev1.ResourceRequirements, broker PodBroker) *corev1.Pod {
	broker = broker.forAgents(spec.Agents)
	agents := spec.Agents
	claim := naming.Workspace(meta.Name)
	runnerEnv := append(own, []corev1.EnvVar{
		{Name: "AI_STATE_DIR", Value: RunnerMountPath},
		{Name: "AI_EXCHANGE", Value: ExchangeMountPath},
		{Name: "AI_AGENT_SOCKET", Value: AgentSocket},
		{Name: "HOME", Value: RunnerMountPath},
		{Name: "GITLAB_TOKEN", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &spec.GitLab.TokenSecretRef}},
		// The agent container's memory limit as this pod has it, in bytes.
		{Name: "AI_AGENT_MEMORY_BYTES", ValueFrom: &corev1.EnvVarSource{
			ResourceFieldRef: &corev1.ResourceFieldSelector{ContainerName: AgentContainer, Resource: "limits.memory"},
		}},
	}...)
	runnerMounts := []corev1.VolumeMount{
		{Name: "workspace", MountPath: RunnerMountPath, SubPath: "runner"},
		{Name: "exchange", MountPath: ExchangeMountPath},
		{Name: "runner-tmp", MountPath: "/tmp"},
		{Name: "kube-api-access", MountPath: ServiceAccountMountPath, ReadOnly: true},
	}

	agentMounts := []corev1.VolumeMount{
		{Name: "workspace", MountPath: WorkspaceMountPath, SubPath: "agent"},
		{Name: "exchange", MountPath: ExchangeMountPath},
		{Name: "agent-tmp", MountPath: "/tmp"},
	}

	volumes := []corev1.Volume{
		{Name: "workspace",
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: claim}},
		{Name: "exchange", EmptyDir: &corev1.EmptyDirVolumeSource{}},
		{Name: "runner-tmp", EmptyDir: &corev1.EmptyDirVolumeSource{}},
		{Name: "agent-tmp", EmptyDir: &corev1.EmptyDirVolumeSource{}},
		serviceAccountTokenVolume(),
	}
	var cacheEnv []corev1.EnvVar
	if agents.CacheClaimName != "" {
		volumes = append(volumes, corev1.Volume{Name: "cache",
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: agents.CacheClaimName}})
		agentMounts = append(agentMounts, corev1.VolumeMount{Name: "cache", MountPath: CacheMountPath})
		cacheEnv = []corev1.EnvVar{
			{Name: "GOMODCACHE", Value: CacheMountPath + "/go/mod"},
			{Name: "GOCACHE", Value: CacheMountPath + "/go/build"},
			{Name: "npm_config_cache", Value: CacheMountPath + "/npm"},
			{Name: "PIP_CACHE_DIR", Value: CacheMountPath + "/pip"},
			{Name: "YARN_CACHE_FOLDER", Value: CacheMountPath + "/yarn"},
		}
	}
	runnerEnv = append(runnerEnv, logLevelEnv(agents)...)
	runnerEnv = append(runnerEnv, extra...)
	// Both containers commit: the runner its start commit, the agent
	// container the step commits.
	gitEnv := id.env()
	runnerEnv = append(runnerEnv, gitEnv...)
	if deskURL != "" {
		runnerEnv = append(runnerEnv, corev1.EnvVar{Name: "AI_DESK_URL", Value: deskURL})
	}
	// The runner reads Cursor's usage with the agents' key (runner's
	// cursorUsage); optional, the secret may have no Cursor key.
	runnerEnv = append(runnerEnv, corev1.EnvVar{Name: "CURSOR_API_KEY", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
		Name: agents.CredentialsSecretName, Key: "CURSOR_API_KEY", Optional: new(true)}}})

	// The runner tells the implementer what the agent container may use.
	if q, ok := agentRes.Limits[corev1.ResourceMemory]; ok {
		runnerEnv = append(runnerEnv, corev1.EnvVar{Name: "AI_AGENT_MEMORY_LIMIT", Value: q.String()})
	}
	// Limits only: a CPU request is a scheduling share, not a cap, and told as
	// "0.5 CPUs" it made agents build with 2 jobs on an idle 8-core node.
	if cpu, ok := agentRes.Limits[corev1.ResourceCPU]; ok {
		runnerEnv = append(runnerEnv, corev1.EnvVar{Name: "AI_AGENT_CPUS", Value: strconv.FormatFloat(float64(cpu.MilliValue())/1000, 'f', -1, 64)})
	}

	meta.Annotations[AnnotationAgentResources] = resourcesHash(agentRes)

	initResources := runnerResources(agents)
	podSpec := agentPodSpec(agents)
	podSpec.RestartPolicy = corev1.RestartPolicyAlways
	podSpec.Volumes = volumes
	// Kubelet would create missing sub-path directories as root; create them
	// as the agent user first.
	podSpec.InitContainers = []corev1.Container{{
		Name:            "init-workspace",
		Image:           agents.Image,
		ImagePullPolicy: agents.ImagePullPolicy,
		Command:         []string{"ai-runner", "init-workspace", "/data/runner", "/data/agent"},
		VolumeMounts:    []corev1.VolumeMount{{Name: "workspace", MountPath: "/data"}},
		Resources:       initResources,
		SecurityContext: containerSecurity(true),
	}}
	brokerEnv := broker.agentEnv(spec.GitLab.Project, meta.Namespace, meta.Name)
	if broker.enabled() {
		if brokerEnv == nil {
			meta.Annotations[AnnotationOIDCBrokerError] = "credential_issue_failed"
		} else {
			meta.Annotations[AnnotationOIDCBroker] = broker.annotation(spec.GitLab.Project)
		}
	}
	agentEnvironment := overrideEnv(agentEnv(agents, language, append(cacheEnv, gitEnv...)...), brokerEnv)
	podSpec.Containers = []corev1.Container{
		runnerContainer(agents, command, runnerEnv, runnerMounts),
		agentContainer(agents, agentEnvironment, agentMounts, agentRes),
	}

	return &corev1.Pod{ObjectMeta: meta, Spec: podSpec}
}

// agentPodSpec is what the pods of tasks and research runs share: the
// project's service account and scheduling, the agent user, and no
// automatically mounted token, service links or shared process namespace.
func agentPodSpec(agents aiv1.AgentsSpec) corev1.PodSpec {
	return corev1.PodSpec{
		ServiceAccountName: agents.ServiceAccountName,
		// The token is mounted explicitly into the runner container only.
		AutomountServiceAccountToken:  new(false),
		EnableServiceLinks:            new(false),
		ShareProcessNamespace:         new(false),
		TerminationGracePeriodSeconds: ptr.To[int64](60),
		NodeSelector:                  agents.NodeSelector,
		Tolerations:                   agents.Tolerations,
		SecurityContext: &corev1.PodSecurityContext{
			RunAsNonRoot: new(true),
			RunAsUser:    ptr.To[int64](AgentUID),
			RunAsGroup:   ptr.To[int64](AgentUID),
			FSGroup:      ptr.To[int64](AgentUID),
			// Pods start for every run; only fix up ownership when the
			// volume root is off, not for every file on every mount.
			FSGroupChangePolicy: ptr.To(corev1.FSGroupChangeOnRootMismatch),
			SeccompProfile:      &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
		},
	}
}

// runnerContainer runs ai-runner with command; it is the only container with
// the service account token.
func runnerContainer(agents aiv1.AgentsSpec, command []string, env []corev1.EnvVar, mounts []corev1.VolumeMount) corev1.Container {
	return corev1.Container{
		Name:            RunnerContainer,
		Image:           agents.Image,
		ImagePullPolicy: agents.ImagePullPolicy,
		Command:         command,
		Env:             env,
		Resources:       runnerResources(agents),
		VolumeMounts:    mounts,
		WorkingDir:      RunnerMountPath,
		SecurityContext: containerSecurity(true),
	}
}

// agentContainer runs the agent server with only the agent CLI credentials.
func agentContainer(agents aiv1.AgentsSpec, env []corev1.EnvVar, mounts []corev1.VolumeMount, res corev1.ResourceRequirements) corev1.Container {
	return corev1.Container{
		Name:            AgentContainer,
		Image:           agents.Image,
		ImagePullPolicy: agents.ImagePullPolicy,
		Command:         []string{"ai-runner", "agent-server"},
		Env:             env,
		EnvFrom: []corev1.EnvFromSource{{
			SecretRef: &corev1.SecretEnvSource{Name: agents.CredentialsSecretName},
		}},
		Resources:       res,
		VolumeMounts:    mounts,
		WorkingDir:      WorkspaceMountPath,
		SecurityContext: containerSecurity(false),
	}
}

// agentEnv is the agent container's environment: extra goes before the log
// level, then AI_AGENT_LANGUAGE when language is set (the operator's
// --agent-language), then the project's agents.env, which can override both
// except for operator-issued AI_OIDC_* settings.
func agentEnv(agents aiv1.AgentsSpec, language string, extra ...corev1.EnvVar) []corev1.EnvVar {
	env := []corev1.EnvVar{
		{Name: "AI_WORKSPACE", Value: WorkspaceMountPath},
		{Name: "AI_EXCHANGE", Value: ExchangeMountPath},
		{Name: "AI_AGENT_SOCKET", Value: AgentSocket},
		{Name: "HOME", Value: WorkspaceMountPath + "/home"},
	}
	env = append(env, extra...)
	env = append(env, logLevelEnv(agents)...)
	if language != "" {
		env = append(env, corev1.EnvVar{Name: "AI_AGENT_LANGUAGE", Value: language})
	}
	for _, variable := range agents.Env {
		// OIDC helper settings are issued by the trusted operator, never by
		// project configuration. The broker override below adds them only for
		// projects that explicitly opt into Vibe.
		if strings.HasPrefix(variable.Name, "AI_OIDC_") {
			continue
		}
		env = append(env, variable)
	}
	return env
}

func logLevelEnv(agents aiv1.AgentsSpec) []corev1.EnvVar {
	if agents.LogLevel == "" {
		return nil
	}
	return []corev1.EnvVar{{Name: "AI_LOG_LEVEL", Value: string(agents.LogLevel)}}
}

func runnerResources(agents aiv1.AgentsSpec) corev1.ResourceRequirements {
	if agents.RunnerResources != nil {
		return *agents.RunnerResources
	}
	return defaultRunnerResources
}

func containerSecurity(readOnlyRoot bool) *corev1.SecurityContext {
	return &corev1.SecurityContext{
		AllowPrivilegeEscalation: new(false),
		ReadOnlyRootFilesystem:   new(readOnlyRoot),
		Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
	}
}

// serviceAccountTokenVolume is the equivalent of the automatically mounted
// kube-api-access volume, so it can be mounted into one container only.
func serviceAccountTokenVolume() corev1.Volume {
	return corev1.Volume{Name: "kube-api-access",
		Projected: &corev1.ProjectedVolumeSource{
			DefaultMode: ptr.To[int32](0o444),
			Sources: []corev1.VolumeProjection{
				{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Path: "token", ExpirationSeconds: ptr.To[int64](3607)}},
				{ConfigMap: &corev1.ConfigMapProjection{
					Name:  "kube-root-ca.crt",
					Items: []corev1.KeyToPath{{Key: "ca.crt", Path: "ca.crt"}},
				}},
				{DownwardAPI: &corev1.DownwardAPIProjection{Items: []corev1.DownwardAPIVolumeFile{{
					Path: "namespace", FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.namespace"},
				}}}},
			},
		}}
}

// AnnotationAgentResources holds a hash of the agent container's resources,
// so a pod started with other ones is replaced between runs: the resources of
// a running container cannot change.
const AnnotationAgentResources = "ai.wiemers.me/agent-resources"

func resourcesHash(r corev1.ResourceRequirements) string {
	b, _ := json.Marshal(r)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// AnnotationCompanion on a task's pod is the companion projects its
// companion token is for, sorted and joined with ","; absent without one.
const AnnotationCompanion = "ai.wiemers.me/companion"

// companionToken is the secret of the task's companion token, always the
// home token (spec.gitlab.tokenSecretRef), and the companion projects it is
// for, sorted and joined with ",": those of spec.companions, and each one
// the runner still records (status.run.companions) that is no longer in the
// spec, so the next run can close its merge request and delete its branch.
// Only the projects cr still grants (aiv1.ResolveCompanion) count; the runner
// leaves the others out of the run with a notice. Nil when none is granted:
// the pod then has no companion token.
func companionToken(task *aiv1.AgentTask, spec aiv1.AgentProjectSpec, cr crossRepoLists) (*corev1.SecretKeySelector, string) {
	var projects []string
	for _, c := range task.Spec.Companions {
		projects = append(projects, c.Project)
	}
	for _, run := range task.Status.Run.Companions {
		if task.Spec.CompanionSpecFor(run.Project) == nil {
			projects = append(projects, run.Project)
		}
	}
	var granted []string
	for _, p := range projects {
		if c, why := cr.resolve(spec.GitLab.Project, p); why == "" && !slices.Contains(granted, c.Project) {
			granted = append(granted, c.Project)
		}
	}
	if len(granted) == 0 {
		return nil, ""
	}
	slices.Sort(granted)
	return spec.GitLab.TokenSecretRef.DeepCopy(), strings.Join(granted, ",")
}

// podOutdated reports whether pod was started with other agent resources than
// spec asks for now (pods from before the annotation count as current), with
// another companion token than the task needs now, or, for a pilot, with
// another service account or other values to redact than it should have (read).
func podOutdated(pod *corev1.Pod, task *aiv1.AgentTask, spec aiv1.AgentProjectSpec, cr crossRepoLists, read PilotClusterRead) bool {
	return podOutdatedWithBroker(pod, task, spec, cr, read, PodBroker{})
}

func podOutdatedWithBroker(pod *corev1.Pod, task *aiv1.AgentTask, spec aiv1.AgentProjectSpec, cr crossRepoLists, read PilotClusterRead, broker PodBroker) bool {
	broker = broker.forAgents(spec.Agents)
	if brokerPodOutdated(pod, broker, spec.GitLab.Project) {
		return true
	}
	if task.Spec.Type == aiv1.TaskTypeCoordinate && (pod.Spec.ServiceAccountName != read.account(task, spec) || read.redactOutdated(pod, task, spec)) {
		return true
	}
	_, companion := companionToken(task, spec, cr)
	if pod.Annotations[AnnotationCompanion] != companion {
		return true
	}
	h, ok := pod.Annotations[AnnotationAgentResources]
	return ok && h != resourcesHash(agentResources(task, spec))
}

// agentResources are the agent container's resources for task: the
// project's, with the memory limit the operator raised for the task after OOM
// kills while that is higher. A memory request grows in proportion.
func agentResources(task *aiv1.AgentTask, spec aiv1.AgentProjectSpec) corev1.ResourceRequirements {
	res := *spec.Agents.Resources.DeepCopy()
	// The cap applies as it is now: lowering it (or the limit) lowers a
	// raise made before.
	raised, ok := spec.Agents.EffectiveMemory(task.Status.AgentMemoryLimit)
	if !ok {
		return res
	}
	limit := res.Limits[corev1.ResourceMemory]
	res.Limits[corev1.ResourceMemory] = raised
	if req, ok := res.Requests[corev1.ResourceMemory]; ok && limit.Value() > 0 {
		scaled := int64(float64(req.Value()) * float64(raised.Value()) / float64(limit.Value()))
		res.Requests[corev1.ResourceMemory] = *resource.NewQuantity(scaled/(1<<20)*(1<<20), resource.BinarySI)
	}
	return res
}

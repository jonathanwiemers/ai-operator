package controller

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// Environment of a pilot pod's runner container that may read the cluster.
// Without them the runner offers no cluster operations.
const (
	// PilotReadNamespacesEnv is the readable namespaces, comma separated.
	PilotReadNamespacesEnv = "AI_PILOT_READ_NAMESPACES"
	// OperatorNamespaceEnv is the namespace the operator runs in.
	OperatorNamespaceEnv = "AI_OPERATOR_NAMESPACE"
)

// pilotAccountSuffix makes the pilot's service account name out of the agent
// pods' one; the chart creates it (templates/agent-namespaces.yaml).
const pilotAccountSuffix = "-pilot"

// PilotClusterRead is the pilot's read access to the cluster, as the chart
// set it up (agent.pilotClusterRead). The zero value turns it off.
type PilotClusterRead struct {
	// Namespaces the pilot may read: the agent namespaces and the operator's.
	Namespaces []string
	// AgentNamespaces are those with the pilot's service account.
	AgentNamespaces []string
	// OperatorNamespace is the namespace the operator runs in.
	OperatorNamespace string
	// ServiceAccount is the chart's agent.serviceAccountName. A project with
	// another account keeps it for its pilot too.
	ServiceAccount string
}

// Validate reports a configuration that is on but incomplete: pilot pods
// would name an account that does not exist.
func (p PilotClusterRead) Validate() error {
	if len(p.Namespaces) == 0 {
		return nil
	}
	if len(p.AgentNamespaces) == 0 || p.OperatorNamespace == "" || p.ServiceAccount == "" {
		return errors.New("--pilot-cluster-read-namespaces needs --agent-namespaces, --operator-namespace and --agent-service-account")
	}
	for _, ns := range append([]string{p.OperatorNamespace}, p.AgentNamespaces...) {
		if !slices.Contains(p.Namespaces, ns) {
			return fmt.Errorf("--pilot-cluster-read-namespaces misses the namespace %q", ns)
		}
	}
	return nil
}

// grants reports whether task's pod gets the pilot's service account.
func (p PilotClusterRead) grants(task *aiv1.AgentTask, spec aiv1.AgentProjectSpec) bool {
	return len(p.Namespaces) > 0 &&
		task.Spec.Type == aiv1.TaskTypeCoordinate &&
		slices.Contains(p.AgentNamespaces, task.Namespace) &&
		spec.Agents.ServiceAccountName == p.ServiceAccount
}

// account is the service account task's pod should run with.
func (p PilotClusterRead) account(task *aiv1.AgentTask, spec aiv1.AgentProjectSpec) string {
	if p.grants(task, spec) {
		return p.ServiceAccount + pilotAccountSuffix
	}
	return spec.Agents.ServiceAccountName
}

// env is what the runner container needs to offer the cluster operations;
// nil when task's pod may not read the cluster.
func (p PilotClusterRead) env(task *aiv1.AgentTask, spec aiv1.AgentProjectSpec) []corev1.EnvVar {
	if !p.grants(task, spec) {
		return nil
	}
	env := []corev1.EnvVar{
		{Name: PilotReadNamespacesEnv, Value: strings.Join(p.Namespaces, ",")},
		{Name: OperatorNamespaceEnv, Value: p.OperatorNamespace},
	}
	return append(env, redactEnv(spec.Agents.Env)...)
}

// redactEnv gives the runner the values agents.env takes from Secrets and
// ConfigMaps, only to redact them from what the pilot reads: an agent can
// print its environment. The agent container of the same pod has them anyway.
// Known limit: they are the values from when the pilot's pod started. A log
// written with another value can show it: after a Secret or ConfigMap changed
// or got the key, or after a variable was changed in or removed from agents.env.
func redactEnv(agentsEnv []corev1.EnvVar) []corev1.EnvVar {
	var refs []string
	var env []corev1.EnvVar
	for _, e := range agentsEnv {
		ref := aiv1.EnvRef(e)
		if ref == "" || slices.Contains(refs, ref) {
			continue
		}
		from := e.ValueFrom.DeepCopy()
		// A missing key must not keep the runner from starting.
		if from.SecretKeyRef != nil {
			from.SecretKeyRef.Optional = new(true)
		} else {
			from.ConfigMapKeyRef.Optional = new(true)
		}
		env = append(env, corev1.EnvVar{Name: aiv1.EnvRedactValue(len(refs)), ValueFrom: from})
		refs = append(refs, ref)
	}
	if len(refs) == 0 {
		return nil
	}
	return append(env, corev1.EnvVar{Name: aiv1.EnvRedactRefs, Value: strings.Join(refs, ",")})
}

// redactOutdated reports whether pod's runner holds other values to redact
// than task's pod should: it refuses the cluster reads then.
func (p PilotClusterRead) redactOutdated(pod *corev1.Pod, task *aiv1.AgentTask, spec aiv1.AgentProjectSpec) bool {
	refs := func(env []corev1.EnvVar) string {
		i := slices.IndexFunc(env, func(e corev1.EnvVar) bool { return e.Name == aiv1.EnvRedactRefs })
		if i < 0 {
			return ""
		}
		return env[i].Value
	}
	for _, c := range pod.Spec.Containers {
		if c.Name == RunnerContainer {
			return refs(c.Env) != refs(p.env(task, spec))
		}
	}
	return false
}

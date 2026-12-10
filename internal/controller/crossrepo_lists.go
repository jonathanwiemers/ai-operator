package controller

import (
	"encoding/json"
	"strings"

	corev1 "k8s.io/api/core/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// crossRepoLists are the cluster's companion gate: --cross-repo-allowed-projects,
// --cross-repo-never-projects and --cross-repo-path-limits.
type crossRepoLists struct {
	allowed, never []string
	limits         []aiv1.PathLimit
}

// resolve is aiv1.ResolveCompanion of project for the home project under the
// lists.
func (c crossRepoLists) resolve(home, project string) (aiv1.CompanionSpec, string) {
	return aiv1.ResolveCompanion(home, project, c.allowed, c.never, c.limits)
}

// env passes the lists to a runner container, for the planner's
// ResolveCompanion: AI_CROSS_REPO_ALLOWED_PROJECTS and
// AI_CROSS_REPO_NEVER_PROJECTS comma-separated as the flags,
// AI_CROSS_REPO_PATH_LIMITS as the flag's JSON. None without an allow-list,
// so pods without cross-repo changes stay as they were. Never for the agent
// container.
func (c crossRepoLists) env() []corev1.EnvVar {
	if len(c.allowed) == 0 {
		return nil
	}
	limits := c.limits
	if limits == nil {
		limits = []aiv1.PathLimit{}
	}
	js, err := json.Marshal(limits)
	if err != nil {
		js = []byte("[]") // unreachable: plain strings only
	}
	return []corev1.EnvVar{
		{Name: "AI_CROSS_REPO_ALLOWED_PROJECTS", Value: strings.Join(c.allowed, ",")},
		{Name: "AI_CROSS_REPO_NEVER_PROJECTS", Value: strings.Join(c.never, ",")},
		{Name: "AI_CROSS_REPO_PATH_LIMITS", Value: string(js)},
	}
}

// crossRepoLists are the task reconciler's companion gate.
func (r *AgentTaskReconciler) crossRepoLists() crossRepoLists {
	return crossRepoLists{allowed: r.CrossRepoAllowed, never: r.CrossRepoNever, limits: r.CrossRepoPathLimits}
}

// crossRepoLists are the plan pods' companion gate.
func (c PlanConfig) crossRepoLists() crossRepoLists {
	return crossRepoLists{allowed: c.CrossRepoAllowed, never: c.CrossRepoNever, limits: c.CrossRepoPathLimits}
}

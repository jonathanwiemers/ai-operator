package runner

import (
	"slices"
	"strings"

	"github.com/go-logr/logr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// CrossRepo is the cluster's companion gate as the operator passes it to
// runner pods (AI_CROSS_REPO_ALLOWED_PROJECTS, AI_CROSS_REPO_NEVER_PROJECTS,
// AI_CROSS_REPO_PATH_LIMITS), for aiv1.ResolveCompanion. The zero value, a
// pod without the variables, turns cross-repo changes off.
type CrossRepo struct {
	Allowed, Never []string
	Limits         []aiv1.PathLimit
}

// CrossRepoFromEnv reads the gate from getenv. Path limits that do not parse
// are logged and left out: the operator validated them at startup, and the
// paths it enforces come from the task's companion, not from here.
func CrossRepoFromEnv(getenv func(string) string, log logr.Logger) CrossRepo {
	c := CrossRepo{Allowed: envList(getenv("AI_CROSS_REPO_ALLOWED_PROJECTS")), Never: envList(getenv("AI_CROSS_REPO_NEVER_PROJECTS"))}
	if len(c.Allowed) == 0 {
		return CrossRepo{}
	}
	limits, err := aiv1.ParsePathLimits(getenv("AI_CROSS_REPO_PATH_LIMITS"))
	if err != nil {
		log.Error(err, "AI_CROSS_REPO_PATH_LIMITS does not parse: listing companions without path limits")
	}
	c.Limits = limits
	return c
}

// envList splits a comma-separated list, without blanks.
func envList(s string) []string {
	var out []string
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// on reports whether the cluster allows cross-repo changes at all.
func (c CrossRepo) on() bool { return len(c.Allowed) > 0 }

// resolve is aiv1.ResolveCompanion of project for the home project.
func (c CrossRepo) resolve(home, project string) (aiv1.CompanionSpec, string) {
	return aiv1.ResolveCompanion(home, project, c.Allowed, c.Never, c.Limits)
}

// listed returns the projects (status.companionProjects) the gate grants for
// the home project, normalized, with their path limit, once each and in
// order. A refused one, e.g. never-listed, is left out even if the status
// has it.
func (c CrossRepo) listed(home string, projects []string) []planTarget {
	var out []planTarget
	for _, p := range projects {
		comp, reason := c.resolve(home, p)
		if reason != "" || slices.ContainsFunc(out, func(o planTarget) bool { return o.Project == comp.Project }) {
			continue
		}
		out = append(out, planTarget{Project: comp.Project, Paths: comp.Paths})
	}
	return out
}

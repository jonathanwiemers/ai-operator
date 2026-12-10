package controller

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/projectglob"
)

// companionProject is a candidate of status.companionProjects with its sort
// key.
type companionProject struct {
	path     string
	activity time.Time
}

// refreshCompanionProjects fills status.companionProjects from the cluster's
// allow-list, at most every aiv1.CompanionProjectsRefresh: an exact entry
// is read with GetProject, a glob entry is listed through d, the group of
// its fixed leading segments, subgroups included. An empty allow-list
// clears the list without asking GitLab. A project or group that is not
// found or not visible (404, 403) is left out. Any other GitLab error keeps
// the previous list and time, so the next poll tries again (it costs the
// calls up to the failing entry on each poll until GitLab answers); it never
// fails the poll, as the list is not a gate. d may be nil: glob entries are
// then skipped.
func (r *AgentProjectReconciler) refreshCompanionProjects(ctx context.Context, gl gitlab.API, d gitlab.Discoverer,
	project *aiv1.AgentProject, spec aiv1.AgentProjectSpec) {
	st := &project.Status
	var entries []string
	for _, a := range r.CrossRepoAllowed {
		if e := aiv1.NormalizeProject(a); e != "" && !slices.Contains(entries, e) {
			entries = append(entries, e)
		}
	}
	if len(entries) == 0 {
		st.CompanionProjects, st.CompanionProjectsAt = nil, nil
		return
	}
	now := r.now()
	if st.CompanionProjectsAt != nil && now.Sub(st.CompanionProjectsAt.Time) < aiv1.CompanionProjectsRefresh {
		return
	}
	logger := log.FromContext(ctx).WithName("companion-projects")
	found := map[string]time.Time{}
	add := func(path string, archived bool, activity time.Time) {
		p := aiv1.NormalizeProject(path)
		if archived || p == "" {
			return
		}
		if _, reason := aiv1.ResolveCompanion(spec.GitLab.Project, p, r.CrossRepoAllowed, r.CrossRepoNever, nil); reason != "" {
			return
		}
		if prev, ok := found[p]; !ok || activity.After(prev) {
			found[p] = activity
		}
	}
	for _, e := range entries {
		if !strings.Contains(e, "*") {
			proj, err := gl.GetProject(ctx, e)
			switch {
			case unreadable(err):
				logger.V(1).Info("Allowed project not found or not visible: left out", "project", e)
			case err != nil:
				logger.Info("Reading the companion projects failed, keeping the previous list", "entry", e, "error", err.Error())
				return
			default:
				var at time.Time
				if proj.LastActivityAt != nil {
					at = *proj.LastActivityAt
				}
				add(cmp.Or(proj.PathWithNamespace, e), proj.Archived, at)
			}
			continue
		}
		group := globGroup(e)
		if group == "" || d == nil {
			logger.Info("Glob without a fixed group: not listed", "entry", e)
			continue
		}
		disc, err := d.DiscoverGroup(ctx, group, gitlab.DiscoverOptions{})
		switch {
		case unreadable(err):
			logger.Info("Group of an allowed glob not found or not visible: not listed", "entry", e, "group", group)
			continue
		case err != nil:
			logger.Info("Reading the companion projects failed, keeping the previous list", "entry", e, "error", err.Error())
			return
		}
		for _, p := range disc.Projects {
			if projectglob.MatchAny([]string{e}, p.FullPath) {
				add(p.FullPath, p.Archived, p.LastActivityAt)
			}
		}
	}
	list := make([]companionProject, 0, len(found))
	for p, at := range found {
		list = append(list, companionProject{path: p, activity: at})
	}
	slices.SortFunc(list, func(a, b companionProject) int {
		if c := b.activity.Compare(a.activity); c != 0 {
			return c
		}
		return strings.Compare(a.path, b.path)
	})
	st.CompanionProjects = nil
	for _, p := range list[:min(len(list), aiv1.MaxCompanionProjects)] {
		st.CompanionProjects = append(st.CompanionProjects, p.path)
	}
	at := metav1.NewTime(now)
	st.CompanionProjectsAt = &at
	logger.V(1).Info("Companion projects refreshed", "projects", len(st.CompanionProjects), "found", len(found))
}

// globGroup is the group to list for a project glob: its segments before
// the first one with a wildcard, "" when the first segment has one.
func globGroup(glob string) string {
	segs := strings.Split(glob, "/")
	i := slices.IndexFunc(segs, func(s string) bool { return strings.Contains(s, "*") })
	if i < 0 {
		i = len(segs)
	}
	return strings.Join(segs[:i], "/")
}

// unreadable reports a project or group that is not found or not visible to
// the bot (404, 403): it is left out rather than failing the refresh, which
// would otherwise retry it, and every entry before it, on each poll.
func unreadable(err error) bool {
	return gitlab.IsNotFound(err) || gitlab.StatusCode(err) == http.StatusForbidden
}

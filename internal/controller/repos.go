package controller

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/rules"
)

// The companion repository of an issue (docs/specs/cross-repo-changes.spec.md,
// decisions 3 and 4): the milestone's "/agent repo <project> [merge]" lines,
// the issue's agent-repo label, and the AgentTask.spec.companion the
// operator writes from them for the runner.

// milestoneRepos reads the repo lines of a milestone description for its
// spec task: each line with the problem that makes it ignored (malformed,
// repeated, or a project the cluster refuses, resolveCompanion). Merge is
// kept as written, but nothing merges on it.
func (r *AgentProjectReconciler) milestoneRepos(spec aiv1.AgentProjectSpec, description string) []aiv1.MilestoneRepo {
	prefix := spec.Workflow.CommandPrefix
	lines := rules.Repos(description, prefix)
	if len(lines) == 0 {
		return nil
	}
	out := make([]aiv1.MilestoneRepo, 0, len(lines))
	for _, l := range lines {
		if l.Problem != "" {
			out = append(out, aiv1.MilestoneRepo{Problem: l.Problem, Line: l.Raw})
			continue
		}
		c, why := r.resolveCompanion(spec, l.Project)
		if why != "" {
			out = append(out, aiv1.MilestoneRepo{Project: l.Project, Merge: l.Merge, Line: l.Raw, Problem: refusedCompanion(l.Project, why)})
			continue
		}
		out = append(out, aiv1.MilestoneRepo{Project: c.Project, Merge: l.Merge})
	}
	return out
}

// refusedCompanion says why the cluster refuses project as a companion.
func refusedCompanion(project, why string) string {
	return fmt.Sprintf("the cluster refuses `%s` as a companion repository: %s", strings.ReplaceAll(project, "`", ""), why)
}

// logRepoProblems logs the ignored repo lines of a milestone; without a
// tracking issue that is all that names them.
func logRepoProblems(ctx context.Context, milestone string, repos []aiv1.MilestoneRepo) {
	for _, rp := range repos {
		if rp.Problem != "" {
			log.FromContext(ctx).Info("ignoring a repo line of the milestone", "milestone", milestone, "line", rp.Line, "problem", rp.Problem)
		}
	}
}

// repoNotices names the milestone's ignored repo lines on the tracking
// issue, each once (status.autopilot.repoNotices).
func (a *autopilot) repoNotices(ctx context.Context) error {
	if a.ap.TrackingIssueIID == 0 {
		return nil // named once there is one
	}
	var kept, fresh []string
	var text []string
	for _, rp := range a.st.Spec.Repos {
		switch {
		case rp.Problem == "":
		case slices.Contains(a.ap.RepoNotices, rp.Line):
			kept = append(kept, rp.Line)
		case !slices.Contains(fresh, rp.Line):
			fresh = append(fresh, rp.Line)
			text = append(text, fmt.Sprintf("- `%s`: %s.", strings.ReplaceAll(rp.Line, "`", ""), rp.Problem))
		}
	}
	if len(fresh) > 0 {
		body := "⚠️ The milestone's companion repository lines below are ignored; no issue gets that companion from them:\n\n" + strings.Join(text, "\n")
		if err := a.comment(ctx, body); err != nil {
			return err
		}
		a.log.Info("named the ignored repo lines on the tracking issue", "lines", fresh)
	}
	// A fixed or removed line leaves the list: broken again, it is named again.
	a.ap.RepoNotices = append(kept, fresh...)
	return nil
}

// issueMilestone is what the companion rule needs of an issue's milestone.
type issueMilestone struct {
	description string
	// autopilot: the milestone has the autopilot marker.
	autopilot bool
}

// syncIssueCompanions sets task.spec.companions from the issue's agent-repo
// labels, "agent-repo:<project>" and the legacy "agent-repo::<project>", in
// label order, one entry per project. Each label counts on its own, for a
// project the cluster grants (resolveCompanion), when the milestone has a
// repo line for that project, or when an owner or the bot added that label
// (its label event; the bot adds it only on an owner's "/agent repo" or from
// the plan). A label that does not count is ignored, and the issue is told
// once: the returned notice, naming every newly ignored label, is to be
// posted once the task is saved. The deprecated spec.companion is cleared.
func (r *AgentProjectReconciler) syncIssueCompanions(ctx context.Context, gl gitlab.API, gate *commandGate, spec aiv1.AgentProjectSpec,
	is gitlab.Issue, task *aiv1.AgentTask, ms issueMilestone, owners []string) (string, error) {
	src := &task.Spec.Source
	prefix := spec.Workflow.CommandPrefix
	told := map[string]bool{}
	for _, l := range strings.Split(src.CompanionNotice, "\n") {
		if l != "" {
			told[l] = true
		}
	}
	var (
		companions []aiv1.CompanionSpec
		ignored    []string
		notices    []string
		seen       = map[string]bool{}
	)
	ignore := func(label, why string) {
		ignored = append(ignored, label)
		if told[label] {
			return
		}
		log.FromContext(ctx).Info("ignoring the issue's companion label", "issue", is.IID, "label", label, "reason", why)
		notices = append(notices, fmt.Sprintf("🤖 The label `%s` is ignored, the issue gets no companion repository from it: %s.",
			strings.ReplaceAll(label, "`", ""), why))
	}
	for _, label := range is.Labels {
		project, ok := aiv1.RepoLabelProject(label)
		if !ok || seen[aiv1.NormalizeProject(project)] {
			continue
		}
		seen[aiv1.NormalizeProject(project)] = true
		c, why := r.resolveCompanion(spec, project)
		if why != "" {
			ignore(label, refusedCompanion(project, why))
			continue
		}
		line := slices.ContainsFunc(rules.Repos(ms.description, prefix), func(l rules.RepoLine) bool {
			return l.Problem == "" && l.Project == c.Project
		})
		if !line {
			by, err := r.labelAddedByOwner(ctx, gl, gate, spec, is.IID, label, owners)
			if err != nil {
				return "", err
			}
			if !by {
				ignore(label, fmt.Sprintf("only an owner, the plan or a milestone line `%s repo %s` can give an issue a companion repository. "+
					"An owner can write `%s repo %s`, or set the label by hand", prefix, c.Project, prefix, c.Project))
				continue
			}
		}
		companions = append(companions, aiv1.CompanionSpec{
			Project: c.Project,
			Paths:   c.Paths, // nil: the whole tree minus the runner's fixed guard
			// Every companion of the issue gets the same branch name.
			Branch: naming.CompanionBranch(spec.GitLab.Project, is.IID, is.Title),
			// Autopilot merges every companion of an autopilot milestone;
			// mergeSwitches checks again at merge time.
			AutoMerge: ms.autopilot,
		})
	}
	// A label that goes or counts leaves the set: ignored again, it is told again.
	sort.Strings(ignored)
	src.CompanionNotice = strings.Join(ignored, "\n")
	task.Spec.Companion, task.Spec.Companions = nil, companions
	return strings.Join(notices, "\n\n"), nil
}

// labelAddedByOwner reports whether the last time label was added to the
// issue, an owner or the bot added it.
func (r *AgentProjectReconciler) labelAddedByOwner(ctx context.Context, gl gitlab.API, gate *commandGate, spec aiv1.AgentProjectSpec, iid int64,
	label string, owners []string) (bool, error) {
	events, err := gl.ListIssueLabelEvents(ctx, spec.GitLab.Project, iid)
	if err != nil {
		return false, fmt.Errorf("listing the label events of issue #%d: %w", iid, err)
	}
	var by *gitlab.User
	for i := range events {
		if ev := events[i]; ev.Action == "add" && strings.EqualFold(ev.LabelName(), label) {
			by = &events[i].User
		}
	}
	switch {
	case by == nil:
		return false, nil
	case gate.botID != 0 && by.ID == gate.botID:
		return true, nil
	}
	return gate.isOwner(ctx, by.ID, owners)
}

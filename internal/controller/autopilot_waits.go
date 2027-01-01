package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// An owner can make a pending issue wait for another one until that is closed
// (waitFor, and the issues an openIssue names). The queue keeps the wait
// (AutopilotItem.WaitsFor), as GitLab Free has no blocking links; the link in
// GitLab only shows it.

// maxWaits bounds AutopilotItem.WaitsFor (the CRD's).
const maxWaits = 10

// checkWait is why issue iid of the queue of st cannot wait for issue on, nil
// when it can. Whether on is open is checked in GitLab (checkWaitedFor).
func checkWait(st *aiv1.AgentTask, iid, on int64) error {
	if err := pendingIssue(st, iid); err != nil {
		return err
	}
	item := func(iid int64) *aiv1.AutopilotItem {
		i := slices.IndexFunc(st.Status.Autopilot.Items, func(it aiv1.AutopilotItem) bool { return it.IID == iid })
		if i < 0 {
			return nil
		}
		return &st.Status.Autopilot.Items[i]
	}
	it := item(iid)
	switch {
	case on <= 0:
		return errors.New("waitFor needs the issue to wait for")
	case on == iid:
		return fmt.Errorf("#%d cannot wait for itself", iid)
	case slices.Contains(it.WaitsFor, on):
		return fmt.Errorf("#%d waits for #%d already", iid, on)
	case len(it.WaitsFor) >= maxWaits:
		return fmt.Errorf("#%d waits for %d issues already", iid, maxWaits)
	}
	if dep := item(on); dep != nil && dep.State == aiv1.AutopilotItemMerged {
		return fmt.Errorf("#%d is merged already", on)
	}
	// on must not wait for iid, directly or not.
	seen := map[int64]bool{}
	for next := []int64{on}; len(next) > 0; next = next[1:] {
		n := next[0]
		if n == iid {
			return fmt.Errorf("#%d waits for #%d, so neither could start", on, iid)
		}
		if seen[n] {
			continue
		}
		seen[n] = true
		for _, p := range st.Status.Plan {
			if p.IID == n {
				next = append(next, p.DependsOn...)
			}
		}
		if dep := item(n); dep != nil {
			next = append(next, dep.WaitsFor...)
		}
	}
	return nil
}

// pendingIssue refuses an issue that is not pending in the queue of st.
func pendingIssue(st *aiv1.AgentTask, iid int64) error {
	if !queueRunning(st) {
		return errors.New("this milestone has no autopilot queue")
	}
	if !slices.ContainsFunc(st.Status.Autopilot.Items, func(it aiv1.AutopilotItem) bool {
		return it.IID == iid && it.State == aiv1.AutopilotItemPending
	}) {
		return fmt.Errorf("#%d is no pending issue of the queue", iid)
	}
	return nil
}

// checkWaitedFor refuses to let an issue of st wait for an issue that is
// closed or gone, or one of another autopilot milestone: that runs in its own
// turn, maybe only after st.
func (r *AgentProjectReconciler) checkWaitedFor(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, st *aiv1.AgentTask, on int64) error {
	is, err := gl.GetIssue(ctx, spec.GitLab.Project, on)
	switch {
	case gitlab.IsNotFound(err):
		return fmt.Errorf("#%d does not exist", on)
	case err != nil:
		return fmt.Errorf("getting issue #%d: %w", on, err)
	case is.State != "opened":
		return fmt.Errorf("#%d is closed already", on)
	case is.Milestone == nil:
		return nil
	}
	var tasks aiv1.AgentTaskList
	if err := r.List(ctx, &tasks, client.InNamespace(st.Namespace), client.MatchingLabels{LabelProject: st.Spec.ProjectRef}); err != nil {
		return err
	}
	for i := range tasks.Items {
		if t := &tasks.Items[i]; t.Spec.Milestone != nil && t.Spec.Milestone.IID == is.Milestone.IID && hasOwnTurn(t, st) {
			return fmt.Errorf("#%d is in milestone %%%d, which autopilot runs in its own turn; change the order of the milestones instead", on, is.Milestone.IID)
		}
	}
	return nil
}

// hasOwnTurn reports whether t is the spec task of an autopilot milestone
// other than that of st which is not done.
func hasOwnTurn(t, st *aiv1.AgentTask) bool {
	return t != nil && t.Spec.Type == aiv1.TaskTypeSpec && t.Name != st.Name && t.Spec.Autopilot &&
		(t.Status.Autopilot == nil || t.Status.Autopilot.Phase != aiv1.AutopilotDone)
}

// waitFor applies a waitFor with arg "#N #M", by someone, says so on the
// tracking issue and links the issues in GitLab, as well as that can.
func (a *autopilot) waitFor(ctx context.Context, arg, by string) (string, bool, error) {
	var iid, on int64
	if f := strings.Fields(arg); len(f) == 2 {
		iid, _ = strconv.ParseInt(strings.TrimPrefix(f[0], "#"), 10, 64)
		on, _ = strconv.ParseInt(strings.TrimPrefix(f[1], "#"), 10, 64)
	}
	st := *a.st
	st.Status.Autopilot = a.ap // as the commands before this one left it
	if err := checkWait(&st, iid, on); err != nil {
		return fmt.Sprintf("#%d does not wait for #%d: %s.", iid, on, err), false, nil
	}
	// Comment first: if it fails, the command is applied again on the next
	// poll.
	if err := a.comment(ctx, fmt.Sprintf("⏳ #%d starts only once #%d is closed (%s). `%s startAnyway #%d` ends the wait.", iid, on, by, a.spec.Workflow.CommandPrefix, iid)); err != nil {
		return "", false, err
	}
	if err := gitlab.LinkBlocked(ctx, a.gl, a.spec.GitLab.Project, iid, on); err != nil {
		a.log.Info("could not link an issue to the one it waits for", "issue", iid, "on", on, "error", err.Error())
	}
	a.log.Info("autopilot lets an issue wait for another", "issue", iid, "on", on, "by", by)
	it := a.item(iid)
	it.WaitsFor = append(slices.Clone(it.WaitsFor), on)
	return fmt.Sprintf("#%d starts only once #%d is closed.", iid, on), true, nil
}

// waitedFor is issue on as GitLab has it, read once per poll; nil when it is
// gone. When GitLab cannot tell, it counts as open: the wait stays.
func (a *autopilot) waitedFor(ctx context.Context, on int64) *gitlab.Issue {
	if is, ok := a.issues[on]; ok {
		return &is
	}
	if is, ok := a.outside[on]; ok {
		return is
	}
	is, err := a.gl.GetIssue(ctx, a.spec.GitLab.Project, on)
	if err != nil && !gitlab.IsNotFound(err) {
		a.log.Info("could not read an issue that others wait for", "issue", on, "error", err.Error())
		is = &gitlab.Issue{IID: on, State: "opened"}
	}
	if a.outside == nil {
		a.outside = map[int64]*gitlab.Issue{}
	}
	a.outside[on] = is
	return is
}

// endWaits takes the issues that are closed, merged or gone out of
// it.WaitsFor.
func (a *autopilot) endWaits(ctx context.Context, it *aiv1.AutopilotItem) {
	var open []int64
	for _, on := range it.WaitsFor {
		if dep := a.item(on); dep != nil && dep.State == aiv1.AutopilotItemMerged {
			continue
		}
		if is := a.waitedFor(ctx, on); is != nil && is.State == "opened" {
			open = append(open, on)
		}
	}
	it.WaitsFor = open
}

// waitsOutside reports whether an owner made it wait for an issue that is not
// in the queue and that somebody can finish meanwhile: not one that moved to
// another autopilot milestone, whose turn may come only after this one.
func (a *autopilot) waitsOutside(it *aiv1.AutopilotItem) bool {
	return slices.ContainsFunc(it.WaitsFor, func(on int64) bool {
		if a.item(on) != nil {
			return false
		}
		is := a.outside[on]
		return is == nil || is.Milestone == nil || !hasOwnTurn(a.peers[is.Milestone.IID], a.st)
	})
}

// dropWaits ends what an owner made it wait for, with the blocking links: one
// left would hold it back.
func (a *autopilot) dropWaits(ctx context.Context, it *aiv1.AutopilotItem) error {
	project := a.spec.GitLab.Project
	links, err := a.gl.ListIssueLinks(ctx, project, it.IID)
	if err != nil && !gitlab.IsNotFound(err) {
		return fmt.Errorf("listing the links of #%d: %w", it.IID, err)
	}
	proj, err := a.glProject(ctx)
	if err != nil {
		return err
	}
	for _, l := range links {
		if l.LinkType != gitlab.LinkIsBlockedBy || l.ProjectID != proj.ID || !slices.Contains(it.WaitsFor, l.IID) {
			continue
		}
		if err := a.gl.DeleteIssueLink(ctx, project, it.IID, l.IssueLinkID); err != nil && !gitlab.IsNotFound(err) {
			return fmt.Errorf("unlinking #%d from #%d: %w", it.IID, l.IID, err)
		}
	}
	it.WaitsFor = nil
	return nil
}

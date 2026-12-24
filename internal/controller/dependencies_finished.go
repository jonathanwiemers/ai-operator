package controller

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

// unfinishedUpdate reports whether Renovate's merge request of e left while
// its queue issue was not through yet: finishDependencies ends it.
func unfinishedUpdate(e aiv1.DependencyEntry) bool {
	return e.State == aiv1.DependencyLeft && e.Issue != 0 &&
		(e.Handover == aiv1.HandoverQueued || e.Handover == aiv1.HandoverWaiting)
}

// finishDependencies ends the queue issue of each unfinished entry: its
// Renovate merge request was merged or closed, so nothing is left to do.
// Each changed entry is saved at once, and one that fails stays as it is for
// the next poll.
func (p *projectPoll) finishDependencies(ctx context.Context) error {
	task := p.depsTask
	if task.Status.Dependencies == nil {
		return nil
	}
	var errs []error
	for i := range task.Status.Dependencies.Entries {
		e := task.Status.Dependencies.Entries[i]
		if !unfinishedUpdate(e) {
			continue
		}
		orig := task.DeepCopy()
		if _, err := p.finishEntry(ctx, i); err != nil {
			errs = append(errs, fmt.Errorf("!%d: %w", e.MR, err))
		}
		if !equality.Semantic.DeepEqual(orig.Status.Dependencies.Entries, task.Status.Dependencies.Entries) {
			if err := p.saveDeps(ctx, orig, "dependencies.finished"); err != nil {
				return errors.Join(append(errs, err)...)
			}
		}
	}
	return errors.Join(errs...)
}

// finishEntry ends entry i once Renovate's merge request is merged or closed
// (or gone): the issue, the agent's merge request and the queue item first,
// then the entry. It changes nothing while that one is open, which it
// reports. A fix that landed in the agent's merge request lands as usual.
func (p *projectPoll) finishEntry(ctx context.Context, i int) (open bool, err error) {
	e := &p.depsTask.Status.Dependencies.Entries[i]
	mr, state, err := readUpdate(ctx, p.gl, p.spec.GitLab.Project, e.MR)
	if err != nil || state != "merged" && state != "closed" {
		return state == "opened", err
	}
	end, err := p.finishIssue(ctx, e.Issue, e.MR, mr)
	switch {
	case err != nil:
		return false, err
	case end.landedIn != 0:
		return false, p.landEntry(ctx, i, end.landedIn)
	case end.wait:
		return false, nil
	}
	// Not landEntry: the fix did not land, so its bumps are not superseded.
	e.Handover, e.WaitingReason, e.WaitingSince = aiv1.HandoverClosed, "", nil
	if updateMerged(mr) {
		e.Handover, e.LandedMR = aiv1.HandoverMerged, e.MR
	}
	if e.State != aiv1.DependencyLeft { // not listed since: a reopened one starts over
		e.State, e.LeftAt = aiv1.DependencyLeft, &metav1.Time{Time: p.r.now()}
	}
	log.FromContext(ctx).Info("dependency update finished", "mr", e.MR, "issue", e.Issue, "handover", e.Handover)
	return false, nil
}

// finishIssue is finishUpdate for a step outside syncLoose: it saves the
// queue too.
func (p *projectPoll) finishIssue(ctx context.Context, iid, n int64, renovate *gitlab.MergeRequest) (updateEnd, error) {
	qt := p.queueTask
	if qt == nil {
		qt = p.findQueueTask()
	}
	// The task of an issue that is closed already is only in byIssue, one
	// created in this poll only in implTasks.
	tasks := maps.Clone(p.byIssue)
	maps.Copy(tasks, p.implTasks)
	a := p.queueAutopilot(ctx, qt, tasks)
	end, err := a.finishUpdate(ctx, iid, n, renovate)
	if err != nil {
		return updateEnd{}, err
	}
	if qt != nil && p.spec.LooseIssues.Enabled {
		if err := a.save(ctx); err != nil {
			return updateEnd{}, err
		}
	}
	if end.issueClosed {
		delete(p.issues, iid) // no later step of this poll acts on it
	}
	return end, nil
}

// finishOrphans ends the unfinished queue items of updates without an entry
// in work, which was pruned or lost, once Renovate's merge request ended. The issue's
// hand-over marker says which one that is.
func (p *projectPoll) finishOrphans(ctx context.Context) error {
	qt := p.queueTask
	if !p.spec.LooseIssues.Enabled || qt == nil || qt.Status.Autopilot == nil || p.depsTask.Status.Dependencies == nil {
		return nil
	}
	inWork, open := map[int64]bool{}, map[int64]bool{}
	for _, e := range p.depsTask.Status.Dependencies.Entries {
		if e.Handover == aiv1.HandoverQueued || e.Handover == aiv1.HandoverWaiting {
			inWork[e.Issue] = true // its entry ends it
		}
		open[e.MR] = e.State != aiv1.DependencyLeft // just listed
	}
	a := p.queueAutopilot(ctx, qt, nil)
	var errs []error
	for _, it := range a.ap.Items {
		n := a.updateOf(p.queueIssues[it.IID])
		if finished(it) || n == 0 || inWork[it.IID] || open[n] {
			continue
		}
		mr, state, err := readUpdate(ctx, p.gl, p.spec.GitLab.Project, n)
		if err == nil && (state == "merged" || state == "closed") {
			_, err = p.finishIssue(ctx, it.IID, n, mr)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("#%d of !%d: %w", it.IID, n, err))
		}
	}
	return errors.Join(errs...)
}

// updateStarts reports whether the pending issue iid may start. It reads
// Renovate's merge request of a dependency update's issue: only an open one
// starts, and one that ended finishes the issue.
func (a *autopilot) updateStarts(ctx context.Context, iid int64) (bool, error) {
	n := a.updateOf(a.issues[iid])
	if n == 0 {
		return true, nil
	}
	mr, state, err := readUpdate(ctx, a.gl, a.spec.GitLab.Project, n)
	if err != nil {
		return false, err
	}
	if state == "merged" || state == "closed" {
		_, err = a.finishUpdate(ctx, iid, n, mr)
		return false, err
	}
	return state == "opened", nil
}

// updateOf is the dependency update merge request whose queue issue the bot
// opened as is, 0 for any other issue.
func (a *autopilot) updateOf(is gitlab.Issue) int64 {
	n := marker.DependencyHandoverMR(is.Description)
	if n == 0 || !a.handedOver(&is, n) {
		return 0
	}
	return n
}

// readUpdate reads Renovate's merge request !n and its state. One that is
// gone is nil and closed.
func readUpdate(ctx context.Context, gl gitlab.API, glProject string, n int64) (*gitlab.MergeRequest, string, error) {
	mr, err := gl.GetMergeRequest(ctx, glProject, n)
	if gitlab.IsNotFound(err) {
		return nil, "closed", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("reading Renovate's merge request !%d: %w", n, err)
	}
	return mr, mr.State, nil
}

// updateMerged reports whether Renovate's merge request, nil when it is
// gone, was merged. One that is gone counts as closed.
func updateMerged(renovate *gitlab.MergeRequest) bool {
	return renovate != nil && renovate.State == "merged"
}

// updateEnded says how Renovate's merge request !n ended. It is also why the
// queue item left.
func updateEnded(n int64, merged bool) string {
	if merged {
		return fmt.Sprintf("Renovate !%d was merged", n)
	}
	return fmt.Sprintf("Renovate !%d was closed", n)
}

// updateEnd is what finishUpdate did.
type updateEnd struct {
	// landedIn is the agent's merge request that was merged, 0 without one.
	landedIn int64
	// wait: look again on the next poll, the operator is merging the agent's
	// merge request or a run may still open one.
	wait bool
	// issueClosed: the update's issue is closed now.
	issueClosed bool
}

// finishUpdate ends issue iid of the dependency update !n, whose merge
// request renovate was merged or closed (nil: it is gone): it closes the
// agent's open merge request and the issue, each with one note before the
// close, and ends the queue item. The caller saves the queue. If the agent's
// merge request is merged, that landing counts; while it is about to be
// merged, nothing changes. An issue the operator did not open for !n, or one
// in a milestone, is left alone with its merge request and item.
func (a *autopilot) finishUpdate(ctx context.Context, iid, n int64, renovate *gitlab.MergeRequest) (updateEnd, error) {
	is, err := a.gl.GetIssue(ctx, a.spec.GitLab.Project, iid)
	if gitlab.IsNotFound(err) {
		is = nil
	} else if err != nil {
		return updateEnd{}, fmt.Errorf("getting issue #%d: %w", iid, err)
	}
	ours := is == nil || a.handedOver(is, n)
	mr, err := a.updateMR(ctx, iid, n)
	if err != nil {
		return updateEnd{}, err
	}
	it := newestItem(a.ap.Items, iid)
	if it != nil && finished(*it) {
		it = nil
	}
	switch {
	case mr != nil && mr.State == "merged":
		if it == nil || is == nil || !ours {
			return updateEnd{landedIn: mr.IID}, nil
		}
		if err := a.merged(ctx, it, mr); err != nil {
			return updateEnd{}, err
		}
		return updateEnd{landedIn: mr.IID, issueClosed: true}, nil
	case a.ap.Landing == iid || mr != nil && mr.State == "locked":
		return updateEnd{wait: true}, nil
	case !ours:
		return updateEnd{}, nil
	}

	merged := updateMerged(renovate)
	ended, mark := updateEnded(n, merged), marker.DependencyFinished(n)
	closes := mr != nil && a.openedFor(mr, n)
	if closes {
		text := fmt.Sprintf("%s, so this merge request is closed. Its branch `%s` stays.", ended, mr.SourceBranch)
		if err := closeWithNote(ctx, a.gl, a.spec.GitLab.Project, a.project.Status.BotUserID, mr.IID, mark, text); err != nil {
			return updateEnd{}, fmt.Errorf("closing the agent's merge request !%d: %w", mr.IID, err)
		}
	}
	if is != nil && is.State == "opened" {
		if err := a.closeUpdateIssue(ctx, is, merged, ended+", so this issue is finished.", mark); err != nil {
			return updateEnd{}, err
		}
	}
	if it != nil {
		// The log first: a failed one is tried again on the next poll.
		if err := a.comment(ctx, fmt.Sprintf("↩️ #%d left the queue: %s.", iid, ended)); err != nil {
			return updateEnd{}, err
		}
		if merged && is != nil {
			if err := a.merged(ctx, it, renovate); err != nil {
				return updateEnd{}, err
			}
		} else {
			a.unready(it)
			leave(it, ended, &metav1.Time{Time: a.r.now()})
		}
	}
	// A run opens its draft at its start and may do so until its task is
	// deleted, which the next poll does.
	t := a.tasks[iid]
	return updateEnd{issueClosed: true, wait: !closes && t != nil && runBusy(t)}, nil
}

// handedOver reports whether is is the queue issue the bot opened for the
// dependency update !n, outside any milestone.
func (a *autopilot) handedOver(is *gitlab.Issue, n int64) bool {
	bot := a.project.Status.BotUserID
	return bot != 0 && is.Author.ID == bot && is.Milestone == nil && strings.Contains(is.Description, marker.DependencyHandover(n))
}

// openedFor reports whether mr is an open merge request the bot opened in
// the project itself from the agent's branch of the dependency update !n.
func (a *autopilot) openedFor(mr *gitlab.MergeRequest, n int64) bool {
	bot := a.project.Status.BotUserID
	return mr.State == "opened" && bot != 0 && mr.Author.ID == bot && mr.SourceBranch == naming.DependencyBranch(n) && mr.SourceProjectID == mr.ProjectID
}

// updateMR is the agent's merge request for issue iid of the dependency
// update !n: the one its queue item or implement task names, unless it was
// closed, or else an open one of the agent's branch; nil without one.
func (a *autopilot) updateMR(ctx context.Context, iid, n int64) (*gitlab.MergeRequest, error) {
	var known []int64
	if it := newestItem(a.ap.Items, iid); it != nil {
		known = append(known, it.MergeRequestIID)
	}
	if t := a.tasks[iid]; t != nil {
		known = append(known, t.Status.Run.MergeRequestIID)
	}
	for _, k := range slices.Compact(known) {
		if k == 0 || k == n {
			continue
		}
		mr, err := a.gl.GetMergeRequest(ctx, a.spec.GitLab.Project, k)
		if err != nil && !gitlab.IsNotFound(err) {
			return nil, fmt.Errorf("getting merge request !%d: %w", k, err)
		}
		if err == nil && mr.State != "closed" {
			return mr, nil
		}
	}
	mr, err := a.gl.FindOpenMergeRequest(ctx, a.spec.GitLab.Project, naming.DependencyBranch(n))
	if err != nil {
		return nil, fmt.Errorf("looking for the agent's merge request of !%d: %w", n, err)
	}
	return mr, nil
}

// closeUpdateIssue posts text with mark on the open issue is, unless an
// earlier try did, and closes it without its agent labels; merged adds the
// done label.
func (a *autopilot) closeUpdateIssue(ctx context.Context, is *gitlab.Issue, merged bool, text, mark string) error {
	glProject, wf := a.spec.GitLab.Project, a.spec.Workflow
	notes, err := a.gl.ListIssueNotes(ctx, glProject, is.IID)
	if err != nil {
		return fmt.Errorf("listing notes of issue #%d: %w", is.IID, err)
	}
	if !botNoted(notes, a.project.Status.BotUserID, mark) {
		if _, err := a.gl.CreateIssueNote(ctx, glProject, is.IID, text+"\n\n"+mark); err != nil {
			return fmt.Errorf("commenting on issue #%d: %w", is.IID, err)
		}
	}
	opts := gitlab.UpdateIssueOptions{StateEvent: "close", RemoveLabels: wf.ActiveLabels()}
	for _, l := range is.Labels {
		if strings.HasPrefix(l, wf.BlockedReasonPrefix) {
			opts.RemoveLabels = append(opts.RemoveLabels, l)
		}
	}
	if merged {
		opts.AddLabels = []string{wf.DoneLabel}
	}
	if _, err := a.gl.UpdateIssue(ctx, glProject, is.IID, opts); err != nil {
		return fmt.Errorf("closing issue #%d: %w", is.IID, err)
	}
	a.log.Info("dependency update issue closed", "issue", is.IID, "merged", merged)
	return nil
}

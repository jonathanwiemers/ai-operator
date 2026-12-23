package controller

import (
	"context"
	"fmt"
	"slices"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// blocker is an open issue a queued issue is linked as "blocked by" to.
type blocker struct {
	ref string
	// queued: pending or active in this queue, so autopilot gets there.
	queued bool
}

// blockedByLinks returns the open issues iid is linked as "blocked by" to.
// Such links only exist on GitLab Premium. The plan's own dependencies are
// linked too and met once their issue is merged and closed; links the
// operator made for dependencies the plan dropped since do not count.
func (a *autopilot) blockedByLinks(ctx context.Context, iid int64) ([]blocker, error) {
	links, err := a.gl.ListIssueLinks(ctx, a.spec.GitLab.Project, iid)
	if gitlab.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("listing the links of #%d: %w", iid, err)
	}
	proj, err := a.glProject(ctx)
	if err != nil {
		return nil, err
	}
	var planned aiv1.PlannedIssue
	for _, p := range a.st.Status.Plan {
		if p.IID == iid {
			planned = p
		}
	}
	var out []blocker
	for _, l := range links {
		if l.LinkType != gitlab.LinkIsBlockedBy || l.State != "opened" {
			continue
		}
		if l.ProjectID != proj.ID {
			ref := l.References.Full
			if ref == "" {
				ref = fmt.Sprintf("#%d of project %d", l.IID, l.ProjectID)
			}
			out = append(out, blocker{ref: ref})
			continue
		}
		if slices.Contains(planned.Linked, l.IID) && !slices.Contains(planned.DependsOn, l.IID) {
			continue // the plan dropped this dependency; its link is stale
		}
		dep := a.item(l.IID)
		queued := dep != nil && (dep.State == aiv1.AutopilotItemPending || dep.State == aiv1.AutopilotItemActive)
		out = append(out, blocker{ref: fmt.Sprintf("#%d", l.IID), queued: queued})
	}
	return out, nil
}

// doneByHand reports whether a closed issue was finished outside autopilot:
// its MR was merged, a merged MR of the project closed it, or it was closed as
// done. It returns the merged MR, if any. (GitLab's closed_by only answers for
// open issues, so the issue's state events are used.)
func (a *autopilot) doneByHand(ctx context.Context, iid int64) (*gitlab.MergeRequest, bool, error) {
	is, ok := a.issues[iid]
	if !ok || is.State == "opened" {
		return nil, false, nil
	}
	if it := a.item(iid); it != nil && it.MergeRequestIID != 0 {
		mr, err := a.gl.GetMergeRequest(ctx, a.spec.GitLab.Project, it.MergeRequestIID)
		if err != nil && !gitlab.IsNotFound(err) {
			return nil, false, fmt.Errorf("getting merge request !%d: %w", it.MergeRequestIID, err)
		}
		if err == nil && mr.State == "merged" {
			return mr, true, nil
		}
	}
	// The issue's last state change says whether a merge request closed it;
	// merely mentioning the issue does not count.
	events, err := a.gl.ListIssueStateEvents(ctx, a.spec.GitLab.Project, iid)
	if err != nil {
		return nil, false, fmt.Errorf("listing the state events of #%d: %w", iid, err)
	}
	if n := len(events); n > 0 && events[n-1].State == "closed" && events[n-1].SourceMergeRequest != nil {
		src := events[n-1].SourceMergeRequest
		proj, err := a.gl.GetProject(ctx, a.spec.GitLab.Project)
		if err != nil {
			return nil, false, fmt.Errorf("getting project: %w", err)
		}
		if src.ProjectID == proj.ID {
			mr, err := a.gl.GetMergeRequest(ctx, a.spec.GitLab.Project, src.IID)
			if err != nil && !gitlab.IsNotFound(err) {
				return nil, false, fmt.Errorf("getting merge request !%d: %w", src.IID, err)
			}
			if err == nil && mr.State == "merged" {
				return mr, true, nil
			}
		}
	}
	return nil, is.HasLabel(a.spec.Workflow.DoneLabel), nil
}

// With an empty queue it does nothing: a milestone whose plan is empty or
// was dropped by a re-plan merged nothing and is not done (a real milestone).
// It keeps running until a release contains the milestone's last merge
// (finalRelease), and after that while companions of the milestone have not
// landed; it says once per change which ones it waits for
// (CloseWaitsForCompanions).
func (a *autopilot) done(ctx context.Context) error {
	if len(a.ap.Items) == 0 {
		a.log.Info("autopilot is not done: its queue is empty")
		return nil
	}
	if ok, err := a.finalRelease(ctx); err != nil || !ok {
		return err
	}
	open, err := a.landingCompanions(ctx)
	if err != nil {
		return err
	}
	if len(open) > 0 {
		if err := a.reportCompanionWaits(ctx, open, "⏳ Every issue of the queue is through. Autopilot is done once the companions %s have landed (merged or closed)."); err != nil {
			return err
		}
		a.ap.Phase = aiv1.AutopilotRunning
		return nil
	}
	a.ap.CloseWaitsForCompanions = nil
	merged := 0
	for _, it := range a.ap.Items {
		if it.State == aiv1.AutopilotItemMerged {
			merged++
		}
	}
	a.log.Info("autopilot milestone done", "merged", merged)
	// Close first and comment after, so a failing close does not repeat
	// the comment.
	prev := a.ap.Phase
	a.ap.Phase = aiv1.AutopilotDone // for the description
	if err := a.closeTracking(ctx); err != nil {
		a.ap.Phase = prev // tried again on the next poll
		return err
	}
	return a.comment(ctx, fmt.Sprintf("✅ Autopilot is done: %d of %d issues merged. The decisions are listed in the description.", merged, len(a.ap.Items))+
		a.mention(aiv1.NotifyAutopilotDone))
}

// endMilestone ends the milestone at an owner's answer (by): the pending
// issues are skipped, so none is picked any more, and autopilot is done
// after the active issue. During a pause for a budget the active issue
// cannot go on without spend: it is skipped too, the pause ends and
// autopilot is done now. With an empty queue it only answers that there is
// nothing to end.
func (a *autopilot) endMilestone(ctx context.Context, by string) error {
	if len(a.ap.Items) == 0 {
		// Nothing to skip and nothing to be done with (done): the state stays.
		a.log.Info("autopilot milestone not ended: nothing is planned", "by", by)
		return a.comment(ctx, fmt.Sprintf("⏹️ Nothing to end (%s): nothing is planned in this milestone, so autopilot is not done. "+
			"To stop it, close the milestone in GitLab or remove `%s autopilot` from its description.", by, a.spec.Workflow.CommandPrefix))
	}
	budget := a.budgetPaused()
	var skipped []int64
	var active *aiv1.AutopilotItem
	for i := range a.ap.Items {
		switch it := &a.ap.Items[i]; {
		case it.State == aiv1.AutopilotItemPending, it.State == aiv1.AutopilotItemActive && budget:
			it.State, it.RebasedFrom, it.Hold = aiv1.AutopilotItemSkipped, "", nil
			skipped = append(skipped, it.IID)
		case it.State == aiv1.AutopilotItemActive:
			active = it
		}
	}
	a.log.Info("autopilot milestone ends here", "by", by, "skipped", skipped)
	what := "nothing is left to skip"
	if len(skipped) > 0 {
		what = issueList(skipped) + " skipped"
	}
	if active != nil {
		return a.comment(ctx, fmt.Sprintf("⏹️ The milestone ends here (%s): %s. Autopilot picks no further issue and is done after #%d.", by, what, active.IID))
	}
	if err := a.comment(ctx, fmt.Sprintf("⏹️ The milestone ends here (%s): %s.", by, what)); err != nil {
		return err
	}
	if a.ap.Phase == aiv1.AutopilotDone {
		return nil
	}
	prev := *a.ap
	a.ap.PausedReason, a.ap.PauseKind, a.ap.PausedFor, a.ap.ResumeWhenReady, a.ap.MergeCause = "", "", 0, false, ""
	if prev.Phase == aiv1.AutopilotPaused {
		a.ap.ResumedBy, a.ap.ResumedVia = resolverOf(by), aiv1.ResumedViaCommand // the pause ends with the milestone
	}
	releases := slices.Clone(a.ap.Releases)
	a.dropFinalRelease(by) // a failed final release: ends without one
	if err := a.done(ctx); err != nil {
		a.ap.PausedReason, a.ap.PauseKind, a.ap.PausedFor, a.ap.ResumeWhenReady = prev.PausedReason, prev.PauseKind, prev.PausedFor, prev.ResumeWhenReady
		a.ap.MergeCause, a.ap.ResumedBy, a.ap.ResumedVia = prev.MergeCause, prev.ResumedBy, prev.ResumedVia
		a.ap.Releases = releases
		return err
	}
	return nil
}

// closeMilestone closes the milestone of a done autopilot once no re-plan is
// pending, the retrospective is on the spec task and all its companions have
// landed. Its open issues but the tracking issue are closed as stale first,
// with their open autopilot merge requests; an issue with the working label
// holds the close until its run ends. A failed close returns an error, so
// the next poll retries.
// A closed milestone is no longer planned: the next poll deletes its tasks,
// so the comment after the close is not repeated.
func (a *autopilot) closeMilestone(ctx context.Context) error {
	var retro *aiv1.PilotRetrospective
	if ps := a.st.Status.Pilot; ps != nil {
		retro = ps.Retrospective
	}
	switch {
	case a.st.RunPending():
		return nil // a re-plan may add issues and continue the queue
	case retro == nil && a.pilotTask != nil:
		return nil // the pilot is still writing it
	}
	// A companion recorded after done (its issue finished by hand): the
	// milestone waits for it to land too.
	companions, err := a.landingCompanions(ctx)
	if err != nil {
		return err
	}
	if len(companions) > 0 {
		if err := a.reportCompanionWaits(ctx, companions, "📌 The milestone stays open while the companions %s have not landed. Autopilot closes it once they are merged or closed."); err != nil {
			return err
		}
	}
	a.ap.CloseWaitsForCompanions = companions
	if len(companions) > 0 {
		return nil
	}
	var working, stale []int64
	for iid, is := range a.issues {
		switch {
		case is.State != "opened" || iid == a.ap.TrackingIssueIID:
		case slices.Contains(is.Labels, a.spec.Workflow.WorkingLabel):
			working = append(working, iid)
		default:
			stale = append(stale, iid)
		}
	}
	slices.Sort(working)
	slices.Sort(stale)
	if len(working) > 0 {
		if !slices.Equal(working, a.ap.CloseWaitsFor) {
			verb := "are"
			if len(working) == 1 {
				verb = "is"
			}
			if err := a.comment(ctx, fmt.Sprintf("📌 The milestone stays open while %s %s being worked on. Autopilot closes it as stale once the run ends.",
				issueList(working), verb)); err != nil {
				return err
			}
			a.ap.CloseWaitsFor = working
		}
		return nil
	}
	for _, iid := range stale {
		if err := a.closeStale(ctx, iid); err != nil {
			return err
		}
	}
	a.log.Info("closing the done autopilot milestone", "stale", stale)
	if err := a.gl.CloseMilestone(ctx, a.spec.GitLab.Project, a.st.Spec.Milestone.ID); err != nil && !gitlab.IsNotFound(err) {
		return fmt.Errorf("closing the milestone: %w", err)
	}
	a.ap.CloseWaitsFor, a.ap.CloseWaitsForCompanions = nil, nil
	body := "🏁 The milestone is closed."
	if len(stale) > 0 {
		body += " Closed as stale: " + issueList(stale) + "."
	}
	return a.comment(ctx, body)
}

// staleNote opens the comment on an issue closed as stale; a retried close
// finds it and does not comment twice.
const staleNote = "🧹 Closed as stale"

// closeStale closes the open issue iid of the done milestone as stale: its
// open autopilot merge request first (the branch stays), then the issue with
// a comment, removing the active and draft labels as dropIssue does. An
// issue or merge request that is gone or already closed counts as done.
func (a *autopilot) closeStale(ctx context.Context, iid int64) error {
	project, ms := a.spec.GitLab.Project, fmt.Sprintf("%%%d", a.st.Spec.Milestone.IID)
	for _, it := range a.ap.Items {
		if it.IID != iid || it.MergeRequestIID == 0 {
			continue
		}
		mr, err := a.gl.GetMergeRequest(ctx, project, it.MergeRequestIID)
		if gitlab.IsNotFound(err) || err == nil && mr.State != "opened" {
			continue
		}
		if err != nil {
			return fmt.Errorf("reading !%d of #%d: %w", it.MergeRequestIID, iid, err)
		}
		if _, err := a.gl.CreateMergeRequestNote(ctx, project, mr.IID, fmt.Sprintf("%s with #%d: the milestone %s is done.", staleNote, iid, ms)); err != nil {
			return fmt.Errorf("commenting on !%d: %w", mr.IID, err)
		}
		if _, err := a.gl.UpdateMergeRequest(ctx, project, mr.IID, gitlab.UpdateMergeRequestOptions{StateEvent: "close"}); err != nil && !gitlab.IsNotFound(err) {
			return fmt.Errorf("closing !%d: %w", mr.IID, err)
		}
	}
	notes, err := a.gl.ListIssueNotes(ctx, project, iid)
	if gitlab.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading the notes of #%d: %w", iid, err)
	}
	if !slices.ContainsFunc(notes, func(n gitlab.Note) bool { return strings.HasPrefix(n.Body, staleNote) }) {
		body := fmt.Sprintf("%s: the milestone %s is done and closes. Reopen this issue and give it a new milestone if you still want it.", staleNote, ms)
		if _, err := a.gl.CreateIssueNote(ctx, project, iid, body); err != nil && !gitlab.IsNotFound(err) {
			return fmt.Errorf("commenting on #%d: %w", iid, err)
		}
	}
	wf := a.spec.Workflow
	if _, err := a.gl.UpdateIssue(ctx, project, iid, gitlab.UpdateIssueOptions{
		StateEvent: "close", RemoveLabels: append(wf.ActiveLabels(), wf.DraftLabel),
	}); err != nil && !gitlab.IsNotFound(err) {
		return fmt.Errorf("closing #%d: %w", iid, err)
	}
	return nil
}

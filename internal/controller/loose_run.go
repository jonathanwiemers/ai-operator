package controller

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// loadQueueIssues reads the issue of every pending, active or held item of
// the loose issues queue into a.issues, a map of its own: the queue is short,
// and an issue closed or moved into a milestone must be seen too. An issue
// that is gone is left out (leaveQueue counts it as closed). Each item's title
// follows its issue's.
func (a *autopilot) loadQueueIssues(ctx context.Context) error {
	a.issues = map[int64]gitlab.Issue{}
	for i := range a.ap.Items {
		it := &a.ap.Items[i]
		if finished(*it) {
			continue
		}
		is, err := a.gl.GetIssue(ctx, a.spec.GitLab.Project, it.IID)
		if gitlab.IsNotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("getting issue #%d: %w", it.IID, err)
		}
		a.issues[it.IID], it.Title = *is, is.Title
	}
	return nil
}

// maxTitleReads is how many finished items without a title a poll reads from
// GitLab.
const maxTitleReads = 5

// fillFinishedTitles gives the finished items from before titles were stored
// theirs, newest first: from the implement task, else from GitLab. An issue
// that is gone gets "#<iid>", so it is not asked for again. Any other error
// is logged and the item tried again on the next poll.
func (a *autopilot) fillFinishedTitles(ctx context.Context) {
	reads := 0
	for _, i := range newestFinished(a.ap.Items, len(a.ap.Items)) {
		it := &a.ap.Items[i]
		if it.Title != "" {
			continue
		}
		if t := a.tasks[it.IID]; t != nil && t.Spec.Issue != nil && t.Spec.Issue.Title != "" {
			it.Title = t.Spec.Issue.Title
			continue
		}
		if reads == maxTitleReads {
			continue // a later one may have its task
		}
		reads++
		is, err := a.gl.GetIssue(ctx, a.spec.GitLab.Project, it.IID)
		switch {
		case gitlab.IsNotFound(err):
			it.Title = fmt.Sprintf("#%d", it.IID)
		case err != nil:
			a.log.Error(err, "reading the title of a finished issue", "issue", it.IID)
		default:
			it.Title = is.Title
		}
	}
}

// leaveQueue takes the items whose issue was closed or got a milestone out of
// the queue, with a note on the tracking issue. An issue finished by hand (its
// merge request merged, or closed as done) is recorded as merged, as pick
// does for a milestone's issues done before autopilot got to them.
func (a *autopilot) leaveQueue(ctx context.Context) error {
	for i := range a.ap.Items {
		it := &a.ap.Items[i]
		if finished(*it) {
			continue
		}
		is, ok := a.issues[it.IID]
		reason := "closed"
		switch {
		case ok && is.State == "opened" && is.Milestone == nil:
			continue
		case ok && is.State == "opened":
			reason = fmt.Sprintf("moved into milestone %q", inertLine(is.Milestone.Title, 100))
		case ok:
			mr, done, err := a.doneByHand(ctx, it.IID)
			if err != nil {
				return err
			}
			if done {
				if err := a.merged(ctx, it, mr); err != nil {
					return err
				}
				continue
			}
		}
		// The log first: a failed one is tried again on the next poll.
		if err := a.comment(ctx, fmt.Sprintf("↩️ #%d left the queue: %s.", it.IID, reason)); err != nil {
			return err
		}
		a.unready(it)
		leave(it, reason, &metav1.Time{Time: a.r.now()})
		a.log.Info("issue left the loose issues queue", "issue", it.IID, "reason", reason)
	}
	return nil
}

// pickLoose starts pending items, first taken first started, while fewer
// than maxParallel are active (held ones count). It hands an issue that is
// not in work yet to the agent with the ready label, as pick does. There are
// no dependencies, no milestones ahead and no done: an empty queue is idle.
// The issue of a dependency update that ended is finished instead, and its
// slot stays free for the next one.
func (a *autopilot) pickLoose(ctx context.Context) error {
	wf := a.spec.Workflow
	for i := range a.ap.Items {
		if a.running() >= int(a.maxParallel()) || a.ap.FrozenAt != nil {
			return nil
		}
		it := &a.ap.Items[i]
		if it.State != aiv1.AutopilotItemPending {
			continue
		}
		if ok, err := a.updateStarts(ctx, it.IID); err != nil {
			// It holds back only this issue, until the next poll.
			a.log.Error(err, "checking a dependency update before its start", "issue", it.IID)
			continue
		} else if !ok {
			continue
		}
		a.log.Info("loose issues queue starts the next issue", "issue", it.IID)
		if !hasAny(a.issues[it.IID], wf.ActiveLabels()...) { // else a human already handed it over
			if _, err := a.gl.UpdateIssue(ctx, a.spec.GitLab.Project, it.IID, gitlab.UpdateIssueOptions{
				AddLabels: []string{wf.ReadyLabel}, RemoveLabels: []string{wf.DraftLabel, wf.DoneLabel},
			}); err != nil {
				return fmt.Errorf("moving issue #%d to %q: %w", it.IID, wf.ReadyLabel, err)
			}
		}
		it.State, it.Hold = aiv1.AutopilotItemActive, nil
	}
	return nil
}

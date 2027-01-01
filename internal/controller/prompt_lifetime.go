package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// A prompt lives until it is answered or its source resolves: main is
// green again, its issue is merged or closed, the agent's run moved on, the
// pause it assessed is over (pauseOver), the cause of the hold it assessed is
// fixed (outdatedByTheFix), or a newer prompt has the same source (addPrompt). Only proposals expire by
// time, after proposalTTL, as PilotProposals do.

// syncOpenPrompts runs syncPrompts on holders, the spec tasks and the Queue
// task, and the Implement tasks (by issue) that have open prompts.
// byMilestone are the spec tasks by milestone. One failing task does not hold up the others.
func (r *AgentProjectReconciler) syncOpenPrompts(ctx context.Context, gl gitlab.API, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec,
	holders []*aiv1.AgentTask, byMilestone map[int64]*aiv1.AgentTask, issues map[int64]gitlab.Issue, implTasks map[int64]*aiv1.AgentTask) error {
	open := func(t *aiv1.AgentTask) bool {
		return slices.ContainsFunc(t.Status.Prompts, func(p aiv1.Prompt) bool { return !p.State.Closed() || p.ToDo() != nil })
	}
	now, mh, closed := r.now(), project.Status.MainHealth, closedIssues(ctx, gl, spec.GitLab.Project)
	var errs []error
	for _, st := range holders {
		if !open(st) {
			continue
		}
		// The tasks answerProposal checks a proposal's state with.
		tasks, err := r.pilotTasks(ctx, project, st)
		if err == nil {
			resolved := promptResolved(now, mh, issues, tasks, st, closed)
			if err = r.syncPrompts(ctx, st, resolved); err == nil {
				err = r.syncToDos(ctx, spec, st, issues, tasks, resolved)
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("prompts of %s: %w", pilotOf(st), err))
		}
	}
	for iid, t := range implTasks {
		if !open(t) {
			continue
		}
		var st *aiv1.AgentTask
		if t.Spec.Milestone != nil {
			st = byMilestone[t.Spec.Milestone.IID]
		}
		if err := r.syncPrompts(ctx, t, promptResolved(now, mh, issues, implTasks, st, closed)); err != nil {
			errs = append(errs, fmt.Errorf("prompts of issue #%d: %w", iid, err))
		}
	}
	return errors.Join(errs...)
}

// syncPrompts closes the open prompts of holder that resolved says are
// resolved, in one optimistic-lock patch, and writes only when one is. It
// records why and by whom each one closed.
func (r *AgentProjectReconciler) syncPrompts(ctx context.Context, holder *aiv1.AgentTask, resolved func(aiv1.Prompt) (promptClose, bool)) error {
	due := func(p aiv1.Prompt) bool {
		if p.State.Closed() {
			return false
		}
		_, ok := resolved(p)
		return ok
	}
	if !slices.ContainsFunc(holder.Status.Prompts, due) {
		return nil
	}
	now := metav1.NewTime(r.now())
	var closed []string
	err := r.patchPrompts(ctx, holder, func(list []aiv1.Prompt) []aiv1.Prompt {
		closed = closed[:0]
		for i := range list {
			if q := &list[i]; !q.State.Closed() {
				if c, ok := resolved(*q); ok {
					q.State, q.ClosedAt, q.ClosedReason, q.ClosedBy = c.State, &now, c.Reason, c.By
					closed = append(closed, q.ID+"="+string(c.Reason))
				}
			}
		}
		return list
	})
	if err == nil && len(closed) > 0 {
		log.FromContext(ctx).Info("prompts closed: their source resolved", "task", holder.Name, "prompts", closed)
	}
	return err
}

// promptClose is how an open prompt closes: its state, why and by whom.
type promptClose struct {
	State  aiv1.PromptState
	Reason aiv1.PromptClosedReason
	By     aiv1.PauseResolver
}

// superseded closes a prompt as superseded for reason, by the operator.
func superseded(reason aiv1.PromptClosedReason) (promptClose, bool) {
	return promptClose{State: aiv1.PromptSuperseded, Reason: reason, By: aiv1.ResolvedByOperator}, true
}

// promptResolved says which open prompts resolved, and how: st is the
// milestone's spec task (nil: none), tasks its issues' tasks, issues the
// open issues of the poll. closed confirms that an issue missing from
// issues is closed; it is asked only for prompts whose issue is missing.
func promptResolved(now time.Time, mh *aiv1.MainHealthStatus, issues map[int64]gitlab.Issue, tasks map[int64]*aiv1.AgentTask, st *aiv1.AgentTask,
	closed func(int64) bool) func(aiv1.Prompt) (promptClose, bool) {
	done := func(iid int64) bool {
		if autopilotItemState(st, iid) == aiv1.AutopilotItemMerged {
			return true
		}
		_, open := issues[iid]
		return !open && closed(iid)
	}
	return func(p aiv1.Prompt) (promptClose, bool) {
		src := p.Source
		switch src.Kind {
		case aiv1.PromptProposal:
			if proposalExpired(p.PostedAt, now) {
				return promptClose{State: aiv1.PromptExpired, Reason: aiv1.ClosedExpired, By: aiv1.ResolvedByOperator}, true
			}
			// Before the state, which an issue that is done changes too.
			if promptIssueDone(p, done) {
				return superseded(aiv1.ClosedIssueDone)
			}
			if p.PilotState != "" && st != nil && proposalState(st, tasks, p) != p.PilotState {
				return superseded(aiv1.ClosedStateChanged)
			}
			return promptClose{}, false
		case aiv1.PromptMainHealth:
			if !mainUnhealthy(mh, src.IssueIID) {
				return superseded(aiv1.ClosedMainHealthy)
			}
		case aiv1.PromptNeedsInput:
			// An answer not shown yet (showAnswers) keeps it.
			if t := tasks[src.IssueIID]; t != nil && src.RunRequest != 0 && t.Spec.RunRequest > src.RunRequest &&
				delivery(t.Spec.Source.PromptAnswers, p.ID) == nil {
				return superseded(aiv1.ClosedAgentRanAgain)
			}
		case aiv1.PromptBudget:
			if budgetResolved(p, st) {
				return superseded(aiv1.ClosedBudgetResolved)
			}
		case aiv1.PromptCompanionMissing:
			if companionMissingOver(p, st) {
				return superseded(aiv1.ClosedPauseOver)
			}
		case aiv1.PromptRevisit:
			// A revisit is about a merged issue's decision: its issue
			// resolves nothing.
			return promptClose{}, false
		case aiv1.PromptAssessment:
			if promptIssueDone(p, done) {
				return superseded(aiv1.ClosedIssueDone)
			}
			if ciHoldLifted(p, st, tasks) {
				return superseded(aiv1.ClosedCIGreen)
			}
			if outdatedByTheFix(st, src.Key, src.IssueIID) {
				return superseded(aiv1.ClosedCauseFixed)
			}
			if pauseOver(p, st, tasks) {
				c, ok := superseded(aiv1.ClosedPauseOver)
				c.By = pauseEndedBy(p, st)
				return c, ok
			}
			return promptClose{}, false
		}
		if promptIssueDone(p, done) {
			return superseded(aiv1.ClosedIssueDone)
		}
		return promptClose{}, false
	}
}

// promptIssueDone reports whether the issue p is about is done. A proposal
// without a source issue is about the issues its options' actions name.
func promptIssueDone(p aiv1.Prompt, done func(int64) bool) bool {
	if iid := p.Source.IssueIID; iid != 0 {
		return done(iid)
	}
	if p.Source.Kind != aiv1.PromptProposal {
		return false
	}
	var actions []aiv1.PilotAction
	for _, o := range p.Options {
		actions = append(actions, o.Actions...)
	}
	return actionsDone(actions, done)
}

// actionsDone reports whether actions name an issue and every one they name
// is done.
func actionsDone(actions []aiv1.PilotAction, done func(int64) bool) bool {
	named := false
	for _, a := range actions {
		if a.IssueIID == 0 {
			continue
		}
		if !done(a.IssueIID) {
			return false
		}
		named = true
	}
	return named
}

// pauseEndedBy is who ended the pause that assessment p, closed by
// pauseOver, was about: the milestone's ResumedBy for a pause or stalled
// event once the milestone is no longer paused. A stuck event (a hold
// records no resolver), a newer pause or an unrecorded resolver count as
// the operator's.
func pauseEndedBy(p aiv1.Prompt, st *aiv1.AgentTask) aiv1.PauseResolver {
	ap := st.Status.Autopilot // pauseOver held: not nil
	paused := ap.Phase == aiv1.AutopilotPaused && ap.PausedAt != nil
	if pauseSource(p.Source.Key) && !paused && ap.ResumedBy != "" {
		return ap.ResumedBy
	}
	return aiv1.ResolvedByOperator
}

// pauseSource reports whether the event source (with or without its
// "event/" prefix) is a pause or stalled event.
func pauseSource(source string) bool {
	key := eventBase(source)
	return strings.HasPrefix(key, "pause-") || strings.HasPrefix(key, aiv1.StalledEventPrefix)
}

// pauseOver reports whether assessment p, of a pause event (pilotEvents), is
// about a pause that ended or a state that moved on. A "stuck" event can also
// be an issue's needs-input label or hold, so it stays while its head and the
// pause or hold it could be about do. So does an explanation (explainKey), and
// that of the milestone while its pause does.
func pauseOver(p aiv1.Prompt, st *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask) bool {
	if st == nil || st.Status.Autopilot == nil {
		return false
	}
	ap := st.Status.Autopilot
	paused := ap.Phase == aiv1.AutopilotPaused && ap.PausedAt != nil
	key := eventBase(p.Source.Key)
	switch {
	case strings.HasPrefix(key, "pause-"):
		return !paused || !strings.HasPrefix(key, fmt.Sprintf("pause-%s/0/", hashString(ap.PausedReason)))
	case strings.HasPrefix(key, aiv1.StalledEventPrefix):
		return !paused || key != fmt.Sprintf("%s%d", aiv1.StalledEventPrefix, ap.PausedAt.Unix())
	case strings.HasPrefix(key, explainPrefix) && p.Source.IssueIID == 0:
		return !paused || aiv1.ProblemIssue(ap) != 0 || p.PostedAt != nil && ap.PausedAt.After(p.PostedAt.Time)
	case headEvent(key):
		iid := p.Source.IssueIID
		if paused && ap.PausedFor == iid && p.PostedAt != nil && ap.PausedAt.After(p.PostedAt.Time) {
			return true // a later pause of the issue
		}
		if it := heldItem(ap, iid); it != nil && p.PostedAt != nil && it.Hold.Since.After(p.PostedAt.Time) {
			return true // a later hold of the issue
		}
		t := tasks[iid]
		return t != nil && !strings.HasSuffix(key, "/"+t.Status.Run.PushedSHA)
	}
	return false
}

// headEvent reports whether key is that of an event about an issue's trouble
// that ends with its head: a stuck event or an explanation.
func headEvent(key string) bool {
	return strings.HasPrefix(key, "stuck/") || strings.HasPrefix(key, explainPrefix)
}

// ciHoldLifted reports whether assessment p, of a headEvent, is about a
// red-CI hold that lifted by itself: the pipeline of the same head turned
// green after p was posted (status.ci.recoveredAt), and the issue is no
// longer held, paused for or in needs-input for red CI. A hold that stays,
// or comes back for another reason, keeps p.
func ciHoldLifted(p aiv1.Prompt, st *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask) bool {
	key := eventBase(p.Source.Key)
	iid := p.Source.IssueIID
	t := tasks[iid]
	if !headEvent(key) || t == nil || p.PostedAt == nil {
		return false
	}
	run, ci := t.Status.Run, t.Status.CI
	if ci == nil || ci.RecoveredAt == nil || run.PushedSHA == "" || ci.SHA != run.PushedSHA ||
		!strings.HasSuffix(key, "/"+run.PushedSHA) || !p.PostedAt.Before(ci.RecoveredAt) ||
		run.NeedsInputCause == aiv1.NeedsInputCIRed {
		return false
	}
	if st == nil || st.Status.Autopilot == nil {
		return true
	}
	ap := st.Status.Autopilot
	paused := ap.Phase == aiv1.AutopilotPaused && ap.PausedAt != nil && ap.PausedFor == iid
	return heldItem(ap, iid) == nil && !paused
}

// proposalState is PilotState of the milestone and the actions of p's
// options, which a proposal prompt records as PilotState when it is made.
// An option made from an owner's answer later does not count.
func proposalState(st *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, p aiv1.Prompt) string {
	var actions []aiv1.PilotAction
	for _, o := range p.Options {
		if !o.FromAnswer {
			actions = append(actions, o.Actions...)
		}
	}
	return aiv1.PilotState(st, tasks, actions)
}

// mainUnhealthy reports whether the default branch is still red (or being
// retried) or flaky for issue iid: the main-red issue, or a flaky issue
// of the last pipeline. Without an issue, whether it is not green at all.
// The watcher switched off counts as green.
func mainUnhealthy(mh *aiv1.MainHealthStatus, iid int64) bool {
	if mh == nil {
		return false
	}
	switch mh.State {
	case aiv1.MainHealthRed, aiv1.MainHealthRetrying:
		return iid == 0 || mh.IssueIID == iid
	case aiv1.MainHealthFlaky:
		return iid == 0 || slices.ContainsFunc(mh.Flaky, func(f aiv1.FlakyJobReport) bool { return f.IssueIID == iid })
	}
	return false
}

// autopilotItemState is the state of issue iid in the autopilot queue of
// st, empty if it is not in it.
func autopilotItemState(st *aiv1.AgentTask, iid int64) aiv1.AutopilotItemState {
	if st == nil || st.Status.Autopilot == nil {
		return ""
	}
	items := st.Status.Autopilot.Items
	if i := slices.IndexFunc(items, func(it aiv1.AutopilotItem) bool { return it.IID == iid }); i >= 0 {
		return items[i].State
	}
	return ""
}

// closedIssues confirms through GetIssue that an issue is closed (or
// gone), once per issue and poll. An error counts as open: the prompt is
// checked again next poll.
func closedIssues(ctx context.Context, gl gitlab.API, project string) func(int64) bool {
	seen := map[int64]bool{}
	return func(iid int64) bool {
		if c, ok := seen[iid]; ok {
			return c
		}
		is, err := gl.GetIssue(ctx, project, iid)
		switch {
		case gitlab.IsNotFound(err):
			seen[iid] = true
		case err != nil:
			log.FromContext(ctx).Info("could not check the issue of a prompt", "issue", iid, "error", err.Error())
			seen[iid] = false
		default:
			seen[iid] = is.State == "closed"
		}
		return seen[iid]
	}
}

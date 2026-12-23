package controller

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// healBaseFailing rebases the active MR whose CI failed only on jobs that
// also fail on the default branch (BaseFailing), once that branch is green at
// a commit the MR is not based on: nothing reruns its pipeline, and a retry
// would run on the old base. Once per green commit (HealedOn); a ciRed pause
// or hold about the issue ends, so drive hands the rebased head to CI. The
// first active item in queue order that needs it, one per poll; a held one
// only for a ciRed hold, also while the milestone is paused.
func (a *autopilot) healBaseFailing(ctx context.Context) error {
	return a.eachItem(ctx, func(it *aiv1.AutopilotItem) bool { return it.Hold == nil || it.Hold.Kind == aiv1.PauseCIRed }, func(ctx context.Context, it *aiv1.AutopilotItem) (bool, error) {
		healed := it.HealedOn
		err := a.healItem(ctx, it)
		return it.HealedOn != healed, err
	})
}

func (a *autopilot) healItem(ctx context.Context, it *aiv1.AutopilotItem) error {
	is, ok := a.issues[it.IID]
	task := a.tasks[it.IID]
	mh := a.r.freshMainHealth(a.spec, a.project.Status.MainHealth, mainHealthStale)
	switch {
	case !ok || is.State != "opened" || task == nil || it.RebasedFrom != "",
		it.Hold == nil && a.ap.Phase != aiv1.AutopilotRunning && (a.ap.Phase != aiv1.AutopilotPaused || a.ap.PausedFor != it.IID || a.ap.PauseKind != aiv1.PauseCIRed),
		mh == nil || mh.State != aiv1.MainHealthGreen || mh.SHA == "" || mh.SHA == it.HealedOn:
		return nil
	}
	// Only the old base's red CI holds the issue, nothing before it.
	if g := a.gateCheck(it, is, task); g.state != gateFailed || g.kind != aiv1.PauseCIRed || task.Status.CI.State != aiv1.CIStateBaseFailing {
		return nil
	}
	mr, err := a.gl.GetMergeRequest(ctx, a.spec.GitLab.Project, it.MergeRequestIID)
	if err != nil {
		return fmt.Errorf("getting merge request !%d: %w", it.MergeRequestIID, err)
	}
	if mr.State != "opened" || mr.SHA != task.Status.Run.PushedSHA || mr.DiffRefs != nil && mr.DiffRefs.BaseSHA == mh.SHA {
		return nil // drive pauses for the MR; or it already has the fix
	}
	base, err := a.base(ctx)
	if err != nil {
		return err
	}
	why := fmt.Sprintf("`%s` is green at %s: rebasing !%d, whose CI failed on jobs that also failed on `%s`", base, short(mh.SHA), mr.IID, base)
	retry, asked := it.JobsRetry, task.Spec.Source.MergeBaseFor
	return a.rebaseActive(ctx, it, mr, task, why, resumption{by: aiv1.ResolvedBySelfHealed, via: aiv1.ResumedViaSelfHealed}, func() {
		it.HealedOn = mh.SHA
		did := store.CaseAction{By: store.CaseByOperator, Key: a.operatorKey("heal", it.IID, mh.SHA)}
		switch {
		case it.JobsRetry != retry:
			did.Action = remedyRetryJobs
		case it.RebasedFrom != "":
			did.Action = remedyRebase
		case task.Spec.Source.MergeBaseFor != asked:
			did.Action = "mergeBase" // the rebase could not help
		default:
			return // it paused anew
		}
		a.r.acted(a.st, it.IID, did)
	})
}

// rebaseActive rebases the active issue's MR (or, if a rebase cannot help,
// mergeBase hands it to the agent) and says so on the tracking issue with
// why; a pause it ends was resolved as res says (see resumeLine). The rebase goes first: if it fails,
// nothing is said and the next poll tries again. Once it was requested,
// requested runs (which records it). An MR already on the default branch's
// head cannot be rebased: its failed jobs run again instead, or nothing
// happens (rebaseRemedy).
func (a *autopilot) rebaseActive(ctx context.Context, it *aiv1.AutopilotItem, mr *gitlab.MergeRequest, task *aiv1.AgentTask, why string, res resumption, requested func()) error {
	remedy, refused, base, err := a.rebaseRemedy(ctx, it, mr, task)
	switch {
	case err != nil:
		return err
	case refused != "":
		a.log.Info("autopilot does not rebase the active merge request", "issue", it.IID, "mr", mr.IID, "why", refused)
		return nil
	case remedy == remedyRetryJobs:
		// A rebase exit of the ciRed hold or pause, so it ends.
		return a.remedyActive(ctx, it, remedyRebase, fmt.Sprintf("!%d is already on `%s`: its failed jobs run again instead", mr.IID, base), res, func() error {
			if err := a.retryJobs(ctx, it, mr, task); err != nil {
				return err
			}
			requested()
			return nil
		})
	}
	a.log.Info("autopilot rebases the active merge request", "issue", it.IID, "mr", mr.IID, "why", why)
	return a.remedyActive(ctx, it, remedyRebase, why, res, func() error {
		if err := a.rebase(ctx, it, mr, task); err != nil {
			return err
		}
		requested()
		return nil
	})
}

// remedyActive runs act, the remedy exit (aiv1.PauseExits) on the active
// issue, and says so on the tracking issue with why. A pause about the
// issue, or its hold, of a kind the remedy is an exit of ends, unless act
// paused or held anew, so drive follows the new head, resolved as res says.
// The pause or hold ends before the comment, so a failed comment can neither
// repeat act nor leave it in place.
func (a *autopilot) remedyActive(ctx context.Context, it *aiv1.AutopilotItem, remedy, why string, res resumption, act func() error) error {
	exitOf := func(kind aiv1.PauseKind) bool {
		return slices.ContainsFunc(aiv1.PauseExits(kind), func(e aiv1.PauseExit) bool { return e.ID == remedy })
	}
	paused := a.ap.Phase == aiv1.AutopilotPaused && a.ap.PausedFor == it.IID && exitOf(a.ap.PauseKind)
	reason := a.ap.PausedReason
	hold := it.Hold
	if hold != nil && !exitOf(hold.Kind) {
		hold = nil
	}
	if err := act(); err != nil {
		return err
	}
	line := "🔄 " + why + "."
	switch prefix := a.spec.Workflow.CommandPrefix; {
	case hold != nil && it.Hold != nil && it.Hold.Reason == hold.Reason:
		it.Hold = nil // as unhold, but before the comment
		if err := a.unblockItem(ctx, it); err != nil {
			return err
		}
		line = goesOnLine(it.IID, res, why, prefix)
	case paused && a.ap.Phase == aiv1.AutopilotPaused && a.ap.PausedReason == reason:
		a.lift(res.by, res.via)
		line = resumeLine(res, why, prefix)
	}
	return a.comment(ctx, line)
}

// mrCommand applies "rebase #N", "mergeBase #N" and "retryJobs #N" (by an
// owner on the tracking issue, or the pilot's tools): GitLab rebases the
// active issue's MR (rebaseActive), the agent merges the default branch into
// it (mergeBase), or the failed jobs of its red head pipeline run again
// (retryJobs). Anything else, or a head none can help, is answered.
func (a *autopilot) mrCommand(ctx context.Context, word, arg, by string) (string, bool, error) {
	prefix := a.spec.Workflow.CommandPrefix
	iid, _ := strconv.ParseInt(strings.TrimPrefix(arg, "#"), 10, 64)
	it, task := a.item(iid), a.tasks[iid]
	refuse := func(format string, args ...any) (string, bool, error) {
		return fmt.Sprintf("`%s` needs the active issue with a merge request, e.g. `%s %s #12`: ", word, prefix, word) + fmt.Sprintf(format, args...) + ".", false, nil
	}
	switch {
	case it == nil || it.State != aiv1.AutopilotItemActive || it == a.ap.MainRedFix:
		return refuse("#%d is not the active issue of the queue", iid)
	case it.MergeRequestIID == 0 || task == nil || task.Status.Run.PushedSHA == "":
		return refuse("#%d has no pushed merge request", iid)
	case task.RunPending():
		return refuse("a run of #%d is pending, wait for it", iid)
	case it.RebasedFrom != "":
		return refuse("a rebase of !%d is in progress", it.MergeRequestIID)
	}
	mr, err := a.gl.GetMergeRequest(ctx, a.spec.GitLab.Project, it.MergeRequestIID)
	if err != nil {
		return "", false, fmt.Errorf("getting merge request !%d: %w", it.MergeRequestIID, err)
	}
	base, err := a.base(ctx)
	if err != nil {
		return "", false, err
	}
	switch {
	case mr.State != "opened":
		return refuse("!%d is %s", mr.IID, mr.State)
	case word != "mergeBase" && mr.SHA != task.Status.Run.PushedSHA:
		// A rebase would carry someone's push past the review, a retry
		// would check another head.
		return refuse("the head of !%d (%s) is not the commit the agent pushed (%s)", mr.IID, short(mr.SHA), short(task.Status.Run.PushedSHA))
	case word == "retryJobs" && !redHead(task, mr):
		return refuse("the pipeline of !%d is not red", mr.IID)
	case word == "retryJobs":
		a.log.Info("autopilot runs the failed jobs again on request", "issue", it.IID, "mr", mr.IID, "by", by)
		return fmt.Sprintf("Retrying the failed jobs of !%d.", mr.IID), true, a.remedyActive(ctx, it, remedyRetryJobs, fmt.Sprintf("%s asked to run the failed jobs of !%d again", by, mr.IID), byCommand(by), func() error {
			return a.retryJobs(ctx, it, mr, task)
		})
	case word == "mergeBase" && !*a.spec.Workflow.ResolveConflicts:
		return refuse("the agent does not merge the default branch here (`workflow.resolveConflicts` is off)")
	case word == "mergeBase" && task.Spec.Source.MergeBaseFor == mr.SHA:
		return refuse("the agent merged `%s` into this head of !%d before", base, mr.IID)
	case word == "rebase":
		remedy, refused, _, err := a.rebaseRemedy(ctx, it, mr, task)
		switch {
		case err != nil:
			return "", false, err
		case refused != "":
			return refused + ".", false, nil
		case remedy == remedyRetryJobs:
			return fmt.Sprintf("!%d is already on `%s`: its failed jobs run again instead.", mr.IID, base), true, a.rebaseActive(ctx, it, mr, task, "", byCommand(by), func() {})
		}
		return fmt.Sprintf("Rebasing !%d.", mr.IID), true, a.rebaseActive(ctx, it, mr, task, fmt.Sprintf("%s asked to rebase !%d onto `%s`", by, mr.IID, base), byCommand(by), func() {})
	}
	a.log.Info("autopilot asks the agent to merge the default branch", "issue", it.IID, "mr", mr.IID, "by", by)
	return fmt.Sprintf("The agent merges `%s` into !%d.", base, mr.IID), true, a.remedyActive(ctx, it, "mergeBase", fmt.Sprintf("%s asked the agent to merge `%s` into !%d", by, base, mr.IID), byCommand(by), func() error {
		if err := a.mergeBase(ctx, it, mr, task, "asked by "+by); err != nil {
			return err
		}
		// A pause the remedy is no exit of holds: the run is by's takeover.
		notePauseRun(a.ap, it.IID, by, mr.SHA)
		return nil
	})
}

package controller

import (
	"cmp"
	"fmt"

	"k8s.io/apimachinery/pkg/api/meta"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// gateState is where the active issue stands at the merge gate's run,
// review and CI checks (the MR itself is checked when the gate runs).
type gateState int

const (
	// gateWaiting: the agent or CI is still working on it.
	gateWaiting gateState = iota
	// gateCIUnfinished: in review, but the CI loop never finished the
	// pushed commit.
	gateCIUnfinished
	// gateFailed: it cannot be merged; reason says why.
	gateFailed
	// gateReReview: its reviewers failed transiently; reviewed again
	// after review.retryAfter.
	gateReReview
	// gatePassed: reviewed and green.
	gatePassed
)

type gateResult struct {
	state  gateState
	kind   aiv1.PauseKind
	reason string
	// byRun: a later run can fix it (pauseRun), else a human must
	// (pauseActive).
	byRun bool
	// block: the pause also blocks the issue, for no human's fault.
	block aiv1.BlockReason
	// stranded: the issue is still on the working label after a failed run
	// that is over (strandedRun); the caller retries or moves the label.
	stranded bool
}

// strandedRun reports whether task's last run failed and recorded its cause,
// and no run is pending, running or blocked, nor asked to be blocked: its
// issue should have left the working label.
func strandedRun(task *aiv1.AgentTask) bool {
	if task == nil {
		return false
	}
	run := task.Status.Run
	// A failure with a block reason leaves the labels to syncRunBlock on purpose.
	return !task.RunPending() && run.ActiveRunRequest <= run.ObservedRunRequest && task.Status.Blocked == nil && run.BlockReason == "" &&
		run.LastResult == aiv1.RunResultFailed && run.NeedsInputCause == aiv1.NeedsInputRunFailed
}

// gateCheck checks the active issue's run, review and CI against the merge
// gate. drive pauses on a failure; while paused, autoResume continues on a
// pass and announces a failure for another reason.
func (a *autopilot) gateCheck(it *aiv1.AutopilotItem, is gitlab.Issue, task *aiv1.AgentTask) gateResult {
	wf := a.spec.Workflow
	failed := gateFailure
	stalled := a.stalledPast(it.IID, task)
	switch {
	case is.HasLabel(wf.NeedsInputLabel) && task != nil && companionCIRed(task) != "":
		// The CI loop handed the red companion to a human after the fix
		// rounds: red CI, in the companion.
		return failed(true, aiv1.PauseCIRed, "%s", companionCIRed(task))
	case is.HasLabel(wf.NeedsInputLabel):
		if reason, ok := needsInputReason(it.IID, task); ok {
			return failed(true, aiv1.PauseNeedsInput, "%s", reason)
		}
		return failed(true, aiv1.PauseNeedsInput, "#%d needs input (see its last comments): CI is still red, the run failed or the agent asked a question", it.IID)
	case !hasAny(is, wf.ActiveLabels()...):
		return failed(false, aiv1.PauseConfig, "#%d is open but has no workflow label any more; move it back to `%s` or close it", it.IID, wf.ReviewLabel)
	case stalled != "":
		return failed(true, aiv1.PauseStalled, "%s", stalled)
	case is.HasLabel(wf.WorkingLabel) && strandedRun(task):
		// The failure report could not move the label (GitLab was down or
		// rate-limited): the caller retries the run or moves the label.
		reason, _ := needsInputReason(it.IID, task)
		g := failed(true, aiv1.PauseRunFailed, "%s", reason)
		g.stranded = true
		return g
	case !is.HasLabel(wf.ReviewLabel) || task == nil || task.RunPending() || task.Status.Blocked != nil:
		return gateResult{state: gateWaiting} // blocked: waits for an outside reason
	}
	if g := a.reviewCheck(it, task); g.state != gatePassed {
		return g
	}
	for _, g := range a.ciChecks(it, task) {
		if g.state != gatePassed {
			return g
		}
	}
	return gateResult{state: gatePassed}
}

// gateFailure is a failed check of the merge gate.
func gateFailure(byRun bool, kind aiv1.PauseKind, format string, args ...any) gateResult {
	return gateResult{state: gateFailed, kind: kind, reason: fmt.Sprintf(format, args...), byRun: byRun}
}

// reviewCheck is the gate's check of the last run and its review, behind the
// workflow labels: gatePassed once only CI is left to judge.
func (a *autopilot) reviewCheck(it *aiv1.AutopilotItem, task *aiv1.AgentTask) gateResult {
	failed := gateFailure
	run := task.Status.Run
	// An owner's merge override skips the review checks for its head.
	reviewed := !a.overridden(it, run.PushedSHA, run)
	switch {
	case run.LastResult != aiv1.RunResultSucceeded && run.NeedsInputCause == aiv1.NeedsInputRunFailed:
		// A failed run records its cause, also a blocked one a human lifted.
		reason, _ := needsInputReason(it.IID, task)
		return failed(true, aiv1.PauseRunFailed, "%s", reason)
	case run.LastResult != aiv1.RunResultSucceeded:
		return failed(true, aiv1.PauseRunFailed, "the last run of #%d ended with %q", it.IID, run.LastResult)
	case reviewed && run.BlockingFindings > 0:
		return failed(true, aiv1.PauseFindings, "%d blocking review findings remain on !%d", run.BlockingFindings, it.MergeRequestIID)
	case reviewed && run.ReviewErrors > 0:
		return a.reviewErrors(it, task)
	case it.MergeRequestIID == 0 || run.PushedSHA == "":
		return failed(false, aiv1.PauseConfig, "#%d is in review without a pushed merge request", it.IID)
	case len(a.spec.Agents.Review.Reviewers) == 0:
		return failed(false, aiv1.PauseConfig, "no reviewers are configured (`agents.review.reviewers`), and autopilot only merges reviewed changes")
	case reviewed && run.ReviewedSHA != run.PushedSHA:
		return failed(true, aiv1.PauseNotReviewed, "the head of !%d (%s) was not reviewed (the last review saw %s)", it.MergeRequestIID, short(run.PushedSHA), short(run.ReviewedSHA))
	case reviewed && run.CompanionUnreviewed():
		// A companion-only push (a run without reviewers) after the review;
		// the first unreviewed companion in label order names the pause.
		for _, c := range pushedCompanions(task) {
			if c.ReviewedSHA != c.PushedSHA {
				return failed(true, aiv1.PauseNotReviewed, "the companion head of #%d (%s, %s) was not reviewed (the last review saw %s)",
					it.IID, c.Project, short(c.PushedSHA), cmp.Or(short(c.ReviewedSHA), "none"))
			}
		}
	}
	return gateResult{state: gatePassed}
}

// ciChecks is the gate's check of each pipeline of it's pushed heads: home
// first, then the companions in label order; none while CI is disabled.
func (a *autopilot) ciChecks(it *aiv1.AutopilotItem, task *aiv1.AgentTask) []gateResult {
	if a.spec.CI.Disabled {
		return nil
	}
	out := []gateResult{homeCICheck(it, task)}
	for _, c := range pushedCompanions(task) {
		out = append(out, companionCICheck(&c, task.Status.CI.CompanionCI(c.Project)))
	}
	return out
}

func homeCICheck(it *aiv1.AutopilotItem, task *aiv1.AgentTask) gateResult {
	switch ci := task.Status.CI; {
	case ci == nil || ci.SHA != task.Status.Run.PushedSHA || !ci.State.Final():
		return gateResult{state: gateCIUnfinished}
	case ci.State == aiv1.CIStateCanceled:
		return gateFailure(true, aiv1.PauseCICanceled, "the pipeline of !%d was canceled", it.MergeRequestIID)
	case ci.State == aiv1.CIStateBaseFailing:
		return gateFailure(true, aiv1.PauseCIRed, "CI of !%d is red with jobs that also fail on the default branch (%s)", it.MergeRequestIID, problem.JobList(ci.FailedJobs))
	case ci.State == aiv1.CIStateFailed:
		return gateFailure(true, aiv1.PauseCIRed, "CI of !%d is red (%s)", it.MergeRequestIID, problem.JobList(ci.FailedJobs))
	}
	return gateResult{state: gatePassed}
}

// companionCICheck: a companion must be green on its pushed head too. No
// pipeline (None) passes like at home: its landing checks it again before its
// merge.
func companionCICheck(c *aiv1.CompanionRun, cc *aiv1.CompanionCI) gateResult {
	switch ref := companionRef(c); {
	case cc == nil || cc.SHA != c.PushedSHA || !cc.State.Final():
		return gateResult{state: gateCIUnfinished}
	case cc.State == aiv1.CIStateCanceled:
		return gateFailure(true, aiv1.PauseCICanceled, "the pipeline of the companion %s was canceled", ref)
	case cc.State == aiv1.CIStateFailed:
		return gateFailure(true, aiv1.PauseCIRed, "CI of the companion %s is red (%s)", ref, problem.JobList(cc.FailedJobs))
	}
	return gateResult{state: gatePassed}
}

// stalledPast is why issue iid's stalled run pauses the autopilot
// (aiv1.PauseStalled), "" while it is not stalled or may still be restarted:
// the pilot's tries for it are used up or its one restart did not help (an
// overdue tool call may be restarted again; no pilot restarts it at all), or the run was interrupted MaxInterruptions
// times.
func (a *autopilot) stalledPast(iid int64, task *aiv1.AgentTask) string {
	if task == nil || !meta.IsStatusConditionTrue(task.Status.Conditions, aiv1.ConditionStalled) {
		return ""
	}
	stall := meta.FindStatusCondition(task.Status.Conditions, aiv1.ConditionStalled)
	run, limit, used, spent := task.Status.Run, a.spec.Pilot.MaxTriesPerProblem, int32(0), false
	if a.pilotTask == nil {
		spent = true
	} else if ps := a.pilotTask.Status.Pilot; ps != nil {
		tries := ps.Tries[problemKey(iid, string(aiv1.PauseStalled))]
		used, spent = tries.Count, tries.Count >= limit ||
			overdueStall(task) == nil && restartFailed(tries, stall.LastTransitionTime.Time, a.r.now())
	}
	if !spent && run.Interruptions < aiv1.MaxInterruptions {
		return ""
	}
	reason := fmt.Sprintf("#%d's run is stalled again after %d of %d pilot tries: %s", iid, used, limit, aiv1.StallText(*stall))
	if a.pilotTask == nil {
		reason = fmt.Sprintf("#%d's run is stalled and no pilot restarts it: %s", iid, aiv1.StallText(*stall))
	}
	if run.CurrentStep != "" && run.CurrentStepSince != nil {
		reason += fmt.Sprintf("; step %s runs for %s", run.CurrentStep, minutes(a.r.now().Sub(run.CurrentStepSince.Time)))
	}
	return reason + fmt.Sprintf(" (interruption %d of %d)", run.Interruptions, aiv1.MaxInterruptions)
}

// companionRef names a companion merge request, "group/infra!3", or its
// project without one.
func companionRef(c *aiv1.CompanionRun) string {
	if c.MRIID == 0 {
		return c.Project
	}
	return fmt.Sprintf("%s!%d", c.Project, c.MRIID)
}

// companionCIRed is the reason a companion pipeline that stayed red after
// the fix rounds holds the issue, naming the first such companion in label
// order, "" if none did.
func companionCIRed(task *aiv1.AgentTask) string {
	ci := task.Status.CI
	if ci == nil || ci.SHA != task.Status.Run.PushedSHA || ci.State == aiv1.CIStateFailed {
		return ""
	}
	for _, c := range pushedCompanions(task) {
		if cc := ci.CompanionCI(c.Project); cc != nil && cc.SHA == c.PushedSHA && cc.State == aiv1.CIStateFailed {
			return fmt.Sprintf("CI of the companion %s is still red after %d fix rounds (%s)", companionRef(&c), task.Status.Run.CIRound, problem.JobList(cc.FailedJobs))
		}
	}
	return ""
}

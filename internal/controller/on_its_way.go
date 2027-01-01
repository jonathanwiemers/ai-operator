package controller

import (
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// onItsWay reports whether the held it is fixed and lacks only the end of a
// pipeline: a later run can end the hold, none is pending, the merge gate
// passes the run and its review, and at least one pipeline of a pushed head is
// not over while every other one passes. gateCheck does not say so by itself:
// it answers gateWaiting on the working label, which the issue keeps while the
// CI loop follows its pipeline, and it stops at the first unfinished pipeline,
// while another one may be red. The merge request's head is checked by
// noteOnItsWay.
func (a *autopilot) onItsWay(it *aiv1.AutopilotItem, is gitlab.Issue, task *aiv1.AgentTask) bool {
	wf := a.spec.Workflow
	switch {
	case it.Hold == nil || !it.Hold.ResumeWhenReady || task == nil:
		return false
	case is.HasLabel(wf.NeedsInputLabel) || !hasAny(is, wf.WorkingLabel, wf.ReviewLabel):
		return false
	case task.RunPending() || task.Status.Blocked != nil || strandedRun(task) ||
		meta.IsStatusConditionTrue(task.Status.Conditions, aiv1.ConditionStalled):
		return false
	case a.reviewCheck(it, task).state != gatePassed:
		return false
	}
	unfinished := false
	for _, g := range a.ciChecks(it, task) {
		switch g.state {
		case gateCIUnfinished:
			unfinished = true
		case gatePassed:
		default:
			return false
		}
	}
	return unfinished && !pipelineGivenUp(task)
}

// pipelineGivenUp reports whether a pipeline of task's pushed heads that is
// not over is known to be red: the agent is fixing it, or its last retry after
// a failure of the runner failed too, which the CI loop keeps as running until
// the other pipelines are over (syncCI).
func pipelineGivenUp(task *aiv1.AgentTask) bool {
	red := func(state aiv1.CIState, pipeline int64, in *aiv1.CIInfraRetry) bool {
		return state == aiv1.CIStateFixing || in != nil && in.PipelineID != 0 && in.PipelineID == pipeline && in.DueAt == nil
	}
	ci := task.Status.CI
	if ci == nil {
		return false
	}
	if ci.SHA == task.Status.Run.PushedSHA && red(ci.State, ci.PipelineID, ci.Infra) {
		return true
	}
	for _, c := range pushedCompanions(task) {
		if cc := ci.CompanionCI(c.Project); cc != nil && cc.SHA == c.PushedSHA && red(cc.State, cc.PipelineID, cc.Infra) {
			return true
		}
	}
	return false
}

// noteOnItsWay records on it's hold since when it is on its way (onItsWay), or
// that it is not. mr is its merge request as this poll read it, nil when it was
// not read: then the hold only loses the record.
func (a *autopilot) noteOnItsWay(it *aiv1.AutopilotItem, is gitlab.Issue, task *aiv1.AgentTask, mr *gitlab.MergeRequest) {
	switch {
	case it.Hold == nil:
	case !a.onItsWay(it, is, task), mr != nil && (mr.State != "opened" || mr.SHA != task.Status.Run.PushedSHA):
		it.Hold.OnItsWaySince = nil
	case mr != nil && it.Hold.OnItsWaySince == nil:
		a.log.Info("a held issue is fixed and waits for its pipeline", "issue", it.IID)
		it.Hold.OnItsWaySince = &metav1.Time{Time: a.r.now()}
	}
}

// waitsForTheFix reports whether the event of key about the held issue iid of
// st waits until its fix is over: the issue is on its way, or a run that is
// neither stalled nor blocked works on it. That covers its hold and its
// needs-input label. What the reason says is from before the fix, so the pilot
// is asked anew, with the head and reason of then, if the hold is still there.
func waitsForTheFix(st *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, key string, iid int64) bool {
	if ap := st.Status.Autopilot; !strings.HasPrefix(key, "stuck/") || ap == nil || heldItem(ap, iid) == nil {
		return false
	}
	t := tasks[iid]
	return problem.OnItsWay(st, iid) || t != nil && t.RunPending() && !isStalled(t) && t.Status.Blocked == nil
}

// outdatedByTheFix reports whether what the pilot made of event source
// ("event/<key>@<request>") about issue iid of st is out of date because the
// issue is on its way: it judged the reason from before. Not what it made of
// the default branch, a GitLab limit, a spend heads-up or a re-review.
func outdatedByTheFix(st *aiv1.AgentTask, source string, iid int64) bool {
	key, event := strings.CutPrefix(source, "event/")
	return event && problem.OnItsWay(st, iid) &&
		!slices.ContainsFunc([]string{aiv1.MainRedEventPrefix, aiv1.FlakyEventPrefix, gitLabEventPrefix, budgetAlertPrefix, rereviewPrefix},
			func(prefix string) bool { return strings.HasPrefix(key, prefix) })
}

// anyOnItsWay reports whether an issue of st is on its way.
func anyOnItsWay(st *aiv1.AgentTask) bool {
	return slices.ContainsFunc(st.Status.Autopilot.Items, func(it aiv1.AutopilotItem) bool { return problem.OnItsWay(st, it.IID) })
}

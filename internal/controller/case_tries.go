package controller

import (
	"slices"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// tryEnded reports whether what was tried on the problem of issue iid of st
// has had its effect: no run of the issue's task is pending or running, the
// pipelines of its pushed heads are final, and no rebase is in progress. For
// the milestone or queue itself (iid 0), no command of the pilot waits to be
// applied. st is nil for an issue on no queue, task for one without a task.
func tryEnded(spec aiv1.AgentProjectSpec, st, task *aiv1.AgentTask, iid int64, now time.Time) bool {
	if iid == 0 {
		return !problem.PilotCommandWaits(st)
	}
	if task != nil && (task.RunPending() || !pipelinesEnded(spec, task) || companionRebasing(task, now)) {
		return false
	}
	if st == nil || st.Status.Autopilot == nil {
		return true
	}
	return !slices.ContainsFunc(st.Status.Autopilot.Items, func(it aiv1.AutopilotItem) bool {
		return it.IID == iid && it.RebasedFrom != "" && problem.WithinRebase(it.RebasedAt, now)
	})
}

// pipelinesEnded reports whether the CI loop is done with task's pushed heads,
// home and companions, or has nothing to follow. A head the status is not about
// yet is followed on the next poll, but only after a run that succeeded.
func pipelinesEnded(spec aiv1.AgentProjectSpec, task *aiv1.AgentTask) bool {
	run, ci := task.Status.Run, task.Status.CI
	if spec.CI.Disabled || run.PushedSHA == "" {
		return true
	}
	behind := ci == nil || ci.SHA != run.PushedSHA || slices.ContainsFunc(pushedCompanions(task), func(c aiv1.CompanionRun) bool {
		cc := ci.CompanionCI(c.Project)
		return cc == nil || cc.SHA != c.PushedSHA
	})
	if behind {
		return run.LastResult != aiv1.RunResultSucceeded
	}
	return ci.Done()
}

// companionRebasing reports whether a rebase of one of task's companion merge
// requests is in progress.
func companionRebasing(task *aiv1.AgentTask, now time.Time) bool {
	return slices.ContainsFunc(pushedCompanions(task), func(c aiv1.CompanionRun) bool {
		return rebasing(task, c) && problem.WithinRebase(task.Spec.Source.CompanionRebase.At, now)
	})
}

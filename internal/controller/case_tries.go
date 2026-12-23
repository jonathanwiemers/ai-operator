package controller

import (
	"slices"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// tryEnded reports whether what was tried on the problem of issue iid of st
// has had its effect: no run of the issue's task is pending or running, the
// pipelines of its pushed heads are final, and no rebase is in progress. For
// the milestone or queue itself (iid 0), no command of the pilot waits to be
// applied. st is nil for an issue on no queue, task for one without a task.
func tryEnded(spec aiv1.AgentProjectSpec, st, task *aiv1.AgentTask, iid int64, now time.Time) bool {
	if iid == 0 {
		return !pilotCommandWaits(st)
	}
	if task != nil && (task.RunPending() || !pipelinesEnded(spec, task) || companionRebasing(task, now)) {
		return false
	}
	if st == nil || st.Status.Autopilot == nil {
		return true
	}
	return !slices.ContainsFunc(st.Status.Autopilot.Items, func(it aiv1.AutopilotItem) bool {
		return it.IID == iid && it.RebasedFrom != "" && withinRebase(it.RebasedAt, now)
	})
}

// pilotCommandWaits reports whether a queue command of the pilot (or of an
// owner through it) on st was not applied yet: by the revisits for a revisit,
// else by the autopilot.
func pilotCommandWaits(st *aiv1.AgentTask) bool {
	if st == nil || st.Status.Pilot == nil {
		return false
	}
	var applied, revisited int64
	if ap := st.Status.Autopilot; ap != nil {
		applied = ap.LastPilotCommand
	}
	if rs := st.Status.Revisits; rs != nil {
		revisited = rs.LastPilotCommand
	}
	return slices.ContainsFunc(st.Status.Pilot.Commands, func(c aiv1.PilotCommand) bool {
		if c.Action.Tool == "revisit" {
			return c.Seq > revisited
		}
		return c.Seq > applied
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
		return rebasing(task, c) && withinRebase(task.Spec.Source.CompanionRebase.At, now)
	})
}

// withinRebase reports whether a rebase asked for at at can still be running.
// The record of one that did not help stays while the issue is held, so it
// counts for rebaseGrace only.
func withinRebase(at *metav1.Time, now time.Time) bool {
	return at != nil && now.Sub(at.Time) < rebaseGrace
}

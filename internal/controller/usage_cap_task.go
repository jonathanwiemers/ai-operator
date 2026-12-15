package controller

import (
	"fmt"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// holdForUsageCap applies the project's usage cap to the task's pending run.
// A held run is recorded like a usage-limit deferral minus the limit:
// status.run.deferredUntil is the cap's until (a later deferral is kept) and
// the block reason is quota; deferrals, usage limits and the last result stay
// as they are. A quota deferral without a deferring limit whose run the cap no
// longer holds (the cap was raised or cleared, or an owner wrote to the pilot)
// is released at once.
//
// It reports whether the cap alone holds the run: the pod and queue decisions
// then treat the run as not pending, so chat turns and warm requests still get
// a pod, while the runner keeps the run from starting.
func holdForUsageCap(task *aiv1.AgentTask, status aiv1.AgentProjectStatus, now time.Time) bool {
	run := &task.Status.Run
	_, limited := run.DeferringLimit()
	hold, held := aiv1.UsageCapHolds(task, status, now)
	if !held {
		inProgress := run.ActiveRunRequest > run.ObservedRunRequest
		if task.RunPending() && !inProgress && !limited && run.BlockReason == aiv1.BlockQuota &&
			run.DeferredUntil != nil && run.DeferredUntil.After(now) {
			run.DeferredUntil = nil
		}
		return false
	}
	if run.DeferredUntil == nil || run.DeferredUntil.Before(&hold.Until) {
		until := hold.Until
		run.DeferredUntil = &until
		run.BlockReason = aiv1.BlockQuota
	}
	return run.BlockReason == aiv1.BlockQuota && !limited
}

// usageCapMessage is the Waiting message of a run the cap holds, e.g.
// "claude five_hour at 82 % (usage cap 80 %); starts at 2026-12-15T18:00:00Z".
func usageCapMessage(c aiv1.UsageCap) string {
	return fmt.Sprintf("%s %s at %d %% (usage cap %d %%); starts at %s",
		c.Engine, c.Window, c.Percent, c.CapPercent, c.Until.UTC().Format(time.RFC3339))
}

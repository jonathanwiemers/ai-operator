package v1alpha1

import (
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// DefaultMaxUsagePercent is the usage cap of an install that sets no
// --agent-max-usage-percent: autonomous runs wait while a usage window of the
// claude engine is at or over it.
const DefaultMaxUsagePercent int32 = 80

// UsageCap is a usage cap that holds: a window of the Claude subscription is
// at or over the project's effective cap, so new autonomous runs wait.
type UsageCap struct {
	// Engine whose window is over the cap; always claude.
	Engine Engine `json:"engine"`

	// Window is the name of the window that holds longest, e.g. five_hour or
	// seven_day.
	Window string `json:"window"`

	// Percent of the window that is used.
	Percent int32 `json:"percent"`

	// CapPercent is the project's effective cap.
	CapPercent int32 `json:"capPercent"`

	// Until is when the hold ends: the latest reset among the windows at or
	// over the cap.
	Until metav1.Time `json:"until"`
}

// EffectiveMaxUsagePercent is the project's usage cap: its own
// maxUsagePercent, else the install's (--agent-max-usage-percent), else
// DefaultMaxUsagePercent when install is 0.
func (a AgentsSpec) EffectiveMaxUsagePercent(install int32) int32 {
	switch {
	case a.MaxUsagePercent != nil:
		return *a.MaxUsagePercent
	case install != 0:
		return install
	}
	return DefaultMaxUsagePercent
}

// ComputeUsageCap returns the hold of capPercent over the claude engine's
// windows in usage whose reset is after now: Until is the latest reset among
// the windows at or over the cap, Window and Percent those of that window.
// It returns nil when no window qualifies, or when capPercent is 100 or more
// (the cap is off; only hard limits defer).
func ComputeUsageCap(usage []EngineUsage, capPercent int32, now time.Time) *UsageCap {
	if capPercent >= 100 {
		return nil
	}
	var held *UsageCap
	for _, u := range usage {
		if u.Engine != EngineClaude {
			continue
		}
		for _, w := range u.Windows {
			if w.Percent < capPercent || w.ResetsAt == nil || !w.ResetsAt.After(now) {
				continue
			}
			if held == nil || w.ResetsAt.After(held.Until.Time) {
				held = &UsageCap{Engine: EngineClaude, Window: w.Name, Percent: w.Percent,
					CapPercent: capPercent, Until: *w.ResetsAt}
			}
		}
	}
	return held
}

// UsageCapHold reports the project's usage cap while it holds: set, and its
// Until after now. It covers the time between project syncs.
func (s AgentProjectStatus) UsageCapHold(now time.Time) (UsageCap, bool) {
	if s.UsageCap == nil || !s.UsageCap.Until.After(now) {
		return UsageCap{}, false
	}
	return *s.UsageCap, true
}

// UsageCapHolds reports whether the project's usage cap holds the task's
// pending run, and the cap. The operator and the runner both decide with it.
// It holds a pending run that is not interrupted (an interrupted run restarts
// to finish its job) of a Spec, Implement, Dependencies or Lessons task, or of a
// Coordinate task whose pending requests include no owner-started work: a
// pilot message, a prompt refine or a follow-up draft. Pilot runs for events
// or the retrospective, and queue pilot rounds, are held. Queue tasks and
// chat turns are never held.
func UsageCapHolds(task *AgentTask, status AgentProjectStatus, now time.Time) (UsageCap, bool) {
	held, ok := status.UsageCapHold(now)
	if !ok || !task.RunPending() || task.Status.Run.ActiveRunRequest > task.Status.Run.ObservedRunRequest {
		return UsageCap{}, false
	}
	switch task.Spec.Type {
	case TaskTypeSpec, TaskTypeImplement, TaskTypeDependencies, TaskTypeLessons:
		return held, true
	case TaskTypeCoordinate:
		if ownerStartedPending(task) {
			return UsageCap{}, false
		}
		return held, true
	}
	return UsageCap{}, false
}

// ownerStartedPending reports whether a pending run request of the task
// carries an owner's pilot message, prompt refine or follow-up draft.
func ownerStartedPending(task *AgentTask) bool {
	pending := func(q int64) bool {
		return q > task.Status.Run.ObservedRunRequest && q <= task.Spec.RunRequest
	}
	src := task.Spec.Source
	for _, m := range src.PilotMessages {
		if pending(m.Request) {
			return true
		}
	}
	for _, r := range src.PromptRefines {
		if pending(r.Request) {
			return true
		}
	}
	return src.FollowUpDraft != nil && pending(src.FollowUpDraft.Request)
}

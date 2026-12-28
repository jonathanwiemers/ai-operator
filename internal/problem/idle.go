package problem

import (
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// IdleSince is since when nothing moves on problem e: its last progress or
// owner's action, or the end of a wait that is known (waitEnd), also one
// ahead. waiting are the tasks whose wait counts, nil ones too: the pilot and
// the issue's, for a problem of the milestone or queue itself its own task and
// those of the active issues. The operator hands a problem over, and the Desk
// says when, by this clock.
func IdleSince(spec aiv1.AgentProjectSpec, e aiv1.ProblemStatus, waiting []*aiv1.AgentTask) time.Time {
	since := e.LastProgressAt.Time
	later := func(at time.Time) {
		if at.After(since) {
			since = at
		}
	}
	if e.OwnerActedAt != nil {
		later(e.OwnerActedAt.Time)
	}
	for _, t := range waiting {
		later(waitEnd(spec, t))
	}
	return since
}

// waitEnd is when the wait of t's run ends that has a known end, also once it
// has passed: a limit that deferred it, or the retry of one that failed for an
// outside reason. Zero without one.
func waitEnd(spec aiv1.AgentProjectSpec, t *aiv1.AgentTask) time.Time {
	if t == nil {
		return time.Time{}
	}
	run := t.Status.Run
	switch {
	case t.RunPending() && run.DeferredUntil != nil:
		return run.DeferredUntil.Time
	case !t.RunPending() && run.LastResult == aiv1.RunResultFailed && run.BlockReason == aiv1.BlockInfra &&
		t.Spec.Source.InfraRetry != run.ObservedRunRequest && run.LastActivityTime != nil && t.Spec.Type != aiv1.TaskTypeCoordinate:
		return run.LastActivityTime.Add(spec.Lifecycle.InfraRetryAfter.Duration)
	}
	return time.Time{}
}

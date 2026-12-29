package problem

import (
	"slices"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// RebaseGrace is how long GitLab may take to show a rebased head after the
// rebase was asked for.
const RebaseGrace = 5 * time.Minute

// PilotCommandWaits reports whether a queue command of the pilot (or of an
// owner through it) on st was not applied yet: by the revisits for a revisit,
// else by the autopilot.
func PilotCommandWaits(st *aiv1.AgentTask) bool {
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

// WithinRebase reports whether a rebase asked for at at can still be running.
// The record of one that did not help stays while the issue is held, so it
// counts for RebaseGrace only.
func WithinRebase(at *metav1.Time, now time.Time) bool {
	return at != nil && now.Sub(at.Time) < RebaseGrace
}

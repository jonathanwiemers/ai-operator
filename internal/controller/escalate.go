package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
)

// escalate tells the owners once that a stuck pause cannot move: after
// pilot.escalateAfter, when every active item is held and the pilot has used
// up its tries on each held issue's problem (or there is no pilot). It is sent
// once per pause and heads (status.autopilot.escalation); lift clears it. The
// comment goes first: a failed one is tried again on the next poll.
func (a *autopilot) escalate(ctx context.Context) error {
	after := a.spec.Pilot.EscalateAfterOf()
	if a.ap.Phase != aiv1.AutopilotPaused || a.ap.PauseKind != aiv1.PauseStuck || after <= 0 || a.ap.PausedAt == nil {
		return nil
	}
	now := a.r.now()
	stuck := now.Sub(a.ap.PausedAt.Time)
	if stuck < after {
		return nil
	}
	held, heads, ok := a.spentHolds()
	if !ok {
		return nil
	}
	if e := a.ap.Escalation; e != nil && e.PausedAt.Equal(a.ap.PausedAt) && e.Heads == heads {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "🚨 Autopilot is stuck for %s and the pilot has nothing left to try.", minutes(stuck))
	for _, it := range held {
		fmt.Fprintf(&b, "\n\n#%d (%s): %s\n%s", it.IID, it.Hold.Kind, notify.Defuse(it.Hold.Reason), a.exitLines(it.Hold.Kind, it.IID, true))
	}
	a.log.Info("autopilot escalates a stuck pause", "stuckFor", stuck)
	url, err := a.commentURL(ctx, b.String()+a.mention(aiv1.NotifyAutopilotPaused))
	if err != nil {
		return err
	}
	a.ap.Escalation = &aiv1.AutopilotEscalation{At: metav1.Time{Time: now}, PausedAt: *a.ap.PausedAt, Heads: heads, NoteURL: url}
	return nil
}

// spentHolds returns the held active items and a hash of their IIDs and
// pushed heads, ok when there is at least one, none is unheld, and each has
// used up pilot.maxTriesPerProblem for its hold's kind, is stalled past the
// pilot's help (stalledPast), or there is no pilot.
func (a *autopilot) spentHolds() (held []*aiv1.AutopilotItem, heads string, ok bool) {
	var ps *aiv1.PilotStatus
	if a.pilotTask != nil {
		ps = a.pilotTask.Status.Pilot
	}
	h := sha256.New()
	for i := range a.ap.Items {
		it := &a.ap.Items[i]
		if it.State != aiv1.AutopilotItemActive {
			continue
		}
		if it.Hold == nil {
			return nil, "", false
		}
		head := ""
		if t := a.tasks[it.IID]; t != nil {
			head = t.Status.Run.PushedSHA
		}
		if a.pilotTask != nil {
			var used int32
			if ps != nil {
				used = ps.Tries[problemKey(it.IID, string(it.Hold.Kind))].Count
			}
			// A stalled run is past help before that once its one restart
			// failed: no other try is waited for.
			past := it.Hold.Kind == aiv1.PauseStalled && a.stalledPast(it.IID, a.tasks[it.IID]) != ""
			if used < a.spec.Pilot.MaxTriesPerProblem && !past {
				return nil, "", false
			}
		}
		fmt.Fprintf(h, "%d=%s\n", it.IID, head)
		held = append(held, it)
	}
	if len(held) == 0 {
		return nil, "", false
	}
	return held, hex.EncodeToString(h.Sum(nil))[:16], true
}

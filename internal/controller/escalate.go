package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
)

// escalate tells the owners once that a stuck pause cannot move: after
// pilot.escalateAfter, when every active item is held and the pilot has used
// up its tries on each held issue's problem (or there is no pilot). It is sent
// once per pause and heads (status.autopilot.escalation); lift clears it. The
// comment goes first: a failed one is tried again on the next poll. Owners who
// were asked with what was tried (asked) hear nothing more, and the pilot's
// last look at each issue comes first.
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
	if !ok || a.asked(held) || slices.ContainsFunc(held, a.lastLookDue) {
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

// asked reports whether a prompt that lists the used-up tries put each held
// item to the owners: one still open, or answered since the last try without
// anything to run (else the tries had started again).
func (a *autopilot) asked(held []*aiv1.AutopilotItem) bool {
	return !slices.ContainsFunc(held, func(it *aiv1.AutopilotItem) bool {
		last := a.triesOf(it).LastAt
		return !slices.ContainsFunc(a.st.Status.Prompts, func(p aiv1.Prompt) bool {
			return p.TriesUsed && p.Source.IssueIID == it.IID && (!p.State.Closed() ||
				p.State == aiv1.PromptAnswered && p.PostedAt != nil && last != nil && !p.PostedAt.Before(last))
		})
	})
}

// lastLookDue reports whether the pilot has yet to look at held item it after
// its last try: the try has not ended, or the look is not handed over, not over
// or not put to the owners.
func (a *autopilot) lastLookDue(it *aiv1.AutopilotItem) bool {
	t := a.triesOf(it)
	if t.Seq == 0 || t.Count < a.spec.Pilot.MaxTriesPerProblem {
		return false
	}
	if !tryOver(a.spec, a.st, a.tasks[it.IID], t, it.IID, string(it.Hold.Kind), a.r.now()) {
		return true
	}
	coord := a.pilotTask
	look := func(key string) bool {
		return strings.Contains(key, fmt.Sprintf("/%d/", it.IID)) && strings.HasSuffix(key, againKey("", t.Seq))
	}
	if i := slices.IndexFunc(coord.Spec.Source.PilotEvents, func(ev aiv1.PilotEvent) bool { return look(ev.Key) }); i >= 0 &&
		coord.Spec.Source.PilotEvents[i].Request > coord.Status.Run.ObservedRunRequest {
		return true
	}
	return !slices.ContainsFunc(coord.Status.Pilot.Events, look) || len(coord.Status.Pilot.Proposed) > 0
}

// triesOf are the pilot's tries on the problem of held item it.
func (a *autopilot) triesOf(it *aiv1.AutopilotItem) aiv1.PilotTries {
	if a.pilotTask == nil {
		return aiv1.PilotTries{}
	}
	return triesOn(pilotTries(a.pilotTask), problemKey(it.IID, string(it.Hold.Kind)), 0)
}

// spentHolds returns the held active items and a hash of their IIDs and
// pushed heads, ok when there is at least one, none is unheld, and each has
// used up pilot.maxTriesPerProblem for its hold's kind, is stalled past the
// pilot's help (stalledPast), or there is no pilot.
func (a *autopilot) spentHolds() (held []*aiv1.AutopilotItem, heads string, ok bool) {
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
			// A stalled run is past help before that once its one restart
			// failed: no other try is waited for.
			past := it.Hold.Kind == aiv1.PauseStalled && a.stalledPast(it.IID, a.tasks[it.IID]) != ""
			if a.triesOf(it).Count < a.spec.Pilot.MaxTriesPerProblem && !past {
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

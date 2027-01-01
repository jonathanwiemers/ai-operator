package controller

import (
	"context"
	"fmt"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// The autopilot side of a plan item whose companion the milestone lacks
// (aiv1.PauseCompanionMissing): the pending issue is held before it starts,
// and what waits only for it is a wait, not a stuck pause.

// companionMissingHeld says whether it is held for a missing companion.
func companionMissingHeld(it *aiv1.AutopilotItem) bool {
	return it.Hold != nil && it.Hold.Kind == aiv1.PauseCompanionMissing
}

// missingCompanions are the companions the plan gives issue iid although
// the milestone has no repo line for them, nil for none.
func (a *autopilot) missingCompanions(iid int64) (projects []string) {
	for _, p := range a.st.Status.Plan {
		if p.IID == iid {
			for _, m := range p.MissingCompanions {
				projects = append(projects, m.Project)
			}
			return projects
		}
	}
	return nil
}

// companionsText names projects in backticks: "the companion `a`" for one,
// "the companions `a`, `b`" for several.
func companionsText(projects []string) string {
	quoted := make([]string, len(projects))
	for i, p := range projects {
		quoted[i] = "`" + p + "`"
	}
	if len(projects) == 1 {
		return "the companion " + quoted[0]
	}
	return "the companions " + strings.Join(quoted, ", ")
}

// companionMissing holds each pending item whose plan entry names a
// companion the milestone lacks, with one comment (hold says it once per
// reason), and lifts the hold once the plan no longer does: a re-plan with
// the companion, or one that dropped it. An item that left pending (closed,
// skipped, started) drops the hold silently.
func (a *autopilot) companionMissing(ctx context.Context) error {
	prefix := a.spec.Workflow.CommandPrefix
	for i := range a.ap.Items {
		it := &a.ap.Items[i]
		if it.State != aiv1.AutopilotItemPending {
			if companionMissingHeld(it) {
				it.Hold = nil
			}
			continue
		}
		switch projects := a.missingCompanions(it.IID); {
		case len(projects) > 0:
			reason := fmt.Sprintf("the plan gives it %s, which the milestone has no `%s repo` line for", companionsText(projects), prefix)
			if err := a.hold(ctx, it, aiv1.PauseCompanionMissing, reason); err != nil {
				return err
			}
		case companionMissingHeld(it):
			res := resumption{by: aiv1.ResolvedByOperator, via: aiv1.ResumedViaCauseGone}
			if err := a.unhold(ctx, it, res, "the plan no longer gives it a companion the milestone lacks"); err != nil {
				return err
			}
		}
	}
	return nil
}

// waitsOnlyForOwners says whether every pending item waits only for items
// held for a missing companion or for an issue outside the queue that an owner
// chose (waitsOutside): it does so itself, or each dependency it
// still waits for does so. The queue then waits for the owners' answer
// instead of pausing stuck.
func (a *autopilot) waitsOnlyForOwners() bool {
	memo := map[int64]bool{}
	pending := false
	for _, it := range a.ap.Items {
		if it.State != aiv1.AutopilotItemPending {
			continue
		}
		pending = true
		if !a.waitsForOwner(it.IID, memo) {
			return false
		}
	}
	return pending
}

func (a *autopilot) waitsForOwner(iid int64, memo map[int64]bool) bool {
	if v, ok := memo[iid]; ok {
		return v
	}
	memo[iid] = false // a cycle is no such wait
	it := a.item(iid)
	if it == nil || it.State != aiv1.AutopilotItemPending {
		return false
	}
	if companionMissingHeld(it) || a.waitsOutside(it) {
		memo[iid] = true
		return true
	}
	waits := false
	for _, d := range a.deps(iid) {
		dep := a.item(d)
		if dep == nil || dep.State == aiv1.AutopilotItemMerged || dep.State == aiv1.AutopilotItemSkipped && it.StartAnyway {
			continue
		}
		if !a.waitsForOwner(d, memo) {
			return false
		}
		waits = true
	}
	memo[iid] = waits
	return waits
}

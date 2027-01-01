package ui

import (
	"slices"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/rules"
)

// draftChange is what a plan's draft holds and what its last change did.
type draftChange struct {
	Requirements, Removed []PlanRequirement // never nil
	Change                PlanChange
	CanUndo, Undone       bool
}

// draftChanges compares the draft at i of a plan's drafts with its previous
// version. A draft without one is new when the plan has an older draft: so the
// drafts of the planner's first answer have no mark, and neither have drafts
// from before createdAt existed. After an undo there are no marks, and a
// created draft, or one being created, has neither marks nor an undo.
func draftChanges(drafts []aiv1.PlanDraft, i int) draftChange {
	d := drafts[i]
	now := rules.Requirements(d.Draft)
	c := draftChange{Requirements: planRequirements(now), Removed: []PlanRequirement{}}
	prev := d.Previous
	switch {
	case d.CreatedMilestoneIID != 0:
	case prev == nil:
		if d.CreatedAt != nil && slices.ContainsFunc(drafts, func(o aiv1.PlanDraft) bool { return o.CreatedAt == nil || o.CreatedAt.Before(d.CreatedAt) }) {
			c.Change = PlanChangeNew
		}
	default:
		c.CanUndo, c.Undone = true, prev.Undone
		if prev.Undone || prev.Title == d.Title && slices.Equal(prev.Companions, d.Companions) && rules.SameText(prev.Draft, d.Draft) {
			break
		}
		c.Change = PlanChangeChanged
		changes, removed := rules.CompareRequirements(rules.Requirements(prev.Draft), now)
		for i, change := range changes {
			c.Requirements[i].Change = PlanChange(change)
		}
		c.Removed = planRequirements(removed)
	}
	return c
}

func planRequirements(list []rules.Requirement) []PlanRequirement {
	out := make([]PlanRequirement, 0, len(list))
	for _, r := range list {
		out = append(out, PlanRequirement{Number: r.Number, Title: r.Title})
	}
	return out
}

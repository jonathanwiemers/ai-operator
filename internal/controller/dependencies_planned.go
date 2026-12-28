package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"k8s.io/apimachinery/pkg/api/equality"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

// linkPlans keeps each entry's link to the plan started from its merge
// request (Decisions 5 and 8): a live plan that names an unlinked entry
// links it as planned, the plan's first created milestone fills Milestone,
// and an entry whose plan is gone, being deleted or failed before any
// milestone is unlinked, so handOverDependencies gives it the handover it
// would get now (D1015-P1). Once Milestone is set, the plan no longer
// matters. Each changed entry is saved at once.
func (p *projectPoll) linkPlans(ctx context.Context) error {
	task := p.depsTask
	if task.Status.Dependencies == nil || len(task.Status.Dependencies.Entries) == 0 {
		return nil
	}
	var list aiv1.AgentPlanList
	if err := p.r.List(ctx, &list, client.InNamespace(p.project.Namespace)); err != nil {
		return fmt.Errorf("listing plans: %w", err)
	}
	plans := map[string]*aiv1.AgentPlan{}
	var byMR []*aiv1.AgentPlan
	for i := range list.Items {
		pl := &list.Items[i]
		if pl.Spec.ProjectRef != p.project.Name || pl.Spec.Source == nil || pl.Spec.Source.DependencyUpdate == nil || pl.DeletionTimestamp != nil {
			continue
		}
		plans[pl.Name] = pl
		// A plan whose milestone left the active list does not link anew:
		// landPlanned unlinked the entry from a deleted one, and a link
		// to it would come back every poll.
		if m := createdMilestone(pl); planLive(pl) && (m == 0 || p.openMilestones[m]) {
			byMR = append(byMR, pl)
		}
	}
	// The oldest live plan naming a merge request links it (D1015-P6).
	slices.SortStableFunc(byMR, func(a, b *aiv1.AgentPlan) int {
		if c := a.CreationTimestamp.Compare(b.CreationTimestamp.Time); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	for i := range task.Status.Dependencies.Entries {
		orig := task.DeepCopy()
		e := &task.Status.Dependencies.Entries[i]
		if e.Handover == aiv1.HandoverPlanned && e.Milestone == 0 {
			pl := plans[e.Plan]
			switch {
			case pl == nil || !planLive(pl):
				log.FromContext(ctx).Info("dependency update unlinked from its plan", "mr", e.MR, "plan", e.Plan)
				e.Handover, e.Plan, e.WaitingReason, e.WaitingSince = "", "", "", nil
			default:
				e.Milestone = createdMilestone(pl)
			}
		}
		if linkable(*e) {
			if j := slices.IndexFunc(byMR, func(pl *aiv1.AgentPlan) bool { return pl.Spec.Source.DependencyUpdate.MR == e.MR }); j >= 0 {
				pl := byMR[j]
				e.Handover, e.Plan, e.Milestone, e.WaitingReason, e.WaitingSince = aiv1.HandoverPlanned, pl.Name, createdMilestone(pl), "", nil
				log.FromContext(ctx).Info("dependency update linked to its plan", "mr", e.MR, "plan", pl.Name)
			}
		}
		if !equality.Semantic.DeepEqual(orig.Status.Dependencies.Entries, task.Status.Dependencies.Entries) {
			if err := p.saveDeps(ctx, orig, "dependencies.planned"); err != nil {
				return err
			}
		}
	}
	return nil
}

// linkable reports whether a plan may link e: it is open, not planned yet,
// was never handed to the queue, and its handover is empty or waiting
// without a queue issue.
func linkable(e aiv1.DependencyEntry) bool {
	return e.State != aiv1.DependencyLeft && e.HandedOver == nil && e.Issue == 0 &&
		(e.Handover == "" || e.Handover == aiv1.HandoverWaiting)
}

// planLive reports whether pl may hold a link: it has not failed before any
// of its drafts has a milestone.
func planLive(pl *aiv1.AgentPlan) bool {
	return pl.Status.Phase != aiv1.AgentPlanFailed || createdMilestone(pl) > 0
}

// createdMilestone is the IID of the first of pl's drafts with a created
// milestone; 0 when there is none.
func createdMilestone(pl *aiv1.AgentPlan) int64 {
	for _, d := range pl.Status.Drafts {
		if d.CreatedMilestoneIID > 0 {
			return d.CreatedMilestoneIID
		}
	}
	return 0
}

// landPlanned lands the planned entries whose milestone closed (Decision 7):
// Renovate's merge request, if still open, is closed with "Landed in %N."
// and the milestone's marker, and the entry is merged with its Milestone
// (D1015-P2). A milestone in the poll's active list is not read again; one
// missing from it is read once (D1015-P4), and a deleted one unlinks the
// entry (D1015-P5). Each changed entry is saved at once.
func (p *projectPoll) landPlanned(ctx context.Context) error {
	task := p.depsTask
	if task.Status.Dependencies == nil || p.openMilestones == nil {
		return nil
	}
	var errs []error
	for i := range task.Status.Dependencies.Entries {
		e := task.Status.Dependencies.Entries[i]
		if e.Handover != aiv1.HandoverPlanned || e.Milestone <= 0 || p.openMilestones[e.Milestone] {
			continue
		}
		orig := task.DeepCopy()
		if err := p.landPlannedEntry(ctx, &task.Status.Dependencies.Entries[i]); err != nil {
			errs = append(errs, fmt.Errorf("!%d: %w", e.MR, err))
		}
		if !equality.Semantic.DeepEqual(orig.Status.Dependencies.Entries, task.Status.Dependencies.Entries) {
			if err := p.saveDeps(ctx, orig, "dependencies.landed"); err != nil {
				return errors.Join(append(errs, err)...)
			}
		}
	}
	return errors.Join(errs...)
}

// landPlannedEntry reads e's milestone and lands or unlinks e; on an error
// e stays as it is, so the next poll tries again.
func (p *projectPoll) landPlannedEntry(ctx context.Context, e *aiv1.DependencyEntry) error {
	glProject := p.spec.GitLab.Project
	m, err := p.gl.GetMilestoneByIID(ctx, glProject, e.Milestone)
	switch {
	case gitlab.IsNotFound(err):
		log.FromContext(ctx).Info("dependency update unlinked: its milestone is gone", "mr", e.MR, "milestone", e.Milestone)
		e.Handover, e.Plan, e.Milestone, e.WaitingReason, e.WaitingSince = "", "", 0, "", nil
		return nil
	case err != nil:
		return fmt.Errorf("reading %%%d: %w", e.Milestone, err)
	case m.State != "closed":
		return nil
	}
	state := "left"
	if e.State != aiv1.DependencyLeft {
		mr, err := p.gl.GetMergeRequest(ctx, glProject, e.MR)
		if err != nil {
			return fmt.Errorf("reading the merge request: %w", err)
		}
		state = mr.State
		// Merged or closed meanwhile: nothing to close.
		if mr.State == "opened" {
			if err := p.closeLanded(ctx, e.MR, marker.DependencyLandedMilestone(e.Milestone), fmt.Sprintf("Landed in %%%d.", e.Milestone)); err != nil {
				return err
			}
		}
	}
	e.Handover, e.LandedMR, e.WaitingReason, e.WaitingSince = aiv1.HandoverMerged, 0, "", nil
	log.FromContext(ctx).Info("dependency update landed in its milestone", "mr", e.MR, "milestone", e.Milestone, "state", state)
	return nil
}

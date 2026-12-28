package ui

import (
	"fmt"
	"net/http"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// PlanSourceView is what a plan was started from.
type PlanSourceView struct {
	DependencyUpdate *PlanDependencyUpdateView `json:"dependencyUpdate,omitempty"`
}

// PlanDependencyUpdateView is the Renovate merge request a plan links. Title
// and URL come from the project's Dependencies entry while it is listed, and
// only in the single-plan view and the create answer.
type PlanDependencyUpdateView struct {
	MR    int64  `json:"mr"`
	Title string `json:"title,omitempty"`
	URL   string `json:"url,omitempty"`
}

// planSourceRequest is the "source" of a create: {"dependencyUpdate": {"mr": N}}.
type planSourceRequest struct {
	DependencyUpdate *struct {
		MR int64 `json:"mr"`
	} `json:"dependencyUpdate"`
}

// planSourceView is the view of pl's source, with the entry's title and link
// when tasks still list it; nil without a source.
func planSourceView(pl *aiv1.AgentPlan, tasks []aiv1.AgentTask) *PlanSourceView {
	if pl.Spec.Source == nil || pl.Spec.Source.DependencyUpdate == nil {
		return nil
	}
	v := &PlanDependencyUpdateView{MR: pl.Spec.Source.DependencyUpdate.MR}
	if e := dependencyEntry(dependenciesTask(tasks), v.MR); e != nil {
		v.Title, v.URL = e.Title, e.WebURL
	}
	return &PlanSourceView{DependencyUpdate: v}
}

// dependencyEntry is the entry of t for mr, nil without one.
func dependencyEntry(t *aiv1.AgentTask, mr int64) *aiv1.DependencyEntry {
	if t == nil || t.Status.Dependencies == nil {
		return nil
	}
	for i, e := range t.Status.Dependencies.Entries {
		if e.MR == mr {
			return &t.Status.Dependencies.Entries[i]
		}
	}
	return nil
}

// planLinksMR reports whether pl is live and links the Renovate merge request
// mr. A plan is live until it is being deleted or failed before any of its
// drafts created a milestone; once a milestone exists the link stays.
func planLinksMR(pl *aiv1.AgentPlan, mr int64) bool {
	if src := pl.Spec.Source; src == nil || src.DependencyUpdate == nil || src.DependencyUpdate.MR != mr || pl.DeletionTimestamp != nil {
		return false
	}
	if pl.Status.Phase != aiv1.AgentPlanFailed || pl.Status.CreatedMilestoneIID > 0 {
		return true
	}
	for _, d := range pl.Status.Drafts {
		if d.CreatedMilestoneIID > 0 {
			return true
		}
	}
	return false
}

// planSource checks the source of a create in the scope's project and builds
// the spec's: the merge request must be an assessed entry of the project's
// Dependencies task without a queue fix (400 on "source"), and no other live
// plan may link it (409). status is 0 when the source is fine.
func planSource(sc planScope, req *planSourceRequest) (src *aiv1.PlanSource, status int, msg string) {
	if req.DependencyUpdate == nil || req.DependencyUpdate.MR <= 0 {
		return nil, http.StatusBadRequest, "the source must name a Renovate merge request (dependencyUpdate.mr)"
	}
	mr := req.DependencyUpdate.MR
	var e *aiv1.DependencyEntry
	if sc.Project.Spec.DependencyUpdates.Enabled {
		e = dependencyEntry(dependenciesTask(sc.Tasks), mr)
	}
	switch {
	case e == nil || e.State != aiv1.DependencyAssessed || e.AssessedSHA == "" || e.SourceBranch == "":
		return nil, http.StatusBadRequest, fmt.Sprintf("!%d is not an assessed Renovate merge request of this project", mr)
	case e.HandedOver != nil:
		return nil, http.StatusBadRequest, fmt.Sprintf("!%d's fix is in the loose issues queue", mr)
	case e.Handover != "" && e.Handover != aiv1.HandoverWaiting && e.Handover != aiv1.HandoverPlanned:
		return nil, http.StatusBadRequest, fmt.Sprintf("!%d is %s already", mr, e.Handover)
	}
	for i := range sc.Plans {
		if pl := &sc.Plans[i]; planLinksMR(pl, mr) {
			title := pl.Status.Title
			if title == "" {
				title = pl.Spec.Title
			}
			return nil, http.StatusConflict, fmt.Sprintf("!%d is planned in %q (%s) already", mr, title, pl.Name)
		}
	}
	return &aiv1.PlanSource{DependencyUpdate: &aiv1.PlanDependencyUpdate{MR: mr, SourceBranch: e.SourceBranch, AssessedSHA: e.AssessedSHA}}, 0, ""
}

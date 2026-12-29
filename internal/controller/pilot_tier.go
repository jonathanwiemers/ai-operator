package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// A pilot that manages moves an issue to a stronger tier on its own, once per
// issue: after a try that did not help, up to the first tier with another
// model, and never over a model or effort somebody chose for the issue.

// tierSteps are the tiers the pilot may move an issue with these labels to on
// its own, lowest first: those above its own up to the first with another
// model, or only the next one when none has another. None on the highest
// tier, and when the issue's model or effort was chosen by hand or its tier is
// not known.
func tierSteps(spec aiv1.AgentProjectSpec, labels []string) []string {
	wf := spec.Workflow
	if slices.ContainsFunc(labels, func(l string) bool {
		return wf.ModelLabelPrefix != "" && strings.HasPrefix(l, wf.ModelLabelPrefix) || wf.EffortLabelPrefix != "" && strings.HasPrefix(l, wf.EffortLabelPrefix)
	}) {
		return nil
	}
	list := spec.Agents.Profiles // lowest first
	role, name := spec.ImplementRole(labels)
	at := slices.IndexFunc(list, func(p aiv1.AgentProfile) bool {
		if name != "" {
			return p.Name == name
		}
		return p.Engine == role.Engine && p.Model == role.Model && p.Effort == role.Effort
	})
	if at < 0 || at == len(list)-1 {
		return nil
	}
	var out []string
	for _, p := range list[at+1:] {
		out = append(out, p.Name)
		if p.Engine != list[at].Engine || p.Model != list[at].Model {
			return out
		}
	}
	return out[:1]
}

// ownTierSteps are the tierSteps of the issues the pilot's own runs want to
// move (proposed). An issue GitLab does not show has none: the owners are
// asked.
func (r *AgentProjectReconciler) ownTierSteps(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, proposed []aiv1.PilotProposal) (map[int64][]string, error) {
	var out map[int64][]string
	for _, p := range proposed {
		for _, a := range append(slices.Clone(p.Actions), recommendedActions(p.Options)...) {
			if _, ok := out[a.IssueIID]; ok || a.Tool != "setTier" || a.IssueIID <= 0 {
				continue
			}
			is, err := gl.GetIssue(ctx, spec.GitLab.Project, a.IssueIID)
			if err != nil && !gitlab.IsNotFound(err) {
				return nil, fmt.Errorf("getting issue #%d for its tier: %w", a.IssueIID, err)
			}
			if out == nil {
				out = map[int64][]string{}
			}
			if err == nil && is.State == "opened" {
				out[a.IssueIID] = tierSteps(spec, is.Labels)
			} else {
				out[a.IssueIID] = nil
			}
		}
	}
	return out, nil
}

// refuseOwnTier is why the pilot may not take setTier a on its own for the
// problem of t, "" when it may; steps are the tiers it may take.
func refuseOwnTier(t aiv1.PilotTries, a aiv1.PilotAction, steps []string) string {
	switch {
	case t.TierRaised:
		return "the pilot moved this issue to a stronger tier before"
	case !slices.ContainsFunc(t.Actions, func(x aiv1.PilotTriedAction) bool { return !slices.Contains(freeTools, x.Tool) }):
		return "nothing was tried on its own tier yet"
	case !slices.Contains(steps, a.Profile):
		return "only an owner chooses this tier"
	}
	return ""
}

// checkOwnTier is refuseOwnTier's last check, on the labels the issue has as
// setTier a runs.
func checkOwnTier(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, a aiv1.PilotAction) error {
	is, err := gl.GetIssue(ctx, spec.GitLab.Project, a.IssueIID)
	switch {
	case err != nil:
		return fmt.Errorf("getting issue #%d: %w", a.IssueIID, err)
	case is.State != "opened":
		return fmt.Errorf("#%d is closed", a.IssueIID)
	case !slices.Contains(tierSteps(spec, is.Labels), a.Profile):
		return fmt.Errorf("the tier of #%d changed, or its model was chosen by hand", a.IssueIID)
	}
	return nil
}

// tryLeft is t with at least one of limit tries left: a stronger tier gets a
// try of its own. The setTier, t's newest action, keeps that it gave one, for
// refund.
func tryLeft(t aiv1.PilotTries, limit int32) aiv1.PilotTries {
	if t.Count >= max(1, limit) {
		t.Count = max(1, limit) - 1
		t.Actions = slices.Clone(t.Actions)
		t.Actions[len(t.Actions)-1].GaveTry = true
	}
	return t
}

// withoutTier is why action j of p, which the pilot runs on its own, may not
// run: the step to a stronger tier it was proposed with, on the same issue, did
// not happen (errs), and on the old tier it would only repeat what failed.
func withoutTier(p aiv1.PilotProposal, j int, errs []error) error {
	if p.AcceptedBy != "" || p.Actions[j].Tool == "setTier" {
		return nil
	}
	for i, a := range p.Actions[:j] {
		if a.Tool == "setTier" && a.IssueIID == p.Actions[j].IssueIID && errs[i] != nil {
			return errors.New("the issue did not get the stronger tier")
		}
	}
	return nil
}

// tierFirst is actions with the setTier ones first: the run asked for with
// them has to start on the new tier.
func tierFirst(actions []aiv1.PilotAction) []aiv1.PilotAction {
	out := slices.Clone(actions)
	slices.SortStableFunc(out, func(a, b aiv1.PilotAction) int {
		switch at, bt := a.Tool == "setTier", b.Tool == "setTier"; {
		case at == bt:
			return 0
		case at:
			return -1
		}
		return 1
	})
	return out
}

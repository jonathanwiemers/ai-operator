package controller

import (
	"context"
	"fmt"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// applyUsageCap merges the usage readings of every other AgentProject of the
// install, in all namespaces, into the project's, so the freshest reading per
// engine counts everywhere: the install is one subscription. It then sets
// status.usageCapPercent to the project's effective cap and status.usageCap
// from that cap. When the list fails, both fields still come from the
// project's own readings and the error is returned for the sync's errors.
func (r *AgentProjectReconciler) applyUsageCap(ctx context.Context, project *aiv1.AgentProject, agents aiv1.AgentsSpec) error {
	var list aiv1.AgentProjectList
	err := r.List(ctx, &list)
	if err != nil {
		err = fmt.Errorf("listing the projects for the usage cap: %w", err)
	}
	for _, p := range list.Items {
		if p.Namespace == project.Namespace && p.Name == project.Name {
			continue
		}
		for _, u := range p.Status.EngineUsage {
			project.Status.EngineUsage = aiv1.MergeEngineUsage(project.Status.EngineUsage, u)
		}
	}
	capPct := agents.EffectiveMaxUsagePercent(r.MaxUsagePercent)
	project.Status.UsageCapPercent = capPct
	project.Status.UsageCap = aiv1.ComputeUsageCap(project.Status.EngineUsage, capPct, r.now())
	return err
}

package controller

import (
	"context"
	"errors"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// engineCredits returns the state of each credit of agents.credits, with
// what its engine spent since the last reset day across all namespaces and
// projects (one credential per install), and the usage limits of the
// credits used up, until their next reset day. A credit whose spend cannot
// be read is logged and left out: no status and no limit.
func (r *AgentProjectReconciler) engineCredits(ctx context.Context, credits []aiv1.EngineCreditSpec) ([]aiv1.EngineCredit, []aiv1.UsageLimit) {
	if len(credits) == 0 {
		return nil, nil
	}
	if r.Spend == nil {
		log.FromContext(ctx).Error(errors.New("no history database"), "cannot count the engines' credits; agents.credits limits nothing")
		return nil, nil
	}
	now := r.now()
	var out []aiv1.EngineCredit
	var limits []aiv1.UsageLimit
	for _, c := range credits {
		since, next := aiv1.CreditPeriod(int(c.ResetDay), now)
		t, err := r.Spend.SpendTotals(ctx, store.SpendScope{Engine: string(c.Engine), Since: since})
		if err != nil {
			log.FromContext(ctx).Error(err, "cannot read the engine's spend; its credit limits nothing until it can", "engine", c.Engine)
			continue
		}
		spent := aiv1.FormatCost(t.CostUSD.USD)
		out = append(out, aiv1.EngineCredit{Engine: c.Engine, USD: c.USD, SpentUSD: spent,
			ResetsAt: metav1.NewTime(next), ObservedAt: metav1.NewTime(now)})
		// Compared as stored (4 decimals), so a float sum of 99.99999 is
		// not short of 100.
		if aiv1.CostOf(spent) >= aiv1.CostOf(c.USD) {
			limits = append(limits, aiv1.UsageLimit{Engine: c.Engine, Until: metav1.NewTime(next),
				Message: fmt.Sprintf("API credit used up ($%s of $%s)", aiv1.ShowCost(aiv1.CostOf(spent)), c.USD)})
		}
	}
	return out, limits
}

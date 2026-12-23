package runner

import (
	"context"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// newCall describes one engine call of the run that started at start for
// status.run.calls. res may be nil (the call failed without a result).
func (r *Runner) newCall(engine aiv1.Engine, inv Invocation, res *Result, start time.Time) aiv1.AgentCall {
	c := agentCall(engine, inv, res, start, r.now())
	c.Run = r.runNumber
	c.Arm = r.arm
	if inv.Kind == aiv1.CallKindImplement {
		c.StepSession = r.stepSession
	}
	return c
}

// agentCall describes one engine call that ran from start to end; res may
// be nil. Seq and Run are left to the caller.
func agentCall(engine aiv1.Engine, inv Invocation, res *Result, start, end time.Time) aiv1.AgentCall {
	c := aiv1.AgentCall{
		At: metav1.Time{Time: start}, Kind: inv.Kind, Role: inv.Role, Engine: engine, Model: inv.Model, Effort: inv.Effort,
		Resumed: inv.Resume != "", FallbackFrom: inv.FallbackFrom, CostSource: aiv1.CostUnknown,
		DurationMS: end.Sub(start).Milliseconds(),
		// The basis describes this code, not the data: calls without usage too.
		TokenBasis: aiv1.TokenBasisModels,
	}
	if res == nil {
		return c
	}
	if engine.ClaudeCLI() || res.CostReported {
		// Cursor reports a cost only in an ACP usage_update in USD; without
		// one the cost stays unknown, for the operator to estimate from
		// tokens.
		c.CostUSD, c.CostSource = aiv1.FormatCost(res.CostUSD), aiv1.CostReported
	}
	u := res.CallUsage
	if u == nil {
		return c
	}
	if ran := ranModel(inv.Model, u); ran != "" {
		c.Model = ran
		if inv.Model != "" && inv.Model != ran {
			c.RequestedModel = inv.Model
		}
	}
	// The sum of the models when there are any: one basis with c.Models.
	// The cost stays total_cost_usd.
	c.InputTokens, c.OutputTokens, c.CacheReadTokens, c.CacheWriteTokens = u.tokens()
	c.Turns, c.SubagentCalls, c.ReadGateBlocks = u.Turns, u.SubagentCalls, u.ReadGateBlocks
	c.LinesAdded, c.LinesDeleted, c.StepGateNudges = u.LinesAdded, u.LinesDeleted, u.StepGateNudges
	if u.DurationMS > 0 {
		c.DurationMS = u.DurationMS
	}
	for _, m := range u.Models {
		c.Models = append(c.Models, aiv1.CallModelUsage{Model: m.Model, InputTokens: m.InputTokens, OutputTokens: m.OutputTokens,
			CacheReadTokens: m.CacheReadTokens, CacheWriteTokens: m.CacheWriteTokens, CostUSD: aiv1.FormatCost(m.CostUSD)})
	}
	c.ContextSeries, c.SubagentTurns = u.ContextSeries, u.SubagentTurns
	if engine.ClaudeCLI() {
		c.ToolResults = u.ToolResults
		// The base context is the size of a new session's first turn: a
		// resumed call's (or a later turn of an open session, which the
		// runner resumes by ID) starts with the earlier turns.
		if inv.Resume == "" {
			c.BaseContextTokens = u.BaseContextTokens
		}
	}
	return c
}

// ranModel is the reported model that ran for a call configured with
// configured: the configured model when it was reported as is, else the
// reported model that names it as a dash-separated token ("opus" in
// "claude-opus-5-6"), else the main model. "" when the engine reported no
// models.
func ranModel(configured string, u *CallUsage) string {
	for _, m := range u.Models {
		if strings.EqualFold(m.Model, configured) {
			return m.Model
		}
	}
	want := strings.ToLower(configured)
	if i := strings.IndexByte(want, '['); i >= 0 {
		want = want[:i] // "opus[1m]": the context suffix names no model
	}
	if want != "" {
		for _, m := range u.Models {
			if slices.Contains(strings.Split(strings.ToLower(m.Model), "-"), want) {
				return m.Model
			}
		}
	}
	return u.MainModel()
}

// recordCall adds a call to the pending ones and writes them to the status
// at once, so spend is visible (and budgets can be checked) between calls.
func (r *Runner) recordCall(ctx context.Context, c aiv1.AgentCall) {
	r.callsMu.Lock()
	r.pendingCalls = append(r.pendingCalls, c)
	r.callsMu.Unlock()
	if err := r.patchRunWithCalls(ctx, nil); err != nil {
		r.log().Info("could not record the agent call, trying again with the next status update", "kind", c.Kind, "error", err.Error())
	}
}

// patchRunWithCalls is patchRun that also appends the pending calls; mutate
// may be nil. The calls stay pending when the patch fails, for the next one
// to write.
func (r *Runner) patchRunWithCalls(ctx context.Context, mutate func(*aiv1.RunStatus)) error {
	r.callsMu.Lock()
	defer r.callsMu.Unlock()
	pending := r.pendingCalls
	if mutate == nil && len(pending) == 0 {
		return nil // another call's patch wrote them
	}
	err := r.patchRun(ctx, func(s *aiv1.RunStatus) {
		aiv1.AppendCalls(s, pending...)
		r.recordGitLabRateLimit(s)
		if mutate != nil {
			mutate(s)
		}
	})
	if err == nil {
		r.pendingCalls = nil
	}
	return err
}

package runner

import (
	"context"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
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
		TokenBasis:    aiv1.TokenBasisModels,
		PromptVersion: promptVersion(inv.SystemPrompt), GuideVersion: inv.GuideVersion,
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

// recordFindings adds a review round's findings to the pending ones and
// writes them to the status at once, like recordCall: a run stopped later
// keeps them.
func (r *Runner) recordFindings(ctx context.Context, findings []Finding) {
	if len(findings) == 0 {
		return
	}
	r.callsMu.Lock()
	r.pendingFindings = append(r.pendingFindings, reviewFindings(r.runNumber, findings, r.now()))
	r.callsMu.Unlock()
	if err := r.patchRunWithCalls(ctx, nil); err != nil {
		r.log().Info("could not record the review findings, trying again with the next status update", "findings", len(findings), "error", err.Error())
	}
}

// The bounds of a stored finding's texts, in characters.
const (
	maxFindingTitle    = 200
	maxFindingFile     = 300
	maxFindingSeverity = 20
)

// reviewFindings are a round's findings for the status, blocking ones first
// and without detail and suggestion. AppendReviewFindings sets the round.
func reviewFindings(run int64, findings []Finding, at time.Time) []aiv1.ReviewFinding {
	// Truncate adds an ellipsis to what it cuts: one character.
	out := make([]aiv1.ReviewFinding, 0, len(findings))
	for _, f := range findings {
		out = append(out, aiv1.ReviewFinding{Run: run, At: metav1.Time{Time: at}, Reviewer: f.Reviewer,
			Severity: textutil.Truncate(f.Severity, maxFindingSeverity-1), Blocking: f.Blocking(),
			Title: textutil.Truncate(strings.TrimSpace(f.Title), maxFindingTitle-1), File: textutil.Truncate(f.File, maxFindingFile-1), Line: int64(f.Line)})
	}
	slices.SortStableFunc(out, func(a, b aiv1.ReviewFinding) int {
		switch {
		case a.Blocking == b.Blocking:
			return 0
		case a.Blocking:
			return -1
		}
		return 1
	})
	return out
}

// patchRunWithCalls is patchRun that also appends the pending calls and
// review findings; mutate may be nil. They stay pending when the patch
// fails, for the next one to write.
func (r *Runner) patchRunWithCalls(ctx context.Context, mutate func(*aiv1.RunStatus)) error {
	r.callsMu.Lock()
	defer r.callsMu.Unlock()
	pending, rounds := r.pendingCalls, r.pendingFindings
	if mutate == nil && len(pending) == 0 && len(rounds) == 0 {
		return nil // another call's patch wrote them
	}
	err := r.patchRun(ctx, func(s *aiv1.RunStatus) {
		aiv1.AppendCalls(s, pending...)
		for _, fs := range rounds {
			aiv1.AppendReviewFindings(s, fs[0].Run, fs)
		}
		r.recordGitLabRateLimit(s)
		if mutate != nil {
			mutate(s)
		}
	})
	if err == nil {
		r.pendingCalls, r.pendingFindings = nil, nil
	}
	return err
}

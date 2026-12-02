package runner

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// creditLimitedReview is a limit env whose reviewers run on claude-api with
// a cursor fallback, the project holding the limit of a used-up API credit
// until resetsAt; after is how long past the env's now the run starts.
func creditLimitedReview(t *testing.T, after time.Duration) (*limitEnv, *recordedEngine) {
	t.Helper()
	e, engine, rec := cursorLimitedEnv(t, func(a *aiv1.AgentsSpec) {
		a.Review.Engine, a.Review.Model = aiv1.EngineClaudeAPI, "claude-sonnet-5-5"
		a.Review.Fallback = &aiv1.RoleFallback{Engine: aiv1.EngineCursor, Model: "auto"}
		a.Models = []aiv1.ModelOption{{Engine: aiv1.EngineCursor, Model: "auto"}}
		a.Credits = []aiv1.EngineCreditSpec{{Engine: aiv1.EngineClaudeAPI, USD: "100", ResetDay: 1}}
	}, func(s *aiv1.AgentProjectStatus) {
		resetsAt := metav1.NewTime(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
		s.EngineCredits = []aiv1.EngineCredit{{Engine: aiv1.EngineClaudeAPI, USD: "100", SpentUSD: "100.4000", ResetsAt: resetsAt}}
		s.UsageLimits = []aiv1.UsageLimit{{Engine: aiv1.EngineClaudeAPI, Until: resetsAt, Message: "API credit used up ($100.40 of $100)"}}
	})
	// Cursor is not limited here.
	engine.limitIf = func(Invocation) bool { return false }
	e.now = e.now.Add(after)
	return e, rec
}

func TestCreditLimitedReviewRunsOnTheFallback(t *testing.T) {
	e, rec := creditLimitedReview(t, 0)
	if !e.step() {
		t.Fatal("the run must not be deferred: the reviewers have a fallback")
	}
	for _, reviewer := range []string{"bugbot", "security"} {
		if models := rec.models(reviewer); len(models) == 0 || models[0] != "auto" {
			t.Errorf("%s must review on cursor while the credit is used up, ran %v", reviewer, models)
		}
	}
}

func TestReviewRunsOnClaudeAPIAgainAfterTheCreditReset(t *testing.T) {
	// 2026-11-01 00:00 UTC has passed: the limit in the status is over.
	e, rec := creditLimitedReview(t, 16*24*time.Hour)
	if !e.step() {
		t.Fatal("expected a run")
	}
	for _, reviewer := range []string{"bugbot", "security"} {
		if models := rec.models(reviewer); len(models) == 0 || models[0] != "claude-sonnet-5-5" {
			t.Errorf("%s must review on claude-api after the reset, ran %v", reviewer, models)
		}
	}
}

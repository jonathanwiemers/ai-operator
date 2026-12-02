package controller

import (
	"errors"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// creditEnv is a project with a $100 claude-api credit resetting on the
// 1st, synced on 2026-11-20 with a spend source of the given spend or
// error.
func creditEnv(t *testing.T, spent float64, err error, credits ...aiv1.EngineCreditSpec) (*projectEnv, *fakeSpend) {
	e := newProjectEnv(t)
	now := time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC)
	e.r.Now = func() time.Time { return now }
	src := &fakeSpend{spend: store.Spend{Totals: store.SpendTotals{CostUSD: store.USD(spent)}}, err: err}
	e.r.Spend = src
	p := e.project()
	p.Spec.Agents.Credits = credits
	if err := e.c.Update(e.ctx, &p); err != nil {
		t.Fatal(err)
	}
	e.reconcile()
	return e, src
}

var apiCredit = aiv1.EngineCreditSpec{Engine: aiv1.EngineClaudeAPI, USD: "100", ResetDay: 1}

func TestEngineCreditBelowTheAmountLimitsNothing(t *testing.T) {
	e, src := creditEnv(t, 99.99, nil, apiCredit)
	since := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if len(src.scopes) != 1 || src.scopes[0] != (store.SpendScope{Engine: "claude-api", Since: since}) {
		t.Errorf("scopes = %+v, want claude-api since %s across all projects", src.scopes, since)
	}
	p := e.project()
	want := aiv1.EngineCredit{Engine: aiv1.EngineClaudeAPI, USD: "100", SpentUSD: "99.9900",
		ResetsAt: metav1.NewTime(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)), ObservedAt: metav1.NewTime(e.r.now())}
	if c := p.Status.EngineCredits; len(c) != 1 || c[0].Engine != want.Engine || c[0].USD != want.USD || c[0].SpentUSD != want.SpentUSD ||
		!c[0].ResetsAt.Equal(&want.ResetsAt) || !c[0].ObservedAt.Equal(&want.ObservedAt) {
		t.Errorf("engineCredits = %+v, want [%+v]", c, want)
	}
	if l := p.Status.UsageLimits; len(l) != 0 {
		t.Errorf("usageLimits = %+v, want none", l)
	}
}

func TestEngineCreditUsedUpLimitsTheEngineUntilTheReset(t *testing.T) {
	e, _ := creditEnv(t, 100, nil, apiCredit)
	p := e.project()
	if c := p.Status.EngineCredits; len(c) != 1 || c[0].SpentUSD != "100.0000" {
		t.Errorf("engineCredits = %+v, want 100.0000 spent", c)
	}
	reset := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if l := p.Status.UsageLimits; len(l) != 1 || l[0].Engine != aiv1.EngineClaudeAPI || !l[0].Until.Time.Equal(reset) ||
		l[0].Message != "API credit used up ($100.00 of $100)" {
		t.Errorf("usageLimits = %+v, want claude-api until %s", l, reset)
	}
}

func TestEngineCreditUnreadableWritesNothing(t *testing.T) {
	e, _ := creditEnv(t, 500, errors.New("database down"), apiCredit)
	p := e.project()
	if len(p.Status.EngineCredits) != 0 || len(p.Status.UsageLimits) != 0 {
		t.Errorf("engineCredits = %+v, usageLimits = %+v, want neither", p.Status.EngineCredits, p.Status.UsageLimits)
	}
	// No spend source: the same.
	e.r.Spend = nil
	e.reconcile()
	if p := e.project(); len(p.Status.EngineCredits) != 0 || len(p.Status.UsageLimits) != 0 {
		t.Errorf("without a source: engineCredits = %+v, usageLimits = %+v", p.Status.EngineCredits, p.Status.UsageLimits)
	}
}

func TestEngineCreditRemovedClearsItsStatus(t *testing.T) {
	e, src := creditEnv(t, 100, nil, apiCredit)
	p := e.project()
	p.Spec.Agents.Credits = nil
	if err := e.c.Update(e.ctx, &p); err != nil {
		t.Fatal(err)
	}
	src.scopes = nil
	e.reconcile()
	if p := e.project(); len(p.Status.EngineCredits) != 0 || len(p.Status.UsageLimits) != 0 || len(src.scopes) != 0 {
		t.Errorf("engineCredits = %+v, usageLimits = %+v, scopes %v: want none", p.Status.EngineCredits, p.Status.UsageLimits, src.scopes)
	}
}

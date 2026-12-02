package store_test

import (
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// TestSpendTotalsByEngineSince sums one engine's calls since a time across
// namespaces and projects, as an API credit counts them.
func TestSpendTotalsByEngineSince(t *testing.T) {
	owner := storetest.New(t)
	s := asReader(t, owner)
	ctx := t.Context()
	since := time.Now().Add(-24 * time.Hour).Truncate(time.Second)
	exp := time.Now().Add(24 * time.Hour)
	n := 0
	call := func(ns, project, engine string, at time.Duration, usd float64) store.Call {
		n++
		key := "k" + string(rune('a'+n))
		return store.Call{Key: key, At: since.Add(at), Namespace: ns, Project: project, Task: project + "-1", Run: 1, Seq: int64(n),
			Kind: "review", Role: "review", Engine: engine, Model: "claude-sonnet-5-5", CostUSD: &usd, CostSource: "reported", ExpiresAt: exp}
	}
	if _, err := owner.InsertCalls(ctx, []store.Call{
		call("agents", "orbit", "claude-api", 0, 40),           // on the reset: counts
		call("infra", "cluster", "claude-api", time.Hour, 2.5), // another namespace and project: counts
		call("agents", "orbit", "claude-api", -time.Second, 7), // before the reset
		call("agents", "orbit", "claude", time.Hour, 11),       // the subscription
		call("infra", "cluster", "cursor", time.Hour, 13),
	}); err != nil {
		t.Fatal(err)
	}
	// A legacy run from before agent_calls: no engine, so never a credit's.
	if _, err := owner.InsertEvents(ctx, []store.Event{{Key: "legacy", At: since.Add(time.Hour), Namespace: "agents", Project: "orbit",
		Task: "orbit-9", Kind: "run.finished", Data: map[string]any{"costUSD": "17.0000", "runCount": 1}, ExpiresAt: exp}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		sc   store.SpendScope
		want float64
	}{
		{store.SpendScope{Engine: "claude-api", Since: since}, 42.5},
		{store.SpendScope{Engine: "claude-api"}, 49.5},
		{store.SpendScope{Engine: "claude-api", Since: since, Namespace: "infra", Project: "cluster"}, 2.5},
		{store.SpendScope{Engine: "cursor", Since: since}, 13},
		// Since alone keeps the legacy run.
		{store.SpendScope{Since: since}, 42.5 + 11 + 13 + 17},
	} {
		got, err := s.SpendTotals(ctx, tc.sc)
		if err != nil {
			t.Fatalf("SpendTotals(%+v): %v", tc.sc, err)
		}
		if got.CostUSD.USD != tc.want {
			t.Errorf("SpendTotals(%+v) = %v, want %v", tc.sc, got.CostUSD.USD, tc.want)
		}
	}
	if _, err := s.SpendTotals(ctx, store.SpendScope{}); err == nil {
		t.Error("SpendTotals of an empty scope succeeded, want an error")
	}
	if _, err := s.Spend(ctx, store.SpendScope{Engine: "claude-api", Since: since}); err == nil {
		t.Error("Spend of an engine scope succeeded, want an error")
	}
}

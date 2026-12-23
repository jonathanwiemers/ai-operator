package ui

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

func (f *fakeCosts) FindingsInRange(_ context.Context, q store.CostQuery) (store.FindingsRange, error) {
	f.findingCalls = append(f.findingCalls, q)
	return f.findings, nil
}

// TestMetricsFindings: the view of the store's counts and titles, the range,
// the project filter, an invisible project, bad parameters and no database.
func TestMetricsFindings(t *testing.T) {
	env, fake := costsEnv(t, false, "devs")
	const path = "/api/v1/metrics/findings"
	var v MetricsFindingsView
	// Nothing stored: empty lists, no nulls.
	if code := env.get(t, path, &v); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	sameJSON(t, v, `{"total": 0, "counts": [], "titles": []}`)

	fake.findings = store.FindingsRange{
		Counts: []store.FindingCount{
			{Namespace: "team-a", Project: "shop", Reviewer: "bugbot", Severity: "blocker", Count: 2},
			{Namespace: "team-a", Project: "shop", Reviewer: "security", Severity: "minor", Count: 3},
		},
		Titles: []store.FindingTitle{{Title: "Nil deref", Count: 4, Milestones: 2}, {Title: "Typo", Count: 1}},
	}
	v = MetricsFindingsView{}
	if code := env.get(t, path+"?range=7d&kind=review&engine=cursor&group=kind", &v); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	sameJSON(t, v, `{"total": 5, "counts": [
		{"project": "team-a/shop", "reviewer": "bugbot", "severity": "blocker", "count": 2},
		{"project": "team-a/shop", "reviewer": "security", "severity": "minor", "count": 3}],
		"titles": [{"title": "Nil deref", "count": 4, "milestones": 2}, {"title": "Typo", "count": 1, "milestones": 0}]}`)
	if code := env.get(t, path+"?project=team-a/shop", &v); code != http.StatusOK {
		t.Fatalf("project: status %d", code)
	}
	// Only the viewer's project reaches the store, over the range, without
	// the kind and engine.
	if len(fake.findingCalls) != 3 {
		t.Fatalf("queries %d, want 3", len(fake.findingCalls))
	}
	for i, q := range fake.findingCalls {
		if !slices.Equal(q.Projects, shopKey) || q.Kind != "" || q.Engine != "" {
			t.Errorf("query %d = %+v", i, q)
		}
	}
	if q := fake.findingCalls[1]; q.To.Sub(q.From).Hours() != 7*24 {
		t.Errorf("7d: from %s to %s", q.From, q.To)
	}

	for query, want := range map[string]int{
		"project=team-b/billing": http.StatusNotFound, "project=team-a/nope": http.StatusNotFound,
		"range=week": http.StatusBadRequest, "tz=Mars/Base": http.StatusBadRequest, "from=2026-01-01": http.StatusBadRequest,
		"kind=nope": http.StatusBadRequest, "group=nope": http.StatusBadRequest,
	} {
		if code := env.get(t, path+"?"+query, nil); code != want {
			t.Errorf("%s: status %d, want %d", query, code, want)
		}
	}
	if len(fake.findingCalls) != 3 {
		t.Errorf("refused requests reached the store: %d queries", len(fake.findingCalls))
	}

	none, _ := costsEnv(t, true, "devs")
	if code := none.get(t, path, nil); code != http.StatusServiceUnavailable {
		t.Errorf("without the database: status %d", code)
	}
	off := milestonesEnv(t)
	off.server.costReads = &fakeCosts{}
	if code := off.get(t, path, nil); code != http.StatusNotFound {
		t.Errorf("research off: status %d", code)
	}
}

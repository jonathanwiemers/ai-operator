package ui

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

func (f *fakeCosts) VersionMetrics(_ context.Context, q store.CostQuery) (store.VersionMetrics, error) {
	f.versionCalls = append(f.versionCalls, q)
	return f.versions, nil
}

// TestMetricsVersions: the view of the store's groups, with and without
// issues and merged lines; the project filter, an invisible project, bad
// parameters and no database.
func TestMetricsVersions(t *testing.T) {
	env, fake := costsEnv(t, false, "devs")
	const path = "/api/v1/metrics/versions"
	var v MetricsVersionsView
	// Nothing stored: empty lists, no nulls.
	if code := env.get(t, path, &v); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	sameJSON(t, v, `{"prompts": [], "guides": []}`)

	first := time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("CET", 3600))
	fake.versions = store.VersionMetrics{
		Prompts: []store.VersionGroup{
			{Namespace: "team-a", Project: "shop", Role: "implement", Version: "bbbbbbbbbbbb", FirstSeen: first, LastSeen: first.Add(time.Hour),
				Issues: 8, MergedIssues: 5, ReviewCalls: 12, BlockingFindings: 4, FixCalls: 2, MergedLines: 400, CostUSD: 10},
			{Namespace: "team-a", Project: "shop", Role: "spec", Version: "eeeeeeeeeeee", FirstSeen: first, LastSeen: first},
		},
		Guides: []store.VersionGroup{{Namespace: "team-a", Project: "shop", Version: "111111111111", FirstSeen: first, LastSeen: first,
			Issues: 2, MergedIssues: 4, ReviewCalls: 1, CostUSD: 3}},
	}
	v = MetricsVersionsView{}
	if code := env.get(t, path+"?range=7d&kind=review&engine=cursor&group=kind", &v); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	sameJSON(t, v, `{"prompts": [
		{"project": "team-a/shop", "role": "implement", "version": "bbbbbbbbbbbb", "firstSeen": "2026-12-01T08:00:00Z",
			"lastSeen": "2026-12-01T09:00:00Z", "issues": 8, "mergedIssues": 5, "reviewCallsPerIssue": 1.5, "blockingPerIssue": 0.5,
			"fixCallsPerIssue": 0.25, "mergedLines": 400, "costUSD": 10, "costPer100Lines": 2.5, "low": false},
		{"project": "team-a/shop", "role": "spec", "version": "eeeeeeeeeeee", "firstSeen": "2026-12-01T08:00:00Z",
			"lastSeen": "2026-12-01T08:00:00Z", "issues": 0, "mergedIssues": 0, "reviewCallsPerIssue": 0, "blockingPerIssue": 0,
			"fixCallsPerIssue": 0, "mergedLines": 0, "costUSD": 0, "costPer100Lines": 0, "low": true}],
		"guides": [{"project": "team-a/shop", "version": "111111111111", "firstSeen": "2026-12-01T08:00:00Z",
			"lastSeen": "2026-12-01T08:00:00Z", "issues": 2, "mergedIssues": 4, "reviewCallsPerIssue": 0.5, "blockingPerIssue": 0,
			"fixCallsPerIssue": 0, "mergedLines": 0, "costUSD": 3, "costPer100Lines": 0, "low": true}]}`)
	if code := env.get(t, path+"?project=team-a/shop", &v); code != http.StatusOK {
		t.Fatalf("project: status %d", code)
	}
	// Only the viewer's project reaches the store, over the range, without
	// the kind and engine.
	if len(fake.versionCalls) != 3 {
		t.Fatalf("queries %d, want 3", len(fake.versionCalls))
	}
	for i, q := range fake.versionCalls {
		if !slices.Equal(q.Projects, shopKey) || q.Kind != "" || q.Engine != "" {
			t.Errorf("query %d = %+v", i, q)
		}
	}
	if q := fake.versionCalls[1]; q.To.Sub(q.From).Hours() != 7*24 {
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
	if len(fake.versionCalls) != 3 {
		t.Errorf("refused requests reached the store: %d queries", len(fake.versionCalls))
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

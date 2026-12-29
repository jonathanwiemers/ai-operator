package ui

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

func (f *fakeCosts) CasesInRange(_ context.Context, q store.CostQuery, bucket string) (store.CasesRange, error) {
	f.caseCalls = append(f.caseCalls, costSeriesCall{q: q, bucket: bucket})
	return f.cases, nil
}

// TestMetricsCases: the view of the store's cases with every bucket of the
// range, the figure per milestone, the project filter, an invisible project,
// bad parameters and no database.
func TestMetricsCases(t *testing.T) {
	env, fake := costsEnv(t, false, "devs")
	const path = "/api/v1/metrics/cases"
	const days = path + "?from=2026-09-10&to=2026-09-12&tz=Europe/Berlin"
	var v MetricsCasesView
	// Nothing stored: zeros and empty lists, no nulls, no figure.
	if code := env.get(t, days, &v); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	sameJSON(t, v, `{"range": "custom", "from": "2026-09-10", "to": "2026-09-12", "bucket": "day", "tz": "Europe/Berlin",
		"owner": 0, "ownerInMilestones": 0, "mergedMilestones": 0, "buckets": [
		{"bucket": "2026-09-10", "owner": 0, "pilot": 0, "operator": 0},
		{"bucket": "2026-09-11", "owner": 0, "pilot": 0, "operator": 0},
		{"bucket": "2026-09-12", "owner": 0, "pilot": 0, "operator": 0}], "kinds": [], "causes": [],
		"previous": {"owner": 0, "ownerInMilestones": 0, "mergedMilestones": 0}}`)

	fake.cases = store.CasesRange{
		Totals:  store.CaseTotals{Owner: 4, OwnerInMilestones: 3, MergedMilestones: 2},
		Buckets: []store.CaseBucket{{Bucket: "2026-09-11", Owner: 4, Pilot: 2, Operator: 1}},
		Kinds:   []store.CaseKind{{Kind: "ciRed", Closed: 4, Pilot: 1}, {Kind: "question", Closed: 1}},
		Causes:  []store.CaseCause{{Kind: "ciRed", Cause: "CI of !7 is red", Count: 3, Milestones: 2}, {Kind: "question", Count: 1}},
	}
	v = MetricsCasesView{}
	if code := env.get(t, days+"&project=team-a/shop&kind=review&engine=cursor&group=kind", &v); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	sameJSON(t, v, `{"range": "custom", "from": "2026-09-10", "to": "2026-09-12", "bucket": "day", "tz": "Europe/Berlin",
		"owner": 4, "ownerInMilestones": 3, "mergedMilestones": 2, "ownerPerMilestone": 1.5, "buckets": [
		{"bucket": "2026-09-10", "owner": 0, "pilot": 0, "operator": 0},
		{"bucket": "2026-09-11", "owner": 4, "pilot": 2, "operator": 1},
		{"bucket": "2026-09-12", "owner": 0, "pilot": 0, "operator": 0}],
		"kinds": [{"kind": "ciRed", "closed": 4, "pilot": 1, "pilotShare": 0.25},
			{"kind": "question", "closed": 1, "pilot": 0, "pilotShare": 0}],
		"causes": [{"kind": "ciRed", "cause": "CI of !7 is red", "count": 3, "milestones": 2},
			{"kind": "question", "cause": "", "count": 1, "milestones": 0}],
		"previous": {"owner": 4, "ownerInMilestones": 3, "mergedMilestones": 2}}`)
	// Only the viewer's project reaches the store, in the viewer's zone,
	// without the kind and engine: the range, then the days before it.
	if len(fake.caseCalls) != 4 {
		t.Fatalf("queries %d, want 4", len(fake.caseCalls))
	}
	if !fake.caseCalls[3].q.To.Equal(fake.caseCalls[2].q.From) {
		t.Errorf("the period before ends %s, the range starts %s", fake.caseCalls[3].q.To, fake.caseCalls[2].q.From)
	}
	for i, c := range fake.caseCalls {
		if !slices.Equal(c.q.Projects, shopKey) || c.q.Kind != "" || c.q.Engine != "" || c.bucket != "day" ||
			c.q.Loc.String() != "Europe/Berlin" || c.q.To.Sub(c.q.From).Hours() != 3*24 {
			t.Errorf("query %d = %+v", i, c)
		}
	}

	// Recorded from the period before on: compared. From later on, that
	// period's count is too low: left out, and not read.
	start := fake.caseCalls[3].q.From
	for since, want := range map[time.Time]bool{start: true, start.Add(time.Second): false} {
		fake.caseCalls, fake.cases.RecordedSince = nil, since
		v = MetricsCasesView{}
		if code := env.get(t, days, &v); code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		if got := v.Previous != nil; got != want || v.Owner != 4 || (len(fake.caseCalls) == 2) != want {
			t.Errorf("recorded since %s: previous %v, want %v; owner %d, %d queries", since, got, want, v.Owner, len(fake.caseCalls))
		}
	}

	fake.caseCalls = nil
	for query, want := range map[string]int{
		"project=team-b/billing": http.StatusNotFound, "project=team-a/nope": http.StatusNotFound,
		"range=week": http.StatusBadRequest, "tz=Mars/Base": http.StatusBadRequest,
		"kind=nope": http.StatusBadRequest, "engine=nope": http.StatusBadRequest,
	} {
		if code := env.get(t, path+"?"+query, nil); code != want {
			t.Errorf("%s: status %d, want %d", query, code, want)
		}
	}
	if len(fake.caseCalls) != 0 {
		t.Errorf("refused requests reached the store: %d queries", len(fake.caseCalls))
	}

	none, _ := costsEnv(t, true, "devs")
	if code := none.get(t, path, nil); code != http.StatusServiceUnavailable {
		t.Errorf("without the database: status %d", code)
	}
}

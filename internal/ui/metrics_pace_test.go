package ui

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

func (f *fakeCosts) PaceInRange(_ context.Context, q store.CostQuery, bucket string, _ time.Time) (store.PaceRange, error) {
	f.paceCalls = append(f.paceCalls, costSeriesCall{q: q, bucket: bucket})
	return f.pace, nil
}

// TestMetricsPace: the view of the store's milestones with every bucket of
// the range, the milestones' minutes per 100 lines, no agent time without
// calls; the project filter, an invisible project, bad parameters and no
// database.
func TestMetricsPace(t *testing.T) {
	env, fake := costsEnv(t, false, "devs")
	const path = "/api/v1/metrics/pace"
	const weeks = path + "?from=2026-09-07&to=2026-09-27&tz=Europe/Berlin"
	var v MetricsPaceView
	if code := env.get(t, path+"?from=2026-09-07&to=2026-09-07", &v); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	const none = `{"milestones": 0, "lines": 0, "elapsedMinPer100": 0, "medianElapsedSec": 0, "agentMilestones": 0, "agentMinPer100": 0, "medianAgentSec": 0}`
	sameJSON(t, v, `{"range": "custom", "from": "2026-09-07", "to": "2026-09-07", "bucket": "day", "tz": "UTC",
		"buckets": [{"bucket": "2026-09-07", "figures": `+none+`}], "totals": `+none+`, "previous": `+none+`, "milestones": [], "unmeasured": 0, "partial": 0}`)

	end := time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC)
	figures := store.PaceFigures{Milestones: 2, Lines: 400, ElapsedMinPer100: 45, MedianElapsedSec: 5400, AgentMilestones: 1, AgentMinPer100: 15, MedianAgentSec: 1800}
	fake.pace = store.PaceRange{
		Buckets: []store.PaceBucket{{Bucket: "2026-09-14", Figures: figures}},
		Totals:  figures, Previous: store.PaceFigures{Milestones: 1}, Unmeasured: 3, Partial: 1,
		Milestones: []store.PaceMilestone{
			{Namespace: "team-a", Project: "shop", IID: 5, Title: "Cart", StartedAt: end.Add(-time.Hour), FinishedAt: end, Issues: 1, Lines: 200, Calls: 2, AgentMS: 1_800_000},
			{Namespace: "team-a", Project: "shop", IID: 4, Title: "Old", StartedAt: end.Add(-3 * time.Hour), FinishedAt: end.Add(-time.Hour), Issues: 2, Lines: 200},
		},
	}
	v = MetricsPaceView{}
	if code := env.get(t, weeks+"&project=team-a/shop&kind=review&engine=cursor&group=kind", &v); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if v.Bucket != "week" || len(v.Buckets) != 3 || v.Buckets[0].Figures.Milestones != 0 || v.Buckets[1].Bucket != "2026-09-14" ||
		v.Buckets[1].Figures != PaceFiguresView(figures) || v.Previous.Milestones != 1 || v.Unmeasured != 3 || v.Partial != 1 {
		t.Errorf("view = %+v", v)
	}
	sameJSON(t, v.Milestones, `[
		{"namespace": "team-a", "project": "shop", "iid": 5, "title": "Cart", "finishedAt": "2026-09-16T10:00:00Z", "issues": 1, "lines": 200,
			"elapsedSec": 3600, "elapsedMinPer100": 30, "agentSec": 1800},
		{"namespace": "team-a", "project": "shop", "iid": 4, "title": "Old", "finishedAt": "2026-09-16T09:00:00Z", "issues": 2, "lines": 200,
			"elapsedSec": 7200, "elapsedMinPer100": 60}]`)
	if c := fake.paceCalls[1]; len(fake.paceCalls) != 2 || !slices.Equal(c.q.Projects, shopKey) || c.q.Kind != "" || c.q.Engine != "" ||
		c.bucket != "week" || c.q.Loc.String() != "Europe/Berlin" || c.q.To.Sub(c.q.From).Hours() != 21*24 {
		t.Errorf("queries = %+v", fake.paceCalls)
	}

	// Days up to 14 days, months above 180. The view lists the latest 50.
	fake.pace.Milestones = slices.Repeat(fake.pace.Milestones, 40)
	if code := env.get(t, path+"?from=2026-09-07&to=2026-09-20", &v); code != http.StatusOK || v.Bucket != "day" || len(v.Milestones) != 50 {
		t.Errorf("14 days: status %d, bucket %s, %d milestones", code, v.Bucket, len(v.Milestones))
	}
	if code := env.get(t, path+"?range=12m", &v); code != http.StatusOK || v.Bucket != "month" {
		t.Errorf("12m: status %d, bucket %s", code, v.Bucket)
	}

	// The history does not reach back to the year before: no comparison
	// with figures that are too low.
	for _, metric := range []string{"pace", "flow", "cases"} {
		for query, want := range map[string]bool{"range=30d": true, "range=12m": false} {
			var got map[string]any
			if code := env.get(t, "/api/v1/metrics/"+metric+"?"+query, &got); code != http.StatusOK {
				t.Fatalf("%s %s: status %d", metric, query, code)
			}
			if _, ok := got["previous"]; ok != want {
				t.Errorf("%s %s: previous sent %t, want %t", metric, query, ok, want)
			}
		}
	}

	for query, want := range map[string]int{
		"project=team-b/billing": http.StatusNotFound, "range=week": http.StatusBadRequest, "kind=nope": http.StatusBadRequest,
	} {
		if code := env.get(t, path+"?"+query, nil); code != want {
			t.Errorf("%s: status %d, want %d", query, code, want)
		}
	}
	off, _ := costsEnv(t, true, "devs")
	if code := off.get(t, path, nil); code != http.StatusServiceUnavailable {
		t.Errorf("without the database: status %d", code)
	}
}

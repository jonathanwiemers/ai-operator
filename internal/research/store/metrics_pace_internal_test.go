package store

import (
	"testing"
	"time"
)

// TestPaceRange: the minutes per 100 lines weigh milestones by their lines,
// the medians do not; the period before is apart; a milestone without
// calls is in the elapsed figures only; one without a run start, lines or
// measured lines is only counted.
func TestPaceRange(t *testing.T) {
	from := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC) // a Monday
	at := func(h int) time.Time { return from.Add(time.Duration(h) * time.Hour) }
	row := func(iid int64, start, end int, lines, calls, agentMin int64) paceRow {
		s := at(start)
		return paceRow{Namespace: "agents", Project: "shop", IID: iid, StartedAt: &s, FinishedAt: at(end), Issues: 1, Lines: lines,
			Measured: true, Calls: calls, AgentMS: agentMin * 60_000}
	}
	unstarted, unmeasured := row(8, 0, 30, 500, 1, 1), row(9, 0, 31, 500, 1, 1)
	unstarted.StartedAt, unmeasured.Measured = nil, false
	r := paceRange([]paceRow{
		row(4, 192, 200, 100, 0, 0), // the second week, no calls: 8 h
		unmeasured, unstarted,
		row(7, 0, 29, 0, 1, 1),       // no production lines
		row(3, 20, 24, 100, 3, 60),   // 4 h
		row(2, 8, 10, 900, 5, 120),   // 2 h
		row(1, -30, -20, 200, 2, 30), // the period before: 10 h
	}, from, "week", nil)

	if r.Unmeasured != 3 || len(r.Milestones) != 3 || r.Milestones[0].IID != 4 || r.Milestones[2].IID != 2 {
		t.Errorf("unmeasured %d, milestones %+v", r.Unmeasured, r.Milestones)
	}
	// 14 h over 1100 lines; the agent figures leave out milestone 4: 180 min
	// over 1000 lines.
	want := PaceFigures{Milestones: 3, Lines: 1100, ElapsedMinPer100: 840.0 * 100 / 1100, MedianElapsedSec: 4 * 3600,
		AgentMilestones: 2, AgentMinPer100: 18, MedianAgentSec: 90 * 60}
	if r.Totals != want {
		t.Errorf("totals = %+v, want %+v", r.Totals, want)
	}
	if want := (PaceFigures{Milestones: 1, Lines: 200, ElapsedMinPer100: 300, MedianElapsedSec: 36000, AgentMilestones: 1,
		AgentMinPer100: 15, MedianAgentSec: 1800}); r.Previous != want {
		t.Errorf("previous = %+v, want %+v", r.Previous, want)
	}
	if len(r.Buckets) != 2 || r.Buckets[0].Bucket != "2026-11-02" || r.Buckets[0].Figures.ElapsedMinPer100 != 36 ||
		r.Buckets[1].Bucket != "2026-11-09" || r.Buckets[1].Figures.AgentMilestones != 0 || r.Buckets[1].Figures.AgentMinPer100 != 0 {
		t.Errorf("buckets = %+v", r.Buckets)
	}

	// Nothing finished: zeros, no nil slices. A run start after the merge is
	// no negative time.
	if r := paceRange(nil, from, "day", nil); r.Buckets == nil || r.Milestones == nil || r.Totals != (PaceFigures{}) {
		t.Errorf("none = %+v", r)
	}
	if r := paceRange([]paceRow{row(1, 5, 4, 100, 1, 1)}, from, "day", nil); r.Totals.ElapsedMinPer100 != 0 || r.Totals.Milestones != 1 {
		t.Errorf("rerun = %+v", r.Totals)
	}
}

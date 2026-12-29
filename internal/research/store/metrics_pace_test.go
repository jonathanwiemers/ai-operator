package store_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// TestPaceInRange: a finished milestone counts once, whole and at its last
// merge, with its companions' lines and the calls before the range; one still
// running, finished after the range, of another project, or with a merge
// or a companion's merge without lines stays out of the figures. One with a
// partly counted merge is in them, and counted.
func TestPaceInRange(t *testing.T) {
	owner := storetest.New(t)
	s := asReader(t, owner)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	exp, gone := now.Add(24*time.Hour), now.Add(-time.Minute)
	from, to := now.Add(-7*24*time.Hour), now.Add(-time.Hour)
	n := 0
	ev := func(project string, milestone, issue int64, kind string, at time.Time, lines int) store.Event {
		n++
		e := store.Event{Key: fmt.Sprint("e", n), At: at, Namespace: "agents", Project: project, MilestoneIID: milestone, IssueIID: issue,
			Task: "t", Kind: kind, ExpiresAt: exp}
		if lines > 0 {
			e.Data = map[string]any{"lines": map[string]any{"production": map[string]int{"added": lines - 10, "deleted": 10}, "tests": map[string]int{"added": 999}}}
		}
		return e
	}
	for _, m := range []struct {
		project string
		iid     int64
		done    bool
	}{{"shop", 1, true}, {"shop", 2, true}, {"shop", 3, false}, {"shop", 4, true}, {"shop", 5, true}, {"billing", 6, true}, {"shop", 7, true}, {"shop", 8, true}} {
		snap := store.MilestoneSnapshot{Project: store.ProjectKey{Namespace: "agents", Name: m.project}, IID: m.iid, State: "open",
			Title: fmt.Sprint("Milestone ", m.iid), StartedAt: from}
		if m.done {
			snap.State, snap.DoneAt = "closed", now
		}
		if _, err := owner.SaveMilestone(ctx, snap, exp); err != nil {
			t.Fatal(err)
		}
	}
	mid := now.Add(-48 * time.Hour)
	expired := ev("shop", 1, 9, "run.started", from.Add(-100*time.Hour), 0)
	expired.ExpiresAt = gone
	if _, err := owner.InsertEvents(ctx, []store.Event{
		expired,
		// Milestone 1: started 2 h before the range, one merge before it and
		// the last in it; the Queue task's own run (no issue) is no start.
		ev("shop", 1, 0, "run.started", from.Add(-9*time.Hour), 0),
		ev("shop", 1, 1, "run.started", from.Add(-2*time.Hour), 0),
		ev("shop", 1, 1, "merged", from.Add(-time.Hour), 100),
		ev("shop", 1, 2, "companion.merged", from.Add(2*time.Hour), 50),
		ev("shop", 1, 2, "merged", from.Add(3*time.Hour), 150),
		// Milestone 2: a merge without lines.
		ev("shop", 2, 3, "run.started", mid, 0),
		ev("shop", 2, 3, "merged", mid.Add(time.Hour), 100),
		ev("shop", 2, 4, "merged", mid.Add(2*time.Hour), 0),
		// Milestone 3 still runs; 4 merged again after the range; 6 is
		// another project's.
		ev("shop", 3, 5, "run.started", mid, 0),
		ev("shop", 3, 5, "merged", mid.Add(time.Hour), 100),
		ev("shop", 4, 6, "run.started", mid, 0),
		ev("shop", 4, 6, "merged", mid.Add(time.Hour), 100),
		ev("shop", 4, 7, "merged", to, 100),
		ev("billing", 6, 8, "run.started", mid, 0),
		ev("billing", 6, 8, "merged", mid.Add(time.Hour), 100),
		// Milestone 7: a companion's lines were not counted.
		ev("shop", 7, 11, "run.started", mid, 0),
		ev("shop", 7, 11, "companion.merged", mid.Add(time.Hour), 0),
		ev("shop", 7, 11, "merged", mid.Add(time.Hour), 100),
		// Milestone 5: the period before.
		ev("shop", 5, 10, "run.started", from.Add(-30*time.Hour), 0),
		ev("shop", 5, 10, "merged", from.Add(-25*time.Hour), 200),
	}); err != nil {
		t.Fatal(err)
	}
	call := func(seq int64, milestone int64, kind string, at time.Time, min int64) store.Call {
		return store.Call{Key: fmt.Sprint("c", seq), At: at, Namespace: "agents", Project: "shop", MilestoneIID: milestone, IssueIID: 1,
			Task: "t", Run: 1, Seq: seq, Kind: kind, Role: kind, Engine: "claude", Model: "claude-opus-5-5", CostSource: "unknown",
			DurationMS: min * 60_000, ExpiresAt: exp}
	}
	if _, err := owner.InsertCalls(ctx, []store.Call{
		call(1, 1, "implement", from.Add(-90*time.Minute), 45),
		call(2, 1, "review", from.Add(time.Hour), 15),
		call(3, 1, "research", from.Add(time.Hour), 500),
	}); err != nil {
		t.Fatal(err)
	}

	q := store.CostQuery{Projects: []store.ProjectKey{{Namespace: "agents", Name: "shop"}}, From: from, To: to, Loc: time.UTC,
		Kind: "review", Engine: "cursor"}
	r, err := s.PaceInRange(ctx, q, "month", now)
	if err != nil {
		t.Fatal(err)
	}
	// 5 h and 60 agent minutes over 300 lines.
	want := store.PaceFigures{Milestones: 1, Lines: 300, ElapsedMinPer100: 100, MedianElapsedSec: 5 * 3600, AgentMilestones: 1,
		AgentMinPer100: 20, MedianAgentSec: 3600}
	if r.Totals != want || r.Unmeasured != 2 || r.Partial != 0 {
		t.Errorf("totals = %+v, unmeasured %d, want %+v and 2", r.Totals, r.Unmeasured, want)
	}
	if want := (store.PaceFigures{Milestones: 1, Lines: 200, ElapsedMinPer100: 150, MedianElapsedSec: 5 * 3600}); r.Previous != want {
		t.Errorf("previous = %+v, want %+v", r.Previous, want)
	}
	if len(r.Milestones) != 1 || r.Milestones[0].Title != "Milestone 1" || r.Milestones[0].Issues != 2 || len(r.Buckets) != 1 ||
		r.Buckets[0].Figures != want {
		t.Errorf("milestones = %+v, buckets = %+v", r.Milestones, r.Buckets)
	}

	// Milestone 8: some files of its merge were not counted.
	partly := ev("shop", 8, 12, "merged", mid.Add(time.Hour), 100)
	partly.Data["lines"].(map[string]any)["partial"] = true
	if _, err := owner.InsertEvents(ctx, []store.Event{ev("shop", 8, 12, "run.started", mid, 0), partly}); err != nil {
		t.Fatal(err)
	}
	if r, err := s.PaceInRange(ctx, q, "month", now); err != nil || r.Totals.Milestones != 2 || r.Unmeasured != 2 || r.Partial != 1 {
		t.Errorf("partly counted = %+v, %v", r, err)
	}

	// No projects: nothing, not nil; an unknown bucket is an error.
	if r, err := s.PaceInRange(ctx, store.CostQuery{From: from, To: to}, "day", now); err != nil || r.Totals.Milestones != 0 || r.Buckets == nil {
		t.Errorf("no projects = %+v, %v", r, err)
	}
	if _, err := s.PaceInRange(ctx, q, "year", now); err == nil {
		t.Error("unknown bucket: no error")
	}
}

// TestPaceInRangeUsesIndexes: the merges are read by time, each
// milestone's events and calls by milestone, none by a scan of the table.
func TestPaceInRangeUsesIndexes(t *testing.T) {
	owner := storetest.New(t)
	fillEvents(t)
	q := store.CostQuery{Projects: []store.ProjectKey{{Namespace: "agents", Name: "shop"}, {Namespace: "agents", Name: "billing"}},
		From: time.Now().Add(-30 * 24 * time.Hour), To: time.Now()}
	sql, args := store.PaceQuery(q, time.Now())
	assertUsesIndex(t, owner.Pool(), sql, args, "history_events_kind_at_idx")
	assertUsesIndex(t, owner.Pool(), sql, args, "history_events_milestone_idx")
	assertUsesIndex(t, owner.Pool(), sql, args, "agent_calls_")
}

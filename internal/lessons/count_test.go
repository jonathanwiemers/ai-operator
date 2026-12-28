package lessons

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// countNow is a Monday noon.
var countNow = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

// day is n days from countNow.
func day(n int) time.Time { return countNow.AddDate(0, 0, n) }

func ptr(t time.Time) *time.Time { return &t }

// seen are n observations that started at the same time.
func seen(n int, started time.Time, isCase bool) []Observation {
	out := make([]Observation, n)
	for i := range out {
		out[i] = Observation{Started: started, Case: isCase}
	}
	return out
}

func join(parts ...[]Observation) (out []Observation) {
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestCount(t *testing.T) {
	landed, live := day(-20), day(-10)
	for _, c := range []struct {
		name    string
		windows []int
		span    Span
		obs     []Observation
		before  Before
		after   Tally
		verdict Verdict
	}{
		{"the borders of before and after", IssueWindows, Span{Landed: &landed, Live: &live}, join(
			seen(9, day(-50).Add(-time.Second), true), // before the 30 days
			seen(3, day(-50), true), seen(97, landed.Add(-time.Second), false),
			seen(5, landed, true), seen(5, live.Add(-time.Second), true), // neither
			seen(1, live, true), seen(99, countNow.Add(-time.Second), false)),
			Before{Tally{3, 100}, 30}, Tally{1, 100}, NoChange},
		{"3 cases in 30 days", IssueWindows, Span{Landed: &landed, Live: &landed}, join(
			seen(3, day(-21), true), seen(4, day(-60), true)), Before{Tally{3, 3}, 30}, Tally{}, TooEarly},
		{"2 cases in 30 days", IssueWindows, Span{Landed: &landed, Live: &landed}, join(
			seen(2, day(-21), true), seen(4, day(-110), true), seen(1, day(-111), true)), Before{Tally{6, 6}, 90}, Tally{}, TooEarly},
		{"milestones look back 90 days at once", MilestoneWindows, Span{Landed: &landed, Live: &landed}, join(
			seen(3, day(-21), true), seen(4, day(-60), false)), Before{Tally{3, 7}, 90}, Tally{}, TooEarly},
		{"no landing", IssueWindows, Span{}, join(
			seen(3, day(-1), true), seen(7, day(-30), false)), Before{Tally{3, 10}, 30}, Tally{}, NotLive},
		{"landed, not live", IssueWindows, Span{Landed: &landed}, join(
			seen(3, day(-21), true), seen(9, day(-1), true)), Before{Tally{3, 3}, 30}, Tally{}, NotLive},
		{"an end", IssueWindows, Span{Landed: &landed, Live: &live, End: ptr(day(-5))}, join(
			seen(3, day(-21), true), seen(1, day(-6), true), seen(8, day(-5), true)), Before{Tally{3, 3}, 30}, Tally{1, 1}, TooEarly},
		{"an end to come", IssueWindows, Span{Landed: &landed, Live: &live, End: ptr(day(80))},
			seen(2, day(-1), true), Before{Days: 90}, Tally{2, 2}, TooEarly},
		{"nothing seen", IssueWindows, Span{Landed: &landed, Live: &live}, nil, Before{Days: 90}, Tally{}, TooEarly},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.span.Now = countNow
			got, verdict := Count(Issues, c.windows, c.span, c.obs)
			if got.Before != c.before || got.After != c.after || verdict != c.verdict {
				t.Errorf("got %+v, %+v, %s, want %+v, %+v, %s", got.Before, got.After, verdict, c.before, c.after, c.verdict)
			}
		})
	}
}

// TestCountWeeks: the weeks begin on Monday in UTC, also for times of another
// zone, and end with the week of the end.
func TestCountWeeks(t *testing.T) {
	east := time.FixedZone("", 2*60*60)
	first := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
	live := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC) // a Monday
	obs := join(
		seen(1, first.Add(-time.Second), true), seen(2, first, true),
		// Monday 01:00 in the east is still Sunday in UTC.
		seen(1, time.Date(2026, 12, 14, 1, 0, 0, 0, east), true), seen(3, live, false),
		seen(1, day(0).Add(-time.Hour), true))
	want := []Week{{"2026-10-19", Tally{2, 2}}, {"2026-10-26", Tally{}}, {"2026-11-02", Tally{}}, {"2026-11-09", Tally{}},
		{"2026-11-16", Tally{}}, {"2026-11-23", Tally{}}, {"2026-11-30", Tally{}}, {"2026-12-07", Tally{1, 1}},
		{"2026-12-14", Tally{0, 3}}, {"2026-12-21", Tally{}}, {"2026-12-28", Tally{1, 1}}}
	got, _ := Count(Issues, IssueWindows, Span{Landed: ptr(live.Add(-time.Hour)), Live: ptr(live.In(east)), Now: countNow}, obs)
	if !reflect.DeepEqual(got.Weeks, want) {
		t.Errorf("weeks = %v\nwant %v", got.Weeks, want)
	}

	sunday := day(-1)
	for name, c := range map[string]struct {
		span        Span
		first, last string
		n           int
	}{
		"no landing":       {Span{}, "2026-11-02", "2026-12-28", 9},
		"landed, not live": {Span{Landed: &sunday}, "2026-10-26", "2026-12-28", 10},
		"an end":           {Span{Landed: &live, Live: &live, End: &sunday}, "2026-10-19", "2026-12-21", 10},
	} {
		c.span.Now = countNow
		got, _ := Count(Issues, IssueWindows, c.span, nil)
		if w := got.Weeks; len(w) != c.n || w[0].Week != c.first || w[len(w)-1].Week != c.last {
			t.Errorf("%s: weeks = %v, want %d from %s to %s", name, w, c.n, c.first, c.last)
		}
	}
}

func TestCountsJSON(t *testing.T) {
	landed := day(0).Add(-time.Hour)
	for name, c := range map[string]struct {
		obs  []Observation
		want string
	}{
		"cases": {join(seen(3, day(-1), true), seen(1, day(-1), false)),
			`{"unit":"issues","before":{"cases":3,"total":4,"days":30},"after":{"cases":0,"total":0},"expected":0,"needed":4,"weeks":[]}`},
		"no cases": {nil,
			`{"unit":"issues","before":{"cases":0,"total":0,"days":90},"after":{"cases":0,"total":0},"weeks":[]}`},
	} {
		got, _ := Count(Issues, IssueWindows, Span{Landed: &landed, Live: &landed, Now: countNow}, c.obs)
		got.Weeks = got.Weeks[:0]
		if b, err := json.Marshal(got); err != nil || string(b) != c.want {
			t.Errorf("%s: %s, %v\nwant %s", name, b, err, c.want)
		}
	}
}

func TestCountMilestonesHasNoWeeks(t *testing.T) {
	landed := day(-20)
	got, _ := Count(Milestones, MilestoneWindows, Span{Landed: &landed, Live: &landed, Now: countNow}, seen(3, day(-21), true))
	if b, err := json.Marshal(got); err != nil || string(b) != `{"unit":"milestones","before":{"cases":3,"total":3,"days":90},"after":{"cases":0,"total":0},"expected":0,"needed":3,"weeks":[]}` {
		t.Errorf("counts %s, %v", b, err)
	}
}

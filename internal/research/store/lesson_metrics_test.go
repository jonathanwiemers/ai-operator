package store_test

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// lessonFixture collects the rows of the figure tests; every row expires in a
// day unless its test says otherwise.
type lessonFixture struct {
	events   []store.Event
	calls    []store.Call
	findings []store.Finding
	exp      time.Time
}

func (f *lessonFixture) event(p store.ProjectKey, ms, issue, mr int64, kind string, at time.Time) *store.Event {
	f.events = append(f.events, store.Event{Key: fmt.Sprintf("e/%d", len(f.events)), At: at, Namespace: p.Namespace, Project: p.Name,
		MilestoneIID: ms, IssueIID: issue, MergeRequestIID: mr, Task: "t", Kind: kind, ExpiresAt: f.exp})
	return &f.events[len(f.events)-1]
}

func (f *lessonFixture) prompt(p store.ProjectKey, ms, issue int64, kind string, at time.Time) {
	f.event(p, ms, issue, 0, "prompt.posted", at).Data = map[string]any{"promptKind": kind}
}

// call adds a call; a negative cost is an unknown one.
func (f *lessonFixture) call(p store.ProjectKey, issue int64, kind string, at time.Time, cost float64, lines int64) {
	c := store.Call{Key: fmt.Sprintf("c/%d", len(f.calls)), At: at, Namespace: p.Namespace, Project: p.Name, IssueIID: issue, Task: "t",
		Run: 1, Seq: int64(len(f.calls)), Kind: kind, Role: kind, Engine: "claude", CostSource: "unknown",
		LinesAdded: lines - lines/4, LinesDeleted: lines / 4, ExpiresAt: f.exp}
	if cost >= 0 {
		c.CostUSD, c.CostSource = &cost, "reported"
	}
	f.calls = append(f.calls, c)
}

func (f *lessonFixture) finding(p store.ProjectKey, issue int64, blocking bool, at time.Time) {
	f.findings = append(f.findings, store.Finding{Key: fmt.Sprintf("f/%d", len(f.findings)), At: at, Namespace: p.Namespace,
		Project: p.Name, IssueIID: issue, Task: "t", Run: 1, Round: 1, Blocking: blocking, Title: "x", ExpiresAt: f.exp})
}

func (f *lessonFixture) insert(t *testing.T, s *store.Store) {
	t.Helper()
	if _, err := s.InsertEvents(t.Context(), f.events); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertCalls(t.Context(), f.calls); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertFindings(t.Context(), f.findings); err != nil {
		t.Fatal(err)
	}
}

func checkFigure(t *testing.T, what string, got store.LessonFigure, value float64, issues, milestones int64) {
	t.Helper()
	if got.Value == nil || math.Abs(*got.Value-value) > 1e-9 || got.Issues != issues || got.Milestones != milestones {
		v := math.NaN()
		if got.Value != nil {
			v = *got.Value
		}
		t.Errorf("%s = %v of %d issues, %d milestones; want %v of %d, %d", what, v, got.Issues, got.Milestones, value, issues, milestones)
	}
}

// TestLessonFigure: every metric over the 30 days before an accept and over
// the time since. Three issues (one loose) merged before, two since. Rows of
// other projects and unmerged issues, and expired rows stay out.
func TestLessonFigure(t *testing.T) {
	owner := storetest.New(t)
	s := asReader(t, owner)
	now := time.Now().UTC().Truncate(time.Second)
	accept := now.Add(-10 * 24 * time.Hour)
	from, before, since := accept.Add(-store.LessonBaselineFor), accept.Add(-24*time.Hour), accept.Add(24*time.Hour)
	f := &lessonFixture{exp: now.Add(24 * time.Hour)}

	// Before: #1 and #2 of milestones 4 and 5, #3 without a milestone.
	f.event(shop, 4, 1, 101, "merged", from)
	f.event(shop, 4, 1, 101, "merged", before) // merged twice counts once
	f.event(shop, 5, 2, 102, "merged", before)
	f.event(shop, 0, 3, 103, "merged", before)
	// #1 is measured whole: its first call was before the range.
	f.call(shop, 1, "implement", from.Add(-time.Hour), 3, 100)
	f.call(shop, 1, "review", before, 0.5, 0)
	f.call(shop, 1, "review", before, 0.5, 0)
	f.call(shop, 1, "fix", before, 1, 40) // a fix's lines do not count
	f.call(shop, 2, "implement", before, 1, 100)
	f.call(shop, 2, "review", before, -1, 0) // unknown cost
	f.call(shop, 3, "fix", before, 0, 0)
	f.call(shop, 3, "review", before, 0, 0)
	f.call(shop, 3, "research", before, 90, 0)
	f.finding(shop, 1, true, from.Add(-time.Hour))
	f.finding(shop, 1, true, before)
	f.finding(shop, 1, false, before)
	f.finding(shop, 3, true, before)
	f.prompt(shop, 4, 1, "needsInput", before)
	f.prompt(shop, 4, 1, "needsInput", before)
	f.prompt(shop, 5, 2, "needsInput", before)
	f.prompt(shop, 5, 2, "budget", before)
	f.prompt(shop, 0, 3, "needsInput", before) // no milestone, no divisor
	f.event(shop, 4, 1, 0, "prompt.answered", before).Data = map[string]any{"promptKind": "needsInput"}

	// Since: #11 and #12 of milestone 6.
	f.event(shop, 6, 11, 111, "merged", accept)
	f.event(shop, 6, 12, 112, "merged", since)
	f.call(shop, 11, "implement", since, 1, 40)
	f.call(shop, 11, "review", since, 1, 0)
	f.call(shop, 12, "fix", since, 0, 0)
	f.call(shop, 12, "fix", since, 0, 0)
	f.call(shop, 12, "fix", since, 0, 0)
	f.finding(shop, 11, true, since)
	f.prompt(shop, 6, 12, "needsInput", since)

	// Not counted: another project's issue with the same IID, an unmerged
	// issue, and expired rows.
	f.event(blog, 4, 1, 1, "merged", before)
	f.call(blog, 1, "review", before, 50, 0)
	f.finding(blog, 1, true, before)
	f.prompt(blog, 4, 1, "needsInput", before)
	f.call(shop, 9, "review", before, 50, 0)
	f.finding(shop, 9, true, before)
	f.event(shop, 7, 8, 108, "merged", before).ExpiresAt = now.Add(-time.Hour)
	f.call(shop, 1, "review", before, 50, 0)
	f.calls[len(f.calls)-1].ExpiresAt = now.Add(-time.Hour)
	f.finding(shop, 1, true, before)
	f.findings[len(f.findings)-1].ExpiresAt = now.Add(-time.Hour)
	f.insert(t, owner)

	for _, c := range []struct {
		metric        string
		before, after float64
	}{
		{"blockingFindingsPerIssue", 3.0 / 3, 1.0 / 2},
		{"reviewCallsPerIssue", 4.0 / 3, 1.0 / 2},
		{"fixCallsPerIssue", 2.0 / 3, 3.0 / 2},
		{"needsInputPerMilestone", 3.0 / 2, 1},
		{"costPerMergedLine", 6.0 / 200, 2.0 / 40},
	} {
		got, err := s.LessonFigure(t.Context(), shop, c.metric, from, accept, now)
		if err != nil {
			t.Fatal(err)
		}
		checkFigure(t, c.metric+" before", got, c.before, 3, 2)
		if got, err = s.LessonFigure(t.Context(), shop, c.metric, accept, now, now); err != nil {
			t.Fatal(err)
		}
		checkFigure(t, c.metric+" after", got, c.after, 2, 1)
	}
	if _, err := s.LessonFigure(t.Context(), shop, "nope", from, accept, now); err == nil {
		t.Error("an unknown metric has a figure")
	}
}

// TestLessonFigureNoDivisor: without merged issues no metric has a value; a
// loose issue without lines has no milestone and no lines to divide by.
func TestLessonFigureNoDivisor(t *testing.T) {
	s := storetest.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	f := &lessonFixture{exp: now.Add(24 * time.Hour)}
	f.event(blog, 0, 1, 1, "merged", now.Add(-time.Hour))
	f.call(blog, 1, "review", now.Add(-time.Hour), 2, 0)
	f.insert(t, s)
	for metric, valued := range map[string]bool{"blockingFindingsPerIssue": true, "reviewCallsPerIssue": true, "fixCallsPerIssue": true,
		"needsInputPerMilestone": false, "costPerMergedLine": false} {
		got, err := s.LessonFigure(t.Context(), shop, metric, now.Add(-store.LessonBaselineFor), now, now)
		if err != nil || got != (store.LessonFigure{}) {
			t.Errorf("%s without issues = %+v, %v", metric, got, err)
		}
		got, err = s.LessonFigure(t.Context(), blog, metric, now.Add(-store.LessonBaselineFor), now, now)
		if err != nil || (got.Value != nil) != valued || got.Issues != 1 || got.Milestones != 0 {
			t.Errorf("%s of a loose issue = %+v, %v, want a value: %v", metric, got, err, valued)
		}
	}
}

func TestLessonLanded(t *testing.T) {
	owner := storetest.New(t)
	s := asReader(t, owner)
	now := time.Now().UTC().Truncate(time.Second)
	at := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	f := &lessonFixture{exp: now.Add(24 * time.Hour)}
	// #1: the first merged event wins, also over an earlier close.
	f.event(shop, 0, 1, 10, "closed", at(-9))
	f.event(shop, 0, 1, 10, "merged", at(-7))
	f.event(shop, 0, 1, 10, "merged", at(-5))
	// #2: merged by hand, closed with its merge request.
	f.event(shop, 0, 2, 0, "closed", at(-8))
	f.event(shop, 0, 2, 11, "closed", at(-6))
	// #3: closed without one. #4: not closed. #5: another project's.
	f.event(shop, 0, 3, 0, "closed", at(-6))
	f.event(shop, 0, 4, 12, "ci", at(-6))
	f.event(blog, 0, 5, 13, "merged", at(-6))
	f.event(shop, 0, 6, 14, "merged", at(-6)).ExpiresAt = at(-1)
	f.insert(t, owner)
	for issue, want := range map[int64]int{1: -7, 2: -6, 3: 0, 4: 0, 5: 0, 6: 0} {
		got, err := s.LessonLanded(t.Context(), shop, issue, now)
		if err != nil {
			t.Fatal(err)
		}
		if want == 0 && got != nil || want != 0 && (got == nil || !got.Equal(at(want))) {
			t.Errorf("#%d landed %v, want hour %d", issue, got, want)
		}
	}
}

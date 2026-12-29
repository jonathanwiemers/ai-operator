package store_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// caseRow is a row of pilot_cases in agents/shop, closed and handled by the
// operator, unless it says otherwise. The fingerprint is "f" without one.
type caseRow struct {
	project         string
	at              time.Time
	ms              int64 // 0: the loose issues queue
	kind, cause, fp string
	by              string // "-" is nobody
	open, gone      bool
}

func insertCaseRows(t *testing.T, owner *store.Store, rows []caseRow) {
	t.Helper()
	or := func(s, d string) string {
		if s == "" {
			return d
		}
		return s
	}
	for i, r := range rows {
		by, exp := or(r.by, "operator"), time.Now().Add(time.Hour)
		if by == "-" {
			by = ""
		}
		if r.gone {
			exp = time.Now().Add(-time.Hour)
		}
		if _, err := owner.Pool().Exec(t.Context(), `INSERT INTO pilot_cases (key, namespace, project, milestone_iid, queue,
				issue_iid, kind, cause, fingerprint, opened_at, closed_at, handled_by, expires_at)
			VALUES ($1, 'agents', $2, nullif($3::bigint, 0), $3::bigint = 0, $4, $5, $6, $7, $8::timestamptz,
				CASE WHEN $9 THEN NULL ELSE $8::timestamptz + interval '60 days' END, $10, $11)`,
			fmt.Sprintf("case/%d", i), or(r.project, "shop"), r.ms, i+1, or(r.kind, "ciRed"), r.cause, or(r.fp, "f"),
			r.at, r.open, by, exp); err != nil {
			t.Fatal(err)
		}
	}
}

// casesInRange reads the cases; its lists are never nil.
func casesInRange(t *testing.T, s *store.Store, q store.CostQuery, bucket string) store.CasesRange {
	t.Helper()
	got, err := s.CasesInRange(t.Context(), q, bucket)
	if err != nil {
		t.Fatal(err)
	}
	if got.Buckets == nil || got.Kinds == nil || got.Causes == nil {
		t.Errorf("nil lists: %+v", got)
	}
	return got
}

// TestCasesInRange: the counts by handler, bucket, kind and cause over two
// projects, the milestones that divide, and what does not count.
func TestCasesInRange(t *testing.T) {
	owner := storetest.New(t)
	s := asReader(t, owner)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 9, 10, 0, 0, 0, 0, berlin)
	to := from.AddDate(0, 0, 2)
	at := func(hour int) time.Time { return from.Add(time.Duration(hour) * time.Hour) }
	insertCaseRows(t, owner, []caseRow{
		// One cause in two milestones and the queue; the newest wording is
		// not the last one written. All closed after the range.
		{at: at(25), ms: 3, by: "owner", cause: "CI of !9 is red"},
		{at: at(1), ms: 4, by: "owner", cause: "CI of !7 is red"},
		{at: at(2), by: "owner", cause: "CI of !8 is red"},
		// 23:30 UTC the day before is 01:30 on the 11th in Berlin.
		{at: time.Date(2026, 9, 10, 23, 30, 0, 0, time.UTC), ms: 3, by: "pilot"},
		{at: at(3), ms: 3},
		// Open: an owner's counts, except under its kind; an untouched one
		// counts nowhere.
		{at: at(4), ms: 5, kind: "question", fp: "q", by: "owner", open: true},
		{at: at(4), ms: 5, kind: "stalled", by: "-", open: true},
		{project: "billing", at: at(5), ms: 3, by: "owner", cause: "CI of !1 is red"},
		// Not counted: before, at the end, expired, another project.
		{at: at(-1), ms: 8, by: "owner"},
		{at: to, ms: 8, by: "owner"},
		{at: at(1), ms: 8, by: "owner", gone: true},
		{project: "secret", at: at(1), ms: 8, by: "owner"},
	})
	var events []store.Event
	merged := func(project string, ms, issue int64, at time.Time, kind string, exp time.Duration) {
		events = append(events, store.Event{Key: fmt.Sprintf("e/%d", len(events)), At: at, Namespace: "agents", Project: project,
			MilestoneIID: ms, IssueIID: issue, Kind: kind, ExpiresAt: time.Now().Add(exp)})
	}
	merged("shop", 3, 1, at(6), "merged", time.Hour)
	merged("shop", 3, 2, at(7), "merged", time.Hour)
	merged("shop", 6, 3, at(7), "merged", time.Hour) // a milestone without a case
	merged("billing", 3, 1, at(7), "merged", time.Hour)
	// These add no milestone: 4 and 5 have no issue merged in the range.
	merged("shop", 4, 4, at(-1), "merged", time.Hour)
	merged("shop", 4, 5, at(7), "merged", -time.Hour)
	merged("shop", 5, 6, at(7), "run.started", time.Hour)
	merged("shop", 0, 7, at(7), "merged", time.Hour)
	merged("secret", 8, 8, at(7), "merged", time.Hour)
	if _, err := owner.InsertEvents(t.Context(), events); err != nil {
		t.Fatal(err)
	}

	// Recorded since before the range.
	recordedAt := func(at time.Time) {
		if _, err := owner.Pool().Exec(t.Context(), `UPDATE schema_migrations SET applied_at = $1 WHERE version = 20261223160848`, at); err != nil {
			t.Fatal(err)
		}
	}
	recordedAt(at(-2))

	// Kind and engine do not apply.
	q := store.CostQuery{Projects: []store.ProjectKey{findingsShop, findingsBilling}, From: from, To: to, Loc: berlin,
		Kind: "review", Engine: "cursor"}
	got := casesInRange(t, s, q, "day")
	// The queue's case is in the total only; the cases of milestones 4 and 5
	// count although nothing merged there.
	if want := (store.CaseTotals{Owner: 5, OwnerInMilestones: 4, MergedMilestones: 3}); got.Totals != want {
		t.Errorf("totals = %+v, want %+v", got.Totals, want)
	}
	if want := []store.CaseBucket{{Bucket: "2026-09-10", Owner: 4, Operator: 1}, {Bucket: "2026-09-11", Owner: 1, Pilot: 1}}; !slices.Equal(got.Buckets, want) {
		t.Errorf("buckets = %+v, want %+v", got.Buckets, want)
	}
	if want := []store.CaseKind{{Kind: "ciRed", Closed: 6, Pilot: 1}}; !slices.Equal(got.Kinds, want) {
		t.Errorf("kinds = %+v, want %+v", got.Kinds, want)
	}
	if want := []store.CaseCause{{Kind: "ciRed", Cause: "CI of !9 is red", Count: 4, Milestones: 3},
		{Kind: "question", Count: 1, Milestones: 1}}; !slices.Equal(got.Causes, want) {
		t.Errorf("causes = %+v, want %+v", got.Causes, want)
	}
	// In UTC the days end two hours later: the case at 01:00 opened on the
	// 9th, those at 01:30 and 01:00 of the 11th on the 10th.
	q.Loc = nil
	if b, want := casesInRange(t, s, q, "day").Buckets, []store.CaseBucket{{Bucket: "2026-09-09", Owner: 1},
		{Bucket: "2026-09-10", Owner: 4, Pilot: 1, Operator: 1}}; !slices.Equal(b, want) {
		t.Errorf("UTC buckets = %+v, want %+v", b, want)
	}
	if b := casesInRange(t, s, q, "week").Buckets; !slices.Equal(b, []store.CaseBucket{{Bucket: "2026-09-07", Owner: 5, Pilot: 1, Operator: 1}}) {
		t.Errorf("week buckets = %+v", b)
	}

	q.Projects = []store.ProjectKey{findingsBilling}
	if got := casesInRange(t, s, q, "day"); got.Totals != (store.CaseTotals{Owner: 1, OwnerInMilestones: 1, MergedMilestones: 1}) {
		t.Errorf("billing: totals = %+v", got.Totals)
	}
	for name, projects := range map[string][]store.ProjectKey{"no projects": nil, "no cases": {{Namespace: "agents", Name: "empty"}}} {
		q.Projects = projects
		if got := casesInRange(t, s, q, "day"); got.Totals != (store.CaseTotals{}) || len(got.Buckets)+len(got.Kinds)+len(got.Causes) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Recorded since the middle of the range: the merge at 06:00 is from
	// before, so of milestone 3 only the one at 07:00 counts, and none after.
	q.Projects = []store.ProjectKey{findingsShop}
	for hour, want := range map[int]int64{7: 2, 8: 0} {
		recordedAt(at(hour))
		if got := casesInRange(t, s, q, "day"); got.Totals.MergedMilestones != want || !got.RecordedSince.Equal(at(hour)) {
			t.Errorf("recorded since %s: %d milestones, want %d; since %s", at(hour), got.Totals.MergedMilestones, want, got.RecordedSince)
		}
	}
	if _, err := s.CasesInRange(t.Context(), q, "year"); err == nil {
		t.Error("unknown bucket: no error")
	}
}

// TestCasesTopCauses: 12 causes are cut to the 10 most frequent; ties, at the
// edge too, are by text in byte order.
func TestCasesTopCauses(t *testing.T) {
	owner := storetest.New(t)
	at := time.Now().Add(-time.Hour)
	var rows []caseRow
	add := func(cause string, n int) {
		for range n {
			rows = append(rows, caseRow{at: at, by: "owner", cause: cause, fp: "f-" + cause})
		}
	}
	// Inserted against the order. "a-z" sorts before "aa" by bytes only.
	for _, cause := range []string{"d", "aa", "a-z", "b"} {
		add(cause, 1)
	}
	for i := range 8 {
		add(fmt.Sprintf("cause %d", i), i/2+2)
	}
	insertCaseRows(t, owner, rows)
	got := casesInRange(t, owner, store.CostQuery{Projects: []store.ProjectKey{findingsShop}, From: at.Add(-time.Hour), To: time.Now()}, "day")
	var causes []string
	for _, c := range got.Causes {
		causes = append(causes, fmt.Sprintf("%s %d", c.Cause, c.Count))
	}
	if want := []string{"cause 6 5", "cause 7 5", "cause 4 4", "cause 5 4", "cause 2 3", "cause 3 3", "cause 0 2", "cause 1 2",
		"a-z 1", "aa 1"}; !slices.Equal(causes, want) {
		t.Errorf("causes = %q, want %q", causes, want)
	}
}

// TestCasesInRangeUsesIndex: every statement reads pilot_cases through its
// (namespace, project, kind, opened_at) index, and the merged events through
// the index by kind and time.
func TestCasesInRangeUsesIndex(t *testing.T) {
	owner := storetest.New(t)
	fillEvents(t)
	sqls, args := store.CasesQueries(store.CostQuery{Projects: []store.ProjectKey{findingsShop},
		From: time.Now().Add(-30 * 24 * time.Hour), To: time.Now()}, "day")
	// The last one reads the start of recording, not the cases.
	for i, sql := range sqls[:len(sqls)-1] {
		assertUsesIndex(t, owner.Pool(), sql, args[i], "pilot_cases_kind_idx")
	}
	assertUsesIndex(t, owner.Pool(), sqls[0], args[0], "history_events_kind_at_idx")
}

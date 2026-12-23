package store_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

var (
	caseProject = store.ProjectKey{Namespace: "agents", Name: "orbit"}
	caseStart   = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	issue148    = store.CaseScope{MilestoneIID: 20, IssueIID: 148}
)

func newCase(key string, sc store.CaseScope, kind string) store.Case {
	return store.Case{CaseScope: sc, Key: key, Kind: kind, Cause: "CI is red", Fingerprint: "f1",
		FailedJobs: []string{"test"}, OpenedAt: caseStart, ExpiresAt: caseStart.Add(1000 * time.Hour)}
}

// syncCases writes the open cases of caseProject at caseStart+after.
func syncCases(t *testing.T, s *store.Store, after time.Duration, merged []int64, open ...store.Case) {
	t.Helper()
	if err := s.SyncCases(t.Context(), store.CaseSet{Project: caseProject, At: caseStart.Add(after), Open: open, Merged: merged}); err != nil {
		t.Fatal(err)
	}
}

func caseAction(key string, sc store.CaseScope, after time.Duration, by store.CaseActor) store.CaseAction {
	return store.CaseAction{CaseScope: sc, Key: key, Project: caseProject, At: caseStart.Add(after), By: by,
		Actor: "ada", Action: "retry", ExpiresAt: caseStart.Add(1000 * time.Hour)}
}

func addActions(t *testing.T, s *store.Store, want int64, actions ...store.CaseAction) {
	t.Helper()
	if n, err := s.AddCaseActions(t.Context(), actions); err != nil || n != want {
		t.Fatalf("AddCaseActions = %d, %v; want %d", n, err, want)
	}
}

// wantCases compares the cases as "key open|closed|reopened handled_by" and
// the actions as "key case_key result", both by key.
func wantCases(t *testing.T, step string, cases, actions []string) {
	t.Helper()
	for sql, want := range map[string][]string{
		`SELECT key || ' ' || CASE WHEN closed_at IS NOT NULL THEN 'closed' WHEN reopened_at IS NOT NULL THEN 'reopened'
			ELSE 'open' END || ' ' || handled_by FROM pilot_cases ORDER BY key`: cases,
		`SELECT key || ' ' || case_key || ' ' || result FROM pilot_case_actions ORDER BY key`: actions,
	} {
		var got []string
		for _, r := range storetest.Rows(t, sql) {
			got = append(got, strings.TrimSpace(r[0]))
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: got %q, want %q", step, got, want)
		}
	}
}

func TestSyncCases(t *testing.T) {
	s := storetest.New(t)
	c := newCase("c1", issue148, "ciRed")
	queue := newCase("q1", store.CaseScope{Queue: true, IssueIID: 148}, "ciRed")
	milestone := newCase("m1", store.CaseScope{MilestoneIID: 20}, "stuck")
	other := store.ProjectKey{Namespace: "agents", Name: "other"}
	if err := s.SyncCases(t.Context(), store.CaseSet{Project: other, At: caseStart, Open: []store.Case{newCase("o1", issue148, "ciRed")}}); err != nil {
		t.Fatal(err)
	}
	syncCases(t, s, 0, nil, c, queue, milestone)
	syncCases(t, s, 0, nil, c, queue, milestone)
	wantCases(t, "written twice", []string{"c1 open", "m1 open", "o1 open", "q1 open"}, nil)

	// The same problem under a new key keeps its row and takes the news.
	changed := c
	changed.Key, changed.Cause, changed.Fingerprint, changed.FailedJobs = "c2", "the run failed", "f2", nil
	syncCases(t, s, time.Hour, nil, changed, queue, milestone)
	wantCases(t, "changed", []string{"c1 open", "m1 open", "o1 open", "q1 open"}, nil)
	got := storetest.Rows(t, `SELECT cause, fingerprint, failed_jobs::text, (opened_at = $1)::text FROM pilot_cases WHERE key = 'c1'`, caseStart)
	if want := "[[the run failed f2 [] true]]"; fmt.Sprint(got) != want {
		t.Errorf("changed case = %v, want %s", got, want)
	}
	got = storetest.Rows(t, `SELECT key FROM pilot_cases WHERE num_nulls(milestone_iid, issue_iid) = 1 ORDER BY key`)
	if want := "[[m1] [q1]]"; fmt.Sprint(got) != want {
		t.Errorf("cases with one NULL IID = %v, want %s", got, want)
	}

	// Another kind is another case; an empty list closes the project's only.
	syncCases(t, s, 2*time.Hour, nil, newCase("c3", issue148, "findings"))
	wantCases(t, "other kind", []string{"c1 closed operator", "c3 open", "m1 closed operator", "o1 open", "q1 closed operator"}, nil)
	syncCases(t, s, 3*time.Hour, nil)
	wantCases(t, "empty list", []string{"c1 closed operator", "c3 closed operator", "m1 closed operator", "o1 open", "q1 closed operator"}, nil)
}

func TestCaseReopens(t *testing.T) {
	s := storetest.New(t)
	again := newCase("c2", issue148, "ciRed")
	syncCases(t, s, 0, nil, newCase("c1", issue148, "ciRed"))
	done := caseAction("a1", issue148, time.Minute, store.CaseByPilot)
	done.Result = store.CaseWorked
	addActions(t, s, 2, done, caseAction("a2", issue148, 2*time.Minute, store.CaseByPilot))
	syncCases(t, s, time.Hour, nil)
	wantCases(t, "closed", []string{"c1 closed pilot"}, []string{"a1 c1 worked", "a2 c1 pending"})

	syncCases(t, s, 25*time.Hour-time.Second, nil, again)
	wantCases(t, "back within 24 h", []string{"c1 reopened pilot"}, []string{"a1 c1 failed", "a2 c1 failed"})

	addActions(t, s, 1, caseAction("a3", issue148, 26*time.Hour, store.CaseByOwner))
	syncCases(t, s, 30*time.Hour, nil)
	syncCases(t, s, 54*time.Hour, nil, again)
	wantCases(t, "back after 24 h", []string{"c1 closed owner", "c2 open"}, []string{"a1 c1 failed", "a2 c1 failed", "a3 c1 pending"})
}

func TestCaseResults(t *testing.T) {
	s := storetest.New(t)
	i149 := store.CaseScope{MilestoneIID: 20, IssueIID: 149}
	a, b := newCase("a", issue148, "ciRed"), newCase("b", i149, "ciRed")
	syncCases(t, s, 0, nil, a, b)
	addActions(t, s, 3, caseAction("a1", issue148, time.Hour, store.CaseByPilot),
		caseAction("a2", issue148, 2*time.Hour, store.CaseByPilot), caseAction("b1", i149, time.Hour, store.CaseByPilot))

	tried := a
	tried.TriedUntil = caseStart.Add(time.Hour)
	syncCases(t, s, 3*time.Hour, nil, tried, b)
	wantCases(t, "tried until", []string{"a open pilot", "b open pilot"}, []string{"a1 a failed", "a2 a pending", "b1 b pending"})

	syncCases(t, s, 4*time.Hour, []int64{148})
	wantCases(t, "merged", []string{"a closed pilot", "b closed pilot"}, []string{"a1 a failed", "a2 a worked", "b1 b pending"})

	for _, tc := range []struct {
		after time.Duration
		want  int64
	}{{28*time.Hour - time.Second, 0}, {28 * time.Hour, 1}, {29 * time.Hour, 0}} {
		if n, err := s.SettleCases(t.Context(), caseStart.Add(tc.after)); err != nil || n != tc.want {
			t.Errorf("SettleCases after %s = %d, %v; want %d", tc.after, n, err, tc.want)
		}
	}
	wantCases(t, "settled", []string{"a closed pilot", "b closed pilot"}, []string{"a1 a failed", "a2 a worked", "b1 b worked"})
}

func TestAddCaseActions(t *testing.T) {
	s := storetest.New(t)
	addActions(t, s, 0)
	addActions(t, s, 0, caseAction("none", issue148, 0, store.CaseByOwner)) // no case at all
	older, newer := newCase("c1", issue148, "ciRed"), newCase("c2", issue148, "needsInput")
	newer.OpenedAt = caseStart.Add(time.Minute)
	syncCases(t, s, 0, nil, older, newer)

	// Without a kind the newest open case, with one that kind's.
	ofKind := caseAction("a2", issue148, time.Hour, store.CaseByOperator)
	ofKind.Kind = "ciRed"
	first := caseAction("a1", issue148, time.Hour, store.CaseByPilot)
	addActions(t, s, 2, first, ofKind)
	addActions(t, s, 0, first, ofKind)
	addActions(t, s, 0, caseAction("queue", store.CaseScope{Queue: true, IssueIID: 148}, 0, store.CaseByOwner))
	wantCases(t, "attached", []string{"c1 open operator", "c2 open pilot"}, []string{"a1 c2 pending", "a2 c1 pending"})

	// handled_by rises only; a stored key changes nothing.
	addActions(t, s, 1, caseAction("a3", issue148, time.Hour, store.CaseByOwner))
	first.By = store.CaseByOwner
	addActions(t, s, 1, caseAction("a4", issue148, time.Hour, store.CaseByPilot), first)
	// An open case goes before one that closed later than it opened.
	syncCases(t, s, 2*time.Hour, nil, older)
	addActions(t, s, 1, caseAction("a5", issue148, 3*time.Hour, store.CaseByPilot))
	wantCases(t, "risen", []string{"c1 open pilot", "c2 closed owner"},
		[]string{"a1 c2 pending", "a2 c1 pending", "a3 c2 pending", "a4 c2 pending", "a5 c1 pending"})

	// A closed case takes actions for less than 24 h.
	syncCases(t, s, 4*time.Hour, nil)
	addActions(t, s, 1, caseAction("a6", issue148, 28*time.Hour-time.Second, store.CaseByOwner),
		caseAction("a7", issue148, 28*time.Hour, store.CaseByOwner))
	wantCases(t, "closed", []string{"c1 closed owner", "c2 closed owner"},
		[]string{"a1 c2 pending", "a2 c1 pending", "a3 c2 pending", "a4 c2 pending", "a5 c1 pending", "a6 c1 pending"})

	bad := caseAction("a8", issue148, 5*time.Hour, "nobody")
	if n, err := s.AddCaseActions(t.Context(), []store.CaseAction{caseAction("a9", issue148, 5*time.Hour, store.CaseByOwner), bad}); err == nil || n != 0 {
		t.Errorf("AddCaseActions with an unknown By = %d, %v; want an error", n, err)
	}
	if n := storetest.Rows(t, "SELECT key FROM pilot_case_actions WHERE key IN ('a8', 'a9')"); len(n) != 0 {
		t.Errorf("a failed batch left %v", n)
	}
}

func TestCaseTextsAndRetention(t *testing.T) {
	s := storetest.New(t)
	c := newCase("c1", issue148, "ciRed")
	c.Cause, c.ExpiresAt = strings.Repeat("ü", 600), caseStart
	short := newCase("c2", store.CaseScope{IssueIID: 149}, "ciRed")
	short.Cause = "a\x00b\xffc"
	syncCases(t, s, 0, nil, c, short)
	long, kept := caseAction("a1", issue148, 0, store.CaseByOwner), caseAction("a2", issue148, 0, store.CaseByOwner)
	long.Hint, long.ExpiresAt = strings.Repeat("€", 2001), caseStart
	kept.Hint = strings.Repeat("€", 2000)
	addActions(t, s, 2, long, kept)
	got := storetest.Rows(t, `SELECT text FROM (SELECT key, cause AS text FROM pilot_cases
		UNION ALL SELECT key, hint FROM pilot_case_actions) t ORDER BY key`)
	want := [][]string{{kept.Hint}, {kept.Hint}, {strings.Repeat("ü", 500)}, {"ab\uFFFDc"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("stored texts %.40q, want %.40q", got, want)
	}

	if n, err := s.DeleteExpiredCases(t.Context(), caseStart.Add(time.Second)); err != nil || n != 2 {
		t.Errorf("DeleteExpiredCases = %d, %v; want 2", n, err)
	}
	wantCases(t, "retention", []string{"c2 open"}, []string{"a2 c1 pending"})
}

// The cases a new problem of caseProject is compared with, at caseStart.
func TestPastCases(t *testing.T) {
	s := storetest.New(t)
	const day = 24 * time.Hour
	since := caseStart.Add(-90 * day)
	iid := int64(0)
	// past stores a case that opened at age before caseStart and closed.
	past := func(p store.ProjectKey, name, kind, fingerprint string, age time.Duration, closed bool, actions ...store.CaseAction) {
		t.Helper()
		iid++
		c := newCase(name, store.CaseScope{MilestoneIID: 20, IssueIID: iid}, kind)
		c.Cause, c.Fingerprint, c.OpenedAt = name, fingerprint, caseStart.Add(-age)
		sync := func(at time.Time, open ...store.Case) {
			t.Helper()
			if err := s.SyncCases(t.Context(), store.CaseSet{Project: p, At: at, Open: open}); err != nil {
				t.Fatal(err)
			}
		}
		sync(c.OpenedAt, c)
		for i := range actions {
			actions[i].Project, actions[i].CaseScope = p, c.CaseScope
		}
		addActions(t, s, int64(len(actions)), actions...)
		if closed {
			sync(c.OpenedAt.Add(time.Hour))
		}
	}
	at := func(key string, after time.Duration, by store.CaseActor, action, hint string, res store.CaseResult) store.CaseAction {
		a := caseAction(key, store.CaseScope{}, after, by)
		a.Action, a.Hint, a.Result = action, hint, res
		return a
	}
	past(caseProject, "too old", "ciRed", "same", 90*day+time.Second, true)
	past(caseProject, "same, oldest", "ciRed", "same", 90*day, true)
	past(caseProject, "same, newer", "ciRed", "same", 60*day, true,
		at("late", -60*day+2*time.Minute, store.CaseByOwner, "instruct", "pin the clock", store.CaseWorked),
		at("early", -60*day+time.Minute, store.CaseByPilot, "retry", "", store.CaseFailed))
	past(caseProject, "other, older", "ciRed", "f2", 50*day, true)
	past(caseProject, "other, newer", "ciRed", "f3", 2*day, true)
	past(caseProject, "another kind", "stuck", "same", day, true)
	past(store.ProjectKey{Namespace: "agents", Name: "other"}, "another project", "ciRed", "same", day, true)
	past(store.ProjectKey{Namespace: "else", Name: caseProject.Name}, "another namespace", "ciRed", "same", day, true)
	past(caseProject, "still open", "ciRed", "same", day, false)

	want := []string{"same, newer", "same, oldest", "other, newer", "other, older"}
	for _, limit := range []int{5, 3, 1} {
		got, err := s.PastCases(t.Context(), caseProject, "ciRed", "same", since, limit)
		if err != nil {
			t.Fatal(err)
		}
		var causes []string
		for _, c := range got {
			causes = append(causes, c.Cause)
		}
		if w := want[:min(limit, len(want))]; fmt.Sprint(causes) != fmt.Sprint(w) {
			t.Errorf("limit %d: %q, want %q", limit, causes, w)
		}
		if w := []store.PastAction{{By: store.CaseByPilot, Action: "retry", Result: store.CaseFailed},
			{By: store.CaseByOwner, Action: "instruct", Hint: "pin the clock", Result: store.CaseWorked}}; got[0].Kind != "ciRed" || !slices.Equal(got[0].Actions, w) {
			t.Errorf("limit %d: %+v, want the actions %+v", limit, got[0], w)
		}
		if c := got[0]; c.CaseScope != (store.CaseScope{MilestoneIID: 20, IssueIID: 3}) || !c.ClosedAt.Equal(caseStart.Add(-60*day+time.Hour)) {
			t.Errorf("limit %d: scope and close time of %+v", limit, c)
		}
		if limit > 1 && len(got[1].Actions) != 0 {
			t.Errorf("a case without actions: %+v", got[1])
		}
	}
}

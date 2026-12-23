package store_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// insertFindings stores findings of agents/shop, unless they say otherwise,
// that expire tomorrow, unless they say otherwise.
func insertFindings(t *testing.T, owner *store.Store, findings []store.Finding) {
	t.Helper()
	for i := range findings {
		f := &findings[i]
		f.Key, f.Namespace, f.Task, f.Run, f.Round = fmt.Sprintf("f/%d", i), "agents", "t", 1, 1
		if f.Project == "" {
			f.Project = "shop"
		}
		if f.ExpiresAt.IsZero() {
			f.ExpiresAt = time.Now().Add(24 * time.Hour)
		}
	}
	if _, err := owner.InsertFindings(t.Context(), findings); err != nil {
		t.Fatal(err)
	}
}

var (
	findingsShop    = store.ProjectKey{Namespace: "agents", Name: "shop"}
	findingsBilling = store.ProjectKey{Namespace: "agents", Name: "billing"}
)

// TestFindingsInRange: counts by project, reviewer and severity, spellings of
// one title, milestones of two projects, and what does not count.
func TestFindingsInRange(t *testing.T) {
	owner := storetest.New(t)
	s := asReader(t, owner)
	day := time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)
	at := func(hour int) time.Time { return day.Add(time.Duration(hour) * time.Hour) }
	insertFindings(t, owner, []store.Finding{
		// The newest spelling is not the last one written.
		{At: at(5), MilestoneIID: 3, Reviewer: "bugbot", Severity: "major", Title: " Nil Deref  "},
		{At: at(0), MilestoneIID: 3, Reviewer: "bugbot", Severity: "major", Title: "NIL DEREF"},
		{At: at(2), MilestoneIID: 4, Reviewer: "bugbot", Severity: "blocker", Title: " nil deref "},
		{At: at(3), Reviewer: "security", Severity: "minor", Title: "Nil deref"},
		{Project: "billing", At: at(4), MilestoneIID: 3, Reviewer: "bugbot", Severity: "major", Title: "nil deref"},
		// Without a milestone, without a title, unknown severities.
		{At: at(6), Reviewer: "bugbot", Severity: "nit", Title: "Typo"},
		{At: at(6), MilestoneIID: 3, Reviewer: "bugbot", Severity: "minor", Title: "  "},
		{At: at(6), MilestoneIID: 3, Reviewer: "bugbot", Severity: "zeta"},
		{At: at(6), MilestoneIID: 3, Reviewer: "bugbot", Severity: "alpha"},
		// Not counted: before, at the end, expired, another project.
		{At: at(-1), MilestoneIID: 8, Reviewer: "bugbot", Severity: "major", Title: "Nil deref"},
		{At: at(24), MilestoneIID: 8, Reviewer: "bugbot", Severity: "major", Title: "Nil deref"},
		{At: at(1), MilestoneIID: 8, Reviewer: "bugbot", Severity: "major", Title: "Nil deref", ExpiresAt: time.Now().Add(-time.Hour)},
		{Project: "secret", At: at(1), MilestoneIID: 8, Reviewer: "bugbot", Severity: "major", Title: "Nil deref"},
	})

	check := func(name string, q store.CostQuery, counts []store.FindingCount, titles []store.FindingTitle) {
		t.Helper()
		q.From, q.To = day, at(24)
		got, err := s.FindingsInRange(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		if got.Counts == nil || !slices.Equal(got.Counts, counts) {
			t.Errorf("%s: counts =\n%+v\nwant\n%+v", name, got.Counts, counts)
		}
		if got.Titles == nil || !slices.Equal(got.Titles, titles) {
			t.Errorf("%s: titles =\n%+v\nwant\n%+v", name, got.Titles, titles)
		}
	}
	billingCount := store.FindingCount{Namespace: "agents", Project: "billing", Reviewer: "bugbot", Severity: "major", Count: 1}
	shop := func(reviewer, severity string, n int64) store.FindingCount {
		return store.FindingCount{Namespace: "agents", Project: "shop", Reviewer: reviewer, Severity: severity, Count: n}
	}
	// Kind and engine do not apply.
	check("both", store.CostQuery{Projects: []store.ProjectKey{findingsShop, findingsBilling}, Kind: "review", Engine: "cursor"},
		[]store.FindingCount{billingCount, shop("bugbot", "blocker", 1), shop("bugbot", "major", 2), shop("bugbot", "minor", 1),
			shop("bugbot", "nit", 1), shop("bugbot", "alpha", 1), shop("bugbot", "zeta", 1), shop("security", "minor", 1)},
		// Milestones 3 and 4 of shop and 3 of billing.
		[]store.FindingTitle{{Title: "Nil Deref", Count: 5, Milestones: 3}, {Title: "Typo", Count: 1}})
	check("billing", store.CostQuery{Projects: []store.ProjectKey{findingsBilling}},
		[]store.FindingCount{billingCount}, []store.FindingTitle{{Title: "nil deref", Count: 1, Milestones: 1}})
	check("no projects", store.CostQuery{}, nil, nil)
}

// TestFindingsTopTitles: 12 titles are cut to the 10 most frequent; ties, at
// the edge too, are by the compared title in byte order.
func TestFindingsTopTitles(t *testing.T) {
	owner := storetest.New(t)
	at := time.Now().Add(-time.Hour)
	var findings []store.Finding
	add := func(title string, n int) {
		for range n {
			findings = append(findings, store.Finding{At: at, Reviewer: "bugbot", Severity: "nit", Title: title})
		}
	}
	// Inserted against the order. "a-z" sorts before "aa" by bytes only.
	for _, title := range []string{"E", "d", "aa", "a-z"} {
		add(title, 1)
	}
	for i := range 8 {
		add(fmt.Sprintf("title %d", i), i/2+2)
	}
	insertFindings(t, owner, findings)
	got, err := owner.FindingsInRange(t.Context(), store.CostQuery{Projects: []store.ProjectKey{findingsShop},
		From: at.Add(-time.Hour), To: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, f := range got.Titles {
		titles = append(titles, fmt.Sprintf("%s %d", f.Title, f.Count))
	}
	if want := []string{"title 6 5", "title 7 5", "title 4 4", "title 5 4", "title 2 3", "title 3 3", "title 0 2", "title 1 2",
		"a-z 1", "aa 1"}; !slices.Equal(titles, want) {
		t.Errorf("titles = %q, want %q", titles, want)
	}
}

// TestFindingsInRangeUsesIndex: both statements read review_findings through
// its (namespace, project, at) index.
func TestFindingsInRangeUsesIndex(t *testing.T) {
	owner := storetest.New(t)
	sqls, args := store.FindingsQueries(store.CostQuery{Projects: []store.ProjectKey{findingsShop},
		From: time.Now().Add(-30 * 24 * time.Hour), To: time.Now()})
	if len(sqls) != 2 {
		t.Fatalf("%d statements, want 2", len(sqls))
	}
	for i, sql := range sqls {
		assertUsesIndex(t, owner.Pool(), sql, args[i], "review_findings_project_at_idx")
	}
}

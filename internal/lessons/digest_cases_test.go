package lessons

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

func TestLessonCaseText(t *testing.T) {
	g := store.LessonCaseGroup{Kind: "stuck", Count: 2}
	if got, want := caseItem(g).Text, "stuck → an owner handled 0 of 2"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	g.Cause, g.Remedies = "no\nprogress", []store.LessonCaseRemedy{{Action: "retry", Worked: 2}, {Action: "rebase", Worked: 1}}
	if got, want := caseItem(g).Text, "stuck: no progress → an owner handled 0 of 2; worked without a hint: retry 2×, rebase 1×"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	// One long hint has its 200 bytes; five are cut alike, and all stay.
	g.Cause = strings.Repeat("ü", 500)
	for i := range 5 {
		g.Hints = append(g.Hints, store.LessonCaseHint{Text: fmt.Sprint(i, strings.Repeat("x", 2000)), Used: 1})
		text := caseItem(g).Text
		if len(text) > maxCase || strings.Count(text, "(used 1×") != i+1 || !strings.Contains(text, fmt.Sprintf("“%dxxx", i)) || !strings.HasSuffix(text, "rebase 1×") {
			t.Errorf("%d hints: %d bytes: %s", i+1, len(text), text)
		}
		if i == 0 && !strings.Contains(text, "“0"+strings.Repeat("x", maxHint-1)+"…”") {
			t.Errorf("one hint is cut too short: %s", text)
		}
	}
}

func TestLessonBuildCapWithCases(t *testing.T) {
	f := &fakeSource{}
	for i := range 300 {
		f.rows = append(f.rows, problem(int64(i%4+1), i, "problem"))
		f.cases = append(f.cases, store.LessonCaseGroup{Kind: "ciRed", Cause: fmt.Sprint(i), Count: 1, Milestones: []int64{int64(i%4 + 1)},
			At:    now.Add(-time.Duration(i) * time.Hour),
			Hints: slices.Repeat([]store.LessonCaseHint{{Text: strings.Repeat("<", 2000), Used: 1}}, 5)})
	}
	d, err := Build(t.Context(), f, shop, now)
	if err != nil {
		t.Fatal(err)
	}
	if size := len(encode(t, d)); size > MaxBytes || len(d.Items) == 0 || len(d.Items) >= 600 {
		t.Fatalf("%d bytes with %d items", size, len(d.Items))
	}
	kinds := map[string]int{}
	for i, it := range d.Items {
		kinds[it.Kind]++
		if it.Ref != fmt.Sprintf("E%d", i+1) {
			t.Fatalf("item %d has ref %s", i, it.Ref)
		}
	}
	if kinds[store.LessonCase] == 0 || kinds[store.LessonProblem] == 0 {
		t.Errorf("kinds: %v", kinds)
	}
}

// TestLessonCasesFromStore: a hint repeated in 3 milestones is one item that
// carries a proposal; the same on loose issues only does not.
func TestLessonCasesFromStore(t *testing.T) {
	s := storetest.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	billing, loose := store.ProjectKey{Namespace: "agents", Name: "billing"}, store.ProjectKey{Namespace: "agents", Name: "loose"}
	add := func(p store.ProjectKey, cause, hint string, scopes ...store.CaseScope) {
		t.Helper()
		set := store.CaseSet{Project: p, At: now}
		var acts []store.CaseAction
		for i, sc := range scopes {
			key := fmt.Sprint(p.Name, i)
			set.Open = append(set.Open, store.Case{CaseScope: sc, Key: key, Kind: "ciRed", Cause: cause, Fingerprint: "f",
				OpenedAt: now.Add(-time.Duration(i+1) * time.Hour), ExpiresAt: now.Add(time.Hour)})
			acts = append(acts, store.CaseAction{CaseScope: sc, Key: key, Project: p, At: now, By: store.CaseByOwner, Action: "instruct",
				Hint: hint, Result: store.CaseWorked, ExpiresAt: now.Add(time.Hour)})
		}
		if err := s.SyncCases(t.Context(), set); err != nil {
			t.Fatal(err)
		}
		if n, err := s.AddCaseActions(t.Context(), acts); err != nil || n != int64(len(acts)) {
			t.Fatalf("%d actions, %v", n, err)
		}
	}
	add(shop, "CI is red: lint", "Run make lint", store.CaseScope{MilestoneIID: 1, IssueIID: 10},
		store.CaseScope{MilestoneIID: 2, IssueIID: 20}, store.CaseScope{MilestoneIID: 3, IssueIID: 30})
	add(billing, "secret", "secret", store.CaseScope{MilestoneIID: 1, IssueIID: 10})
	add(loose, "CI is red: lint", "Run make lint", store.CaseScope{Queue: true, IssueIID: 10},
		store.CaseScope{Queue: true, IssueIID: 20}, store.CaseScope{Queue: true, IssueIID: 30})

	d, err := Build(t.Context(), s, shop, now)
	if err != nil {
		t.Fatal(err)
	}
	want := Item{"E1", "case", "ciRed: CI is red: lint → an owner handled 3 of 3; hints: “Run make lint” (used 3×, 3× by an owner, worked 3×)",
		3, []int64{1, 2, 3}, []int64{10, 20, 30}, now.Add(-time.Hour)}
	if len(d.Items) != 1 || fmt.Sprint(d.Items[0]) != fmt.Sprint(want) {
		t.Errorf("items =\n%+v\nwant\n%+v", d.Items, want)
	}
	cite := []aiv1.LessonProposal{proposal(func(p *aiv1.LessonProposal) { p.Evidence = []string{"E1"} })}
	if valid, dropped := Check(cite, d, nil, false); len(valid) != 1 {
		t.Errorf("the item alone is not enough: %q", dropped)
	}

	if _, err := Build(t.Context(), s, loose, now); !errors.Is(err, ErrNotEnoughEvidence) {
		t.Errorf("only loose cases: %v", err)
	}
	groups, err := s.LessonCases(t.Context(), loose, now.Add(-Window))
	if err != nil || len(groups) != 1 {
		t.Fatalf("%+v, %v", groups, err)
	}
	it := caseItem(groups[0])
	it.Ref = "E1"
	if valid, dropped := Check(cite, &Digest{Items: []Item{it}}, nil, false); len(valid) != 0 || !strings.Contains(fmt.Sprint(dropped), "spans 0 milestones") {
		t.Errorf("only loose cases: %d valid, dropped %q", len(valid), dropped)
	}
}

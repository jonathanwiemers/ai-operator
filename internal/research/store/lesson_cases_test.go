package store_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// TestLessonCases: the groups with their counts, places, hints and remedies,
// and what stays out.
func TestLessonCases(t *testing.T) {
	s := storetest.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	since, exp := now.Add(-90*24*time.Hour), now.Add(time.Hour)
	at := func(h int) time.Time { return now.Add(time.Duration(h-100) * time.Hour) }
	billing := store.ProjectKey{Namespace: "agents", Name: "billing"}
	in := func(ms, issue int64) store.CaseScope {
		return store.CaseScope{MilestoneIID: ms, IssueIID: issue, Queue: ms == 0}
	}
	open := func(sc store.CaseScope, fp, cause string, opened time.Time) store.Case {
		return store.Case{CaseScope: sc, Key: fmt.Sprint(sc, fp), Kind: "ciRed", Cause: cause, Fingerprint: fp, OpenedAt: opened, ExpiresAt: exp}
	}
	gone := open(in(9, 91), "lint", "expired", at(9))
	gone.ExpiresAt = now.Add(-time.Hour)
	for p, cases := range map[store.ProjectKey][]store.Case{
		lessonShop: {
			open(in(3, 31), "lint", "CI of !3 is red", at(1)), open(in(1, 11), "lint", " CI of !1 is red ", at(4)),
			open(in(2, 21), "lint", "CI of !2 is red", at(3)), open(in(0, 5), "lint", "", at(5)), // the newest has no cause
			open(in(4, 0), "space", "no space left", at(2)),
			open(in(9, 90), "lint", "too old", since.Add(-time.Second)), gone,
		},
		billing: {open(in(8, 31), "lint", "secret", at(9))},
	} {
		if err := s.SyncCases(t.Context(), store.CaseSet{Project: p, At: now, Open: cases}); err != nil {
			t.Fatal(err)
		}
	}
	var acts []store.CaseAction
	act := func(p store.ProjectKey, sc store.CaseScope, h int, by store.CaseActor, action, hint string, result store.CaseResult) {
		acts = append(acts, store.CaseAction{CaseScope: sc, Key: fmt.Sprint(len(acts)), Project: p, At: at(h), By: by,
			Action: action, Hint: hint, Result: result, ExpiresAt: exp})
	}
	act(lessonShop, in(3, 31), 11, store.CaseByOwner, "instruct", "Run make lint", store.CaseWorked)
	act(lessonShop, in(2, 21), 12, store.CaseByOwner, "instruct", "run  make\nLINT ", store.CaseWorked)
	act(lessonShop, in(1, 11), 13, store.CaseByPilot, "instruct", "Run make lint", store.CaseFailed)
	act(lessonShop, in(1, 11), 14, store.CaseByPilot, "retry", "", store.CaseWorked)
	act(lessonShop, in(0, 5), 14, store.CaseByOperator, "retry", "", store.CaseWorked)
	act(lessonShop, in(0, 5), 14, store.CaseByOperator, "rebase", "", store.CaseWorked)
	act(lessonShop, in(0, 5), 15, store.CaseByOperator, "reReview", "", store.CaseFailed)
	for i := range 6 { // once each: the newest four have room
		act(lessonShop, in(3, 31), 20+i, store.CaseByOwner, "instruct", fmt.Sprintf("Try %d", i), store.CasePending)
	}
	act(billing, in(8, 31), 30, store.CaseByOwner, "instruct", "secret", store.CaseWorked)
	if n, err := s.AddCaseActions(t.Context(), acts); err != nil || n != int64(len(acts)) {
		t.Fatalf("%d actions, %v", n, err)
	}

	got, err := asReader(t, s).LessonCases(t.Context(), lessonShop, since)
	if err != nil {
		t.Fatal(err)
	}
	for i := range got {
		got[i].At = got[i].At.UTC()
	}
	once := func(i int) store.LessonCaseHint {
		return store.LessonCaseHint{Text: fmt.Sprintf("Try %d", i), Used: 1, Owner: 1}
	}
	want := []store.LessonCaseGroup{
		{Kind: "ciRed", Cause: "CI of !1 is red", Count: 4, Owner: 2, Milestones: []int64{1, 2, 3}, Issues: []int64{5, 11, 21, 31}, At: at(5),
			Hints:    []store.LessonCaseHint{{Text: "Run make lint", Used: 3, Owner: 2, Worked: 2}, once(5), once(4), once(3), once(2)},
			Remedies: []store.LessonCaseRemedy{{Action: "retry", Worked: 2}, {Action: "rebase", Worked: 1}}},
		{Kind: "ciRed", Cause: "no space left", Count: 1, Milestones: []int64{4}, Issues: []int64{}, At: at(2),
			Hints: []store.LessonCaseHint{}, Remedies: []store.LessonCaseRemedy{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("groups =\n%+v\nwant\n%+v", got, want)
	}
	sql, args := store.LessonCasesQuery(lessonShop, since)
	assertUsesIndex(t, s.Pool(), sql, args, "pilot_cases_kind_idx")
}

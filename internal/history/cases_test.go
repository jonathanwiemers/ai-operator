package history

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	clocktesting "k8s.io/utils/clock/testing"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// caseSet is the project's list at at with a red CI on each of issues.
func caseSet(at time.Time, issues ...int64) store.CaseSet {
	set := store.CaseSet{Project: orbitKey, At: at}
	for _, iid := range issues {
		set.Open = append(set.Open, store.Case{CaseScope: store.CaseScope{MilestoneIID: 20, IssueIID: iid},
			Key: fmt.Sprintf("case/%d/%d", iid, at.Unix()), Kind: "ciRed", Cause: "CI is red", FailedJobs: []string{"test"}, OpenedAt: now})
	}
	return set
}

func retryOf(key string, iid int64, at time.Time) store.CaseAction {
	return store.CaseAction{CaseScope: store.CaseScope{MilestoneIID: 20, IssueIID: iid}, Key: key, Project: orbitKey,
		At: at, By: store.CaseByOwner, Actor: "ada", Action: "retry"}
}

// queuedCases empties the case queue.
func queuedCases(r *Recorder) []caseOp {
	var ops []caseOp
	for len(r.cases) > 0 {
		ops = append(ops, <-r.cases)
	}
	return ops
}

func startedRecorder(t *testing.T, db Database) *Recorder {
	r := NewRecorder(db, time.Hour, clocktesting.NewFakeClock(now), testLogger(t))
	r.started.Store(true)
	return r
}

func TestRecordCasesNoop(t *testing.T) {
	(*Recorder)(nil).RecordCases(caseSet(now, 148))
	(*Recorder)(nil).RecordCaseAction(retryOf("a1", 148, now))
	r := NewRecorder(nil, time.Hour, clocktesting.NewFakeClock(now), testLogger(t))
	r.RecordCases(caseSet(now, 148))
	r.RecordCaseAction(retryOf("a1", 148, now))
	if len(r.cases) != 0 || len(r.lastCases) != 0 {
		t.Error("recorded before start")
	}
}

// A list is queued once until it changes, in one order with the actions, and
// expires the retention after its time.
func TestRecordCasesSkipsUnchanged(t *testing.T) {
	r := startedRecorder(t, nil)
	set := caseSet(now, 148)
	r.RecordCases(set)
	set.At = now.Add(time.Minute)
	r.RecordCases(set)
	r.RecordCaseAction(retryOf("a1", 148, time.Time{}))
	r.RecordCases(store.CaseSet{Project: orbitKey, At: now.Add(2 * time.Minute)})
	other := set
	other.Project.Name = "other"
	r.RecordCases(other)

	ops := queuedCases(r)
	if len(ops) != 4 || ops[0].set == nil || ops[1].action == nil || ops[2].set == nil || ops[3].set == nil {
		t.Fatalf("queued %+v, want list, action, empty list and the other project's list", ops)
	}
	if c := ops[0].set.Open[0]; !c.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Errorf("the case expires %v", c.ExpiresAt)
	}
	if a := ops[1].action; !a.At.Equal(now) || !a.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Errorf("an action without a time got %v, expiring %v", a.At, a.ExpiresAt)
	}
	merged := store.CaseSet{Project: orbitKey, At: now, Merged: []int64{148}}
	r.RecordCases(merged)
	r.RecordCases(merged)
	if ops := queuedCases(r); len(ops) != 1 {
		t.Errorf("a new merge queued %d lists, want 1", len(ops))
	}
	// A restarted operator knows no list.
	r = startedRecorder(t, nil)
	r.RecordCases(merged)
	if ops := queuedCases(r); len(ops) != 1 {
		t.Errorf("after a restart: %d lists, want 1", len(ops))
	}
}

// A full queue drops and counts; the dropped list goes with the next poll.
func TestRecordCasesDropsWhenFull(t *testing.T) {
	r := startedRecorder(t, nil)
	for range queueSize {
		r.RecordCaseAction(retryOf("a", 148, now))
	}
	r.RecordCaseAction(retryOf("a", 148, now))
	r.RecordCases(caseSet(now, 148))
	if n := r.droppedCases.Load(); n != 2 {
		t.Errorf("dropped %d, want 2", n)
	}
	queuedCases(r)
	r.RecordCases(caseSet(now, 148))
	if ops := queuedCases(r); len(ops) != 1 || ops[0].set == nil {
		t.Errorf("after the drop queued %+v, want the list", ops)
	}
}

func storedCases(t *testing.T) (cases, actions []string) {
	t.Helper()
	for _, row := range storetest.Rows(t, `SELECT issue_iid || CASE WHEN closed_at IS NULL THEN ' open' ELSE ' closed' END
		|| CASE WHEN reopened_at IS NULL THEN '' ELSE ' reopened' END || ' ' || handled_by FROM pilot_cases ORDER BY id`) {
		cases = append(cases, row[0])
	}
	for _, row := range storetest.Rows(t, `SELECT key || ' ' || result FROM pilot_case_actions ORDER BY key`) {
		actions = append(actions, row[0])
	}
	return cases, actions
}

// An action written before the list that closes its case is attached to it;
// the same problem within 24 hours reopens the case.
func TestRecorderWritesCasesInOrder(t *testing.T) {
	s := storetest.New(t)
	r := startedRecorder(t, readyDB{s})
	want := func(step string, cases, actions []string) {
		t.Helper()
		r.writeCases(t.Context(), queuedCases(r))
		gotCases, gotActions := storedCases(t)
		if !slices.Equal(gotCases, cases) || !slices.Equal(gotActions, actions) {
			t.Errorf("%s: cases %q, actions %q; want %q and %q", step, gotCases, gotActions, cases, actions)
		}
	}
	r.RecordCases(caseSet(now, 148, 149))
	r.RecordCaseAction(retryOf("a1", 148, now.Add(time.Minute)))
	r.RecordCases(caseSet(now.Add(2*time.Minute), 149))
	want("closed", []string{"148 closed owner", "149 open "}, []string{"a1 pending"})

	r.RecordCases(caseSet(now.Add(23*time.Hour), 148, 149))
	want("came back", []string{"148 open reopened owner", "149 open "}, []string{"a1 failed"})
}

// A list the database refused is sent again by the next poll.
func TestRecorderForgetsAFailedList(t *testing.T) {
	r := startedRecorder(t, readyDB{storetest.New(t)})
	r.RecordCases(caseSet(now, 148))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r.writeCases(ctx, queuedCases(r))
	r.RecordCases(caseSet(now, 148))
	if ops := queuedCases(r); len(ops) != 1 {
		t.Errorf("queued %d lists after the failed write, want 1", len(ops))
	}
}

// Start settles the actions of cases closed for a day and writes what is
// recorded.
func TestRecorderStartSettlesAndWritesCases(t *testing.T) {
	s := storetest.New(t)
	day := now.Add(-25 * time.Hour)
	if err := s.SyncCases(t.Context(), caseSet(day, 148)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddCaseActions(t.Context(), []store.CaseAction{retryOf("a1", 148, day)}); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncCases(t.Context(), caseSet(day)); err != nil {
		t.Fatal(err)
	}
	r := startedRecorder(t, readyDB{s})
	r.RecordCases(caseSet(now, 149))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- r.Start(ctx) }()
	var cases, actions []string
	for deadline := time.Now().Add(10 * time.Second); len(cases) < 2 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		cases, actions = storedCases(t)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("Start = %v", err)
	}
	if !slices.Equal(cases, []string{"148 closed owner", "149 open "}) || !slices.Equal(actions, []string{"a1 worked"}) {
		t.Errorf("cases %q, actions %q", cases, actions)
	}
}

// A later TriedUntil alone is no news, unless it covers an action no list
// covered yet, also one from before a restart.
func TestRecordCasesSettlesATryOnce(t *testing.T) {
	r := startedRecorder(t, nil)
	at := func(min int) time.Time { return now.Add(time.Duration(min) * time.Minute) }
	// poll records the list at min, idle as of two minutes before, and wants
	// n lists queued.
	poll := func(what string, min, n int) {
		t.Helper()
		set := caseSet(now, 148)
		set.At, set.Open[0].TriedUntil = at(min), at(min-2)
		r.RecordCases(set)
		if got := len(queuedCases(r)); got != n {
			t.Fatalf("%s: queued %d lists, want %d", what, got, n)
		}
	}
	poll("the first list", 0, 1)
	poll("nothing is known to be tried since", 1, 0)
	poll("what a restart may have hidden", 2, 1)
	poll("once", 3, 0)
	r.RecordCaseAction(retryOf("a1", 148, at(4)))
	r.RecordCaseAction(retryOf("b1", 149, at(4))) // no case of the list
	queuedCases(r)
	poll("within the margin", 5, 0)
	poll("the retry failed", 6, 1)
	poll("settled", 7, 0)
}

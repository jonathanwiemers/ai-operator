package history

import (
	"context"
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/clock"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// withFindings appends n findings of a review round to the status, as the
// runner does.
func withFindings(run int64, n int) func(*aiv1.AgentTask) {
	return func(t *aiv1.AgentTask) {
		fs := make([]aiv1.ReviewFinding, n)
		for i := range fs {
			fs[i] = aiv1.ReviewFinding{At: metav1.NewTime(now), Reviewer: "bugbot", Severity: "major", Blocking: true,
				Title: "Nil map write", File: "a.go", Line: int64(i + 1)}
		}
		aiv1.AppendReviewRound(&t.Status.Run, aiv1.ReviewRound{Run: run, Round: aiv1.LastReviewRound(&t.Status.Run, run) + 1}, fs)
	}
}

func all(muts ...func(*aiv1.AgentTask)) func(*aiv1.AgentTask) {
	return func(t *aiv1.AgentTask) {
		for _, mut := range muts {
			mut(t)
		}
	}
}

func findingKeys(fs []store.Finding) []string {
	var ks []string
	for _, f := range fs {
		ks = append(ks, f.Key)
	}
	return ks
}

func TestFindings(t *testing.T) {
	bump := func(t *aiv1.AgentTask) { t.Status.Run.RunCount++ }
	one, two := withFindings(2, 2), all(withFindings(2, 2), withFindings(2, 1))
	for _, tc := range []struct {
		name     string
		old, cur *aiv1.AgentTask
		want     []string
	}{
		{"no old task, two rounds", nil, task("1", two), []string{"finding/u1/2/1/0", "finding/u1/2/1/1", "finding/u1/2/2/0"}},
		{"new round", task("1", one), task("2", two), []string{"finding/u1/2/2/0"}},
		{"clean round", task("1", one), task("2", all(one, withFindings(2, 0), withFindings(2, 1))), []string{"finding/u1/2/3/0"}},
		{"unchanged", task("1", two), task("2", two), nil},
		{"a later run without a review", task("1", two), task("2", all(two, bump)), nil},
		{"a later run with a review", task("1", two), task("2", all(two, bump, withFindings(3, 1))), []string{"finding/u1/3/1/0"}},
		// Round 1 is cut to 10 of its 30 findings: no key moves.
		{"cut round", task("1", withFindings(2, 30)), task("2", all(withFindings(2, 30), withFindings(2, 40))),
			findingKeys(findings(nil, task("2", all(withFindings(2, 30), withFindings(2, 40)))))[10:]},
		{"none", nil, task("1", nil), nil},
	} {
		if got := findingKeys(findings(tc.old, tc.cur)); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}

	cur := task("1", all(func(t *aiv1.AgentTask) { t.Status.Run.MergeRequestIID = 702 }, one))
	want := store.Finding{Key: "finding/u1/2/1/1", At: now, Namespace: "agents", Project: "orbit", MilestoneIID: 20,
		IssueIID: 148, MergeRequestIID: 702, Task: "orbit-148", Run: 2, Round: 1, Reviewer: "bugbot", Severity: "major",
		Blocking: true, Title: "Nil map write", File: "a.go", Line: 2}
	if got := findings(nil, cur)[1]; got != want {
		t.Errorf("finding %+v, want %+v", got, want)
	}
}

// The recorder writes the findings of the existing tasks at its start and
// those recorded later.
func TestRecorderWritesFindings(t *testing.T) {
	s := storetest.New(t)
	old := task("1", withFindings(2, 2))
	cur := task("2", all(withFindings(2, 2), withFindings(2, 1)))
	r := NewRecorder(readyDB{s}, time.Hour, clock.RealClock{}, testLogger(t))
	r.existingFindings = func(context.Context) ([]store.Finding, error) { return findings(nil, old), nil }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- r.Start(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Start = %v", err)
		}
	}()
	// take waits for want rows by deleting them once they expire, an hour
	// after the findings' time and not earlier.
	take := func(want int64) {
		t.Helper()
		if n, err := s.DeleteExpiredFindings(t.Context(), now.Add(time.Hour)); err != nil || n != 0 {
			t.Fatalf("%d findings expired too early (%v)", n, err)
		}
		var got int64
		for deadline := time.Now().Add(10 * time.Second); got < want && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			n, err := s.DeleteExpiredFindings(t.Context(), now.Add(time.Hour+time.Second))
			if err != nil {
				t.Fatal(err)
			}
			got += n
		}
		if got != want {
			t.Fatalf("%d findings written, want %d", got, want)
		}
	}
	take(2)
	for _, f := range findings(old, cur) {
		r.RecordFinding(f)
	}
	take(1)
}

func TestRecordFindingDropsWhenNotStartedOrFull(t *testing.T) {
	(*Recorder)(nil).RecordFinding(store.Finding{})
	r := NewRecorder(nil, time.Hour, clock.RealClock{}, testLogger(t))
	r.RecordFinding(store.Finding{Key: "a"})
	if len(r.findings) != 0 {
		t.Fatal("recorded before start")
	}
	r.started.Store(true)
	for range queueSize + 5 {
		r.RecordFinding(store.Finding{Key: "a"})
	}
	if n := r.droppedFinds.Load(); n != 5 {
		t.Errorf("dropped %d findings, want 5", n)
	}
	if f := <-r.findings; f.At.IsZero() || !f.ExpiresAt.Equal(f.At.Add(time.Hour)) {
		t.Errorf("a finding without a time got %v, expiring %v", f.At, f.ExpiresAt)
	}
}

func TestStoreCallCarriesVersions(t *testing.T) {
	c := StoreCall(aiv1.AgentCall{PromptVersion: "0123456789ab", GuideVersion: "ba9876543210"})
	if c.PromptVersion != "0123456789ab" || c.GuideVersion != "ba9876543210" {
		t.Errorf("versions %q and %q", c.PromptVersion, c.GuideVersion)
	}
}

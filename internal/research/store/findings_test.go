package store_test

import (
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

func TestReviewFindings(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	full := store.Finding{Key: "finding/u1/2/1/0", At: at, Namespace: "agents", Project: "orbit", MilestoneIID: 20,
		IssueIID: 148, MergeRequestIID: 702, Task: "orbit-148", Run: 2, Round: 1, Reviewer: "bugbot", Severity: "major",
		Blocking: true, Title: "Nil map write", File: "a/b.go", Line: 12, ExpiresAt: at.Add(24 * time.Hour)}
	bare := store.Finding{Key: "finding/u2/1/1/0", At: at, Namespace: "agents", Project: "orbit", Task: "orbit-x",
		Run: 1, Round: 1, ExpiresAt: at.Add(-time.Hour)}
	for i, want := range []int64{2, 0} {
		if n, err := s.InsertFindings(ctx, []store.Finding{full, bare}); err != nil || n != want {
			t.Fatalf("InsertFindings %d = %d, %v; want %d", i, n, err, want)
		}
	}
	if n, err := s.InsertFindings(ctx, nil); err != nil || n != 0 {
		t.Errorf("InsertFindings(nil) = %d, %v", n, err)
	}
	if n := count(t, s.Pool(), "review_findings"); n != 2 {
		t.Fatalf("%d rows, want one per finding", n)
	}

	var got store.Finding
	if err := s.Pool().QueryRow(ctx, `SELECT key, at, namespace, project, milestone_iid, issue_iid, mr_iid, task, run, round,
			reviewer, severity, blocking, title, file, line, expires_at FROM review_findings WHERE key = $1`, full.Key).
		Scan(&got.Key, &got.At, &got.Namespace, &got.Project, &got.MilestoneIID, &got.IssueIID, &got.MergeRequestIID,
			&got.Task, &got.Run, &got.Round, &got.Reviewer, &got.Severity, &got.Blocking, &got.Title, &got.File,
			&got.Line, &got.ExpiresAt); err != nil {
		t.Fatal(err)
	}
	got.At, got.ExpiresAt = got.At.UTC(), got.ExpiresAt.UTC()
	if got != full {
		t.Errorf("stored %+v, want %+v", got, full)
	}
	var nulls int
	if err := s.Pool().QueryRow(ctx, `SELECT num_nulls(milestone_iid, issue_iid, mr_iid) FROM review_findings
		WHERE key = $1`, bare.Key).Scan(&nulls); err != nil || nulls != 3 {
		t.Errorf("finding without IIDs: %d NULL IIDs, %v; want 3", nulls, err)
	}

	// One bad row fails the whole batch.
	bad, good := full, full
	bad.Key, bad.Title, good.Key = "finding/u3/1/1/1", "a\x00b", "finding/u3/1/1/0"
	if _, err := s.InsertFindings(ctx, []store.Finding{good, bad}); err == nil {
		t.Error("InsertFindings with a NUL byte succeeded, want an error")
	}

	if n, err := s.DeleteExpiredFindings(ctx, at); err != nil || n != 1 {
		t.Errorf("DeleteExpiredFindings = %d, %v; want 1", n, err)
	}
	var left string
	if err := s.Pool().QueryRow(ctx, "SELECT string_agg(key, ',') FROM review_findings").Scan(&left); err != nil || left != full.Key {
		t.Errorf("left %q, %v; want only %s", left, err, full.Key)
	}
}

// The versions are stored as given, empty as NULL, and read back through the
// spend read path of a run's calls.
func TestCallVersions(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	mk := func(seq int64, model, prompt, guide string) store.Call {
		return store.Call{Key: model, At: at, Namespace: "agents", Project: "p", Task: "t", Run: 1, Seq: seq, Kind: "implement",
			Model: model, PromptVersion: prompt, GuideVersion: guide, CostSource: "unknown", ExpiresAt: at.Add(24 * time.Hour)}
	}
	if _, err := s.InsertCalls(ctx, []store.Call{mk(1, "with", "0123456789ab", "ba9876543210"), mk(2, "without", "", "")}); err != nil {
		t.Fatal(err)
	}
	var nulls int
	if err := s.Pool().QueryRow(ctx, "SELECT num_nulls(prompt_version, guide_version) FROM agent_calls WHERE key = 'without'").
		Scan(&nulls); err != nil || nulls != 2 {
		t.Errorf("call without versions: %d NULL columns, %v; want 2", nulls, err)
	}
	sp, err := s.Spend(ctx, store.SpendScope{Namespace: "agents", Project: "p", Task: "t", Run: 1})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]string{}
	for _, c := range sp.Children {
		if c.Call != nil {
			got[c.Call.Model] = [2]string{c.Call.PromptVersion, c.Call.GuideVersion}
		}
	}
	if len(got) != 2 || got["with"] != [2]string{"0123456789ab", "ba9876543210"} || got["without"] != [2]string{} {
		t.Errorf("versions read back: %v", got)
	}
}

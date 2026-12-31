package v1alpha1

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// The largest texts and lists the runner writes pass the schema: a bound that
// is lower there would fail the whole status patch. A milestone of 40 issues
// with the largest briefs stays below half of etcd's 1.5 MiB, also when each
// character takes four bytes.
func TestLargestRunFactsFitTheTasksStatus(t *testing.T) {
	text := func(n int) string { return strings.Repeat("😀", n) }
	brief := &IssueBrief{Goal: text(MaxBriefGoal), AcceptanceLeftOut: math.MaxInt32}
	for range MaxBriefAcceptance {
		brief.Acceptance = append(brief.Acceptance, text(MaxBriefPoint))
	}
	st := AgentTaskStatus{Run: RunStatus{Brief: brief, Change: &MergeRequestChange{Why: text(MaxChangeWhy), What: text(MaxChangeWhat)}}}
	for i := range int32(MaxReviewRounds) {
		AppendReviewRound(&st.Run, ReviewRound{Run: 1, Round: i + 1, At: metav1.Now(), Reviewers: 2}, nil)
	}
	for i := range int64(40) {
		st.Plan = append(st.Plan, PlannedIssue{Key: "k", IID: i + 1, Brief: brief})
	}
	obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&st)
	if err != nil {
		t.Fatal(err)
	}
	stored, errs := loadCRD(t, "agenttasks").admit(map[string]any{
		"spec": map[string]any{"projectRef": "shop", "type": "Spec"}, "status": obj})
	if len(errs) > 0 {
		t.Fatalf("refused: %.600s", errs)
	}
	b, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 3<<18 {
		t.Errorf("the task has %d bytes, want at most half of etcd's 1.5 MiB", len(b))
	}
	t.Logf("%d bytes", len(b))
}

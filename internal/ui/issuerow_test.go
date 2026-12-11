package ui

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

func TestIssueRowMergedAt(t *testing.T) {
	at := time.Date(2026, 12, 10, 9, 30, 0, 0, time.UTC)
	mt := metav1.NewTime(at)
	st := lanesSpec(
		aiv1.AutopilotItem{IID: 1, State: aiv1.AutopilotItemMerged, MergedAt: &mt},
		aiv1.AutopilotItem{IID: 2, State: aiv1.AutopilotItemSkipped, MergedAt: &mt},
		aiv1.AutopilotItem{IID: 3, State: aiv1.AutopilotItemMerged},
		aiv1.AutopilotItem{IID: 4, State: aiv1.AutopilotItemPending})
	rows := issueRows(&aiv1.AgentProjectSpec{}, &st, nil, at.Add(time.Hour))
	got := map[int64]*time.Time{}
	for _, r := range rows {
		got[r.IID] = r.MergedAt
	}
	if g := got[1]; g == nil || !g.Equal(at) {
		t.Errorf("merged item: MergedAt = %v, want %v", g, at)
	}
	for _, iid := range []int64{2, 3, 4} {
		if got[iid] != nil {
			t.Errorf("issue %d: MergedAt = %v, want none", iid, got[iid])
		}
	}
	bare := lanesSpec()
	bare.Status.Autopilot = nil
	for _, r := range issueRows(&aiv1.AgentProjectSpec{}, &bare, nil, at) {
		if r.MergedAt != nil {
			t.Errorf("no autopilot: issue %d has MergedAt", r.IID)
		}
	}
}

func TestStoredMilestoneViewMergedAt(t *testing.T) {
	at := time.Date(2026, 12, 10, 9, 30, 0, 0, time.UTC)
	d := store.MilestoneDetail{Issues: []store.IssueFigures{
		{IID: 1, State: "merged", MergedAt: &at},
		{IID: 2, State: "skipped", MergedAt: &at},
		{IID: 3, State: "merged"},
	}}
	v := storedMilestoneView(&aiv1.AgentProject{}, d)
	if g := v.Issues[0].MergedAt; g == nil || !g.Equal(at) {
		t.Errorf("merged: MergedAt = %v, want %v", g, at)
	}
	for _, i := range []int{1, 2} {
		if v.Issues[i].MergedAt != nil {
			t.Errorf("issue %d: MergedAt = %v, want none", v.Issues[i].IID, v.Issues[i].MergedAt)
		}
	}
}

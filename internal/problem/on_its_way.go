package problem

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// FixedAt is since when the cause of the hold of st's issue iid is fixed and
// only a pipeline has to end (ItemHold.OnItsWaySince), nil while it is not.
func FixedAt(st *aiv1.AgentTask, iid int64) *metav1.Time {
	if st == nil || st.Status.Autopilot == nil || iid == 0 {
		return nil
	}
	for _, it := range st.Status.Autopilot.Items {
		if it.IID == iid && it.State == aiv1.AutopilotItemActive && it.Hold != nil {
			return it.Hold.OnItsWaySince
		}
	}
	return nil
}

// OnItsWay reports whether the held issue iid of st is fixed and needs nobody:
// it merges by itself once its pipeline is green. Not once it was handed over
// because that pipeline did not move. The operator and the Desk both ask here.
func OnItsWay(st *aiv1.AgentTask, iid int64) bool {
	at := FixedAt(st, iid)
	if at == nil {
		return false
	}
	for _, e := range st.Status.Problems {
		if e.IssueIID == iid && e.HandedOverFor == aiv1.HandOverNoProgress && e.HandedOverAt != nil && !e.HandedOverAt.Before(at) {
			return false
		}
	}
	return true
}

package problem

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestOnItsWay(t *testing.T) {
	at := func(min int) *metav1.Time {
		return &metav1.Time{Time: time.Date(2027, 1, 1, 13, min, 0, 0, time.UTC)}
	}
	for name, tc := range map[string]struct {
		iid     int64
		hold    *aiv1.ItemHold
		problem aiv1.ProblemStatus
		want    bool
	}{
		"fixed":                         {iid: 1, hold: &aiv1.ItemHold{OnItsWaySince: at(5)}, want: true},
		"held, not fixed":               {iid: 1, hold: &aiv1.ItemHold{}},
		"not held":                      {iid: 1},
		"another issue":                 {iid: 2, hold: &aiv1.ItemHold{OnItsWaySince: at(5)}},
		"the milestone":                 {iid: 0, hold: &aiv1.ItemHold{OnItsWaySince: at(5)}},
		"handed over before the fix":    {iid: 1, hold: &aiv1.ItemHold{OnItsWaySince: at(5)}, problem: aiv1.ProblemStatus{IssueIID: 1, HandedOverFor: aiv1.HandOverNoProgress, HandedOverAt: at(4)}, want: true},
		"its pipeline did not move":     {iid: 1, hold: &aiv1.ItemHold{OnItsWaySince: at(5)}, problem: aiv1.ProblemStatus{IssueIID: 1, HandedOverFor: aiv1.HandOverNoProgress, HandedOverAt: at(6)}},
		"handed over for another thing": {iid: 1, hold: &aiv1.ItemHold{OnItsWaySince: at(5)}, problem: aiv1.ProblemStatus{IssueIID: 1, HandedOverFor: aiv1.HandOverOwnersChoice, HandedOverAt: at(6)}, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			st := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Problems: []aiv1.ProblemStatus{tc.problem},
				Autopilot: &aiv1.AutopilotStatus{Items: []aiv1.AutopilotItem{{IID: 1, State: aiv1.AutopilotItemActive, Hold: tc.hold}}}}}
			if got := OnItsWay(st, tc.iid); got != tc.want {
				t.Fatalf("OnItsWay = %t, want %t", got, tc.want)
			}
		})
	}
	if OnItsWay(nil, 1) || OnItsWay(&aiv1.AgentTask{}, 1) {
		t.Fatal("no milestone, no autopilot")
	}
}

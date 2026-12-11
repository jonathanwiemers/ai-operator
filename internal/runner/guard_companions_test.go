package runner

import (
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// TestGuardCompanions: the spec's companions, then each recorded run
// companion no longer in the spec, without autoMerge.
func TestGuardCompanions(t *testing.T) {
	if got := guardCompanions(nil); got != nil {
		t.Fatalf("nil task: %+v", got)
	}
	task := &aiv1.AgentTask{}
	task.Spec.Companions = []aiv1.CompanionSpec{{Project: "g/a", AutoMerge: true}, {Project: "g/b"}}
	task.Status.Run.Companions = []aiv1.CompanionRun{{Project: "G/A"}, {Project: "g/c"}}
	got := guardCompanions(task)
	want := []aiv1.CompanionSpec{{Project: "g/a", AutoMerge: true}, {Project: "g/b"}, {Project: "g/c"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i].Project != want[i].Project || got[i].AutoMerge != want[i].AutoMerge {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
}

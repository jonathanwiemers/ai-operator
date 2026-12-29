package problem

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestPilotCommandWaitsUntilItsOwnStepApplied(t *testing.T) {
	st := &aiv1.AgentTask{}
	if PilotCommandWaits(nil) || PilotCommandWaits(st) {
		t.Fatal("no command, nothing waits")
	}
	waits := func(tool string, seq int64) bool {
		st.Status.Pilot = &aiv1.PilotStatus{Commands: []aiv1.PilotCommand{{Seq: seq, Action: aiv1.PilotAction{Tool: tool}}}}
		return PilotCommandWaits(st)
	}
	st.Status.Autopilot = &aiv1.AutopilotStatus{LastPilotCommand: 4}
	st.Status.Revisits = &aiv1.RevisitStatus{LastPilotCommand: 2}
	if waits("resume", 4) || !waits("resume", 5) || waits("revisit", 2) || !waits("revisit", 3) {
		t.Fatal("a revisit waits for the revisits, any other command for the autopilot")
	}
}

func TestWithinRebaseEnds(t *testing.T) {
	now := time.Now()
	at := func(ago time.Duration) *metav1.Time { m := metav1.NewTime(now.Add(-ago)); return &m }
	if WithinRebase(nil, now) || !WithinRebase(at(time.Minute), now) || WithinRebase(at(RebaseGrace), now) {
		t.Fatal("a rebase counts for the grace only")
	}
}

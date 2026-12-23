package problem

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestFingerprint(t *testing.T) {
	const cause = "the run failed: push of 1a2b3c4d5e to #148 rejected"
	base := Fingerprint("runFailed", []string{"test", "lint"}, cause)
	if len(base) != 12 {
		t.Errorf("Fingerprint = %q, want 12 characters", base)
	}
	for _, tc := range []struct {
		name  string
		kind  string
		jobs  []string
		cause string
		same  bool
	}{
		{"other SHA and issue", "runFailed", []string{"test", "lint"}, "the run failed: push of 9f8e7d6c5b4a39281706f5e4d3c2b1a098765432 to #7 rejected", true},
		{"jobs in another order", "runFailed", []string{"lint", "test"}, cause, true},
		{"case and spacing", "runFailed", []string{"test", "lint"}, " The run FAILED:\n push of 1A2B3C4D5E  to #148 rejected", true},
		{"other kind", "ciRed", []string{"test", "lint"}, cause, false},
		{"other jobs", "runFailed", []string{"test"}, cause, false},
		{"jobs do not run together", "runFailed", []string{"test lint"}, cause, false},
		{"other cause", "runFailed", []string{"test", "lint"}, "the run failed: no space left", false},
	} {
		if got := Fingerprint(tc.kind, tc.jobs, tc.cause); (got == base) != tc.same {
			t.Errorf("%s: %s, base %s, want same %v", tc.name, got, base, tc.same)
		}
	}
	for _, tc := range [][2]string{
		{"see https://gitlab.example/g/p/-/jobs/1 now", "see http://other.example/x?y=z#note_9 now"},
		{"see (https://a.example/b) now", "see (https://c.example/d/e) now"},
		{"unknown field \"spec.a\" in `x.yaml`", "unknown field \"b\" in `y z.yaml`"},
		{"resets 2026-11-21 16:00 UTC after 1.5 h", "resets 2026-12-01 09:30 UTC after 12 h"},
	} {
		if a, b := Fingerprint("k", nil, tc[0]), Fingerprint("k", nil, tc[1]); a != b {
			t.Errorf("%q and %q differ", tc[0], tc[1])
		}
	}
}

func TestKind(t *testing.T) {
	spec := func(ap aiv1.AutopilotStatus) *aiv1.AgentTask {
		return &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Autopilot: &ap}}
	}
	held := func(iid int64, kind aiv1.PauseKind) aiv1.AutopilotItem {
		return aiv1.AutopilotItem{IID: iid, State: aiv1.AutopilotItemActive, Hold: &aiv1.ItemHold{Kind: kind}}
	}
	stalled := []metav1.Condition{{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue}}
	asks := aiv1.RunStatus{LastResult: aiv1.RunResultNeedsInput}
	all := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Blocked: &aiv1.BlockedStatus{}, Conditions: stalled, Run: asks}}
	merged := held(5, aiv1.PauseCIRed)
	merged.State = aiv1.AutopilotItemMerged
	for _, tc := range []struct {
		name     string
		st, task *aiv1.AgentTask
		iid      int64
		want     string
	}{
		{"hold before the pause and the task", spec(aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseStuck,
			PausedFor: 5, Items: []aiv1.AutopilotItem{held(4, aiv1.PauseFindings), held(5, aiv1.PauseCIRed)}}), all, 5, "ciRed"},
		{"pause for the issue", spec(aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseRunFailed, PausedFor: 5}), all, 5, "runFailed"},
		{"pause for another issue", spec(aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseRunFailed, PausedFor: 6}), all, 5, "blocked"},
		{"pause that ended", spec(aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, PauseKind: aiv1.PauseBudget}), nil, 0, "stuck"},
		{"hold of a merged item", spec(aiv1.AutopilotStatus{Items: []aiv1.AutopilotItem{merged}}), nil, 5, "stuck"},
		{"milestone's pause", spec(aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseBudget}), nil, 0, "budget"},
		{"pause of an older release", spec(aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused}), nil, 0, "stuck"},
		{"blocked first", nil, all, 5, "blocked"},
		{"stalled", nil, &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Conditions: stalled, Run: asks}}, 5, "stalled"},
		{"needs input by result", nil, &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Run: asks}}, 5, "needsInput"},
		{"needs input by cause", nil, &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{
			Run: aiv1.RunStatus{NeedsInputCause: aiv1.NeedsInputCIRed}}}, 5, "needsInput"},
		{"nothing known", &aiv1.AgentTask{}, &aiv1.AgentTask{}, 5, "stuck"},
		{"the milestone has no task", nil, all, 0, "stuck"},
	} {
		if got := Kind(tc.st, tc.task, tc.iid); got != tc.want {
			t.Errorf("%s: Kind = %q, want %q", tc.name, got, tc.want)
		}
	}
}

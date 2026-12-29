package controller

import (
	"fmt"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

func TestTryEnded(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *metav1.Time { return &metav1.Time{Time: now.Add(-d)} }
	const infra = "g/infra"
	companion := func(ci *aiv1.CompanionCI) func(*aiv1.AgentTask, *aiv1.AgentTask) {
		return func(_, task *aiv1.AgentTask) {
			task.Status.Run.Companions = []aiv1.CompanionRun{{Project: infra, PushedSHA: "c1"}}
			if ci != nil {
				task.Status.CI.Companions = []aiv1.CompanionCI{*ci}
			}
		}
	}
	rebased := func(at *metav1.Time) func(*aiv1.AgentTask, *aiv1.AgentTask) {
		return func(st, _ *aiv1.AgentTask) {
			st.Status.Autopilot.Items[0].RebasedFrom, st.Status.Autopilot.Items[0].RebasedAt = "h1", at
		}
	}
	companionRebased := func(at *metav1.Time) func(*aiv1.AgentTask, *aiv1.AgentTask) {
		return func(st, task *aiv1.AgentTask) {
			companion(&aiv1.CompanionCI{Project: infra, SHA: "c1", State: aiv1.CIStateSuccess})(st, task)
			task.Spec.Source.CompanionRebase = &aiv1.CompanionRebase{Project: infra, From: "c1", At: at}
		}
	}
	ci := func(state aiv1.CIState) func(*aiv1.AgentTask, *aiv1.AgentTask) {
		return func(_, task *aiv1.AgentTask) { task.Status.CI.State = state }
	}
	commands := func(tool string, seq int64) func(*aiv1.AgentTask, *aiv1.AgentTask) {
		return func(st, _ *aiv1.AgentTask) {
			st.Status.Pilot = &aiv1.PilotStatus{Commands: []aiv1.PilotCommand{{Seq: seq, Action: aiv1.PilotAction{Tool: tool}}}}
			st.Status.Autopilot.LastPilotCommand = 4
			st.Status.Revisits = &aiv1.RevisitStatus{LastPilotCommand: 2}
		}
	}
	for _, tc := range []struct {
		name string
		iid  int64
		edit func(st, task *aiv1.AgentTask)
		want bool
	}{
		{"red and idle", 1, nil, true},
		{"a run is pending", 1, func(_, task *aiv1.AgentTask) { task.Spec.RunRequest++ }, false},
		{"the pipeline runs", 1, ci(aiv1.CIStateRunning), false},
		{"no pipeline ran", 1, ci(aiv1.CIStateNone), true},
		{"nothing pushed", 1, func(_, task *aiv1.AgentTask) { task.Status.Run.PushedSHA, task.Status.CI = "", nil }, true},
		{"the new head is not followed yet", 1, func(_, task *aiv1.AgentTask) { task.Status.Run.PushedSHA = "h2" }, false},
		{"a failed run's head is not followed", 1, func(_, task *aiv1.AgentTask) {
			task.Status.Run.PushedSHA, task.Status.Run.LastResult = "h2", aiv1.RunResultFailed
		}, true},
		{"the companion's pipeline runs", 1, companion(&aiv1.CompanionCI{Project: infra, SHA: "c1", State: aiv1.CIStateRunning}), true},
		{"green, the companion's pipeline runs", 1, func(st, task *aiv1.AgentTask) {
			companion(&aiv1.CompanionCI{Project: infra, SHA: "c1", State: aiv1.CIStateRunning})(st, task)
			task.Status.CI.State = aiv1.CIStateSuccess
		}, false},
		{"the companion's head is not followed yet", 1, companion(nil), false},
		{"a rebase runs", 1, rebased(ago(time.Minute)), false},
		{"a rebase did not help", 1, rebased(ago(problem.RebaseGrace)), true},
		{"the companion's rebase runs", 1, companionRebased(ago(time.Minute)), false},
		{"the companion's rebase did not help", 1, companionRebased(ago(problem.RebaseGrace)), true},
		{"another issue's rebase", 2, rebased(ago(time.Minute)), true},
		{"milestone", 0, nil, true},
		{"milestone, a run of an issue", 0, func(_, task *aiv1.AgentTask) { task.Spec.RunRequest++ }, true},
		{"milestone, a command waits", 0, commands("resume", 5), false},
		{"milestone, the command is applied", 0, commands("resume", 4), true},
		{"milestone, a revisit waits", 0, commands("revisit", 4), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, task := &aiv1.AgentTask{}, &aiv1.AgentTask{}
			st.Status.Autopilot = &aiv1.AutopilotStatus{Items: []aiv1.AutopilotItem{{IID: 1, State: aiv1.AutopilotItemActive}}}
			task.Spec.RunRequest, task.Status.Run.ObservedRunRequest = 3, 3
			task.Status.Run.PushedSHA, task.Status.Run.LastResult = "h1", aiv1.RunResultSucceeded
			task.Status.CI = &aiv1.CIStatus{SHA: "h1", State: aiv1.CIStateFailed}
			if tc.edit != nil {
				tc.edit(st, task)
			}
			if tc.iid == 2 {
				task = nil
			}
			if got := tryEnded(aiv1.AgentProjectSpec{}, st, task, tc.iid, now); got != tc.want {
				t.Fatalf("ended %v, want %v", got, tc.want)
			}
		})
	}
	task := &aiv1.AgentTask{}
	task.Status.Run.PushedSHA, task.Status.Run.LastResult = "h1", aiv1.RunResultSucceeded
	if tryEnded(aiv1.AgentProjectSpec{}, nil, task, 1, now) || !tryEnded(aiv1.AgentProjectSpec{CI: aiv1.CISpec{Disabled: true}}, nil, task, 1, now) {
		t.Fatal("without CI no pipeline is waited for, on no queue either")
	}
}

// pilotRetryFails has the pilot retry the held #1, whose run ends red again,
// and an owner retry it then, whose run is merged. check runs after each step.
func pilotRetryFails(e *projectEnv, check func(step string)) {
	e.reconcile()
	e.redRun(1, "sha-1")
	e.reconcile()
	e.wantHeld("#1", 1, aiv1.PauseCIRed)
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.reconcile()
	e.after(10 * time.Minute)
	e.reconcile()
	check("the run is going")
	e.redRun(1, "sha-1b")
	e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.CI.State = aiv1.CIStateRunning })
	e.gl.SetLabels(1, "ai-generated", "agent::review")
	e.reconcile()
	check("the pipeline is going")
	e.redRun(1, "sha-1b")
	e.reconcile()
	e.wantHeld("#1 again", 1, aiv1.PauseCIRed)
	check("red again")
	e.gl.AddNote(1, alice, "/agent")
	e.reconcile()
	check("the owner retries")
	e.finishRun(1, "sha-1c", nil)
	e.untilMerged()
	check("merged")
}

// The list of a poll says until when the tries on a case failed: not while
// one goes on, and never one of the last two polls.
func TestCasesSayWhatWasTriedInVain(t *testing.T) {
	e := ownedParallelEnv(t, 2)
	set, acts := recordCases(e), recordActions(e)
	want := map[string]bool{"red again": true}
	pilotRetryFails(e, func(step string) {
		if step == "merged" {
			wantCases(t, step, set, "")
			return
		}
		wantCases(t, step, set, "3/1 ciRed")
		until := set.Open[0].TriedUntil
		if got := !until.IsZero(); got != want[step] {
			t.Fatalf("%s: tried until %v, want one: %v", step, until, want[step])
		}
		if want[step] && (!until.Equal(set.At.Add(-2*time.Minute)) || !acts.got[0].At.Before(until)) {
			t.Fatalf("%s: tried until %v at %v, the retry was at %v", step, until, set.At, acts.got[0].At)
		}
	})
	if len(acts.got) != 2 || acts.got[0].By != store.CaseByPilot || acts.got[1].By != store.CaseByOwner {
		t.Fatalf("the pilot's retry, then the owner's: %+v", acts.got)
	}
}

func TestPilotsRetryFailedAndTheOwnersWorkedInTheStore(t *testing.T) {
	e := ownedParallelEnv(t, 2)
	want := storeCases(t, e)
	pending, failed := "[1 ciRed pilot pilot  retry  pending]", "[1 ciRed pilot pilot  retry  failed]"
	steps := map[string]string{"the run is going": pending, "the pipeline is going": pending, "red again": failed,
		"the owner retries": "[1 ciRed owner pilot  retry  failed] [1 ciRed owner owner alice retry  pending]",
		"merged":            "[1 ciRed owner pilot  retry  failed] [1 ciRed owner owner alice retry  worked]"}
	pilotRetryFails(e, func(step string) { want(step, "["+steps[step]+"]") })
	if got := storetest.Rows(t, `SELECT count(*)::text FROM pilot_cases`); fmt.Sprint(got) != "[[1]]" {
		t.Fatalf("one case: %v", got)
	}
}

func TestWhoHandledAHoldThatEndedWithoutACommandInTheStore(t *testing.T) {
	t.Run("merged by hand", func(t *testing.T) {
		e := heldRed(t)
		want := storeCases(t, e)
		e.reconcile()
		e.gl.MRs[e.tasks()[e.taskOf(1)].Status.Run.MergeRequestIID].State = "merged"
		e.reconcile()
		want("the owner's", "[[1 ciRed owner owner  mergeByHand  worked]]")
	})
	t.Run("cause gone", func(t *testing.T) {
		e, mr := blockedMR(t, 2, func(m *gitlab.MergeRequest) { m.DetailedMergeStatus = "not_approved" })
		want := storeCases(t, e)
		e.reconcile()
		mr.DetailedMergeStatus = "mergeable"
		e.untilMerged()
		want("the operator's", "[[1 mergeRequest operator operator  resume  worked]]")
	})
}

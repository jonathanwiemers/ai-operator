package controller

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// overdueEnv is a managed milestone whose issue #1 has a run in progress in its
// pod, with both reconcilers on one clock and one API server.
type overdueEnv struct {
	*projectEnv
	tr                                  *AgentTaskReconciler
	tracking                            int64
	trackingNotes, issueNotes, requests int
}

func newOverdueEnv(t *testing.T) *overdueEnv {
	e := &overdueEnv{projectEnv: newManagedEnv(t)}
	e.tr = &AgentTaskReconciler{Client: e.c, Scheme: e.r.Scheme, Now: func() time.Time { return e.gl.Clock }, Logs: &fakeLogs{}}
	e.tracking = e.autopilot().TrackingIssueIID
	run := e.implTaskOf(1).Spec.RunRequest
	e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) {
		s.Run.ActiveRunRequest, s.Run.ObservedRunRequest, s.Run.CurrentStep = run, run-1, "4 agent"
	})
	e.runs("", 0)
	e.checkRun()
	e.podRuns()
	e.checkRun()
	e.trackingNotes, e.issueNotes = len(botComments(e.projectEnv, e.tracking)), len(botComments(e.projectEnv, 1))
	return e
}

// podRuns makes #1's pod run since now.
func (e *overdueEnv) podRuns() {
	e.t.Helper()
	var pod corev1.Pod
	key := ctrl.Request{Namespace: ns, Name: e.taskOf(1)}.NamespacedName
	if err := e.c.Get(e.ctx, key, &pod); err != nil {
		e.t.Fatal(err)
	}
	pod.CreationTimestamp = metav1.NewTime(e.gl.Clock)
	if err := e.c.Update(e.ctx, &pod); err != nil {
		e.t.Fatal(err)
	}
	pod.Status.Phase = corev1.PodRunning
	if err := e.c.Status().Update(e.ctx, &pod); err != nil {
		e.t.Fatal(err)
	}
}

// runs reports a command that starts now with a limit of 10 minutes, as the
// runner does, or a model that thinks.
func (e *overdueEnv) runs(command string, cpu int64) {
	now := metav1.NewTime(e.gl.Clock)
	a := &aiv1.RunActivity{SampledAt: &now, ProgressAt: &now}
	if command != "" {
		a.Tool, a.Input, a.Since, a.TimeoutSeconds, a.CPUSeconds = "Bash", command, &now, 600, &cpu
	}
	e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.Run.Activity, s.Run.LastActivityTime = a, &now })
}

// checkRun is a reconcile of #1's task.
func (e *overdueEnv) checkRun() {
	e.t.Helper()
	if _, err := e.tr.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: e.taskOf(1)}); err != nil {
		e.t.Fatal(err)
	}
}

// after lets d pass, then both reconcilers run.
func (e *overdueEnv) after(d time.Duration) {
	e.t.Helper()
	e.gl.Clock = e.gl.Clock.Add(d)
	e.checkRun()
	e.reconcile()
}

// newEvent is the event the pilot was woken for since the last call, nil
// without one.
func (e *overdueEnv) newEvent() *aiv1.PilotEvent {
	e.t.Helper()
	coord := e.pilot()
	if int(coord.Spec.RunRequest) == e.requests {
		return nil
	}
	e.requests = int(coord.Spec.RunRequest)
	evs := coord.Spec.Source.PilotEvents
	if len(evs) == 0 {
		return nil
	}
	return &evs[len(evs)-1]
}

// wantEvent is newEvent with this key.
func (e *overdueEnv) wantEvent(key string) *aiv1.PilotEvent {
	e.t.Helper()
	ev := e.newEvent()
	if ev == nil || ev.Key != key {
		e.t.Fatalf("event %+v, want %s", ev, key)
	}
	return ev
}

// assess ends the pilot's run with an assessment of ev, as the runner does:
// "Restart it" and "Do nothing", the restart recommended or not.
func (e *overdueEnv) assess(ev *aiv1.PilotEvent, restart bool) {
	e.t.Helper()
	actions := []aiv1.PilotAction{{Tool: "restartRun", IssueIID: 1}}
	p := aiv1.PilotProposal{Kind: aiv1.PromptAssessment, Source: fmt.Sprintf("event/%s@%d", ev.Key, ev.Request), Trigger: 1, IssueState: ev.IssueState,
		Quiet: true, Question: "What should happen with the run?", Summary: "Do nothing", Why: "it uses CPU", State: e.pilotState(nil),
		Options: []aiv1.PromptOption{{Label: "Restart it", Recommended: restart, Actions: actions}, {Label: "Do nothing", Recommended: !restart}}}
	if restart {
		p.Summary, p.Why, p.State = "Restart it", "it uses no CPU", e.pilotState(actions)
	}
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Run.ObservedRunRequest = ev.Request
		s.Pilot.Proposed = append(s.Pilot.Proposed, p)
	})
}

// wantNobodyAsked: no prompt, no pause, hold or hand-over (what the Inbox
// shows), no mention, and the command in no note.
func (e *overdueEnv) wantNobodyAsked() {
	e.t.Helper()
	st := e.task(specTaskName)
	if got := promptStates(st); got != "" {
		e.t.Fatalf("prompts: %s", got)
	}
	ap := st.Status.Autopilot
	if ap.Phase != aiv1.AutopilotRunning || slices.ContainsFunc(ap.Items, func(it aiv1.AutopilotItem) bool { return it.Hold != nil }) ||
		slices.ContainsFunc(st.Status.Problems, func(p aiv1.ProblemStatus) bool { return p.HandedOverAt != nil }) {
		e.t.Fatalf("the owners have work: %+v, problems %+v", ap, st.Status.Problems)
	}
	e.wantNoCommand()
	for _, n := range slices.Concat(botNotesSince(e.projectEnv, e.tracking, e.trackingNotes), botNotesSince(e.projectEnv, 1, e.issueNotes)) {
		if strings.Contains(n, "@alice") {
			e.t.Fatalf("the owner is mentioned:\n%s", n)
		}
	}
}

// wantNoCommand: nastyCommand is in no comment and no text of the queue.
func (e *overdueEnv) wantNoCommand() {
	e.t.Helper()
	all := fmt.Sprintf("%+v %+v", e.autopilot(), e.task(specTaskName).Status.Problems) +
		strings.Join(botComments(e.projectEnv, e.tracking), "\n") + strings.Join(botComments(e.projectEnv, 1), "\n")
	if strings.Contains(all, "web-check") || strings.Contains(all, "@all") || strings.Contains(all, "/close") {
		e.t.Fatalf("the command got out:\n%s", all)
	}
}

// stallEvent starts nastyCommand, lets it run for 15 minutes and returns the
// event of the stall.
func (e *overdueEnv) stallEvent(cpu int64) *aiv1.PilotEvent {
	e.t.Helper()
	e.newEvent()
	e.runs(nastyCommand, cpu)
	e.after(aiv1.OverdueAfter)
	ev := e.newEvent()
	if ev == nil || !aiv1.OverdueEvent(*ev) || !strings.Contains(ev.Text, "web-check") {
		e.t.Fatalf("a command of 15 minutes wakes the pilot: %+v", ev)
	}
	return ev
}

// Acceptance 1: a hung command is restarted without a person, also a second
// one after it.
func TestHungCommandIsRestartedWithoutAPerson(t *testing.T) {
	e := newOverdueEnv(t)
	for try := range 2 {
		e.assess(e.stallEvent(0), true)
		e.reconcile()
		if e.podOf1() {
			t.Fatalf("restart %d: the pod is still there", try+1)
		}
		notes := strings.Join(botNotesSince(e.projectEnv, 1, e.issueNotes), "\n")
		if want := fmt.Sprintf("Run restarted by the pilot (on its own, audited on the tracking issue) in step `4 agent` (restart %d of at most 3)", try+1); !strings.Contains(notes, want) {
			t.Fatalf("the issue has no note of restart %d:\n%s", try+1, notes)
		}
		e.wantNobodyAsked()

		// The new pod goes on from the saved work.
		e.after(time.Second)
		if !e.podOf1() {
			t.Fatal("no new pod")
		}
		e.podRuns()
		e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.Run.Interruptions++ })
		e.after(time.Minute)
		if overdueStall(e.task(e.taskOf(1))) != nil {
			t.Fatalf("restart %d: the run is still stalled: %+v", try+1, e.task(e.taskOf(1)).Status)
		}
	}
}

// Acceptance 3: a slow command of 18 minutes that uses CPU costs one look and
// asks nobody.
func TestSlowCommandIsLeftAlone(t *testing.T) {
	e := newOverdueEnv(t)
	e.assess(e.stallEvent(290), false)
	e.after(3 * time.Minute)
	e.wantNobodyAsked()
	e.runs("", 0)
	e.after(0)
	if overdueStall(e.task(e.taskOf(1))) != nil {
		t.Fatal("the call ended, so the stall is over")
	}
	e.after(aiv1.SecondLookAfter)
	if ev := e.newEvent(); ev != nil || !e.podOf1() {
		t.Fatalf("no second look at a command that ended: %+v", ev)
	}
	e.wantNobodyAsked()
}

// An answer that comes once the command ended asks nobody either, whatever it
// recommends, and also when another event woke the pilot meanwhile.
func TestAnswerAfterTheCommandEndedAsksNobody(t *testing.T) {
	for _, restart := range []bool{true, false} {
		e := newOverdueEnv(t)
		ev := e.stallEvent(290)
		e.runs("", 0)
		e.checkRun()
		e.assess(ev, restart)
		coord := e.pilot()
		other := []aiv1.PilotEvent{{Key: "stuck/2/sha2", IssueIID: 2, Text: "Autopilot holds #2"}}
		if err := e.r.wakePilot(e.ctx, e.task(specTaskName), &coord, other, nil); err != nil {
			t.Fatal(err)
		}
		e.reconcile()
		if !e.podOf1() || e.pilot().Status.Pilot.Tries["1/stalled"].Count != 0 {
			t.Fatal("a run that moves again is not restarted")
		}
		if got := promptStates(e.task(specTaskName)); got != "" {
			t.Fatalf("restart recommended %v: %s", restart, got)
		}
	}
}

// A command that still hangs gets one second look, no third.
func TestSecondLookRestartsTheCommand(t *testing.T) {
	e := newOverdueEnv(t)
	first := e.stallEvent(290)
	e.after(20 * time.Minute)
	if ev := e.newEvent(); ev != nil {
		t.Fatalf("no second look while the first is assessed: %+v", ev)
	}
	e.assess(first, false)
	e.after(time.Minute)
	e.after(time.Minute)
	second := e.wantEvent(first.Key + "/2")
	e.assess(second, false)
	e.after(time.Hour)
	if ev := e.newEvent(); ev != nil {
		t.Fatalf("no third look: %+v", ev)
	}
	e.wantNoCommand()
}

// The owners are asked once the tries or the interruptions are used up, and
// for every restart when the pilot only proposes.
func TestOverdueRestartIsLeftToTheOwners(t *testing.T) {
	for name, set := range map[string]func(e *overdueEnv){
		"tries": func(e *overdueEnv) {
			e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
				s.Pilot.Tries = map[string]aiv1.PilotTries{"1/stalled": {Count: 3}}
			})
		},
		"interruptions": func(e *overdueEnv) {
			e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.Run.Interruptions = aiv1.MaxInterruptions })
		},
		"propose": func(e *overdueEnv) {
			e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.Autonomy = aiv1.PilotPropose })
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newOverdueEnv(t)
			ev := e.stallEvent(0)
			set(e)
			e.assess(ev, true)
			e.reconcile()
			if got := promptStates(e.task(specTaskName)); !e.podOf1() || got != "Q1="+string(aiv1.PromptOpen) {
				t.Fatalf("pod %v, prompts %q", e.podOf1(), got)
			}
			e.wantNoCommand()
		})
	}
}

// "Do nothing" of a pilot that only proposes stays a prompt.
func TestProposedDoNothingStaysAPrompt(t *testing.T) {
	e := newOverdueEnv(t)
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.Autonomy = aiv1.PilotPropose })
	e.assess(e.stallEvent(290), false)
	e.reconcile()
	if got := promptStates(e.task(specTaskName)); got == "" {
		t.Fatal("the owners decide")
	}
}

// What the queue does during the assessment does not turn the restart into a
// card.
func TestOverdueRestartSurvivesAChangeOfTheQueue(t *testing.T) {
	e := newOverdueEnv(t)
	ev := e.stallEvent(0)
	e.assess(ev, true)
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) { s.Pilot.Proposed[0].State = "gone" })
	e.reconcile()
	if e.podOf1() {
		t.Fatal("the restart no longer applies")
	}
	e.wantNobodyAsked()
}

// The restart is checked again right before it: the condition can lag behind
// the activity. The try is given back.
func TestOverdueRestartIsRefusedOnceTheCommandEnded(t *testing.T) {
	for name, next := range map[string]string{"the model thinks": "", "another command": "go test ./..."} {
		t.Run(name, func(t *testing.T) {
			e := newOverdueEnv(t)
			ev := e.stallEvent(0)
			e.runs(next, 0) // no reconcile of the task since
			e.assess(ev, true)
			e.reconcile()
			ps := e.pilot().Status.Pilot
			if c := ps.Tries["1/stalled"]; !e.podOf1() || c.Count != 0 || len(c.Actions) != 0 {
				t.Fatalf("pod %v, tries %+v", e.podOf1(), c)
			}
			if !strings.Contains(e.lastReply(), "not run: the run is moving again") {
				t.Fatalf("the audit says so: %q", e.lastReply())
			}
		})
	}
}

func TestSameStall(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	was := overdueTask(at, nil)
	if !sameStall(was, was.DeepCopy(), at) {
		t.Error("nothing changed")
	}
	for name, change := range map[string]func(*aiv1.AgentTask){
		"a new stall": func(t *aiv1.AgentTask) {
			t.Status.Conditions[0].LastTransitionTime = metav1.NewTime(at.Add(time.Minute))
		},
		"moving":       func(t *aiv1.AgentTask) { t.Status.Conditions[0].Status = metav1.ConditionFalse },
		"no condition": func(t *aiv1.AgentTask) { t.Status.Conditions = nil },
		"no activity":  func(t *aiv1.AgentTask) { t.Status.Run.Activity = nil },
		"another call": func(t *aiv1.AgentTask) { t.Status.Run.Activity.Input = "ls" },
	} {
		now := was.DeepCopy()
		change(now)
		if sameStall(was, now, at) {
			t.Errorf("%s: must not be the same stall", name)
		}
	}
	// A silent run has no call to compare.
	was.Status.Conditions[0].Reason = aiv1.StallReasonSilent
	now := was.DeepCopy()
	now.Status.Run.Activity = nil
	if !sameStall(was, now, at) {
		t.Error("a silent run in the same stall")
	}
}

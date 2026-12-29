package controller

import (
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// ownerSays has an owner of the stage comment on its tracking issue.
func (s stage) ownerSays(body string) {
	s.t.Helper()
	who := alice
	if s.holder == queueTaskName {
		who = bob
	}
	s.gl.AddNote(s.tracking, who, body)
	s.later(time.Minute)
}

func (s stage) ownerPauses() {
	s.t.Helper()
	s.ownerSays("/agent pause")
	if ap := s.task(s.holder).Status.Autopilot; !ownerPaused(ap) {
		s.t.Fatalf("not paused: %+v", ap)
	}
}

func (s stage) runs() int64 { return s.implTaskOf(s.iid).Spec.RunRequest }

// stuckEvents are the events about the held issue the pilot has.
func (s stage) stuckEvents() (out []aiv1.PilotEvent) {
	for _, ev := range s.tasks()[s.pilot].Spec.Source.PilotEvents {
		if ev.IssueIID == s.iid && strings.HasPrefix(ev.Key, "stuck/") {
			out = append(out, ev)
		}
	}
	return out
}

// The pilot was at work on the held issue as the owner paused.
func TestAnOwnersPauseDropsAnAssessmentUntilItEnds(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.gl.SetLabels(s.iid, "ai-generated", "agent::needs-input")
		s.later(time.Minute)
		s.later(time.Minute)
		if len(s.stuckEvents()) != 1 {
			t.Fatalf("the pilot was not woken: %+v", s.tasks()[s.pilot].Spec.Source.PilotEvents)
		}
		s.ownerPauses()
		runs, asked := s.runs(), s.tasks()[s.pilot].Spec.RunRequest
		s.look("use the new image")
		for range 3 {
			s.later(time.Minute)
		}
		ps := s.tasks()[s.pilot].Status.Pilot
		if s.runs() != runs || promptStates(s.task(s.holder)) != "" || len(ps.Proposed) != 0 || s.tasks()[s.pilot].Spec.RunRequest != asked {
			t.Fatalf("nothing runs, nobody is asked and the pilot is not woken: %d runs, %q, %+v", s.runs()-runs, promptStates(s.task(s.holder)), ps)
		}
		s.wantMentions("during the pause", 0)

		s.ownerSays("/agent resume")
		for range 3 {
			s.later(time.Minute)
		}
		evs := s.stuckEvents()
		if len(evs) != 1 || evs[0].Request != asked+1 {
			t.Fatalf("the pilot looks once more after the pause (%d): %+v", asked, evs)
		}
		s.look("use the new image")
		s.later(time.Minute)
		s.later(time.Minute)
		if s.runs() != runs+1 {
			t.Fatalf("and its fix runs: %d runs", s.runs()-runs)
		}
	})
}

// A problem that comes up in the pause is new after it.
func TestAProblemOfAnOwnersPauseWaitsForItsEnd(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.ownerPauses()
		s.gl.SetLabels(s.iid, "ai-generated", "agent::needs-input")
		for range 3 {
			s.later(time.Hour)
		}
		if evs := s.tasks()[s.pilot].Spec.Source.PilotEvents; len(evs) != 0 {
			t.Fatalf("the pilot sleeps: %+v", evs)
		}
		s.wantMentions("during the pause", 0)
		s.ownerSays("/agent resume")
		s.later(time.Minute)
		s.later(time.Minute)
		if len(s.stuckEvents()) != 1 {
			t.Fatalf("the pilot looks at it now: %+v", s.tasks()[s.pilot].Spec.Source.PilotEvents)
		}
	})
}

func TestNoAnswerIsTakenInAnOwnersPause(t *testing.T) {
	for name, before := range map[string]bool{"asked before it": true, "asked in it": false} {
		t.Run(name, func(t *testing.T) {
			stages(t, func(t *testing.T, s stage) {
				runs := s.runs()
				if before {
					s.asks(recommendedDraft("PostgreSQL?"))
					s.ownerPauses()
				} else {
					s.ownerPauses()
					s.asks(recommendedDraft("PostgreSQL?"))
				}
				for range 4 {
					s.later(time.Hour)
				}
				q := s.implTaskOf(s.iid).Status.Prompts
				if s.runs() != runs || len(q) != 1 || q[0].State.Closed() || q[0].AnswerAt != nil || q[0].AnswerLapsed {
					t.Fatalf("the question waits: %d runs, %+v", s.runs()-runs, q)
				}
				s.wantMentions("during the pause", 0)

				s.ownerSays("/agent resume")
				s.later(time.Minute)
				s.later(time.Hour)
				if s.runs() != runs {
					t.Fatal("the owners get the whole time again")
				}
				s.later(time.Hour)
				s.later(time.Minute)
				if s.runs() != runs+1 {
					t.Fatalf("then the answer is taken: %d runs", s.runs()-runs)
				}
				s.wantMentions("a timed answer", 0)
			})
		})
	}
}

// Its comment mentioned nobody, so the hand-over after the pause does.
func TestAnOwnersQuestionOfTheirPauseIsHandedOverAfterIt(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.ownerPauses()
		s.asks(aiv1.QuestionDraft{Question: "Which API?", AllowFreeText: true})
		s.later(time.Hour)
		s.wantMentions("during the pause", 0)
		s.ownerSays("/agent resume")
		for range 3 {
			s.later(20 * time.Minute)
		}
		if body := s.wantMentions("after it", 1)[0]; !strings.Contains(body, "handover=") {
			t.Fatalf("the hand-over mentions them:\n%s", body)
		}
	})
}

func TestAnOwnersPauseStopsTheCommandsThePilotQueued(t *testing.T) {
	e := newManagedEnv(t)
	e.pauseBaseFailing()
	e.gl.MRs[1].RebaseInProgress = true
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "rebase", IssueIID: 1})
	e.reconcile()
	if len(e.gl.Rebased) != 0 {
		t.Fatal("the rebase runs on the next poll")
	}
	e.gl.AddNote(e.tracking(), alice, "/agent pause")
	e.reconcile()
	e.reconcile()
	if len(e.gl.Rebased) != 0 || countComments(e, e.tracking(), "The pilot's **rebase** #1 was not run: an owner paused the milestone.") != 1 {
		t.Fatalf("refused once: rebased %v\n%s", e.gl.Rebased, trackingComments(e))
	}
	for key, tries := range e.pilot().Status.Pilot.Tries {
		if tries.Count != 0 || tries.Seq != 0 || len(tries.Actions) != 0 {
			t.Fatalf("its try is given back: %s %+v", key, tries)
		}
	}
	// What an owner asks for runs.
	e.gl.AddNote(e.tracking(), alice, "/agent rebase #1")
	e.reconcile()
	e.reconcile()
	if !slices.Equal(e.gl.Rebased, []int64{1}) {
		t.Fatalf("the owner's rebase runs: %v\n%s", e.gl.Rebased, trackingComments(e))
	}
}

func TestWhatGoesOnInAnOwnersPause(t *testing.T) {
	retry := aiv1.PilotAction{Tool: "retry", IssueIID: 1}
	for name, tc := range map[string]struct {
		key    string // of the event, "" for a comment
		action aiv1.PilotAction
		goesOn bool
	}{
		"a retry":               {"stuck/1/sha1", retry, false},
		"a retry asked for":     {"", retry, false},
		"a stronger tier":       {"stuck/1/sha1", aiv1.PilotAction{Tool: "setTier", IssueIID: 1}, false},
		"a hanging run":         {aiv1.RunStalledEventPrefix + "1/1", aiv1.PilotAction{Tool: "restartRun", IssueIID: 1}, true},
		"the default branch":    {aiv1.MainRedEventPrefix + "51", aiv1.PilotAction{Tool: "retry", IssueIID: 51}, true},
		"a flaky job":           {aiv1.FlakyEventPrefix + "7", aiv1.PilotAction{Tool: "fixFlaky", IssueIID: 52}, true},
		"the fix of a red main": {"stuck/50/sha1", aiv1.PilotAction{Tool: "retry", IssueIID: 50}, true},
	} {
		st := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseOwner,
			MainRedFix: &aiv1.AutopilotItem{IID: 50, State: active}}}}
		ap, p := st.Status.Autopilot, aiv1.PilotProposal{Trigger: tc.action.IssueIID}
		if tc.key != "" {
			p.Source = "event/" + tc.key
			if waitsForOwnersPause(st, tc.key, p.Trigger) == tc.goesOn {
				t.Errorf("%s: its event waits: %v", name, tc.goesOn)
			}
		}
		if why := refuseInOwnersPause(st, ap, p, tc.action); (why == "") != tc.goesOn {
			t.Errorf("%s: %q", name, why)
		}
		if ap.PauseKind = aiv1.PauseStuck; waitsForOwnersPause(st, tc.key, p.Trigger) || refuseInOwnersPause(st, ap, p, tc.action) != "" {
			t.Errorf("%s: only an owner's pause stops it", name)
		}
	}
}

// An action chosen before the pause does not run in it, and gives its try back.
func TestPausedBeforeItsOwnActionsRanRefundsThem(t *testing.T) {
	e := newManagedEnv(t)
	e.gl.AddNote(e.tracking(), alice, "/agent pause")
	e.reconcile()
	before := e.toolEffect()
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{
			Accepted: []aiv1.PilotProposal{{Summary: "retry #1", Actions: []aiv1.PilotAction{{Tool: "retry", IssueIID: 1}}, Problems: []string{"1/stuck"}, Trigger: 1}},
			Tries:    map[string]aiv1.PilotTries{"1/stuck": {Count: 1, Seq: 1, Actions: []aiv1.PilotTriedAction{{Tool: "retry"}}}},
		}
	})
	e.reconcile()
	if after, ps := e.toolEffect(), e.pilot().Status.Pilot; after != before || ps.Tries["1/stuck"].Count != 0 || !strings.Contains(e.lastReply(), "not run: an owner paused the milestone") {
		t.Fatalf("refused and refunded: %+v → %+v, %+v, %q", before, after, ps.Tries, e.lastReply())
	}
}

// With one issue at a time, the owner's pause replaces the one of the red
// issue, so its event is gone while the owner's lasts.
func TestAnAssessmentIsNotLostWhenTheOwnersPauseHidesItsEvent(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.redRun(s.iid, "sha1")
		s.later(time.Minute)
		s.later(time.Minute)
		if len(s.stuckEvents()) != 1 {
			t.Fatalf("the pilot was not woken: %+v", s.tasks()[s.pilot].Spec.Source.PilotEvents)
		}
		s.ownerPauses()
		runs, asked := s.runs(), s.tasks()[s.pilot].Spec.RunRequest
		s.look("pin the clock")
		s.later(time.Minute)
		s.ownerSays("/agent resume")
		for range 3 {
			s.later(time.Minute)
		}
		if evs := s.stuckEvents(); s.runs() != runs || len(evs) != 1 || evs[0].Request != asked+1 {
			t.Fatalf("the pilot looks once more (%d), %d runs: %+v", asked, s.runs()-runs, evs)
		}
		s.look("pin the clock")
		s.later(time.Minute)
		if s.runs() != runs+1 {
			t.Fatalf("and its fix runs: %d runs", s.runs()-runs)
		}
	})
}

// Neither during the pause nor right after it: the pilot looks first, unless a
// question to the owners is still open.
func TestAnOwnersPauseTakesBackAHandOverNotToldYet(t *testing.T) {
	for name, tc := range map[string]struct{ red, handedOver, asks bool }{
		"needs input, handed over":     {false, true, false},
		"red, handed over":             {true, true, false},
		"red, no progress for a while": {true, false, false},
		"a question only they answer":  {true, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			stages(t, func(t *testing.T, s stage) {
				if tc.red {
					s.redRun(s.iid, "sha1")
				}
				s.gl.SetLabels(s.iid, "ai-generated", "agent::needs-input")
				s.later(time.Minute)
				s.later(time.Minute)
				if tc.asks {
					skip := []aiv1.PilotAction{{Tool: "skip", IssueIID: s.iid}}
					holder := s.tasks()[s.holder]
					s.addPrompt(&holder, &holder, aiv1.Prompt{Question: "Skip it?", Quiet: true,
						Source:  aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: s.iid, Key: "event/" + s.stuckEvents()[0].Key + "@1"},
						Options: []aiv1.PromptOption{{ID: "A", Label: "Skip", Recommended: true, Actions: skip}, {ID: "B", Label: "Do nothing"}}})
					s.later(time.Second)
				}
				at := s.gl.Clock
				s.patchStatus(s.holder, func(st *aiv1.AgentTaskStatus) {
					for i := range st.Problems {
						if tc.handedOver && st.Problems[i].IssueIID == s.iid {
							st.Problems[i].HandedOverAt, st.Problems[i].HandedOverFor = &metav1.Time{Time: at}, aiv1.HandOverNoProgress
						}
					}
				})
				s.ranPilot(s.pilot)
				asked := s.tasks()[s.pilot].Spec.RunRequest
				s.ownerPauses()
				for range 9 {
					s.later(20 * time.Minute)
				}
				s.wantMentions("during the pause", 0)
				if got := s.tasks()[s.pilot].Spec.RunRequest; got != asked || len(s.explains(s.pilot)) != 0 {
					t.Fatalf("nor is it explained: %d runs of the pilot", got-asked)
				}
				s.ownerSays("/agent resume")
				for range 5 {
					s.later(10 * time.Minute)
				}
				if promptStates(s.task(s.holder)) == "Q1=open" { // the queue's hold stays, and so does what only they answer
					if body := s.wantMentions("an open question", 1)[0]; !strings.Contains(body, "[Answer Q1]") {
						t.Fatalf("it links to the question:\n%s", body)
					}
				} else {
					s.wantMentions("while the pilot looks", 0)
				}
				if evs := s.stuckEvents(); len(evs) == 0 || evs[len(evs)-1].Request <= asked {
					t.Fatalf("the pilot looks at it: %+v", evs)
				}
			})
		})
	}
}

func TestProposalsInAnOwnersPause(t *testing.T) {
	st := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseOwner}}}
	coord := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{ObservedRunRequest: 3}}}
	ps := []aiv1.PilotProposal{{Source: "event/stuck/1/sha1@3"}, {Source: "event/stuck/2/sha1~1@4"}, {Source: "event/main-red/50@3"}, {Source: "note/7"}}
	rest, later, dropped := inOwnersPause(st, coord, ps)
	if len(rest) != 2 || rest[0].Source != ps[2].Source || rest[1].Source != ps[3].Source ||
		len(later) != 1 || later[0].Source != ps[1].Source || len(dropped) != 1 || dropped[0].Source != ps[0].Source {
		t.Fatalf("rest %+v, later %+v, dropped %+v", rest, later, dropped)
	}
	st.Status.Autopilot.Phase = aiv1.AutopilotRunning
	if rest, later, dropped = inOwnersPause(st, coord, ps); len(rest) != 4 || len(later)+len(dropped) != 0 {
		t.Fatalf("outside a pause all go on: %+v %+v %+v", rest, later, dropped)
	}
}

// A command queued in the pause was let through, one from before it was not.
func TestOnlyCommandsFromBeforeAnOwnersPauseAreRefused(t *testing.T) {
	paused := metav1.NewTime(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	act := aiv1.PilotAction{Tool: "rebase", IssueIID: 1}
	a := &autopilot{st: &aiv1.AgentTask{}, ap: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseOwner, PausedAt: &paused}}
	for name, tc := range map[string]struct {
		key    string
		after  time.Duration
		refuse bool
	}{
		"before":           {"1/ciRed", -time.Minute, true},
		"in the same poll": {"1/ciRed", 0, true},
		"within it":        {"1/mainRed", time.Minute, false},
		"another issue's":  {"11/mainRed", time.Minute, true},
	} {
		coord := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Pilot: &aiv1.PilotStatus{Tries: map[string]aiv1.PilotTries{
			tc.key: {Count: 1, Seq: 1, Actions: []aiv1.PilotTriedAction{{Tool: "rebase", At: metav1.NewTime(paused.Add(tc.after))}}}}}}}
		if why := a.refusedByOwnersPause(coord, act); (why != "") != tc.refuse {
			t.Errorf("%s: %q", name, why)
		}
	}
}

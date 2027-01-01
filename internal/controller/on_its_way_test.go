package controller

import (
	"strconv"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// heldForFindings has the stage's issue held for a review finding on sha1, in
// a milestone that holds issues, and the pilot woken for it.
func (s stage) heldForFindings() {
	s.t.Helper()
	s.patchProject(func(p *aiv1.AgentProject) { p.Spec.Autopilot.MaxParallel = 2 })
	s.finishRun(s.iid, "sha1", func(r *aiv1.RunStatus) { r.BlockingFindings = 1 })
	s.later(time.Minute)
	s.later(time.Minute)
	if h := s.heldOf(s.iid); h == nil || h.Kind != aiv1.PauseFindings || len(s.stuckEvents()) != 1 {
		s.t.Fatalf("not held, or the pilot was not woken: %+v, %+v", h, s.stuckEvents())
	}
}

func (s stage) heldOf(iid int64) *aiv1.ItemHold {
	if it := heldItem(s.task(s.holder).Status.Autopilot, iid); it != nil {
		return it.Hold
	}
	return nil
}

// fixed has the finding gone on the same head, whose pipeline runs: its id.
func (s stage) fixed() int64 {
	s.t.Helper()
	pid := s.gl.AddPipeline("sha1", "agent/sha1", "running", failedTest())
	s.gl.SetLabels(s.iid, "ai-generated", "agent::working")
	s.patchStatus(s.taskOf(s.iid), func(st *aiv1.AgentTaskStatus) { st.Run.BlockingFindings, st.CI = 0, nil })
	s.later(time.Minute)
	if h := s.heldOf(s.iid); h == nil || h.OnItsWaySince == nil {
		s.t.Fatalf("#%d is on its way: %+v", s.iid, h)
	}
	return pid
}

// What happened to Bloop#1383, with the pilot at work as the issue got fixed.
func TestNobodyIsAskedWhileAFixIsOnItsWay(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.heldForFindings()
		asked, runs := s.tasks()[s.pilot].Spec.RunRequest, s.runs()
		ev := s.stuckEvents()[0]
		pid := s.fixed()
		if evs := s.stuckEvents(); len(evs) != 1 || evs[0].Key != ev.Key {
			t.Fatalf("the event it still looks at stays: %+v", evs)
		}
		s.look("fix the finding")
		for range 5 {
			s.later(10 * time.Minute)
		}
		ps := s.tasks()[s.pilot].Status.Pilot
		if s.runs() != runs || promptStates(s.task(s.holder)) != "" || len(ps.Proposed) != 0 || s.tasks()[s.pilot].Spec.RunRequest != asked {
			t.Fatalf("no run, no question, the pilot sleeps: %d runs, %q, %+v", s.runs()-runs, promptStates(s.task(s.holder)), ps)
		}
		s.gl.SetPipelineStatus(pid, "success")
		for range 4 {
			s.later(time.Minute)
		}
		if s.gl.Issues[s.iid].State != "closed" || s.tasks()[s.pilot].Spec.RunRequest != asked {
			t.Fatalf("#%d merges by itself once green", s.iid)
		}
		s.wantMentions("fixed", 0)
	})
}

// The pilot had looked at the same head before: it looks again once the
// pipeline is red for good.
func TestAFixThatFailsOnTheSameHeadWakesThePilotAgain(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.heldForFindings()
		s.ranPilot(s.pilot)
		asked := s.tasks()[s.pilot].Spec.RunRequest
		s.fixed()
		s.later(time.Minute)
		if got := s.tasks()[s.pilot].Spec.RunRequest; got != asked || len(s.stuckEvents()) != 0 {
			t.Fatalf("the pilot sleeps and its event is gone: %d runs, %+v", got-asked, s.stuckEvents())
		}
		s.patchStatus(s.taskOf(s.iid), func(st *aiv1.AgentTaskStatus) {
			st.Run.NeedsInputCause, st.CI.State = aiv1.NeedsInputCIRed, aiv1.CIStateFailed
		})
		s.gl.SetLabels(s.iid, "ai-generated", "agent::needs-input")
		s.later(time.Minute)
		s.later(time.Minute)
		if got := s.tasks()[s.pilot].Spec.RunRequest; got != asked+1 || len(s.stuckEvents()) != 1 {
			t.Fatalf("the pilot looks again: %d runs, %+v", got-asked, s.stuckEvents())
		}
	})
}

func TestWhatWaitsForTheFix(t *testing.T) {
	type state struct {
		hold *aiv1.ItemHold
		task *aiv1.AgentTask
	}
	onItsWay := &aiv1.ItemHold{OnItsWaySince: before(time.Minute)}
	pending := func() *aiv1.AgentTask { return &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{RunRequest: 2}} }
	stalled := pending()
	stalled.Status.Conditions = []metav1.Condition{{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue}}
	blocked := pending()
	blocked.Status.Blocked = &aiv1.BlockedStatus{Reason: aiv1.BlockQuota}
	for name, tc := range map[string]struct {
		state
		key             string
		waits, outdated bool
	}{
		"on its way":              {state{onItsWay, nil}, "stuck/1/sha", true, true},
		"its explanation":         {state{onItsWay, nil}, explainPrefix + "1/5/sha", false, true},
		"a run works on it":       {state{&aiv1.ItemHold{}, pending()}, "stuck/1/sha", true, false},
		"its run stalls":          {state{&aiv1.ItemHold{}, stalled}, "stuck/1/sha", false, false},
		"its run is blocked":      {state{&aiv1.ItemHold{}, blocked}, "stuck/1/sha", false, false},
		"held for good":           {state{&aiv1.ItemHold{}, &aiv1.AgentTask{}}, "stuck/1/sha", false, false},
		"not held":                {state{nil, pending()}, "stuck/1/sha", false, false},
		"a stalled run":           {state{onItsWay, nil}, aiv1.RunStalledEventPrefix + "1/5", false, true},
		"the red default branch":  {state{onItsWay, nil}, aiv1.MainRedEventPrefix + "1", false, false},
		"a flaky default branch":  {state{onItsWay, nil}, aiv1.FlakyEventPrefix + "7/1", false, false},
		"a GitLab deferral":       {state{onItsWay, nil}, gitLabEventPrefix + "1/5", false, false},
		"a spend heads-up":        {state{onItsWay, nil}, budgetAlertPrefix + "1/5", false, false},
		"a rebase reviewed again": {state{onItsWay, nil}, rereviewPrefix + "1/sha", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			st := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{Items: []aiv1.AutopilotItem{{IID: 1, State: active, Hold: tc.hold}}}}}
			if got := waitsForTheFix(st, map[int64]*aiv1.AgentTask{1: tc.task}, tc.key, 1); got != tc.waits {
				t.Errorf("waitsForTheFix = %t", got)
			}
			if got := outdatedByTheFix(st, "event/"+tc.key+"@3", 1); got != tc.outdated {
				t.Errorf("outdatedByTheFix = %t", got)
			}
			if outdatedByTheFix(st, "chat/3", 1) {
				t.Error("what an owner asked for in a chat stays")
			}
		})
	}
}

// asksToWait puts a question about the held issue that recommends doing nothing.
func (s stage) asksToWait() {
	s.t.Helper()
	st := s.task(s.holder)
	s.addPrompt(st, st, aiv1.Prompt{Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: s.iid, Key: "event/stuck/" + strconv.FormatInt(s.iid, 10) + "/sha1@1"},
		Question: "Let it land on its own?", Options: []aiv1.PromptOption{
			{ID: "A", Label: "Do nothing", Recommended: true},
			{ID: "B", Label: "Run again", Actions: []aiv1.PilotAction{{Tool: "retry", IssueIID: s.iid}}}}})
}

// A question to do nothing asks nobody until nothing moved for two hours. Once
// the cause is fixed the hand-over is gone in the same poll, without a comment,
// and a later failure is handed over with one more.
func TestAFixOnItsWayTakesTheHandOverBack(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.heldForFindings()
		s.asksToWait()
		s.later(time.Hour)
		s.wantHandOver("it can wait", s.holder, s.iid, "")
		s.wantMentions("it can wait", 0)
		s.later(time.Hour)
		s.wantHandOver("nothing moved", s.holder, s.iid, aiv1.HandOverNoProgress)
		s.later(time.Hour) // the comment waits for the pilot's explanation
		s.wantMentions("nothing moved", 1)
		comments := len(botComments(s.projectEnv, s.tracking))

		s.fixed()
		s.wantHandOver("its pipeline runs", s.holder, s.iid, "")
		if q := s.prompt(s.holder, "Q1"); q.State != aiv1.PromptSuperseded || q.ClosedReason != aiv1.ClosedCauseFixed || q.ClosedBy != aiv1.ResolvedByOperator {
			t.Fatalf("the question is closed: %+v", q)
		}
		s.later(3 * time.Hour) // a long pipeline
		s.wantHandOver("its pipeline still runs", s.holder, s.iid, "")
		if got := len(botComments(s.projectEnv, s.tracking)); got != comments {
			t.Fatalf("%d new comments", got-comments)
		}

		s.patchStatus(s.taskOf(s.iid), func(st *aiv1.AgentTaskStatus) {
			st.Run.NeedsInputCause, st.CI.State = aiv1.NeedsInputCIRed, aiv1.CIStateFailed
		})
		s.gl.SetLabels(s.iid, "ai-generated", "agent::needs-input")
		for range 4 {
			s.later(time.Hour)
		}
		s.wantHandOver("the fix failed", s.holder, s.iid, aiv1.HandOverNoProgress)
		s.wantMentions("the fix failed", 2)
	})
}

func TestAFixOnItsWayEndsTheToDo(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.heldForFindings()
		s.asksToWait()
		s.patchStatus(s.holder, func(st *aiv1.AgentTaskStatus) {
			q := &st.Prompts[0]
			q.Options[0].Steps = "Set the secret."
			q.State, q.Answer = aiv1.PromptAnswered, &aiv1.PromptAnswer{OptionID: "A", By: "alice"}
		})
		s.later(time.Minute)
		s.wantHandOver("an owner does it by hand", s.holder, s.iid, aiv1.HandOverToDo)
		s.fixed()
		if s.prompt(s.holder, "Q1").ToDo() != nil {
			t.Fatal("nothing is left to do")
		}
		s.wantHandOver("nothing is left to do", s.holder, s.iid, "")
	})
}

// A pipeline that fails for good, round after round: the owners hear of it once,
// by one hand-over, whose time is the key of its Inbox item.
func TestAFixThatFailsForGoodIsHandedOverOnce(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.heldForFindings()
		handed := map[time.Time]bool{}
		look := func(d time.Duration) {
			s.later(d)
			for _, p := range s.task(s.holder).Status.Problems {
				if p.IssueIID == s.iid && p.HandedOverAt != nil {
					handed[p.HandedOverAt.Time] = true
				}
			}
		}
		for round := range 3 {
			s.gl.SetPipelineStatus(s.fixed(), "failed")
			s.patchStatus(s.taskOf(s.iid), func(st *aiv1.AgentTaskStatus) {
				st.Run.NeedsInputCause, st.CI = aiv1.NeedsInputCIRed, &aiv1.CIStatus{State: aiv1.CIStateFailed}
			})
			s.gl.SetLabels(s.iid, "ai-generated", "agent::needs-input")
			for range 3 {
				look(10 * time.Minute)
			}
			if h := s.heldOf(s.iid); h == nil || h.OnItsWaySince != nil || len(handed) != 0 {
				t.Fatalf("round %d: held again, and nobody is asked yet: %+v, %v", round, h, handed)
			}
		}
		s.wantMentions("the tries go on", 0)
		for range 6 {
			look(time.Hour)
		}
		if len(handed) != 1 {
			t.Fatalf("one hand-over: %v", handed)
		}
		s.wantMentions("it failed for good", 1)
	})
}

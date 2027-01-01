package controller

import (
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

var handOverNow = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func before(d time.Duration) *metav1.Time { return &metav1.Time{Time: handOverNow.Add(-d)} }

// heldRecord is a queue whose #1 is held for red CI for an hour, with a pilot
// that has tries and budget left, and the entry of #1.
func heldRecord() (*problemRecord, *aiv1.ProblemStatus) {
	rec := recordFor(handOverNow)
	rec.spec = aiv1.AgentProjectSpec{}.WithDefaults()
	rec.st.Status.Autopilot.Items[0].Hold = &aiv1.ItemHold{Kind: aiv1.PauseCIRed, Since: *before(time.Hour)}
	rec.tasks[1].Status.CI = &aiv1.CIStatus{SHA: "sha", State: aiv1.CIStateFailed}
	rec.pilot = &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeCoordinate, QueueTask: "queue", Autopilot: true}}
	return &rec, &aiv1.ProblemStatus{IssueIID: 1, Kind: string(aiv1.PauseCIRed), OpenedAt: *before(time.Hour), LastProgressAt: *before(time.Hour)}
}

// spendTries uses up the pilot's tries on #1, the last at at, and has its last
// look finished.
func spendTries(rec *problemRecord, at *metav1.Time) {
	rec.tries = map[string]aiv1.PilotTries{"1/ciRed": {Count: 3, Seq: 3, LastAt: at}}
	rec.pilot.Status.Pilot = &aiv1.PilotStatus{Events: []string{"stuck/1/sha~3"}}
}

// waitingPrompt is an open prompt about #1 that recommends a retry.
func waitingPrompt(posted, answerAt *metav1.Time) aiv1.Prompt {
	return aiv1.Prompt{ID: "Q1", Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 1, Key: "event/stuck/1/sha@1"}, State: aiv1.PromptOpen,
		PostedAt: posted, AnswerAt: answerAt, Options: []aiv1.PromptOption{
			{ID: "A", Label: "Retry", Recommended: true, Actions: []aiv1.PilotAction{{Tool: "retry", IssueIID: 1}}}, {ID: "B", Label: "Do nothing"}}}
}

// lapsed is q once its announced answer was not taken.
func lapsed(q aiv1.Prompt) aiv1.Prompt {
	q.AnswerLapsed = true
	return q
}

func failAssessment(rec *problemRecord, at *metav1.Time) {
	rec.pilot.Spec.RunRequest = 4
	rec.pilot.Spec.Source.PilotEvents = []aiv1.PilotEvent{{Key: "stuck/1/sha", IssueIID: 1, Request: 4}}
	rec.pilot.Status.Run = aiv1.RunStatus{ObservedRunRequest: 4, LastResult: aiv1.RunResultFailed, LastActivityTime: at}
}

func TestHandOverReasons(t *testing.T) {
	type change = func(rec *problemRecord, e *aiv1.ProblemStatus)
	prompts := func(ps ...aiv1.Prompt) change {
		return func(rec *problemRecord, _ *aiv1.ProblemStatus) { rec.st.Status.Prompts = ps }
	}
	kind := func(k aiv1.PauseKind) change {
		return func(rec *problemRecord, e *aiv1.ProblemStatus) {
			rec.st.Status.Autopilot.Items[0].Hold.Kind, e.Kind = k, string(k)
		}
	}
	spent := func(rec *problemRecord, _ *aiv1.ProblemStatus) { spendTries(rec, before(30*time.Minute)) }
	acted := func(d time.Duration) change {
		return func(_ *problemRecord, e *aiv1.ProblemStatus) { e.OwnerActedAt = before(d) }
	}
	idle := func(d time.Duration) change {
		return func(_ *problemRecord, e *aiv1.ProblemStatus) { e.OpenedAt, e.LastProgressAt = *before(d), *before(d) }
	}
	noPilot := func(rec *problemRecord, _ *aiv1.ProblemStatus) { rec.pilot = nil }
	broke := func(rec *problemRecord, _ *aiv1.ProblemStatus) {
		rec.pilot.Status.Run.CostUSD = rec.spec.Pilot.MaxBudgetUSD
	}
	netOff := func(rec *problemRecord, _ *aiv1.ProblemStatus) { rec.spec.Pilot.EscalateAfter = &metav1.Duration{} }
	// fixed has #1 on its way since d ago, handed over for why before that.
	fixed := func(d time.Duration, why aiv1.HandOverReason) change {
		return func(rec *problemRecord, e *aiv1.ProblemStatus) {
			rec.st.Status.Autopilot.Items[0].Hold.OnItsWaySince = before(d)
			if why != "" {
				e.HandedOverAt, e.HandedOverFor = before(d+time.Minute), why
			}
		}
	}
	// doNothing is an open question about #1 that recommends its second option.
	doNothing := func(f func(q *aiv1.Prompt)) change {
		q := waitingPrompt(before(time.Minute), nil)
		q.Options[0].Recommended, q.Options[1].Recommended = false, true
		if f != nil {
			f(&q)
		}
		return prompts(q)
	}
	deferred := func(until *metav1.Time) change {
		return func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			rec.tasks[1].Spec.RunRequest = 3
			rec.tasks[1].Status.Run.DeferredUntil = until
			rec.tasks[1].Status.Blocked = &aiv1.BlockedStatus{Reason: aiv1.BlockQuota}
		}
	}
	for name, tc := range map[string]struct {
		changes []change
		want    aiv1.HandOverReason
	}{
		"a try left": {nil, ""},

		"tries used":                        {[]change{spent}, aiv1.HandOverTriesUsed},
		"the last look is due":              {[]change{spent, func(rec *problemRecord, _ *aiv1.ProblemStatus) { rec.pilot.Status.Pilot.Events = nil }}, ""},
		"the last try runs":                 {[]change{spent, func(rec *problemRecord, _ *aiv1.ProblemStatus) { rec.tasks[1].Spec.RunRequest = 3 }}, ""},
		"an owner acted after the last try": {[]change{spent, acted(time.Minute)}, ""},
		"another try after the owner acted": {[]change{spent, acted(40 * time.Minute)}, aiv1.HandOverTriesUsed},

		"budget":                      {[]change{kind(aiv1.PauseBudget)}, aiv1.HandOverOwnersChoice},
		"companion missing":           {[]change{kind(aiv1.PauseCompanionMissing)}, aiv1.HandOverOwnersChoice},
		"budget, but an owner acted":  {[]change{kind(aiv1.PauseBudget), acted(time.Minute)}, ""},
		"held again after they acted": {[]change{kind(aiv1.PauseBudget), idle(3 * time.Hour), acted(90 * time.Minute)}, aiv1.HandOverOwnersChoice},
		"a prompt for an owner":       {[]change{prompts(waitingPrompt(before(time.Minute), nil)), func(rec *problemRecord, _ *aiv1.ProblemStatus) { rec.spec.Pilot.Autonomy = aiv1.PilotPropose }}, aiv1.HandOverOwnersChoice},
		"after /pilot stop": {[]change{prompts(waitingPrompt(before(0), nil)), func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			rec.pilot.Status.Pilot = &aiv1.PilotStatus{AutonomyOverride: &aiv1.PilotAutonomyOverride{Autonomy: aiv1.PilotPropose}}
		}}, aiv1.HandOverOwnersChoice},
		"a prompt not announced yet":   {[]change{prompts(waitingPrompt(before(time.Minute), nil))}, ""},
		"a timed answer":               {[]change{prompts(waitingPrompt(before(time.Hour), before(-time.Hour)))}, ""},
		"a timed answer before others": {[]change{prompts(waitingPrompt(before(3*time.Hour), before(-time.Hour))), spent, broke, idle(3 * time.Hour)}, ""},
		"the announced time lapsed":    {[]change{prompts(lapsed(waitingPrompt(before(2*time.Hour), before(0))))}, aiv1.HandOverOwnersChoice},
		"due, but not taken yet":       {[]change{prompts(waitingPrompt(before(2*time.Hour), before(0)))}, ""},
		"a Desk chat's proposal": {[]change{func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			q := waitingPrompt(before(time.Minute), nil)
			q.Source.Kind, q.Source.Key = aiv1.PromptProposal, "chat/7"
			rec.st.Status.Prompts = []aiv1.Prompt{q}
		}}, ""},
		"a question of its agent": {[]change{func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			rec.tasks[1].Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen, PostedAt: before(time.Minute),
				Source: aiv1.PromptSource{Kind: aiv1.PromptNeedsInput, IssueIID: 1, RunRequest: 2}}}
		}}, aiv1.HandOverOwnersChoice},

		"no pilot":                        {[]change{noPilot}, aiv1.HandOverPilotUnavailable},
		"the pilot may come in this poll": {[]change{noPilot, idle(0)}, ""},
		"the pilot's budget is used up":   {[]change{broke}, aiv1.HandOverPilotUnavailable},
		"its budget of an earlier round": {[]change{broke, func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			rec.pilot.Spec.Source.PilotRound = &aiv1.PilotRound{Number: 2, StartCostUSD: rec.spec.Pilot.MaxBudgetUSD}
		}}, ""},
		"no budget, but a run goes on":  {[]change{broke, func(rec *problemRecord, _ *aiv1.ProblemStatus) { rec.tasks[1].Spec.RunRequest = 3 }}, ""},
		"no budget, but an owner acted": {[]change{broke, acted(time.Minute)}, ""},
		"the assessment failed":         {[]change{func(rec *problemRecord, _ *aiv1.ProblemStatus) { failAssessment(rec, before(time.Minute)) }}, aiv1.HandOverPilotUnavailable},
		"another assessment failed": {[]change{func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			failAssessment(rec, before(time.Minute))
			rec.pilot.Spec.Source.PilotEvents[0].IssueIID = 9
		}}, ""},
		"the run failed after its prompt": {[]change{prompts(func() aiv1.Prompt {
			q := waitingPrompt(before(time.Minute), nil)
			q.Source.Key = "event/stuck/1/sha@4"
			return q
		}()), func(rec *problemRecord, _ *aiv1.ProblemStatus) { failAssessment(rec, before(time.Minute)) }}, ""},

		"nothing moved":                 {[]change{idle(2 * time.Hour)}, aiv1.HandOverNoProgress},
		"not for long enough":           {[]change{idle(2*time.Hour - time.Second)}, ""},
		"the net is off":                {[]change{idle(9 * time.Hour), netOff}, ""},
		"the net is off, tries used":    {[]change{netOff, spent}, aiv1.HandOverTriesUsed},
		"the net is off, owners choose": {[]change{netOff, kind(aiv1.PauseBudget)}, aiv1.HandOverOwnersChoice},
		"the net is off, no pilot":      {[]change{netOff, noPilot}, aiv1.HandOverPilotUnavailable},
		"nothing since the owner acted": {[]change{idle(9 * time.Hour), acted(2 * time.Hour)}, aiv1.HandOverNoProgress},
		"the owner acted since":         {[]change{idle(9 * time.Hour), acted(time.Hour)}, ""},
		"a usage limit ahead":           {[]change{idle(9 * time.Hour), deferred(before(-time.Hour))}, ""},
		"it passed an hour ago":         {[]change{idle(9 * time.Hour), deferred(before(time.Hour))}, ""},
		"it passed 2 hours ago":         {[]change{idle(9 * time.Hour), deferred(before(2 * time.Hour))}, aiv1.HandOverNoProgress},
		"the pilot waits for a limit": {[]change{idle(9 * time.Hour), func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			rec.pilot.Spec.RunRequest, rec.pilot.Status.Run.DeferredUntil = 1, before(-time.Hour)
		}}, ""},

		"tries before choice":       {[]change{spent, kind(aiv1.PauseCIRed), prompts(lapsed(waitingPrompt(before(3*time.Hour), before(time.Hour))))}, aiv1.HandOverTriesUsed},
		"choice before pilot":       {[]change{kind(aiv1.PauseBudget), noPilot}, aiv1.HandOverOwnersChoice},
		"pilot before no progress":  {[]change{noPilot, idle(3 * time.Hour)}, aiv1.HandOverPilotUnavailable},
		"tries before all the rest": {[]change{spent, broke, idle(3 * time.Hour)}, aiv1.HandOverTriesUsed},

		"do nothing": {[]change{doNothing(nil)}, ""},
		"do nothing, on the red branch": {[]change{doNothing(func(q *aiv1.Prompt) {
			q.Source.Kind, q.Source.Key = aiv1.PromptMainHealth, "event/"+aiv1.MainRedEventPrefix+"1@1"
		})}, ""},
		"do nothing, a proposal":          {[]change{doNothing(func(q *aiv1.Prompt) { q.Source.Kind = aiv1.PromptProposal })}, ""},
		"do nothing, nothing moved":       {[]change{doNothing(nil), idle(2 * time.Hour)}, aiv1.HandOverNoProgress},
		"do nothing, the net is off":      {[]change{doNothing(nil), netOff}, aiv1.HandOverOwnersChoice},
		"do nothing, opened again":        {[]change{doNothing(func(q *aiv1.Prompt) { q.Reopened = 1 })}, aiv1.HandOverOwnersChoice},
		"do nothing, tries used":          {[]change{doNothing(nil), spent}, aiv1.HandOverTriesUsed},
		"do nothing, over its budget":     {[]change{doNothing(nil), kind(aiv1.PauseBudget)}, aiv1.HandOverOwnersChoice},
		"do nothing, its answer lapsed":   {[]change{doNothing(func(q *aiv1.Prompt) { q.AnswerAt, q.AnswerLapsed = before(0), true })}, aiv1.HandOverOwnersChoice},
		"steps by hand":                   {[]change{doNothing(func(q *aiv1.Prompt) { q.Options[1].Steps = "Set the secret." })}, aiv1.HandOverOwnersChoice},
		"a question that recommends none": {[]change{doNothing(func(q *aiv1.Prompt) { q.Options[1].Recommended = false })}, aiv1.HandOverOwnersChoice},
		"an agent recommends an option": {[]change{func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			q := waitingPrompt(before(time.Minute), nil)
			q.Source, q.Options[0].Actions = aiv1.PromptSource{Kind: aiv1.PromptNeedsInput, IssueIID: 1, RunRequest: 2}, nil
			rec.spec.Pilot.AnswerAfter = &metav1.Duration{}
			rec.tasks[1].Status.Prompts = []aiv1.Prompt{q}
		}}, aiv1.HandOverOwnersChoice},
		"do nothing, a to-do is open": {[]change{func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			doNothing(nil)(rec, nil)
			by := waitingPrompt(before(time.Hour), nil)
			by.ID, by.State, by.Options[0].Actions, by.Options[0].Steps = "Q0", aiv1.PromptAnswered, nil, "Set the secret."
			by.Answer = &aiv1.PromptAnswer{OptionID: "A"}
			rec.st.Status.Prompts = append(rec.st.Status.Prompts, by)
		}}, aiv1.HandOverToDo},

		"on its way":                        {[]change{spent, broke, fixed(time.Minute, "")}, ""},
		"on its way, handed over before":    {[]change{fixed(time.Minute, aiv1.HandOverOwnersChoice)}, ""},
		"on its way, nothing moved before":  {[]change{idle(9 * time.Hour), fixed(time.Minute, aiv1.HandOverNoProgress)}, ""},
		"on its way, its pipeline is stuck": {[]change{idle(9 * time.Hour), fixed(2*time.Hour, "")}, aiv1.HandOverNoProgress},
		"on its way, stuck, the net is off": {[]change{netOff, idle(9 * time.Hour), fixed(2*time.Hour, "")}, ""},
		"on its way, its pipeline moved":    {[]change{idle(time.Hour), fixed(3*time.Hour, aiv1.HandOverNoProgress)}, ""},
		"on its way, a question is open":    {[]change{prompts(lapsed(waitingPrompt(before(2*time.Hour), before(time.Hour)))), fixed(time.Minute, "")}, ""},
		"on its way, left by an owner":      {[]change{idle(9 * time.Hour), fixed(3*time.Hour, ""), func(_ *problemRecord, e *aiv1.ProblemStatus) { e.LeftByOwner = true }}, ""},
		"the fix of the red branch":         {[]change{kind(aiv1.PauseMainRed), fixed(time.Minute, aiv1.HandOverTriesUsed)}, aiv1.HandOverTriesUsed},

		"left by an owner": {[]change{spent, func(_ *problemRecord, e *aiv1.ProblemStatus) { e.LeftByOwner = true }}, ""},
		"an owner's pause": {[]change{spent, func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			rec.st.Status.Autopilot.Phase, rec.st.Status.Autopilot.PauseKind = aiv1.AutopilotPaused, aiv1.PauseOwner
		}}, ""},
		"handed over before": {[]change{func(_ *problemRecord, e *aiv1.ProblemStatus) {
			e.HandedOverAt, e.HandedOverFor = before(time.Minute), aiv1.HandOverNoProgress
		}}, aiv1.HandOverNoProgress},
	} {
		t.Run(name, func(t *testing.T) {
			rec, e := heldRecord()
			for _, c := range tc.changes {
				c(rec, e)
			}
			if got := rec.handOver(*e); got != tc.want {
				t.Fatalf("handed over for %q, want %q", got, tc.want)
			}
		})
	}
}

// The milestone's own problems, and those of an issue that is not held.
func TestHandOverWithoutAHold(t *testing.T) {
	rec, e := heldRecord()
	ap := rec.st.Status.Autopilot
	ap.Items[0].Hold = nil
	ap.Phase, ap.PausedAt, ap.PauseKind = aiv1.AutopilotPaused, before(time.Hour), aiv1.PauseEmptyPlan
	e.IssueIID, e.Kind = 0, string(aiv1.PauseEmptyPlan)
	if got := rec.handOver(*e); got != aiv1.HandOverOwnersChoice {
		t.Fatalf("an empty plan: %q", got)
	}
	// The question about the red default branch is about the pause for it.
	ap.PauseKind, e.Kind = aiv1.PauseMainRed, string(aiv1.PauseMainRed)
	q := lapsed(waitingPrompt(before(2*time.Hour), before(0)))
	q.Source = aiv1.PromptSource{Kind: aiv1.PromptMainHealth, IssueIID: 40, Key: "event/main-red/40@1"}
	rec.st.Status.Prompts = []aiv1.Prompt{q}
	if got := rec.handOver(*e); got != aiv1.HandOverOwnersChoice {
		t.Fatalf("a red default branch: %q", got)
	}
	// A planning run that is tried again by itself.
	rec.st.Status.Prompts, e.LastProgressAt = nil, *before(9 * time.Hour)
	rec.st.Status.Run = aiv1.RunStatus{LastResult: aiv1.RunResultFailed, BlockReason: aiv1.BlockInfra, ObservedRunRequest: 1, LastActivityTime: before(time.Minute)}
	if got := rec.handOver(*e); got != "" {
		t.Fatalf("the retry of the planning is ahead: %q", got)
	}

	for name, set := range map[string]func(*aiv1.AgentTask, *aiv1.ProblemStatus){
		"blocked": func(t *aiv1.AgentTask, e *aiv1.ProblemStatus) {
			t.Status.Blocked, e.Kind = &aiv1.BlockedStatus{Reason: aiv1.BlockInfra, Since: *before(time.Minute)}, "blocked"
		},
		"stalled": func(t *aiv1.AgentTask, e *aiv1.ProblemStatus) {
			meta.SetStatusCondition(&t.Status.Conditions, metav1.Condition{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue, LastTransitionTime: *before(time.Minute)})
			t.Spec.RunRequest, t.Status.Run.ActiveRunRequest, e.Kind = 3, 3, string(aiv1.PauseStalled)
		},
	} {
		rec, e := heldRecord()
		rec.st.Status.Autopilot.Items[0].Hold, rec.pilot, e.OwnerActedAt = nil, nil, before(30*time.Minute)
		set(rec.tasks[1], e)
		if got := rec.handOver(*e); got != aiv1.HandOverPilotUnavailable {
			t.Errorf("%s after the owner acted: %q", name, got)
		}
		e.OwnerActedAt = before(0)
		if got := rec.handOver(*e); got != "" {
			t.Errorf("%s before the owner acted: %q", name, got)
		}
	}
}

func TestDoNothingLeavesTheProblem(t *testing.T) {
	left := func(t *testing.T) (*problemRecord, aiv1.ProblemStatus) {
		rec, _ := heldRecord()
		spendTries(rec, before(30*time.Minute))
		q := waitingPrompt(before(20*time.Minute), nil)
		q.State, q.Answer = aiv1.PromptAnswered, &aiv1.PromptAnswer{OptionID: "B", By: "ada", At: *before(0)}
		rec.st.Status.Prompts = []aiv1.Prompt{q}
		rec.st.Status.Problems[0].Kind = string(aiv1.PauseCIRed)
		rec.st.Status.Problems = rec.next()
		e := rec.st.Status.Problems[0]
		if !e.LeftByOwner || e.HandedOverAt != nil || e.HandedOverFor != "" || e.NoteURL != "" || e.OwnerActedAt == nil {
			t.Fatalf("left, and no longer handed over: %+v", e)
		}
		return rec, e
	}
	poll := func(rec *problemRecord, d time.Duration) aiv1.ProblemStatus {
		rec.now = metav1.NewTime(rec.now.Add(d))
		rec.st.Status.Problems = rec.next()
		return rec.st.Status.Problems[0]
	}
	rec, _ := left(t)
	rec.tasks[1].Status.CI.PipelineID = 8 // progress, but no push or run
	if e := poll(rec, 9*time.Hour); !e.LeftByOwner || e.HandedOverAt != nil {
		t.Fatalf("nothing hands it over: %+v", e)
	}
	for name, change := range map[string]func(*problemRecord){
		"push": func(rec *problemRecord) { rec.tasks[1].Status.Run.PushedSHA = "sha2" },
		"run":  func(rec *problemRecord) { rec.tasks[1].Spec.RunRequest = 3 },
		"kind": func(rec *problemRecord) { rec.st.Status.Autopilot.Items[0].Hold.Kind = aiv1.PauseFindings },
	} {
		rec, _ := left(t)
		change(rec)
		if e := poll(rec, time.Minute); e.LeftByOwner || e.HandedOverAt != nil {
			t.Errorf("%s: the operator works on it again: %+v", name, e)
		}
		if e := poll(rec, 3*time.Hour); e.HandedOverFor != aiv1.HandOverNoProgress {
			t.Errorf("%s: handed over when it does not move: %+v", name, e)
		}
	}
	rec, _ = left(t)
	q := waitingPrompt(before(0), nil)
	q.ID, q.State, q.Answer = "Q2", aiv1.PromptAnswered, &aiv1.PromptAnswer{OptionID: "A", By: "ada", At: *before(-time.Minute)}
	rec.st.Status.Prompts = append(rec.st.Status.Prompts, q)
	if e := poll(rec, time.Minute); e.LeftByOwner {
		t.Fatalf("an answer that runs something takes it back: %+v", e)
	}
}

// A fix by hand ends the hand-over like any other answer, but the problem is
// not left: when nothing moves, the owners hear again.
func TestFixByHandIsNotDoNothing(t *testing.T) {
	rec, _ := heldRecord()
	spendTries(rec, before(30*time.Minute))
	rec.st.Status.Problems[0].Kind = string(aiv1.PauseCIRed)
	rec.st.Status.Problems[0].HandedOverAt, rec.st.Status.Problems[0].HandedOverFor = before(20*time.Minute), aiv1.HandOverTriesUsed
	q := waitingPrompt(before(20*time.Minute), nil)
	q.Options = append(q.Options, aiv1.PromptOption{ID: "C", Label: "Raise the limit", Steps: "Set `memory: 2Gi`."})
	q.State, q.Answer = aiv1.PromptAnswered, &aiv1.PromptAnswer{OptionID: "C", By: "ada", At: *before(0)}
	rec.st.Status.Prompts = []aiv1.Prompt{q}
	rec.st.Status.Problems = rec.next()
	if e := rec.st.Status.Problems[0]; e.LeftByOwner || e.HandedOverFor != aiv1.HandOverToDo || e.OwnerActedAt == nil {
		t.Fatalf("an owner does it, and it is not left: %+v", e)
	}
	at := rec.st.Status.Problems[0].HandedOverAt
	rec.now = metav1.NewTime(rec.now.Add(3 * time.Hour))
	if e := rec.next()[0]; e.HandedOverFor != aiv1.HandOverToDo || !e.HandedOverAt.Equal(at) {
		t.Fatalf("not asked again because nothing moves: %+v", e)
	}
	// A new cause asks the owners also while they work on it.
	news := *rec.next()[0].DeepCopy()
	failAssessment(rec, before(-time.Hour))
	rec.pilot.Spec.Source.PilotEvents[0].Key = "stuck/1/sha~3"
	if why := rec.handOver(news); why != aiv1.HandOverPilotUnavailable {
		t.Fatalf("a failed assessment since: %q", why)
	}
	rec.pilot.Status.Run = aiv1.RunStatus{}
	// Once it is over, the usual reasons count again.
	rec.st.Status.Prompts[0].Answer.StepsDone = &aiv1.PromptStepsDone{At: rec.now}
	if e := rec.next()[0]; e.HandedOverFor == aiv1.HandOverToDo {
		t.Fatalf("the to-do is over: %+v", e)
	}
}

// wantHandOver fails unless task's problem iid is handed over for want ("":
// not at all).
func (e *projectEnv) wantHandOver(what, task string, iid int64, want aiv1.HandOverReason) {
	e.t.Helper()
	if p := e.problemOn(task, iid); p.HandedOverFor != want || (p.HandedOverAt != nil) != (want != "") {
		e.t.Fatalf("%s: handed over for %q at %v, want %q", what, p.HandedOverFor, p.HandedOverAt, want)
	}
}

// Milestone scenario 5: what nothing moves for 2 hours is handed over, in the
// queue as on a milestone, and an owner's command takes that back.
func TestHandOverAfterTwoHoursWithoutProgress(t *testing.T) {
	for name, start := range map[string]func(t *testing.T) (e *projectEnv, holder string, iid int64, owner gitlab.User){
		"queue": func(t *testing.T) (*projectEnv, string, int64, gitlab.User) {
			e, _ := heldLoose(t)
			return e, queueTaskName, 350, bob
		},
		"milestone": func(t *testing.T) (*projectEnv, string, int64, gitlab.User) {
			e := newManagedEnv(t)
			e.redRun(1, "sha1")
			e.reconcile()
			return e, specTaskName, 1, alice
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, holder, iid, owner := start(t)
			e.reconcile()
			e.wantHandOver("a try is left", holder, iid, "")
			moved := e.problemOn(holder, iid).LastProgressAt
			e.later(moved.Add(2*time.Hour - time.Minute).Sub(e.gl.Clock))
			e.wantHandOver("before 2 h", holder, iid, "")
			e.later(time.Minute)
			e.wantHandOver("after 2 h", holder, iid, aiv1.HandOverNoProgress)
			at := e.problemOn(holder, iid).HandedOverAt
			e.later(time.Hour)
			if got := e.problemOn(holder, iid).HandedOverAt; !got.Equal(at) {
				t.Fatalf("handed over once: %v, then %v", at, got)
			}

			e.gl.AddNote(iid, owner, "/agent use a fixed clock")
			e.later(time.Minute)
			if p := e.problemOn(holder, iid); p.OwnerActedAt == nil {
				t.Fatalf("the command counts: %+v", p)
			}
			e.wantHandOver("its run is ahead", holder, iid, "")
			e.redRun(iid, "sha-again") // and did not help
			e.later(time.Minute)
			e.wantHandOver("an owner acted", holder, iid, "")
			e.later(time.Minute)
			e.wantHandOver("the poll after", holder, iid, "")
			e.later(2 * time.Hour)
			e.wantHandOver("2 h after the owner", holder, iid, aiv1.HandOverNoProgress)
		})
	}
}

// The hand-over for lack of progress comes at problem.IdleSince plus
// escalateAfter to the second, which is the time the Desk shows.
func TestHandOverAtTheSharedClock(t *testing.T) {
	for name, change := range map[string]func(rec *problemRecord, e *aiv1.ProblemStatus){
		"the last progress": func(*problemRecord, *aiv1.ProblemStatus) {},
		"an owner acted":    func(_ *problemRecord, e *aiv1.ProblemStatus) { e.OwnerActedAt = before(10 * time.Minute) },
		"a usage limit": func(rec *problemRecord, _ *aiv1.ProblemStatus) {
			rec.tasks[1].Spec.RunRequest = 3
			rec.tasks[1].Status.Run.DeferredUntil = before(-5 * time.Hour)
		},
	} {
		t.Run(name, func(t *testing.T) {
			rec, e := heldRecord()
			change(rec, e)
			at := problem.IdleSince(rec.spec, *e, []*aiv1.AgentTask{rec.pilot, rec.tasks[1]}).Add(rec.spec.Pilot.EscalateAfterOf())
			rec.now = metav1.NewTime(at.Add(-time.Second))
			if got := rec.handOver(*e); got != "" {
				t.Errorf("a second before: %q", got)
			}
			rec.now = metav1.NewTime(at)
			if got := rec.handOver(*e); got != aiv1.HandOverNoProgress {
				t.Errorf("at %v: %q, want %q", at, got, aiv1.HandOverNoProgress)
			}
		})
	}
}

func TestEscalateAfterZeroTurnsNoProgressOff(t *testing.T) {
	e, _ := heldLoose(t)
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.EscalateAfter = &metav1.Duration{} })
	e.later(24 * time.Hour)
	e.wantHandOver("no net", queueTaskName, 350, "")
}

func TestUsageLimitIsNoStandstill(t *testing.T) {
	e, _ := heldLoose(t)
	e.reconcile()
	task := e.taskOf(350)
	request := e.implTaskOf(350).Spec.RunRequest
	e.patchStatus(task, func(s *aiv1.AgentTaskStatus) {
		s.Run.ObservedRunRequest = request - 1 // the run waits for the limit
		s.Run.DeferredUntil = &metav1.Time{Time: e.gl.Clock.Add(5 * time.Hour)}
	})
	e.later(time.Minute)
	e.later(5*time.Hour - 2*time.Minute)
	e.wantHandOver("before the limit ends", queueTaskName, 350, "")
}

func TestPromptsOfAProblem(t *testing.T) {
	prompt := func(kind aiv1.PromptKind, iid int64, key string) aiv1.Prompt {
		return aiv1.Prompt{Source: aiv1.PromptSource{Kind: kind, IssueIID: iid, Key: key}}
	}
	for name, tc := range map[string]struct {
		iid         int64
		kind        aiv1.PauseKind
		q           aiv1.Prompt
		about, acts bool
	}{
		"the milestone's assessment":     {0, aiv1.PauseStuck, prompt(aiv1.PromptAssessment, 0, "event/pause-ab@1"), true, true},
		"another issue's assessment":     {0, aiv1.PauseStuck, prompt(aiv1.PromptAssessment, 1, "event/stuck/1/sha@1"), false, false},
		"a proposal from a comment":      {0, aiv1.PauseBudget, prompt(aiv1.PromptProposal, 0, "note/9"), false, false},
		"one from a comment on an issue": {1, aiv1.PauseCIRed, prompt(aiv1.PromptProposal, 1, "note/9"), true, true},
		"one from a chat on an issue":    {1, aiv1.PauseCIRed, prompt(aiv1.PromptProposal, 1, "chat/9"), false, true},
		"a flaky job":                    {0, aiv1.PauseBudget, prompt(aiv1.PromptMainHealth, 0, "event/flaky/7@1"), false, false},
		"a flaky job, a red branch":      {0, aiv1.PauseMainRed, prompt(aiv1.PromptMainHealth, 0, "event/flaky/7@1"), false, false},
		"the red branch, its pause":      {0, aiv1.PauseMainRed, prompt(aiv1.PromptMainHealth, 40, "event/main-red/40@1"), true, true},
		"the red branch, another pause":  {0, aiv1.PauseBudget, prompt(aiv1.PromptMainHealth, 40, "event/main-red/40@1"), false, false},
		"the red branch, its issue":      {40, aiv1.PauseStuck, prompt(aiv1.PromptMainHealth, 40, "event/main-red/40@1"), true, true},
		"the budget":                     {0, aiv1.PauseBudget, prompt(aiv1.PromptBudget, 0, "budget"), false, true},
		"the budget, another pause":      {0, aiv1.PauseStuck, prompt(aiv1.PromptBudget, 0, "budget"), false, false},
		"a companion":                    {0, aiv1.PauseCompanionMissing, prompt(aiv1.PromptCompanionMissing, 0, "c"), false, true},
	} {
		e := aiv1.ProblemStatus{IssueIID: tc.iid, Kind: string(tc.kind)}
		if about, acts := problem.About(e, tc.q), problem.ActsOn(e, tc.q); about != tc.about || acts != tc.acts {
			t.Errorf("%s: about %v, acts on it %v, want %v and %v", name, about, acts, tc.about, tc.acts)
		}
	}
}

// Whatever an owner answers to a proposal the pilot made of another comment,
// the milestone's problem stays handed over.
func TestAnswerToAnotherQuestionKeepsTheHandOver(t *testing.T) {
	for _, option := range []string{"A", "B"} {
		t.Run(option, func(t *testing.T) {
			e := newAnswerEnv(t)
			pass := timedClock(e)
			opened := metav1.NewTime(e.r.now())
			e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
				s.Problems = []aiv1.ProblemStatus{{IssueIID: 0, Kind: string(aiv1.PauseBudget), OpenedAt: opened, LastProgressAt: opened,
					HandedOverAt: &opened, HandedOverFor: aiv1.HandOverOwnersChoice, NoteURL: "https://gitlab.example/note"}}
			})
			st := e.task(specTaskName)
			p := flakyPrompt()
			p.Source = aiv1.PromptSource{Kind: aiv1.PromptProposal, Key: "note/9"}
			e.flakyIssue(40, 2)
			q := e.addPrompt(st, st, p)
			pass(time.Minute)
			project, coord := e.project(), e.pilot()
			if reply, ok, err := e.r.answerPrompt(e.ctx, &project, project.Spec.WithDefaults(), st, &coord, "alice", 0,
				chatcmd.Command{Prompt: q.ID, Option: option}, "desk"); err != nil || !ok {
				t.Fatalf("answered: %q %v", reply, err)
			}
			got := e.problemOn(specTaskName, 0)
			(problemRecord{st: e.task(specTaskName)}).answers(&got)
			if got.HandedOverAt == nil || got.NoteURL == "" || got.LeftByOwner || got.OwnerActedAt != nil {
				t.Fatalf("still handed over: %+v", got)
			}
		})
	}
}

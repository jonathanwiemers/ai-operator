package controller

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// handOver is handOverCause, or HandOverToDo while an owner does the fix by hand
// they chose: then only a new cause asks them anything, not that nothing moves.
func (p problemRecord) handOver(e aiv1.ProblemStatus) aiv1.HandOverReason {
	if at := problem.FixedAt(p.st, e.IssueIID); at != nil && e.Kind != string(aiv1.PauseMainRed) {
		return p.handOverFixed(e, at.Time)
	}
	toDo := problem.ToDo(e, p.st.Status.Prompts) != nil
	if e.HandedOverFor == aiv1.HandOverToDo {
		clearHandOver(&e) // decided anew on each poll
	}
	why := p.handOverCause(e)
	if toDo && (why == "" || why == aiv1.HandOverNoProgress) {
		return aiv1.HandOverToDo
	}
	return why
}

// handOverFixed is handOver of a problem whose issue is on its way since at:
// it needs nobody, whatever it was handed over for before, unless its pipeline
// does not move for pilot.escalateAfter. That counts from at, so an older
// hand-over is taken back, and ends once the pipeline moves.
func (p problemRecord) handOverFixed(e aiv1.ProblemStatus, at time.Time) aiv1.HandOverReason {
	if e.LeftByOwner || ownerPaused(p.st.Status.Autopilot) || slices.ContainsFunc(p.openPrompts(e), problem.AnswerAhead) {
		return ""
	}
	if idle := p.idleSince(e); idle.After(at) {
		at = idle
	}
	if after := p.spec.Pilot.EscalateAfterOf(); after > 0 && p.now.Sub(at) >= after {
		return aiv1.HandOverNoProgress
	}
	return ""
}

// handOverCause is why problem e is handed over to the owners as of now, "" while
// the operator or its pilot works on it: the first true reason. Everything
// else reads what it decided from the entry. A hand-over stays until an owner
// acts or the problem ends; only a new timed answer takes it back, an owner's
// pause that began before they were told, and a fix on its way (handOver). A
// reason
// whose cause is not newer than the owner's last action does not count again.
func (p problemRecord) handOverCause(e aiv1.ProblemStatus) aiv1.HandOverReason {
	ap := p.st.Status.Autopilot
	prompts := p.openPrompts(e)
	switch {
	case slices.ContainsFunc(prompts, problem.AnswerAhead):
		return ""
	case e.NoteURL == "" && ownerPaused(ap) && !p.isRed(e.IssueIID):
		return "" // not told yet: the pilot looks again after the pause
	case e.HandedOverAt != nil:
		return e.HandedOverFor
	case e.LeftByOwner, ownerPaused(ap) && !p.isRed(e.IssueIID):
		return ""
	case e.Kind == string(aiv1.PauseMainRed) && !p.isRed(e.IssueIID) && (p.redElsewhere || p.redOpen()):
		return "" // it waits for the default branch, whose own entry is handed over
	}
	news := func(cause time.Time) bool { return e.OwnerActedAt == nil || cause.After(e.OwnerActedAt.Time) }
	t := p.triesOf(e)
	if p.pilot != nil && triesUsed(t, p.spec.Pilot.MaxTriesPerProblem) &&
		!lastLookDue(p.spec, p.st, p.pilot, p.tasks[e.IssueIID], t, e.IssueIID, e.Kind, p.now.Time) {
		var last time.Time
		if t.LastAt != nil {
			last = t.LastAt.Time
		}
		if news(last) {
			return aiv1.HandOverTriesUsed
		}
	}
	since := p.troubleSince(e)
	if problem.OwnersKind(e.Kind) && news(since) {
		return aiv1.HandOverOwnersChoice
	}
	if slices.ContainsFunc(prompts, func(q aiv1.Prompt) bool {
		asked, owners := p.ownersPrompt(q)
		return owners && news(asked)
	}) {
		return aiv1.HandOverOwnersChoice
	}
	if !p.underWay(e, t) {
		if failed, at := p.assessmentFailed(e, t); failed && news(at) || p.noPilot(e) && news(since) {
			return aiv1.HandOverPilotUnavailable
		}
	}
	if after := p.spec.Pilot.EscalateAfterOf(); after > 0 && p.now.Sub(p.idleSince(e)) >= after {
		return aiv1.HandOverNoProgress
	}
	return ""
}

// openPrompts are the open prompts about e, with the questions of its agent.
func (p problemRecord) openPrompts(e aiv1.ProblemStatus) []aiv1.Prompt {
	var out []aiv1.Prompt
	for _, q := range p.st.Status.Prompts {
		if !q.State.Closed() && problem.About(e, q) {
			out = append(out, q)
		}
	}
	if t := p.tasks[e.IssueIID]; t != nil {
		out = append(out, openQuestions(t)...)
	}
	return out
}

// ownersPrompt reports whether only an owner answers open prompt q, and since
// when: its post, or the announced time that passed without the answer. One
// that was not announced yet, though it can be, is none, nor is one that
// recommends doing nothing (recommendsNothing).
func (p problemRecord) ownersPrompt(q aiv1.Prompt) (since time.Time, ok bool) {
	switch {
	case q.PostedAt == nil, p.recommendsNothing(q):
		return time.Time{}, false
	case q.AnswerAt != nil:
		return q.AnswerAt.Time, q.AnswerLapsed
	}
	holder := p.st
	if q.Source.Kind == aiv1.PromptNeedsInput {
		holder = p.tasks[q.Source.IssueIID]
	}
	return q.PostedAt.Time, holder != nil && waitsForOwner(p.spec, holder, p.pilot, p.tasks, q) != ""
}

// recommendsNothing reports whether question q of the pilot recommends doing
// nothing, which is no reason to hand its problem over: it can be answered, and
// pilot.escalateAfter hands the problem over if nothing moves. Without that
// limit it asks the owners at once, as does one they opened again. So does a
// question of an agent, whose options never have actions: the agent waits.
func (p problemRecord) recommendsNothing(q aiv1.Prompt) bool {
	if !slices.Contains([]aiv1.PromptKind{aiv1.PromptAssessment, aiv1.PromptMainHealth, aiv1.PromptProposal}, q.Source.Kind) ||
		p.spec.Pilot.EscalateAfterOf() <= 0 || q.Reopened > 0 || q.AnswerLapsed {
		return false
	}
	o := q.Recommended()
	return o != nil && o.DoesNothing()
}

// triesOf are the pilot's tries on e. Those on a red default branch can count
// on its issue.
func (p problemRecord) triesOf(e aiv1.ProblemStatus) aiv1.PilotTries {
	return triesOn(p.tries, problemKey(e.IssueIID, e.Kind), p.redIssue)
}

// troubleSince is when what is wrong with e now began, which can be after it
// opened: its hold, the pause over it, or its task's block or stall.
func (p problemRecord) troubleSince(e aiv1.ProblemStatus) time.Time {
	ap, t := p.st.Status.Autopilot, p.tasks[e.IssueIID]
	if h := heldItem(ap, e.IssueIID); h != nil {
		return h.Hold.Since.Time
	}
	if ap.Phase == aiv1.AutopilotPaused && ap.PausedAt != nil && aiv1.ProblemIssue(ap) == e.IssueIID {
		return ap.PausedAt.Time
	}
	if t != nil {
		if t.Status.Blocked != nil {
			return t.Status.Blocked.Since.Time
		}
		if c := meta.FindStatusCondition(t.Status.Conditions, aiv1.ConditionStalled); c != nil && isStalled(t) {
			return c.LastTransitionTime.Time
		}
	}
	return e.OpenedAt.Time
}

// underWay reports whether something still works on e without the pilot: a
// run, a pipeline, a retry that comes by itself, or the last try.
func (p problemRecord) underWay(e aiv1.ProblemStatus, t aiv1.PilotTries) bool {
	task := p.tasks[e.IssueIID]
	return p.moves(e.IssueIID) || task != nil && !isStalled(task) && (task.RunPending() || waitEnds(task)) ||
		t.Seq > 0 && !tryOver(p.spec, p.st, task, t, e.IssueIID, e.Kind, p.now.Time)
}

// noPilot reports whether no pilot can look at e: there is none, or its budget
// (the queue's: of the round) is used up. The poll that opens the problem may
// be the one that creates the pilot.
func (p problemRecord) noPilot(e aiv1.ProblemStatus) bool {
	if p.pilot == nil {
		return e.OpenedAt.Before(&p.now)
	}
	left := aiv1.BudgetLeft(p.spec.Pilot.MaxBudgetUSD, p.pilot.Status.Run.CostUSD, 0)
	if rd := p.pilot.Spec.Source.PilotRound; rd != nil && p.pilot.Spec.QueueTask != "" {
		left += aiv1.CostOf(rd.StartCostUSD)
	}
	return left < 0.01 // the runner's bound (pilotLeft)
}

// assessmentFailed reports whether the pilot's last run failed and left the
// newest event about e, whose tries are t, without a prompt; at is its end.
func (p problemRecord) assessmentFailed(e aiv1.ProblemStatus, t aiv1.PilotTries) (failed bool, at time.Time) {
	if p.pilot == nil {
		return false, at
	}
	run := p.pilot.Status.Run
	if p.pilot.RunPending() || run.LastResult != aiv1.RunResultFailed || run.LastActivityTime == nil {
		return false, at
	}
	return slices.ContainsFunc(p.pilot.Spec.Source.PilotEvents, func(ev aiv1.PilotEvent) bool {
		if ev.Request != run.ObservedRunRequest || !strings.HasSuffix(ev.Key, againKey("", t.Seq)) ||
			eventKind(p.st, p.tasks[ev.IssueIID], ev) != e.Kind || ev.IssueIID != e.IssueIID && e.Kind != string(aiv1.PauseMainRed) {
			return false
		}
		source := fmt.Sprintf("event/%s@%d", ev.Key, ev.Request)
		return !slices.ContainsFunc(p.st.Status.Prompts, func(q aiv1.Prompt) bool { return q.Source.Key == source })
	}), run.LastActivityTime.Time
}

// idleSince is since when nothing moves on e (problem.IdleSince).
func (p problemRecord) idleSince(e aiv1.ProblemStatus) time.Time {
	waiting := []*aiv1.AgentTask{p.pilot, p.tasks[e.IssueIID]}
	if e.IssueIID == 0 {
		waiting = append(waiting, p.st)
		for _, it := range p.items() {
			if it.State == aiv1.AutopilotItemActive {
				waiting = append(waiting, p.tasks[it.IID])
			}
		}
	}
	return problem.IdleSince(p.spec, e, waiting)
}

// lastLookDue reports whether pilot coord has yet to look at issue iid's
// problem of kind after its last try (t): the try has not ended, or the look is
// not handed to it, not over or not put to the owners.
func lastLookDue(spec aiv1.AgentProjectSpec, st, coord, task *aiv1.AgentTask, t aiv1.PilotTries, iid int64, kind string, now time.Time) bool {
	if t.Seq == 0 || t.Count < spec.Pilot.MaxTriesPerProblem {
		return false
	}
	if !tryOver(spec, st, task, t, iid, kind, now) {
		return true
	}
	look := func(key string) bool {
		return (strings.Contains(key, fmt.Sprintf("/%d/", iid)) || kind == string(aiv1.PauseMainRed) && strings.HasPrefix(key, aiv1.MainRedEventPrefix)) &&
			strings.HasSuffix(key, againKey("", t.Seq))
	}
	if i := slices.IndexFunc(coord.Spec.Source.PilotEvents, func(ev aiv1.PilotEvent) bool { return look(ev.Key) }); i >= 0 &&
		coord.Spec.Source.PilotEvents[i].Request > coord.Status.Run.ObservedRunRequest {
		return true
	}
	ps := cmp.Or(coord.Status.Pilot, &aiv1.PilotStatus{})
	return !slices.ContainsFunc(ps.Events, look) || len(ps.Proposed) > 0
}

// clearHandOver forgets that e was handed over.
func clearHandOver(e *aiv1.ProblemStatus) {
	e.HandedOverAt, e.HandedOverFor, e.NoteURL, e.NoteHash = nil, "", "", ""
}

// ownerActedOn records on e that an owner acted on it at at: the operator
// works on it again.
func ownerActedOn(e *aiv1.ProblemStatus, at metav1.Time) {
	e.OwnerActedAt, e.LeftByOwner = &at, false
	if e.LastProgressAt.Before(&at) {
		e.LastProgressAt = at
	}
	clearHandOver(e)
}

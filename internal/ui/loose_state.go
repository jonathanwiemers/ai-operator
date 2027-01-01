package ui

import (
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// LooseSection is the part of the Loose issues tab an issue or a problem is
// in: exactly one.
type LooseSection string

const (
	// LooseSectionNeedsYou: its problem is handed over or left by an owner, or it has
	// a question that waits for an owner.
	LooseSectionNeedsYou LooseSection = "needsYou"
	// LooseSectionOnIt: the operator works on its problem or answers its question.
	LooseSectionOnIt LooseSection = "onIt"
	// LooseSectionWorking: active, without a problem or a question, or its
	// problem is fixed and only the pipeline has to end.
	LooseSectionWorking LooseSection = "working"
	// LooseSectionNext: pending, without a problem or a question.
	LooseSectionNext LooseSection = "next"
	// LooseSectionFinished: merged or left, whatever else is recorded.
	LooseSectionFinished LooseSection = "finished"
)

// LooseWait is what an active issue without a run in progress waits for.
type LooseWait string

const (
	// LooseWaitUsageLimit: its run is held by the usage cap or deferred by a
	// limit; until is the end.
	LooseWaitUsageLimit LooseWait = "usageLimit"
	// LooseWaitSlot: its run waits for a run slot or room on a node.
	LooseWaitSlot LooseWait = "slot"
	// LooseWaitCI: the pipeline of its last push.
	LooseWaitCI LooseWait = "ci"
	// LooseWaitMerge: ready, it waits for its turn to merge, or is rebased.
	LooseWaitMerge LooseWait = "merge"
	// LooseWaitReview: its merge request waits for the review.
	LooseWaitReview LooseWait = "review"
	// LooseWaitOperator: the operator's next check.
	LooseWaitOperator LooseWait = "operator"
)

// LooseDoing is what happens with an active issue: Step while a run is in
// progress, else Wait.
type LooseDoing struct {
	Step string    `json:"step,omitempty"`
	Wait LooseWait `json:"wait,omitempty"`
	// Since is when the step or the wait began, Until when the wait ends;
	// unset when not known.
	Since *metav1.Time `json:"since,omitempty"`
	Until *metav1.Time `json:"until,omitempty"`
	// CI and PipelineURL are the pipeline of the pushed head, unset until the
	// operator follows it.
	CI          aiv1.CIState `json:"ci,omitempty" tstype:"aiv1.CIState"`
	PipelineURL string       `json:"pipelineURL,omitempty"`
	// LiveTask is the task whose run is in progress.
	LiveTask string `json:"liveTask,omitempty"`
}

// LooseBlock is why the queue starts nothing.
type LooseBlock string

const (
	LooseBlockedPaused   LooseBlock = "paused"
	LooseBlockedFrozen   LooseBlock = "frozen"
	LooseBlockedSlots    LooseBlock = "slots"
	LooseBlockedUsageCap LooseBlock = "usageCap"
)

// looseState holds what decides the sections of a loose issues queue.
type looseState struct {
	items    map[int64]aiv1.AutopilotItemState
	problems map[int64]aiv1.ProblemStatus
	// asks are the issues with an open question or a to-do of the Queue task that belongs
	// to no problem; true: one of them waits for an owner. 0 is the queue.
	asks map[int64]bool
	// fixed are the issues whose cause is fixed (problem.OnItsWay): true while
	// only their pipeline is in the way, false in the queue's own pause.
	fixed map[int64]bool
}

func looseStateOf(qt *aiv1.AgentTask, tasks []aiv1.AgentTask, now time.Time) looseState {
	s := looseState{items: map[int64]aiv1.AutopilotItemState{}, problems: map[int64]aiv1.ProblemStatus{}, asks: map[int64]bool{}, fixed: map[int64]bool{}}
	if st := qt.Status.Autopilot; st != nil {
		for _, it := range st.Items {
			s.items[it.IID] = it.State
			if problem.OnItsWay(qt, it.IID) {
				s.fixed[it.IID] = onItsWay(qt, it.IID) != nil
			}
		}
	}
	for _, e := range openProblems(qt, func(iid int64) *aiv1.AgentTask { return issueTask(tasks, iid) }, now) {
		s.problems[e.IssueIID] = e
	}
	for _, q := range qt.Status.Prompts {
		if (!q.State.Closed() || q.ToDo() != nil) && !s.belongs(q) {
			iid := q.Source.IssueIID
			s.asks[iid] = s.asks[iid] || !problem.AnswerAhead(q)
		}
	}
	return s
}

// belongs reports whether q acts on an open problem, which stands for it.
func (s looseState) belongs(q aiv1.Prompt) bool {
	for _, e := range s.problems {
		if problem.ActsOn(e, q) {
			return true
		}
	}
	return false
}

// section is the section of issue iid, or of the queue's own problem (0).
// Whether a problem is handed over is only read here, never decided.
func (s looseState) section(iid int64) LooseSection {
	state := s.items[iid]
	switch state {
	case aiv1.AutopilotItemMerged, aiv1.AutopilotItemLeft, aiv1.AutopilotItemSkipped:
		return LooseSectionFinished
	}
	if e, ok := s.problems[iid]; ok {
		if moves, fixed := s.fixed[iid]; moves {
			return LooseSectionWorking
		} else if fixed {
			return LooseSectionOnIt
		}
		if e.HandedOverAt != nil || e.LeftByOwner {
			return LooseSectionNeedsYou
		}
		return LooseSectionOnIt
	}
	if waits, ok := s.asks[iid]; ok {
		if waits {
			return LooseSectionNeedsYou
		}
		return LooseSectionOnIt
	}
	if state == aiv1.AutopilotItemActive {
		return LooseSectionWorking
	}
	return LooseSectionNext
}

// needsYou counts what waits for an owner: the handed-over problems that no
// owner left, the issues with a question, and the pilot's open proposals.
func (s looseState) needsYou(pilot *aiv1.AgentTask) int {
	n := 0
	for iid, e := range s.problems {
		if !e.LeftByOwner && s.section(iid) == LooseSectionNeedsYou {
			n++
		}
	}
	for iid := range s.asks {
		if _, ok := s.problems[iid]; !ok && s.section(iid) == LooseSectionNeedsYou {
			n++
		}
	}
	if pilot != nil && pilot.Status.Pilot != nil {
		n += len(pilot.Status.Pilot.Proposals)
	}
	return n
}

// looseDoing is what happens with the active item it, whose implement task t
// is nil before it exists.
func looseDoing(ap *aiv1.AgentProject, it aiv1.AutopilotItem, t *aiv1.AgentTask, now time.Time) *LooseDoing {
	d := &LooseDoing{Wait: LooseWaitOperator}
	stage := StagePending
	if t != nil {
		run := t.Status.Run
		if ci := t.Status.CI; ci != nil && run.PushedSHA != "" && ci.SHA == run.PushedSHA {
			d.CI, d.PipelineURL = ci.State, ci.PipelineURL
		}
		if t.RunPending() {
			// The limits first: a pod that only answers a chat is Running too.
			started := run.ActiveRunRequest > run.ObservedRunRequest
			if until := limitedUntil(ap, t, now); until != nil && !started {
				d.Wait, d.Until = LooseWaitUsageLimit, until
				return d
			}
			switch t.Status.Phase {
			case aiv1.TaskPhaseRunning:
				d.Wait, d.Step, d.Since, d.LiveTask = "", run.CurrentStep, run.CurrentStepSince, t.Name
				if d.Step == "" {
					d.Step, d.Since = "Starting", nil
					if started { // else the last activity is the run before
						d.Since = run.LastActivityTime
					}
				}
				return d
			case aiv1.TaskPhaseQueued:
				d.Wait, d.Since = LooseWaitSlot, t.Status.QueuedAt
				return d
			}
		}
		stage = stageOf(t, ciWindow(ap), now)
	}
	switch {
	case stage == StageCI:
		d.Wait, d.Since = LooseWaitCI, t.Status.Run.PushedAt
	case it.ReadyAt != nil:
		d.Wait, d.Since = LooseWaitMerge, it.ReadyAt
	case it.RebasedFrom != "":
		d.Wait, d.Since = LooseWaitMerge, it.RebasedAt
	case stage == StageReview:
		d.Wait = LooseWaitReview
	}
	return d
}

// limitedUntil is when the pending run of t may start: the later end of the
// usage cap and of its deferral; nil when neither holds it.
func limitedUntil(ap *aiv1.AgentProject, t *aiv1.AgentTask, now time.Time) *metav1.Time {
	var until *metav1.Time
	if c, ok := aiv1.UsageCapHolds(t, ap.Status, now); ok {
		until = &c.Until
	}
	if d := t.Status.Run.DeferredUntil; d != nil && d.After(now) && (until == nil || until.Before(d)) {
		until = d
	}
	return until
}

// setSlots counts the slots the active items use, a held one too, and says
// why nothing starts; the first reason wins.
func (q *LooseQueue) setSlots(ap *aiv1.AgentProject, items []aiv1.AutopilotItem, now time.Time) {
	for _, it := range items {
		if it.State == aiv1.AutopilotItemActive {
			q.SlotsUsed++
			if it.Hold != nil {
				q.SlotsHeld++
			}
		}
	}
	usage, capped := ap.Status.UsageCapHold(now)
	switch {
	case q.Phase == aiv1.AutopilotPaused:
		q.BlockedBy, q.Blocked = LooseBlockedPaused, "Nothing starts while the queue is paused."
	case q.FrozenAt != nil:
		q.BlockedBy, q.Blocked = LooseBlockedFrozen, "Nothing starts or merges until the default branch is green."
	case q.SlotsUsed >= q.MaxParallel:
		q.BlockedBy = LooseBlockedSlots
		switch q.SlotsHeld {
		case q.SlotsUsed:
			q.Blocked = "Nothing starts until one is solved or dropped."
		case 0:
			q.Blocked = "The next issue starts when one of these is finished."
		default:
			q.Blocked = "The next issue starts when one merges, or a held one is solved or dropped."
		}
	case capped:
		q.BlockedBy, q.Blocked = LooseBlockedUsageCap, "No run starts until the usage window resets."
		q.BlockedUntil = &usage.Until
	}
}

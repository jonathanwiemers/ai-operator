package controller

import (
	"fmt"
	"regexp"

	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/timefmt"
)

// stallAge matches how long a run is stalled in the condition's message: it grows
// on every check, and a summary is written again only for new facts.
var stallAge = regexp.MustCompile(`(?: for|,) (?:\d+h)?\d+m(?: into the run)?`)

// explain completes the pilot's summary of e with the ways out, those of the
// prompt or else the operator's commands, or gives e the operator's own. was is
// the entry of the last poll: while the operator's text is the same, so is its
// time.
func (p problemRecord) explain(e *aiv1.ProblemStatus, was aiv1.ProblemStatus) {
	old := was.Summary
	if s := e.Summary; s != nil {
		if s.Fixes = p.promptFixes(*e); len(s.Fixes) == 0 {
			s.Fixes = p.ownSummary(*e, "").Fixes
		}
		e.FitSummary()
		return
	}
	if old != nil && old.By != aiv1.SummaryByOperator {
		old = nil // the pilot's, and out of date
	}
	limits := p.pilotLimits(*e)
	if limits == "" && old != nil && e.HandedOverAt != nil && e.HandedOverAt.Equal(was.HandedOverAt) {
		limits = old.Limits // the hand-over outlives its cause
	}
	ap := p.st.Status.Autopilot
	stuck := e.IssueIID == 0 && ap.Phase == aiv1.AutopilotPaused && ap.PauseKind == aiv1.PauseStuck
	if stuck && len(p.waits) == 0 && old != nil && was.Kind == e.Kind {
		// This poll did not look for an issue to start (it is being planned,
		// or a read failed): what they waited for still stands.
		e.Summary = old.DeepCopy()
		e.Summary.Limits = limits
	} else {
		e.Summary = p.ownSummary(*e, limits)
	}
	e.Summary.At = p.now
	e.FitSummary()
	if old != nil {
		same := e.Summary.DeepCopy()
		same.At = old.At
		if equality.Semantic.DeepEqual(same, old) {
			e.Summary.At = old.At
		}
	}
}

// ownSummary explains e from the operator's facts.
func (p problemRecord) ownSummary(e aiv1.ProblemStatus, limits string) *aiv1.ProblemSummary {
	return problem.Summarize(problem.SummaryInput{Entry: e, Branch: p.isRed(e.IssueIID) && e.Kind == string(aiv1.PauseMainRed), Facts: p.facts(e.IssueIID), Reason: p.reason(e), Waits: p.waits,
		Exits: problem.Exits(e.Kind), Workflow: p.spec.Workflow, Loose: p.st.Spec.Type == aiv1.TaskTypeQueue, Limits: limits, Asks: len(p.openPrompts(e)) > 0})
}

// facts are the facts of issue iid, none for the milestone or queue.
func (p problemRecord) facts(iid int64) problem.Facts {
	if iid == 0 {
		return problem.Facts{}
	}
	is, task := problem.IssueFacts{IID: iid}, p.tasks[iid]
	for _, pl := range p.st.Status.Plan {
		if pl.IID == iid {
			is.Title = pl.Title
		}
	}
	if task != nil && task.Spec.Issue != nil {
		is.Title, is.URL = task.Spec.Issue.Title, task.Spec.Issue.WebURL
	}
	open := map[int64]bool{}
	for _, it := range p.items() {
		open[it.IID] = it.State == aiv1.AutopilotItemPending || it.State == aiv1.AutopilotItemActive
	}
	return problem.Build(is, task, p.st.Status.Plan, open)
}

// reason is the text of what e is about: its hold, the pause over it, its
// task's block or stall, the failed jobs of the red default branch, else the
// open question.
func (p problemRecord) reason(e aiv1.ProblemStatus) string {
	ap, t := p.st.Status.Autopilot, p.tasks[e.IssueIID]
	if h := heldItem(ap, e.IssueIID); h != nil {
		return h.Hold.Reason
	}
	if ap.Phase == aiv1.AutopilotPaused && aiv1.ProblemIssue(ap) == e.IssueIID {
		return ap.PausedReason
	}
	if t != nil && t.Status.Blocked != nil {
		return t.Status.Blocked.Message
	}
	if t != nil && isStalled(t) {
		c := meta.FindStatusCondition(t.Status.Conditions, aiv1.ConditionStalled)
		return fmt.Sprintf("%s (stalled since %s)", stallAge.ReplaceAllString(aiv1.StallText(*c), ""), timefmt.UTCMinute(c.LastTransitionTime.Time))
	}
	if p.isRed(e.IssueIID) && len(p.redJobs) > 0 {
		return "failed jobs of its last pipeline: " + problem.JobList(p.redJobs)
	}
	if qs := p.openPrompts(e); len(qs) > 0 {
		return qs[0].Question
	}
	return ""
}

// pilotLimits says why the pilot could not look into e, which is handed over;
// "" if it can, or if the operator's facts are enough.
func (p problemRecord) pilotLimits(e aiv1.ProblemStatus) string {
	if e.HandedOverAt == nil || problem.OwnersKind(e.Kind) && e.HandedOverFor != aiv1.HandOverPilotUnavailable {
		return ""
	}
	const not = "The pilot could not look into this: "
	failed := p.explainFailed(e)
	if e.HandedOverFor == aiv1.HandOverPilotUnavailable && !failed {
		failed, _ = p.assessmentFailed(e, p.triesOf(e))
	}
	switch {
	case p.pilot == nil:
		return not + "there is no pilot."
	case p.noPilot(e):
		return not + fmt.Sprintf("its budget of $%s is used up.", showBudget(p.spec.Pilot.MaxBudgetUSD))
	case failed:
		return not + "its assessment failed."
	}
	return ""
}

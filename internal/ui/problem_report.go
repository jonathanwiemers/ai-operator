package ui

import (
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/timefmt"
)

// maxTried bounds ProblemReport.Tried.
const maxTried = 5

// ProblemReport is what the operator recorded about an open problem
// (status.problems): its explanation, whether it needs an owner, and what
// was tried. Its texts are untrusted.
type ProblemReport struct {
	Summary *aiv1.ProblemSummary `json:"summary,omitempty"`
	// HandedOverAt is when it was handed over to the owners, HandedOverFor
	// why; unset while the operator or its pilot works on it.
	HandedOverAt  *time.Time          `json:"handedOverAt,omitempty"`
	HandedOverFor aiv1.HandOverReason `json:"handedOverFor,omitempty"`
	// LeftByOwner: an owner chose to do nothing about it.
	LeftByOwner bool `json:"leftByOwner,omitempty"`
	// Progress is what the operator or its pilot does about it now; unset once
	// it is an owner's.
	Progress *ProblemProgress `json:"progress,omitempty"`
	// Tried are the pilot's actions on it since it opened, newest first, at
	// most maxTried.
	Tried []TriedView `json:"tried"`
}

// TryResult is how a try ended.
type TryResult string

const (
	// TryRunning: its run or pipeline is not over.
	TryRunning TryResult = "running"
	// TryFailed: it is over and the problem is still there.
	TryFailed TryResult = "failed"
	// TryDone: a step that solves nothing by itself, a new issue or a tier.
	TryDone TryResult = "done"
	// tryUnknown: the Desk cannot tell, such as for a pipeline of the default
	// branch that runs again.
	tryUnknown TryResult = ""
)

// TriedView is what the pilot ran for a problem in one go: Steps are its
// actions as the audit comment lists them, with their hints. Its texts are
// untrusted.
type TriedView struct {
	At     time.Time `json:"at"`
	What   string    `json:"what"`
	Steps  []string  `json:"steps,omitempty"`
	Result TryResult `json:"result,omitempty"`
}

// ProblemProgress is what happens with a problem without an owner: Text says
// what runs or is waited for and Since when; Used of Max tries are gone.
type ProblemProgress struct {
	Text  string     `json:"text"`
	Since *time.Time `json:"since,omitempty"`
	Used  int32      `json:"used"`
	Max   int32      `json:"max"`
}

// recordedProblem is the entry of issue iid (0: the milestone or queue
// itself) in the problems of st; nil without one, or when the autopilot is
// off.
func recordedProblem(st *aiv1.AgentTask, iid int64) *aiv1.ProblemStatus {
	if !handsOver(st) {
		return nil
	}
	i := slices.IndexFunc(st.Status.Problems, func(e aiv1.ProblemStatus) bool { return e.IssueIID == iid })
	if i < 0 {
		return nil
	}
	return &st.Status.Problems[i]
}

// report is the report of the problem iid; nil when the operator recorded
// none.
func (l problemTries) report(iid int64) *ProblemReport {
	e := recordedProblem(l.st, iid)
	if e == nil {
		return nil
	}
	r := &ProblemReport{Summary: e.Summary, LeftByOwner: e.LeftByOwner, Tried: triedFor(l.pilot, *e)}
	// The newest that can solve it may still run; a new issue after it does not
	// end it.
	if i := slices.IndexFunc(r.Tried, func(v TriedView) bool { return v.Result == TryFailed }); i >= 0 {
		switch {
		case l.tryRuns(iid):
			r.Tried[i].Result = TryRunning
		case iid == 0:
			r.Tried[i].Result = tryUnknown
		}
	}
	if e.HandedOverAt == nil && !e.LeftByOwner {
		r.Progress = l.progress(*e)
	}
	if e.HandedOverAt != nil {
		at := e.HandedOverAt.Time
		r.HandedOverAt, r.HandedOverFor = &at, e.HandedOverFor
	}
	return r
}

// triedFor are the actions pilot ran for e since it opened, newest first.
func triedFor(pilot *aiv1.AgentTask, e aiv1.ProblemStatus) []TriedView {
	out := []TriedView{}
	if pilot == nil || pilot.Status.Pilot == nil {
		return out
	}
	for _, a := range slices.Backward(pilot.Status.Pilot.Acted) {
		if len(out) < maxTried && a.Ran && slices.Contains(a.Issues, e.IssueIID) && !a.At.Before(&e.OpenedAt) {
			v := TriedView{At: a.At.Time, What: truncateRunes(a.Summary, problem.MaxWhy), Result: TryDone}
			for _, line := range a.Lines {
				line = strings.TrimPrefix(line, "- ")
				v.Steps = append(v.Steps, truncateRunes(line, problem.MaxWhy))
				if !strings.Contains(line, " (not run: ") && !strings.HasPrefix(line, "**openIssue**") && !strings.HasPrefix(line, "**setTier**") {
					v.Result = TryFailed
				}
			}
			if len(a.Lines) == 0 {
				v.Result = TryFailed
			}
			out = append(out, v)
		}
	}
	return out
}

// tryRuns reports whether the newest try on issue iid is not over, as the
// operator's tryEnded: its run or pipeline, a command of the pilot that was not
// applied yet, or a rebase GitLab has yet to finish.
func (l problemTries) tryRuns(iid int64) bool {
	if l.underWay(issueTask(l.tasks, iid)) || problem.PilotCommandWaits(l.st) {
		return true
	}
	ap := l.st.Status.Autopilot
	return ap != nil && slices.ContainsFunc(ap.Items, func(it aiv1.AutopilotItem) bool {
		return it.IID == iid && it.RebasedFrom != "" && problem.WithinRebase(it.RebasedAt, time.Now())
	})
}

// progress is what happens now about e, which no owner has to act on.
func (l problemTries) progress(e aiv1.ProblemStatus) *ProblemProgress {
	p := &ProblemProgress{Max: l.spec.Pilot.MaxTriesPerProblem}
	if t := l.try(e); t != nil {
		p.Used = t.Used
	}
	at := func(t *metav1.Time) *time.Time {
		if t == nil {
			return nil
		}
		return &t.Time
	}
	t := issueTask(l.tasks, e.IssueIID)
	ap := l.st.Status.Autopilot
	switch {
	case onItsWay(l.st, e.IssueIID) != nil:
		p.Text, p.Since = fixInCI, at(problem.FixedAt(l.st, e.IssueIID))
	case t != nil && meta.IsStatusConditionTrue(t.Status.Conditions, aiv1.ConditionStalled):
		p.Text = "The run hangs. The pilot looks at it."
	case t != nil && t.RunPending() && t.Status.Run.DeferredUntil != nil && t.Status.Run.DeferredUntil.After(time.Now()):
		p.Text = "A new run waits for a usage limit until " + timefmt.UTCMinute(t.Status.Run.DeferredUntil.Time) + "."
	case t != nil && t.RunPending() && t.Status.Phase == aiv1.TaskPhaseQueued:
		p.Text, p.Since = "A new run waits for a free slot.", at(t.Status.QueuedAt)
	case t != nil && t.RunPending() && t.Status.Run.CurrentStep != "":
		p.Text, p.Since = "A new run works on it: "+t.Status.Run.CurrentStep, at(t.Status.Run.CurrentStepSince)
	case t != nil && t.RunPending():
		p.Text = "A new run starts."
	case ap != nil && ap.Phase == aiv1.AutopilotPaused && ap.PauseKind == aiv1.PauseOwner &&
		(l.redIssue == 0 || e.IssueIID != l.redIssue): // a red default branch goes on
		p.Text = "It waits until an owner ends the pause."
	case pilotLooksAt(l.pilot, e):
		p.Text, p.Since = "The pilot looks for the cause.", at(l.pilot.Status.Run.CurrentStepSince)
	case l.tryRuns(e.IssueIID):
		p.Text = "CI and GitLab check the last fix."
	case l.answerAhead(e):
		p.Text = "The operator takes the recommended answer unless you answer first."
	case l.pilot == nil:
		p.Text = "The operator waits for the cause to go away."
	default:
		p.Text = "The pilot looks at it next."
	}
	return p
}

// causeOf says what is wrong with the problem iid of st: its summary's
// sentence, else the operator's reason.
func causeOf(st *aiv1.AgentTask, iid int64) string {
	if e := recordedProblem(st, iid); e != nil && e.Summary != nil && e.Summary.What != "" {
		return e.Summary.What
	}
	return problem.Why(st, iid)
}

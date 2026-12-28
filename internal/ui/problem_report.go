package ui

import (
	"slices"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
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
	// Tried are the pilot's actions on it since it opened, newest first, at
	// most maxTried.
	Tried []TriedView `json:"tried"`
}

// TriedView is one action the pilot ran for a problem.
type TriedView struct {
	At   time.Time `json:"at"`
	What string    `json:"what"`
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

// problemReport is the report of the problem iid of st, whose pilot can be
// nil; nil when the operator recorded none.
func problemReport(st, pilot *aiv1.AgentTask, iid int64) *ProblemReport {
	e := recordedProblem(st, iid)
	if e == nil {
		return nil
	}
	r := &ProblemReport{Summary: e.Summary, LeftByOwner: e.LeftByOwner, Tried: triedFor(pilot, *e)}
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
			out = append(out, TriedView{At: a.At.Time, What: truncateRunes(a.Summary, problem.MaxWhy)})
		}
	}
	return out
}

// causeOf says what is wrong with the problem iid of st: its summary's
// sentence, else the operator's reason.
func causeOf(st *aiv1.AgentTask, iid int64) string {
	if e := recordedProblem(st, iid); e != nil && e.Summary != nil && e.Summary.What != "" {
		return e.Summary.What
	}
	return problem.Why(st, iid)
}

package problem

import (
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// summaryWait is how long the owners wait for the pilot's summary at most,
// from the hand-over on.
const summaryWait = 15 * time.Minute

// OwnersKind reports whether only an owner may choose the way out of a problem
// of kind. The operator's facts explain it.
func OwnersKind(kind string) bool {
	switch aiv1.PauseKind(kind) {
	case aiv1.PauseBudget, aiv1.PauseCompanionMissing, aiv1.PauseEmptyPlan:
		return true
	}
	return false
}

// byPilot reports whether e has a summary of the pilot.
func byPilot(e aiv1.ProblemStatus) bool {
	return e.Summary != nil && e.Summary.By == aiv1.SummaryByPilot
}

// NeedsPilot reports whether the pilot has yet to explain e, which is handed
// over: not one the operator's facts explain or an owner's to-do, nor one the pilot cannot look
// into, as the summary's limits say.
func NeedsPilot(e aiv1.ProblemStatus) bool {
	return e.HandedOverAt != nil && !e.LeftByOwner && e.HandedOverFor != aiv1.HandOverPilotUnavailable &&
		e.HandedOverFor != aiv1.HandOverToDo && !OwnersKind(e.Kind) &&
		!byPilot(e) && (e.Summary == nil || e.Summary.Limits == "")
}

// Due reports whether the owners are to be told of e at now: it is handed over
// and not left by them, and the pilot's summary is there, does not come, or did
// not come in time (summaryWait). What they were told of (NoteURL) stays due.
// The comment and the Inbox both read this, so they appear together.
func Due(e aiv1.ProblemStatus, now time.Time) bool {
	if e.HandedOverAt == nil || e.LeftByOwner {
		return false
	}
	return e.NoteURL != "" || !NeedsPilot(e) || now.Sub(e.HandedOverAt.Time) >= summaryWait
}

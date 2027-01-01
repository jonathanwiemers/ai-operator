package problem

import (
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// About reports whether prompt q of the milestone or queue asks about
// problem e. A question about the red default branch is about the pause for it
// too. About no problem are a flaky job, a revisit, a budget or companion
// prompt, a proposal from a Desk chat, and one that names no issue: it comes
// from a comment on the tracking issue, about anything.
func About(e aiv1.ProblemStatus, q aiv1.Prompt) bool {
	same := q.Source.IssueIID == e.IssueIID
	switch q.Source.Kind {
	case aiv1.PromptAssessment:
		return same
	case aiv1.PromptMainHealth:
		return strings.HasPrefix(q.Source.Key, "event/"+aiv1.MainRedEventPrefix) &&
			(e.Kind == string(aiv1.PauseMainRed) || same && e.IssueIID != 0)
	case aiv1.PromptProposal:
		return same && e.IssueIID != 0 && !strings.HasPrefix(q.Source.Key, "chat/")
	}
	return false
}

// ActsOn reports whether an answer to q does something about problem e:
// q is about it or names its issue, or is the budget or companion prompt of a
// pause for that.
func ActsOn(e aiv1.ProblemStatus, q aiv1.Prompt) bool {
	switch {
	case About(e, q):
		return true
	case e.IssueIID != 0:
		return q.Source.IssueIID == e.IssueIID
	}
	return q.Source.Kind == aiv1.PromptBudget && e.Kind == string(aiv1.PauseBudget) ||
		q.Source.Kind == aiv1.PromptCompanionMissing && e.Kind == string(aiv1.PauseCompanionMissing)
}

// ToDo is the newest of prompts about problem e whose fix by hand an owner
// chose and has not done yet, nil without one.
func ToDo(e aiv1.ProblemStatus, prompts []aiv1.Prompt) *aiv1.Prompt {
	for i := len(prompts) - 1; i >= 0; i-- {
		if q := &prompts[i]; q.ToDo() != nil && About(e, *q) {
			return q
		}
	}
	return nil
}

// Question is the newest open question about problem e, or for its budget or
// companion, that waits for an owner, nil without one: one of prompts, those of
// its milestone or queue, or of agents, the questions of its issue's agent.
func Question(e aiv1.ProblemStatus, prompts, agents []aiv1.Prompt) *aiv1.Prompt {
	var newest *aiv1.Prompt
	add := func(q *aiv1.Prompt) {
		// One without a time is not in GitLab yet.
		if !q.State.Closed() && !AnswerAhead(*q) && (newest == nil || q.PostedAt == nil || newest.PostedAt != nil && !q.PostedAt.Before(newest.PostedAt)) {
			newest = q
		}
	}
	for i := range prompts {
		k := prompts[i].Source.Kind
		if About(e, prompts[i]) || (k == aiv1.PromptBudget || k == aiv1.PromptCompanionMissing) && ActsOn(e, prompts[i]) {
			add(&prompts[i])
		}
	}
	for i := range agents {
		add(&agents[i])
	}
	return newest
}

// AnswerAhead reports whether the operator will still take q's recommended
// answer by itself. One that is due and has not lapsed is taken on a next poll.
func AnswerAhead(q aiv1.Prompt) bool { return q.AnswerAt != nil && !q.AnswerLapsed }

// NoneOfItsOwn reports whether ap is paused without a problem of the milestone
// or queue itself: an owner paused it, or it is stuck only because every
// running issue is held, and each of those is a problem.
func NoneOfItsOwn(ap *aiv1.AutopilotStatus) bool {
	if ap == nil || ap.Phase != aiv1.AutopilotPaused {
		return false
	}
	if ap.PauseKind != aiv1.PauseStuck {
		return ap.PauseKind == aiv1.PauseOwner
	}
	held := false
	for _, it := range ap.Items {
		if it.State == aiv1.AutopilotItemActive {
			if it.Hold == nil {
				return false
			}
			held = true
		}
	}
	return held
}

package ui

import (
	"fmt"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// escalationItem is the Inbox item of t's escalation (kind escalation): the
// owners were told that the milestone's stuck pause cannot move
// (status.autopilot.escalation). It is there while that pause lasts; its key
// holds the escalation's time, so a new escalation notifies again. URL is the
// comment on the tracking issue.
func escalationItem(base InboxItem, t *aiv1.AgentTask) (InboxItem, bool) {
	a := t.Status.Autopilot
	if t.Spec.Type != aiv1.TaskTypeSpec || t.Spec.Milestone == nil || a == nil || a.Escalation == nil ||
		a.Phase != aiv1.AutopilotPaused || a.PauseKind != aiv1.PauseStuck || a.PausedAt == nil ||
		!a.Escalation.PausedAt.Equal(a.PausedAt) {
		return InboxItem{}, false
	}
	var held []string
	for _, ai := range a.Items {
		if ai.State == aiv1.AutopilotItemActive && ai.Hold != nil {
			held = append(held, fmt.Sprintf("#%d %s", ai.IID, ai.Hold.Kind))
		}
	}
	reason := "No pilot interventions left"
	if len(held) > 0 {
		reason += ": " + strings.Join(held, ", ")
	}
	it := base
	at := a.Escalation.At.Time
	it.Kind, it.IssueIID, it.Title, it.Reason = "escalation", 0, t.Spec.Milestone.Title, truncateRunes(reason, inboxTitleMax)
	it.URL, it.At, it.PauseKind = a.Escalation.NoteURL, &at, aiv1.PauseStuck
	return it, true
}

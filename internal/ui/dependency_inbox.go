package ui

import (
	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// dependencyItems are the Inbox items of a Dependencies task t: one per
// Renovate merge request that waits for an owner (handover waiting, which
// Risky and Doesn't make sense entries are too) and is still open, unless an
// owner dismissed it after it last turned waiting. The item goes away once the
// merge request is handed over, closed, merged or left. nil for other tasks.
func dependencyItems(base InboxItem, t *aiv1.AgentTask) []InboxItem {
	if t.Spec.Type != aiv1.TaskTypeDependencies || t.Status.Dependencies == nil {
		return nil
	}
	var items []InboxItem
	for _, e := range t.Status.Dependencies.Entries {
		if e.Handover != aiv1.HandoverWaiting || e.State == aiv1.DependencyLeft || dismissed(e) {
			continue
		}
		it := base
		it.Kind, it.MR, it.Title, it.Reason, it.URL, it.At = "dependency", e.MR, e.Title, e.WaitingReason, e.WebURL, nil
		if e.WaitingSince != nil {
			at := e.WaitingSince.Time
			it.At = &at
		}
		items = append(items, it)
	}
	return items
}

// dismissed reports whether an owner dismissed e's Inbox entry since it last
// turned waiting.
func dismissed(e aiv1.DependencyEntry) bool {
	if e.DismissedAt == nil {
		return false
	}
	return e.WaitingSince == nil || !e.DismissedAt.Before(e.WaitingSince)
}

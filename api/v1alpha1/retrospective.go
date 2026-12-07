package v1alpha1

import "strconv"

// FollowUpsSettled reports whether the retrospective's follow-ups no longer
// need an answer: there are none, an owner dismissed them, or all were
// opened or taken over by another milestone.
func (r *PilotRetrospective) FollowUpsSettled() bool {
	if r.Failed != "" || r.DismissedAt != nil || len(r.FollowUps) == 0 || r.PostedAt == nil {
		return true
	}
	for k := range r.FollowUps {
		key := strconv.Itoa(k + 1)
		_, created := r.Created[key]
		if _, taken := r.Taken[key]; !created && !taken {
			return false
		}
	}
	return true
}

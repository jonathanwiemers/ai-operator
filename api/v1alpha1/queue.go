package v1alpha1

// QueueLess reports whether task a goes ahead of task b in its project's run
// queue: the urgent lane (the fix of a red default branch) first, then runs
// that only review, which hold a finished change back from its merge, then
// tasks without a milestone, then the lowest milestone iid, which is the
// oldest milestone. Within a rank the older task goes first, then the name, so the
// order is total.
func QueueLess(a, b *AgentTask) bool {
	if ua, ub := a.Spec.QueueLane == QueueLaneUrgent, b.Spec.QueueLane == QueueLaneUrgent; ua != ub {
		return ua
	}
	if ra, rb := a.reviewOnly(), b.reviewOnly(); ra != rb {
		return ra
	}
	ma, mb := a.Spec.Milestone, b.Spec.Milestone
	switch {
	case ma == nil && mb != nil:
		return true
	case ma != nil && mb == nil:
		return false
	case ma != nil && ma.IID != mb.IID:
		return ma.IID < mb.IID
	}
	if ta, tb := a.CreationTimestamp, b.CreationTimestamp; !ta.Equal(&tb) {
		return ta.Before(&tb)
	}
	return a.Name < b.Name
}

// reviewOnly reports whether the task's next run reviews its head again
// without the implementer (Source.ReviewFor), not yet done for this head.
func (t *AgentTask) reviewOnly() bool {
	f := t.Spec.Source.ReviewFor
	return f != "" && f == t.Status.Run.ReviewKey() && f != t.Status.Run.ReviewedFor
}

// RoomLess reports whether task a goes ahead of task b when queued tasks of
// all projects compete for free node room: the urgent lane first, then runs
// that only review, then the task queued earliest (status.queuedAt; a task
// without one ranks last), then the name and namespace, so the order is
// total. Milestones are not compared: their iids are per project.
func RoomLess(a, b *AgentTask) bool {
	if ua, ub := a.Spec.QueueLane == QueueLaneUrgent, b.Spec.QueueLane == QueueLaneUrgent; ua != ub {
		return ua
	}
	if ra, rb := a.reviewOnly(), b.reviewOnly(); ra != rb {
		return ra
	}
	qa, qb := a.Status.QueuedAt, b.Status.QueuedAt
	switch {
	case qa != nil && qb == nil:
		return true
	case qa == nil && qb != nil:
		return false
	case qa != nil && !qa.Equal(qb):
		return qa.Before(qb)
	}
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	return a.Namespace < b.Namespace
}

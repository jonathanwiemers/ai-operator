package history

import (
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// settleEvery is how often the actions of cases that stayed closed are
// settled.
const settleEvery = time.Hour

// caseOp is one write of the case queue: a project's list of open cases, or
// an action. One queue holds both: an action must be written before the
// list that closes its case.
type caseOp struct {
	set    *store.CaseSet
	action *store.CaseAction
}

// RecordCases queues set, the complete list of its project's open cases,
// unless it says the same as the project's list before it. It never blocks:
// without room the list is dropped, and the project's next one is queued
// even when it is the same. The recorder keeps set.
func (r *Recorder) RecordCases(set store.CaseSet) {
	if r == nil || !r.started.Load() {
		return
	}
	r.caseMu.Lock()
	defer r.caseMu.Unlock()
	last, ok := r.lastCases[set.Project]
	if ok && reflect.DeepEqual(last.Open, set.Open) && slices.Equal(last.Merged, set.Merged) {
		return
	}
	// The queued list gets its own cases: last is compared without expiry.
	queued := set
	if queued.At.IsZero() {
		queued.At = r.clock.Now()
	}
	queued.Open = slices.Clone(set.Open)
	for i := range queued.Open {
		queued.Open[i].ExpiresAt = queued.At.Add(r.retention)
	}
	if !r.queueCase(caseOp{set: &queued}) {
		delete(r.lastCases, set.Project)
		return
	}
	r.lastCases[set.Project] = set
}

// RecordCaseAction queues a, after the lists and actions recorded before it.
// It never blocks: without room the action is dropped.
func (r *Recorder) RecordCaseAction(a store.CaseAction) {
	if r == nil || !r.started.Load() {
		return
	}
	if a.At.IsZero() {
		a.At = r.clock.Now()
	}
	a.ExpiresAt = a.At.Add(r.retention)
	r.queueCase(caseOp{action: &a})
}

// queueCase queues op and reports whether there was room.
func (r *Recorder) queueCase(op caseOp) bool {
	select {
	case r.cases <- op:
		return true
	default:
		r.droppedCases.Add(1)
		return false
	}
}

// writeCases writes ops in order, actions that follow each other together. A
// list that fails is forgotten, so the project's next poll sends it again.
func (r *Recorder) writeCases(ctx context.Context, ops []caseOp) {
	var actions []store.CaseAction
	writeActions := func() {
		if _, err := r.db.Store().AddCaseActions(ctx, actions); err != nil && ctx.Err() == nil {
			r.log.Error(err, "case actions lost", "actions", len(actions))
		}
		actions = actions[:0]
	}
	for _, op := range ops {
		if op.action != nil {
			actions = append(actions, *op.action)
			continue
		}
		writeActions()
		if err := r.db.Store().SyncCases(ctx, *op.set); err != nil {
			r.caseMu.Lock()
			delete(r.lastCases, op.set.Project)
			r.caseMu.Unlock()
			if ctx.Err() == nil {
				r.log.Error(err, "open cases lost until the next poll", "project", op.set.Project)
			}
		}
	}
	writeActions()
	if n := r.droppedCases.Swap(0); n > 0 {
		r.log.Info("case queue full, case lists and actions dropped", "writes", n)
	}
}

// settleCases marks what was done about cases that stayed closed as worked.
func (r *Recorder) settleCases(ctx context.Context) {
	if _, err := r.db.Store().SettleCases(ctx, r.clock.Now()); err != nil && ctx.Err() == nil {
		r.log.Error(err, "settling the cases' actions")
	}
}

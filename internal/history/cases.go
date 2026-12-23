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
// even when it is the same. A list whose cases only have a later TriedUntil says
// the same, unless that covers an action no list covered yet.
func (r *Recorder) RecordCases(set store.CaseSet) {
	if r == nil || !r.started.Load() {
		return
	}
	r.caseMu.Lock()
	defer r.caseMu.Unlock()
	plain := set
	plain.Open = slices.Clone(set.Open)
	for i := range plain.Open {
		plain.Open[i].TriedUntil = time.Time{}
	}
	last, ok := r.lastCases[set.Project]
	if ok && !r.triesDue(set) && reflect.DeepEqual(last.Open, plain.Open) && slices.Equal(last.Merged, set.Merged) {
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
	r.lastCases[set.Project] = plain
	r.settleTries(queued, !ok)
}

// triesDue reports whether set says that an action failed which no list before
// it covered.
func (r *Recorder) triesDue(set store.CaseSet) bool {
	return slices.ContainsFunc(set.Open, func(c store.Case) bool {
		at, ok := r.triedAt[set.Project][c.CaseScope]
		return ok && !c.TriedUntil.IsZero() && !at.After(c.TriedUntil)
	})
}

// settleTries forgets the actions the queued set covers and those without an
// open case. first: the recorder knows no list before set (a restart, a lost
// write), so it may not know every action either: each open case gets one more
// list once its tries up to now have ended.
func (r *Recorder) settleTries(set store.CaseSet, first bool) {
	left := map[store.CaseScope]time.Time{}
	for _, c := range set.Open {
		at, ok := r.triedAt[set.Project][c.CaseScope]
		if first {
			at, ok = set.At, true
		}
		if ok && (c.TriedUntil.IsZero() || at.After(c.TriedUntil)) {
			left[c.CaseScope] = at
		}
	}
	r.triedAt[set.Project] = left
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
	r.caseMu.Lock()
	defer r.caseMu.Unlock()
	if !r.queueCase(caseOp{action: &a}) {
		return
	}
	if r.triedAt[a.Project] == nil {
		r.triedAt[a.Project] = map[store.CaseScope]time.Time{}
	}
	r.triedAt[a.Project][a.CaseScope] = a.At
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

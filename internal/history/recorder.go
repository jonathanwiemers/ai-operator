// Package history appends what happens in the factory to the research
// database: transitions of the AgentTasks' status, the GitLab comments the
// operator reads, every agent call and review finding of the tasks, and the
// projects' open cases. The UI shows them as the projects' streams and spend.
// Recording never blocks or fails a reconcile: a full queue or a database
// outage loses events.
package history

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"
	"k8s.io/utils/clock"

	"github.com/jonathanwiemers/ai-operator/internal/pricing"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const (
	queueSize  = 2000
	batchSize  = 200
	flushEvery = time.Second
	// DefaultRetention is how long events are kept by default.
	DefaultRetention = 365 * 24 * time.Hour
)

// Database is the research database setup: the store once it is migrated.
type Database interface {
	Ready() <-chan struct{}
	Store() *store.Store
}

// Recorder writes events, agent calls, review findings and cases in
// batches. It is a leader-only runnable: other replicas drop what they
// record, the leader sees the same changes.
type Recorder struct {
	db           Database
	retention    time.Duration
	clock        clock.Clock
	log          logr.Logger
	queue        chan store.Event
	calls        chan store.Call
	findings     chan store.Finding
	started      atomic.Bool
	dropped      atomic.Int64
	droppedCalls atomic.Int64
	droppedFinds atomic.Int64
	notes        *seenNotes
	// existing returns the calls of every task, written when the recorder
	// starts: runners append calls while no leader records (Watch sets it).
	existing func(context.Context) ([]store.Call, error)
	// existingFindings returns the review findings of every task, written
	// with the calls when the recorder starts (Watch sets it).
	existingFindings func(context.Context) ([]store.Finding, error)
	// existingEvents returns the events every task's status holds as a
	// list (its call-less checkpoints), written with the calls when the
	// recorder starts (Watch sets it).
	existingEvents func(context.Context) ([]store.Event, error)
	// snaps is the snapshot queue: the newest snapshot (and close) per
	// milestone, written with the events.
	snapMu       sync.Mutex
	snaps        map[snapKey]snapOp
	droppedSnaps atomic.Int64
	// existingSnaps returns the snapshots of every spec task, queued when
	// the recorder starts (Watch sets it).
	existingSnaps func(context.Context) ([]store.MilestoneSnapshot, error)
	// decs is the decision queue: the newest decisions per issue, written
	// after the snapshots.
	decMu       sync.Mutex
	decs        map[decKey]store.IssueDecisions
	droppedDecs atomic.Int64
	// cases is the case queue, in the order recorded; lastCases is the list
	// of open cases last queued per project, which is not queued again.
	cases        chan caseOp
	droppedCases atomic.Int64
	caseMu       sync.Mutex
	lastCases    map[store.ProjectKey]store.CaseSet
	// triedAt is when something was last tried on a scope whose case may have
	// to be told that it failed (Case.TriedUntil).
	triedAt map[store.ProjectKey]map[store.CaseScope]time.Time
	// Pricing estimates the cost of calls the engine reported none for;
	// nil estimates none.
	Pricing *pricing.Table
}

// NewRecorder returns a recorder that keeps events and calls for retention.
func NewRecorder(db Database, retention time.Duration, clk clock.Clock, log logr.Logger) *Recorder {
	return &Recorder{db: db, retention: retention, clock: clk, log: log,
		queue: make(chan store.Event, queueSize), calls: make(chan store.Call, queueSize),
		findings: make(chan store.Finding, queueSize), notes: newSeenNotes(),
		snaps: map[snapKey]snapOp{}, decs: map[decKey]store.IssueDecisions{},
		cases: make(chan caseOp, queueSize), lastCases: map[store.ProjectKey]store.CaseSet{},
		triedAt: map[store.ProjectKey]map[store.CaseScope]time.Time{}}
}

// NeedLeaderElection makes it a leader-only runnable.
func (r *Recorder) NeedLeaderElection() bool { return true }

// Record queues e. It never blocks: without room the event is dropped.
func (r *Recorder) Record(e store.Event) {
	if r == nil || !r.started.Load() {
		return
	}
	r.prepareEvent(&e)
	select {
	case r.queue <- e:
	default:
		r.dropped.Add(1)
	}
}

// RecordCall queues c. It never blocks: without room the call is dropped.
func (r *Recorder) RecordCall(c store.Call) {
	if r == nil || !r.started.Load() {
		return
	}
	r.prepare(&c)
	select {
	case r.calls <- c:
	default:
		r.droppedCalls.Add(1)
	}
}

// RecordFinding queues f. It never blocks: without room the finding is
// dropped.
func (r *Recorder) RecordFinding(f store.Finding) {
	if r == nil || !r.started.Load() {
		return
	}
	r.prepareFinding(&f)
	select {
	case r.findings <- f:
	default:
		r.droppedFinds.Add(1)
	}
}

// prepareEvent sets the event's time, if unset, and its expiry.
func (r *Recorder) prepareEvent(e *store.Event) {
	if e.At.IsZero() {
		e.At = r.clock.Now()
	}
	e.ExpiresAt = e.At.Add(r.retention)
}

// prepare sets the call's expiry and estimates its cost when unknown.
func (r *Recorder) prepare(c *store.Call) {
	if c.At.IsZero() {
		c.At = r.clock.Now()
	}
	c.ExpiresAt = c.At.Add(r.retention)
	Estimate(c, r.Pricing)
}

// prepareFinding sets the finding's time, if unset, and its expiry.
func (r *Recorder) prepareFinding(f *store.Finding) {
	if f.At.IsZero() {
		f.At = r.clock.Now()
	}
	f.ExpiresAt = f.At.Add(r.retention)
}

// Start writes the queued events, calls, findings, snapshots and cases until
// ctx ends, once the database is ready. It first writes the calls, findings and
// call-less checkpoints of the existing tasks and queues the snapshots of the
// existing spec tasks. It settles the cases' actions at the start and then hourly.
func (r *Recorder) Start(ctx context.Context) error {
	r.started.Store(true)
	defer r.started.Store(false)
	select {
	case <-ctx.Done():
		return nil
	case <-r.db.Ready():
	}
	r.writeExisting(ctx)
	r.writeExistingFindings(ctx)
	r.writeExistingEvents(ctx)
	r.queueExisting(ctx)
	r.settleCases(ctx)
	tick := time.NewTicker(flushEvery)
	defer tick.Stop()
	settle := time.NewTicker(settleEvery)
	defer settle.Stop()
	batch := make([]store.Event, 0, batchSize)
	calls := make([]store.Call, 0, batchSize)
	findings := make([]store.Finding, 0, batchSize)
	cases := make([]caseOp, 0, batchSize)
	flush := func() {
		if len(batch) > 0 {
			if _, err := r.db.Store().InsertEvents(ctx, batch); err != nil && ctx.Err() == nil {
				r.log.Error(err, "history events lost", "events", len(batch))
			}
			batch = batch[:0]
		}
		if len(calls) > 0 {
			if _, err := r.db.Store().InsertCalls(ctx, calls); err != nil && ctx.Err() == nil {
				r.log.Error(err, "agent calls lost", "calls", len(calls))
			}
			calls = calls[:0]
		}
		if len(findings) > 0 {
			if _, err := r.db.Store().InsertFindings(ctx, findings); err != nil && ctx.Err() == nil {
				r.log.Error(err, "review findings lost", "findings", len(findings))
			}
			findings = findings[:0]
		}
		r.writeSnapshots(ctx)
		r.writeDecisions(ctx)
		r.writeCases(ctx, cases)
		cases = cases[:0]
		if n := r.dropped.Swap(0); n > 0 {
			r.log.Info("history queue full, events dropped", "events", n)
		}
		if n := r.droppedCalls.Swap(0); n > 0 {
			r.log.Info("history queue full, agent calls dropped", "calls", n)
		}
		if n := r.droppedFinds.Swap(0); n > 0 {
			r.log.Info("history queue full, review findings dropped", "findings", n)
		}
	}
	for {
		select {
		case <-ctx.Done():
			flush()
			return nil
		case e := <-r.queue:
			batch = append(batch, e)
			if len(batch) == batchSize {
				flush()
			}
		case c := <-r.calls:
			calls = append(calls, c)
			if len(calls) == batchSize {
				flush()
			}
		case f := <-r.findings:
			findings = append(findings, f)
			if len(findings) == batchSize {
				flush()
			}
		case op := <-r.cases:
			cases = append(cases, op)
			if len(cases) == batchSize {
				flush()
			}
		case <-settle.C:
			r.settleCases(ctx)
		case <-tick.C:
			flush()
		}
	}
}

// writeExisting writes the calls existing returns, in batches; those
// already stored are skipped by their key.
func (r *Recorder) writeExisting(ctx context.Context) {
	writeExistingRows(ctx, r, r.existing, r.prepare, (*store.Store).InsertCalls, "agent calls", "calls")
}

// writeExistingFindings writes the review findings existingFindings returns,
// in batches; those already stored are skipped by their key.
func (r *Recorder) writeExistingFindings(ctx context.Context) {
	writeExistingRows(ctx, r, r.existingFindings, r.prepareFinding, (*store.Store).InsertFindings, "review findings", "findings")
}

// writeExistingEvents writes the events existingEvents returns, in batches;
// those already stored are skipped by their key.
func (r *Recorder) writeExistingEvents(ctx context.Context) {
	writeExistingRows(ctx, r, r.existingEvents, r.prepareEvent, (*store.Store).InsertEvents, "checkpoints", "events")
}

// writeExistingRows lists T rows of existing tasks, prepares each, and
// inserts them in batches. noun and key build the log messages
// ("agent calls"/"calls", "checkpoints"/"events").
func writeExistingRows[T any](ctx context.Context, r *Recorder, list func(context.Context) ([]T, error), prepare func(*T), insert func(*store.Store, context.Context, []T) (int64, error), noun, key string) {
	if list == nil {
		return
	}
	rows, err := list(ctx)
	if err != nil {
		r.log.Error(err, "listing the "+noun+" of existing tasks")
		return
	}
	var written int64
	for chunk := range slices.Chunk(rows, batchSize) {
		for i := range chunk {
			prepare(&chunk[i])
		}
		n, err := insert(r.db.Store(), ctx, chunk)
		if err != nil {
			if ctx.Err() == nil {
				r.log.Error(err, noun+" of existing tasks lost", key, len(rows))
			}
			return
		}
		written += n
	}
	if written > 0 {
		r.log.Info("wrote "+noun+" of existing tasks", key, written)
	}
}

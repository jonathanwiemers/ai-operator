package webhook

import (
	"maps"
	"slices"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/clock"
)

// Deliveries records when the last valid delivery for each AgentProject
// arrived. It lives in memory only: after a restart it is empty, and the
// projects are polled fully until their next delivery.
//
// A heartbeat (a test delivery the operator asked GitLab for) proves the
// hook works but tells of no change: it counts for Last, not for LastEvent.
type Deliveries struct {
	Clock clock.PassiveClock

	started time.Time
	mu      sync.Mutex
	last    map[types.NamespacedName]time.Time
	event   map[types.NamespacedName]time.Time
	expect  map[types.NamespacedName]time.Time
	noted   map[types.NamespacedName]map[int64]bool
	ready   map[types.NamespacedName][]ReadyMR
	deps    map[types.NamespacedName]bool
}

// ReadyMR is a merge request a delivery reported marked ready (draft to
// ready), and the GitLab user who did it.
type ReadyMR struct {
	IID    int64
	UserID int64
}

// MaxReady is how many ready merge requests are kept per AgentProject until
// its next sync takes them; more are dropped, oldest first.
const MaxReady = 100

// HeartbeatWindow is how long after ExpectHeartbeat the next delivery is
// taken for the heartbeat.
const HeartbeatWindow = time.Minute

// MaxNotes is how many issues with a renovate note wait per AgentProject for
// its next take; more are dropped.
const MaxNotes = 100

// NewDeliveries returns an empty record that takes the time from clk.
func NewDeliveries(clk clock.PassiveClock) *Deliveries {
	return &Deliveries{Clock: clk, started: clk.Now(), last: map[types.NamespacedName]time.Time{}, event: map[types.NamespacedName]time.Time{},
		expect: map[types.NamespacedName]time.Time{},
		noted:  map[types.NamespacedName]map[int64]bool{},
		ready:  map[types.NamespacedName][]ReadyMR{}, deps: map[types.NamespacedName]bool{}}
}

// Record notes a valid delivery that tells of a change for the AgentProject
// n now.
func (d *Deliveries) Record(n types.NamespacedName) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.Clock.Now()
	d.last[n], d.event[n] = now, now
}

// RecordHook notes a valid hook delivery for the AgentProject n now and
// reports whether it was the heartbeat ExpectHeartbeat announced: the first
// delivery within HeartbeatWindow of it. Any other delivery is an event.
func (d *Deliveries) RecordHook(n types.NamespacedName) (heartbeat bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.Clock.Now()
	d.last[n] = now
	if t, ok := d.expect[n]; ok {
		delete(d.expect, n)
		if now.Sub(t) < HeartbeatWindow {
			return true
		}
	}
	d.event[n] = now
	return false
}

// Started returns when the record was made: the operator's start.
func (d *Deliveries) Started() time.Time { return d.started }

// ExpectHeartbeat announces a test delivery for the AgentProject n, which
// the operator is about to ask GitLab for.
func (d *Deliveries) ExpectHeartbeat(n types.NamespacedName) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.expect[n] = d.Clock.Now()
}

// LastEvent returns when the last delivery that told of a change (not a
// heartbeat) for the AgentProject n arrived, and false when none did since
// the operator started.
func (d *Deliveries) LastEvent(n types.NamespacedName) (time.Time, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, ok := d.event[n]
	return t, ok
}

// Last returns when the last valid delivery for the AgentProject n arrived,
// and false when none did since the operator started.
func (d *Deliveries) Last(n types.NamespacedName) (time.Time, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, ok := d.last[n]
	return t, ok
}

// RecordRenovateNote notes a note event on the issue issueIID of the
// AgentProject n whose text names renovate, a possible "/agent renovate"
// the Dependencies task answers. MaxNotes issues at most wait for a take.
func (d *Deliveries) RecordRenovateNote(n types.NamespacedName, issueIID int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.noted[n] == nil {
		d.noted[n] = map[int64]bool{}
	}
	if len(d.noted[n]) < MaxNotes {
		d.noted[n][issueIID] = true
	}
}

// take returns the entry of n in m and deletes it, holding d.mu.
// The maps are only assigned in NewDeliveries, so passing the map value is safe.
func take[V any](d *Deliveries, m map[types.NamespacedName]V, n types.NamespacedName) V {
	d.mu.Lock()
	defer d.mu.Unlock()
	v := m[n]
	delete(m, n)
	return v
}

// TakeRenovateNotes returns the issues RecordRenovateNote named for the
// AgentProject n since the last take, in IID order, and forgets them.
func (d *Deliveries) TakeRenovateNotes(n types.NamespacedName) []int64 {
	return slices.Sorted(maps.Keys(take(d, d.noted, n)))
}

// RecordReady notes that the merge request of m was marked ready in the
// AgentProject n's project. A later record of the same merge request
// replaces the earlier one.
func (d *Deliveries) RecordReady(n types.NamespacedName, m ReadyMR) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rs := slices.DeleteFunc(d.ready[n], func(r ReadyMR) bool { return r.IID == m.IID })
	if len(rs) >= MaxReady {
		rs = rs[len(rs)-MaxReady+1:]
	}
	d.ready[n] = append(rs, m)
}

// TakeReady returns the merge requests recorded ready for the AgentProject
// n, oldest first, and forgets them.
func (d *Deliveries) TakeReady(n types.NamespacedName) []ReadyMR {
	return take(d, d.ready, n)
}

// RecordDependencies notes a merge request delivery on a dependency update
// branch for the AgentProject n: its next full sync lists the open merge
// requests.
func (d *Deliveries) RecordDependencies(n types.NamespacedName) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.deps[n] = true
}

// TakeDependencies reports whether RecordDependencies was called for the
// AgentProject n since the last take, and forgets it.
func (d *Deliveries) TakeDependencies(n types.NamespacedName) bool {
	return take(d, d.deps, n)
}

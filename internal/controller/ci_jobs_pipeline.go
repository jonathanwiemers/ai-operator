package controller

import (
	"maps"
	"slices"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/webhook"
)

const (
	// ciJobsPerPipeline bounds the jobs held of one pipeline.
	ciJobsPerPipeline = 1000
	// ciJobsSettle is how long the recorder waits for late events: after a
	// pipeline's end, and for a created event after its first one.
	ciJobsSettle = 10 * time.Second
	// ciJobsQuiet is how long after a pipeline's last event its running jobs
	// are believed.
	ciJobsQuiet = 3 * time.Hour
)

// ciJobsBackoff is the wait after each failed listing of a pipeline's jobs;
// after the last one the recorder gives up.
var ciJobsBackoff = []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute}

// ciJob is a job with the newest time GitLab told of it, and when the
// operator learned it (zero: from a status or a listing).
type ciJob struct {
	aiv1.CIJob
	at, seen time.Time
	// older: created before the recorder started, as far as is known, so it
	// can be one of the jobs a status only counts (ciPipelineJobs.hidden).
	older bool
}

// ciPipelineJobs are the jobs of one pipeline in the recorder's memory.
type ciPipelineJobs struct {
	jobs map[int64]ciJob
	// hidden counts the jobs of a list from a status that it does not name
	// (more than aiv1.MaxCIJobs), until a listing names them.
	hidden map[aiv1.CIJobState]int32
	// first is the first job event, last the last sign of the pipeline (an
	// event, a listing, or the start with a list from a status).
	first, last time.Time
	// seeded: the list in the status was looked at. Of what follows, each is a
	// reason to list the jobs once (incomplete), until complete.
	seeded     bool
	fromStatus bool // the list came from the status: a restart
	missed     bool // a job is older than the recorder, or was dropped
	created    bool // an event of a job's creation came: no reason if so
	complete   bool
	// endedAt is when the recorder saw the end; done once it dealt with it.
	endedAt time.Time
	done    bool
	// tries counts failed listings; none is sent before tryAt.
	tries int
	tryAt time.Time
}

// ciJobOf is the job of an event that came at now.
func ciJobOf(ev webhook.JobEvent, now time.Time) ciJob {
	j := newCIJob(ev.ID, ev.Name, ev.Stage, ev.State, ev.CreatedAt, ev.StartedAt, ev.FinishedAt)
	j.seen = now
	if !ev.ChangedAt.IsZero() {
		j.at = ev.ChangedAt
	}
	return j
}

// newCIJob is a job whose newest time is its finish, else its start, else its
// creation. The status keeps times by the second.
func newCIJob(id int64, name, stage string, state aiv1.CIJobState, created, started, finished time.Time) ciJob {
	j := ciJob{CIJob: aiv1.CIJob{ID: id, Name: name, Stage: stage, State: state}, at: created}
	if !started.IsZero() {
		j.at, j.StartedAt = started, new(metav1.NewTime(started).Rfc3339Copy())
	}
	if !finished.IsZero() {
		j.at, j.FinishedAt = finished, new(metav1.NewTime(finished).Rfc3339Copy())
	}
	return j
}

// ciJobStage orders the states of one job in time.
func ciJobStage(s aiv1.CIJobState) int {
	switch s {
	case aiv1.CIJobWaiting:
		return 0
	case aiv1.CIJobRunning:
		return 1
	}
	return 2
}

// put takes a job unless it is stale: the newest time of a job wins, and at
// the same time the later state. A job with a higher ID replaces one of the
// same name (a retry).
func (p *ciPipelineJobs) put(j ciJob) webhook.JobResult {
	if cur, ok := p.jobs[j.ID]; ok {
		if c := j.at.Compare(cur.at); c < 0 || c == 0 && ciJobStage(j.State) <= ciJobStage(cur.State) {
			return webhook.JobStale
		}
		p.jobs[j.ID] = j
		return webhook.JobRecorded
	}
	retry := false
	for id, o := range p.jobs {
		if o.Name != j.Name {
			continue
		}
		if id > j.ID {
			return webhook.JobStale
		}
		delete(p.jobs, id)
		retry = true
	}
	if len(p.jobs) >= ciJobsPerPipeline {
		p.missed = true
		return webhook.JobDropped
	}
	if p.jobs == nil {
		p.jobs = map[int64]ciJob{}
	}
	p.jobs[j.ID] = j
	if j.older && !retry {
		p.unhide(j.State)
	}
	return webhook.JobRecorded
}

// unhide takes a job that is named now and has the state s off the hidden
// counts, so it does not count twice. Which count it was in is not known: most
// likely that of a state it just left.
func (p *ciPipelineJobs) unhide(s aiv1.CIJobState) {
	order := []aiv1.CIJobState{aiv1.CIJobRunning, aiv1.CIJobWaiting, s}
	if ciJobStage(s) < 2 {
		order = []aiv1.CIJobState{aiv1.CIJobWaiting, aiv1.CIJobRunning}
	}
	for _, from := range append(order, aiv1.CIJobStates...) {
		if p.hidden[from] > 0 {
			p.hidden[from]--
			return
		}
	}
}

// event takes a job event that came at now; the recorder runs since started.
func (p *ciPipelineJobs) event(ev webhook.JobEvent, now, started time.Time) webhook.JobResult {
	if p.first.IsZero() {
		p.first = now
	}
	p.last = now
	p.created = p.created || ev.Created
	p.missed = p.missed || !ev.CreatedAt.IsZero() && ev.CreatedAt.Before(started)
	j := ciJobOf(ev, now)
	j.older = ev.CreatedAt.Before(started) // also without a time
	return p.put(j)
}

// seed takes the list of the status once, under what events told already.
func (p *ciPipelineJobs) seed(stored *aiv1.CIJobs, now time.Time) {
	if p.seeded {
		return
	}
	p.seeded = true
	if stored == nil {
		return
	}
	p.fromStatus = true
	if p.last.IsZero() {
		p.last = now
	}
	// Jobs of events that came before the list and that it does not name.
	var early []aiv1.CIJobState
	for _, j := range p.jobs {
		if j.older && !slices.ContainsFunc(stored.Items, func(it aiv1.CIJob) bool { return it.ID == j.ID || it.Name == j.Name }) {
			early = append(early, j.State)
		}
	}
	named := map[aiv1.CIJobState]int32{}
	for _, it := range stored.Items {
		named[it.State]++
		j := ciJob{CIJob: it}
		for _, t := range []*metav1.Time{it.StartedAt, it.FinishedAt} {
			if t != nil {
				j.at = t.Time
			}
		}
		p.put(j)
	}
	p.hidden = map[aiv1.CIJobState]int32{}
	for _, s := range aiv1.CIJobStates {
		if n := *stored.Count(s) - named[s]; n > 0 {
			p.hidden[s] = n
		}
	}
	for _, s := range early {
		p.unhide(s)
	}
}

// list is what the status shows of the jobs.
func (p *ciPipelineJobs) list(id int64) *aiv1.CIJobs {
	jobs := make([]aiv1.CIJob, 0, len(p.jobs))
	for _, j := range p.jobs {
		jobs = append(jobs, j.CIJob)
	}
	out := aiv1.NewCIJobs(id, jobs)
	if out != nil {
		for s, n := range p.hidden {
			*out.Count(s) += n
		}
	}
	return out
}

func (p *ciPipelineJobs) has(s aiv1.CIJobState) bool {
	if p.hidden[s] > 0 {
		return true
	}
	for _, j := range p.jobs {
		if j.State == s {
			return true
		}
	}
	return false
}

// drop forgets the jobs of a state.
func (p *ciPipelineJobs) drop(s aiv1.CIJobState) {
	delete(p.hidden, s)
	maps.DeleteFunc(p.jobs, func(_ int64, j ciJob) bool { return j.State == s })
}

// incomplete: job events come, but some may be missing. A pipeline without
// any event is never incomplete.
func (p *ciPipelineJobs) incomplete() bool {
	return !p.first.IsZero() && !p.complete && (p.fromStatus || p.missed || !p.created)
}

// setEnded notes whether the pipeline is over. One that runs again ends anew.
func (p *ciPipelineJobs) setEnded(ended bool, now time.Time) {
	switch {
	case !ended:
		p.endedAt, p.done = time.Time{}, false
	case p.endedAt.IsZero():
		p.endedAt, p.done, p.tries, p.tryAt = now, false, 0, time.Time{}
	}
}

func (p *ciPipelineJobs) ending() bool { return !p.endedAt.IsZero() && !p.done }

// tick does what is due at now. It reports whether the pipeline's jobs are to
// be listed, and when to look again (zero: at the next event).
func (p *ciPipelineJobs) tick(now time.Time) (list bool, next time.Time) {
	var due time.Time // of the listing
	switch {
	case p.ending():
		due = p.endedAt.Add(ciJobsSettle)
		open := p.has(aiv1.CIJobRunning) || p.has(aiv1.CIJobWaiting)
		if !now.Before(due) && !open && !p.incomplete() {
			p.done, due = true, time.Time{}
		}
	case p.incomplete():
		due = p.first
		if !p.fromStatus && !p.missed {
			due = due.Add(ciJobsSettle)
		}
	}
	if !due.IsZero() {
		if p.tryAt.After(due) {
			due = p.tryAt
		}
		if !now.Before(due) {
			return true, time.Time{}
		}
		next = due
	}
	if p.has(aiv1.CIJobRunning) {
		quiet := p.last.Add(ciJobsQuiet)
		if !now.Before(quiet) {
			p.drop(aiv1.CIJobRunning)
		} else if next.IsZero() || quiet.Before(next) {
			next = quiet
		}
	}
	return false, next
}

// listed replaces the jobs by GitLab's listing, asked for at asked; events
// that came since then still count. At the end of the pipeline, what has not
// started did not run.
func (p *ciPipelineJobs) listed(jobs []gitlab.Job, asked, now time.Time) {
	since := p.jobs
	p.jobs, p.hidden = map[int64]ciJob{}, nil
	for _, j := range jobs {
		state, ok := aiv1.CIJobStateOf(j.Status, j.AllowFailure)
		if !ok {
			state = aiv1.CIJobWaiting
		}
		if p.ending() && (state == aiv1.CIJobWaiting || j.Status == "canceling") {
			state = aiv1.CIJobNotRun
		}
		p.put(newCIJob(j.ID, webhook.JobName(j.Name), webhook.JobStage(j.Stage), state, orZero(j.CreatedAt), orZero(j.StartedAt), orZero(j.FinishedAt)))
	}
	for _, j := range since {
		if !j.seen.IsZero() && !j.seen.Before(asked) {
			p.put(j)
		}
	}
	p.last = now
	p.settled()
}

// listFailed notes a listing that failed at now. After the last try, or when
// none can help (final), the recorder goes on with what it has; at the end of
// the pipeline, jobs without a known result do not stay open.
func (p *ciPipelineJobs) listFailed(now time.Time, final bool) {
	if !final && p.tries < len(ciJobsBackoff) {
		p.tryAt = now.Add(ciJobsBackoff[p.tries])
		p.tries++
		return
	}
	if p.ending() {
		p.drop(aiv1.CIJobRunning)
		if n := p.hidden[aiv1.CIJobWaiting]; n > 0 {
			p.hidden[aiv1.CIJobNotRun] += n
			delete(p.hidden, aiv1.CIJobWaiting)
		}
		for id, j := range p.jobs {
			if j.State == aiv1.CIJobWaiting {
				j.State = aiv1.CIJobNotRun
				p.jobs[id] = j
			}
		}
	}
	p.settled()
}

// settled ends the wait for a listing.
func (p *ciPipelineJobs) settled() {
	p.complete, p.tries, p.tryAt = true, 0, time.Time{}
	if p.ending() {
		p.done = true
	}
}

func orZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

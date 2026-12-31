package controller

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/webhook"
)

// ciT0 is when the recorder of these tests starts.
var ciT0 = time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

func ciAt(sec float64) time.Time { return ciT0.Add(time.Duration(sec * float64(time.Second))) }

// jobEvent is an event of job id, in a status since sec seconds after ciT0.
func jobEvent(id int64, name, status string, sec float64) webhook.JobEvent {
	state, ok := aiv1.CIJobStateOf(status, false)
	if !ok {
		panic(status)
	}
	ev := webhook.JobEvent{PipelineID: 7, ID: id, Name: name, Stage: "test", State: state, Created: status == "created", CreatedAt: ciAt(1), ChangedAt: ciAt(sec)}
	if state != aiv1.CIJobWaiting {
		ev.StartedAt = ciAt(sec)
	}
	if ciJobStage(state) == 2 {
		ev.FinishedAt = ciAt(sec)
	}
	return ev
}

// showJobs is a list as "Passed:1 | build=Passed".
func showJobs(j *aiv1.CIJobs) string {
	if j == nil {
		return ""
	}
	var counts, items []string
	for _, s := range aiv1.CIJobStates {
		if n := *j.Count(s); n > 0 {
			counts = append(counts, fmt.Sprintf("%s:%d", s, n))
		}
	}
	for _, it := range j.Items {
		items = append(items, fmt.Sprintf("%s#%d=%s", it.Name, it.ID, it.State))
	}
	return strings.Join(counts, " ") + " | " + strings.Join(items, " ")
}

func wantJobs(t *testing.T, j *aiv1.CIJobs, want string) {
	t.Helper()
	if got := showJobs(j); got != want {
		t.Fatalf("jobs\n got %s\nwant %s", got, want)
	}
}

// Late, double and early events of the same pipeline give one list, in any
// order of arrival.
func TestCIPipelineJobsInAnyOrder(t *testing.T) {
	events := []webhook.JobEvent{
		jobEvent(1, "build", "created", 1), jobEvent(2, "test", "created", 1), jobEvent(1, "build", "pending", 1),
		jobEvent(1, "build", "running", 2), jobEvent(1, "build", "running", 2), jobEvent(1, "build", "failed", 5),
		// The retry of build, then test.
		jobEvent(3, "build", "created", 6), jobEvent(3, "build", "running", 7), jobEvent(3, "build", "success", 9),
		jobEvent(2, "test", "running", 9), jobEvent(1, "build", "failed", 5),
	}
	for seed := range uint64(50) {
		r := rand.New(rand.NewPCG(seed, 1))
		r.Shuffle(len(events), func(i, j int) { events[i], events[j] = events[j], events[i] })
		p := &ciPipelineJobs{}
		for _, ev := range events {
			p.event(ev, ciAt(10), ciT0)
		}
		wantJobs(t, p.list(7), "Running:1 Passed:1 | test#2=Running build#3=Passed")
	}
}

func TestCIPipelineJobsPutResults(t *testing.T) {
	p := &ciPipelineJobs{}
	for _, c := range []struct {
		ev   webhook.JobEvent
		want webhook.JobResult
	}{
		{jobEvent(5, "a", "running", 5), webhook.JobRecorded},
		{jobEvent(5, "a", "running", 5), webhook.JobStale},    // double
		{jobEvent(5, "a", "pending", 4), webhook.JobStale},    // late
		{jobEvent(5, "a", "created", 5), webhook.JobStale},    // same time, earlier state
		{jobEvent(5, "a", "success", 5), webhook.JobRecorded}, // same time, later state
		{jobEvent(4, "a", "success", 9), webhook.JobStale},    // the job it replaced
	} {
		if got := p.event(c.ev, ciAt(10), ciT0); got != c.want {
			t.Fatalf("%+v: %s, want %s", c.ev, got, c.want)
		}
	}
	for i := range int64(ciJobsPerPipeline - 1) {
		p.event(jobEvent(100+i, fmt.Sprint("j", i), "created", 1), ciAt(1), ciT0)
	}
	if got := p.event(jobEvent(9999, "more", "created", 1), ciAt(1), ciT0); got != webhook.JobDropped || len(p.jobs) != ciJobsPerPipeline || !p.incomplete() {
		t.Fatalf("over the bound: %s, %d jobs, incomplete %v", got, len(p.jobs), p.incomplete())
	}
	if l := p.list(7); len(l.Items) != aiv1.MaxCIJobs || l.Total() != ciJobsPerPipeline {
		t.Fatalf("%d items, total %d", len(l.Items), l.Total())
	}
}

// listsAt runs tick each second from ciT0 and returns when it asks for a
// listing; answer is called then.
func (p *ciPipelineJobs) listsAt(until int, answer func(now time.Time)) (at []int) {
	for s := range until {
		if list, _ := p.tick(ciAt(float64(s))); list {
			at = append(at, s)
			answer(ciAt(float64(s)))
		}
	}
	return at
}

// A listing is asked for only where events may be missing, and once.
func TestCIPipelineJobsListing(t *testing.T) {
	old := jobEvent(1, "a", "running", 2)
	old.CreatedAt = ciT0.Add(-time.Minute)
	stored := aiv1.NewCIJobs(7, []aiv1.CIJob{{ID: 1, Name: "a", State: aiv1.CIJobRunning}})
	for _, c := range []struct {
		name   string
		stored *aiv1.CIJobs
		events []webhook.JobEvent
		ended  bool
		want   []int
	}{
		{name: "all events", events: []webhook.JobEvent{jobEvent(1, "a", "created", 1), jobEvent(1, "a", "running", 2)}},
		{name: "no created event", events: []webhook.JobEvent{jobEvent(1, "a", "running", 2)}, want: []int{12}},
		{name: "a job older than the recorder", events: []webhook.JobEvent{old}, want: []int{2}},
		{name: "a restart, then an event", stored: stored, events: []webhook.JobEvent{jobEvent(1, "a", "running", 2)}, want: []int{2}},
		{name: "a restart without an event", stored: stored},
		{name: "ended, all known", events: []webhook.JobEvent{jobEvent(1, "a", "created", 1), jobEvent(1, "a", "success", 2)}, ended: true},
		{name: "ended with an open job", events: []webhook.JobEvent{jobEvent(1, "a", "created", 1)}, ended: true, want: []int{15}},
		{name: "ended while the operator was away", stored: stored, ended: true, want: []int{15}},
		{name: "ended and incomplete: one listing", events: []webhook.JobEvent{jobEvent(1, "a", "success", 2)}, ended: true, want: []int{15}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := &ciPipelineJobs{}
			p.seed(c.stored, ciT0)
			for _, ev := range c.events {
				p.event(ev, ciAt(2), ciT0)
			}
			if c.ended {
				p.setEnded(true, ciAt(5))
			}
			got := p.listsAt(60, func(now time.Time) {
				p.listed([]gitlab.Job{{ID: 1, Name: "a", Status: "success"}, {ID: 2, Name: "b", Status: "manual"}}, now, now)
			})
			if !slices.Equal(got, c.want) {
				t.Fatalf("listed at %v, want %v", got, c.want)
			}
		})
	}
}

// At the end, the listing replaces the list and what never ran is NotRun; a
// job event that comes while it is read still counts.
func TestCIPipelineJobsEnd(t *testing.T) {
	p := &ciPipelineJobs{}
	for id, name := range map[int64]string{1: "a", 2: "b", 3: "gone"} {
		p.event(jobEvent(id, name, "created", 1), ciAt(1), ciT0)
	}
	p.setEnded(true, ciAt(20))
	if list, next := p.tick(ciAt(21)); list || !next.Equal(ciAt(30)) {
		t.Fatalf("list %v, next %v: want a wait for late events", list, next)
	}
	p.event(jobEvent(4, "late", "success", 30), ciAt(30.5), ciT0)
	p.listed([]gitlab.Job{{ID: 1, Name: "a", Status: "success", FinishedAt: new(ciAt(19))}, {ID: 2, Name: "b", Status: "skipped"},
		{ID: 5, Name: "c", Status: "failed", AllowFailure: true}, {ID: 6, Name: "d", Status: "strange"}}, ciAt(30), ciAt(31))
	wantJobs(t, p.list(7), "MayFail:1 Passed:2 NotRun:2 | c#5=MayFail late#4=Passed a#1=Passed b#2=NotRun d#6=NotRun")
	// A manual job started later shows without another listing.
	p.event(jobEvent(2, "b", "running", 60), ciAt(60), ciT0)
	if list, _ := p.tick(ciAt(80)); list || !p.has(aiv1.CIJobRunning) {
		t.Fatal("a job started after the end")
	}
	// Running again, the pipeline ends anew.
	p.setEnded(false, ciAt(90))
	p.setEnded(true, ciAt(100))
	if list, _ := p.tick(ciAt(110)); !list {
		t.Fatal("the second end lists what is open")
	}
}

func TestCIPipelineJobsListingGivesUp(t *testing.T) {
	p := &ciPipelineJobs{}
	p.event(jobEvent(1, "a", "created", 1), ciAt(1), ciT0)
	p.event(jobEvent(2, "b", "running", 2), ciAt(2), ciT0)
	p.setEnded(true, ciT0)
	if got := p.listsAt(400, func(now time.Time) { p.listFailed(now, false) }); !slices.Equal(got, []int{10, 15, 30, 60, 120}) {
		t.Fatalf("listed at %v", got)
	}
	wantJobs(t, p.list(7), "NotRun:1 | a#1=NotRun")

	p.setEnded(false, ciAt(400))
	p.event(jobEvent(3, "c", "created", 400), ciAt(400), ciT0)
	p.setEnded(true, ciAt(400))
	if got := p.listsAt(500, func(now time.Time) { p.listFailed(now, true) }); !slices.Equal(got, []int{410}) {
		t.Fatalf("a refusal is not tried again: %v", got)
	}
}

func TestCIPipelineJobsQuiet(t *testing.T) {
	p := &ciPipelineJobs{}
	p.event(jobEvent(1, "a", "created", 1), ciAt(1), ciT0)
	p.event(jobEvent(2, "b", "running", 2), ciAt(2), ciT0)
	if _, next := p.tick(ciAt(3)); !next.Equal(ciAt(2).Add(ciJobsQuiet)) {
		t.Fatalf("next %v", next)
	}
	p.tick(ciAt(2).Add(ciJobsQuiet))
	wantJobs(t, p.list(7), "Waiting:1 | a#1=Waiting")

	// After a restart the time counts from the start.
	p = &ciPipelineJobs{}
	p.seed(aiv1.NewCIJobs(7, []aiv1.CIJob{{ID: 1, Name: "a", State: aiv1.CIJobRunning}, {ID: 2, Name: "b", State: aiv1.CIJobPassed}}), ciAt(100))
	p.tick(ciAt(99).Add(ciJobsQuiet))
	wantJobs(t, p.list(7), "Running:1 Passed:1 | a#1=Running b#2=Passed")
	p.tick(ciAt(100).Add(ciJobsQuiet))
	wantJobs(t, p.list(7), "Passed:1 | b#2=Passed")
}

// After a restart, jobs the status only counts are not counted twice once
// events name them, also when no listing ever does.
func TestCIPipelineJobsHiddenOnesCountOnce(t *testing.T) {
	var jobs []aiv1.CIJob
	for i := range int64(45) {
		jobs = append(jobs, aiv1.CIJob{ID: i + 1, Name: fmt.Sprint("j", i+1), State: aiv1.CIJobWaiting})
	}
	stored := aiv1.NewCIJobs(7, jobs) // names 1 to 30
	old := func(id int64, status string, sec float64) webhook.JobEvent {
		ev := jobEvent(id, fmt.Sprint("j", id), status, sec)
		ev.CreatedAt = ciT0.Add(-time.Minute)
		return ev
	}
	for _, early := range []bool{false, true} { // an event before the list is read
		p := &ciPipelineJobs{}
		if early {
			p.event(old(31, "running", 1), ciAt(1), ciT0)
		}
		p.seed(stored, ciAt(2))
		if !early {
			p.event(old(31, "running", 1), ciAt(3), ciT0)
		}
		if got := showJobs(p.list(7)); !strings.HasPrefix(got, "Running:1 Waiting:44 |") {
			t.Fatalf("early %v: %s", early, got)
		}
		p.event(old(31, "success", 4), ciAt(4), ciT0)             // named by now
		p.event(old(1, "running", 4), ciAt(4), ciT0)              // named by the list
		p.event(old(32, "failed", 5), ciAt(5), ciT0)              // its start was missed
		p.event(jobEvent(99, "new", "created", 6), ciAt(6), ciT0) // created since
		if got := showJobs(p.list(7)); !strings.HasPrefix(got, "Failed:1 Running:1 Waiting:43 Passed:1 |") {
			t.Fatalf("early %v: %s", early, got)
		}
		// The listing is refused, and the rest of the jobs end.
		p.listFailed(ciAt(7), true)
		for id := range int64(45) {
			p.event(old(id+1, "success", 10), ciAt(10), ciT0)
		}
		if got := showJobs(p.list(7)); !strings.HasPrefix(got, "Waiting:1 Passed:45 |") {
			t.Fatalf("early %v, all ended: %s", early, got)
		}
	}
}

// A list of the status with more jobs than it names keeps its counts.
func TestCIPipelineJobsSeed(t *testing.T) {
	var jobs []aiv1.CIJob
	for i := range int64(45) {
		jobs = append(jobs, aiv1.CIJob{ID: i + 1, Name: fmt.Sprint("j", i), State: aiv1.CIJobPassed})
	}
	stored := aiv1.NewCIJobs(7, jobs)
	p := &ciPipelineJobs{}
	p.seed(stored, ciT0)
	if got := p.list(7); showJobs(got) != showJobs(stored) || got.Total() != 45 {
		t.Fatalf("got %s", showJobs(got))
	}
	// Events told more than the older list.
	p = &ciPipelineJobs{}
	p.event(jobEvent(1, "j0", "failed", 3), ciAt(3), ciT0)
	p.seed(aiv1.NewCIJobs(7, []aiv1.CIJob{{ID: 1, Name: "j0", State: aiv1.CIJobRunning}, {ID: 2, Name: "x", State: aiv1.CIJobWaiting}}), ciAt(4))
	wantJobs(t, p.list(7), "Failed:1 Waiting:1 | j0#1=Failed x#2=Waiting")
}

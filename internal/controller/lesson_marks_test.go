package controller

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/lessons"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// milestone stores the shop's milestone iid, done 0 while it runs.
func (e *lessonsEnv) milestone(iid int64, started time.Time, done time.Duration) {
	e.t.Helper()
	m := store.MilestoneSnapshot{Project: shopKey, IID: iid, State: "open", StartedAt: started}
	if done > 0 {
		m.State, m.DoneAt = "closed", started.Add(done)
	}
	if _, err := e.s.SaveMilestone(e.ctx, m, farAhead); err != nil {
		e.t.Fatal(err)
	}
}

// finding stores a review finding in each milestone.
func (e *lessonsEnv) finding(title string, at time.Time, milestones ...int64) {
	e.t.Helper()
	var rows []store.Finding
	for _, m := range milestones {
		rows = append(rows, store.Finding{Key: fmt.Sprintf("%s/%d", title, m), At: at, Namespace: ns, Project: "shop", MilestoneIID: m,
			IssueIID: 10 * m, Task: "t", Run: 1, Round: 1, Reviewer: "r", Severity: "major", Title: title, ExpiresAt: farAhead})
	}
	if _, err := e.s.InsertFindings(e.ctx, rows); err != nil {
		e.t.Fatal(err)
	}
}

// request moves the clock to the next weekly run, which must start, and
// returns its digest.
func (e *lessonsEnv) request() lessons.Digest {
	e.t.Helper()
	last := e.task().Spec.RunRequest
	e.now = e.status().NextRun.Time
	e.reconcile()
	task := e.task()
	if task.Spec.RunRequest != last+1 {
		e.t.Fatalf("run request %d after %d", task.Spec.RunRequest, last)
	}
	var d lessons.Digest
	if err := json.Unmarshal([]byte(task.Spec.Lessons.Digest), &d); err != nil {
		e.t.Fatal(err)
	}
	return d
}

// answer ends the run a minute later with res, nil for a failed one.
func (e *lessonsEnv) answer(res *aiv1.LessonsResult) {
	e.t.Helper()
	e.end(res)
	e.now = e.now.Add(time.Minute)
	e.reconcile()
	if e.task().Spec.Lessons.Digest != "" {
		e.t.Fatal("the run is not recorded")
	}
}

// refOf is the ref of the item with this text.
func refOf(t *testing.T, d lessons.Digest, text string) string {
	t.Helper()
	for _, it := range d.Items {
		if it.Text == text {
			return it.Ref
		}
	}
	t.Fatalf("no item %q in the digest", text)
	return ""
}

func marks(id int64, refs ...string) *aiv1.LessonsResult {
	return &aiv1.LessonsResult{Recurrences: []aiv1.LessonRecurrence{{Lesson: id, Refs: refs}}}
}

// proposed lets the first run propose a lesson without jobs that cites the
// finding "Missing test", and accepts it.
func (e *lessonsEnv) proposed(target aiv1.LessonTarget, file string) int64 {
	e.t.Helper()
	e.reconcile()
	d := e.request()
	e.answer(&aiv1.LessonsResult{Proposals: []aiv1.LessonProposal{{Title: "Test it", Target: target, Files: []string{file}, Change: "x",
		Why: "y", Problem: "Tests are missing.", Evidence: []string{refOf(e.t, d, "Missing test")}}}})
	id := e.open()[0].ID
	if l := e.lesson(id); l.Counts != nil || l.CheckedAt != nil {
		e.t.Fatalf("an open proposal without jobs has a result: %+v", l.LessonResult)
	}
	e.accept(id, shopKey)
	return id
}

// counts compares the lesson's stored counts after its latest check.
func (e *lessonsEnv) counts(what string, id int64, verdict lessons.Verdict, before, after lessons.Tally) {
	e.t.Helper()
	l := e.lesson(id)
	var c lessons.Counts
	if err := json.Unmarshal(l.Counts, &c); err != nil {
		e.t.Fatalf("%s: counts %q: %v", what, l.Counts, err)
	}
	if l.Verdict != string(verdict) || c.Unit != lessons.Milestones || c.Before.Tally != before || c.After != after {
		e.t.Fatalf("%s: verdict %q, counts %s; want %q, %v before and %v after", what, l.Verdict, l.Counts, verdict, before, after)
	}
}

func TestLessonMarksCount(t *testing.T) {
	const day = 24 * time.Hour
	e := newLessonsEnv(t)
	for iid := int64(1); iid <= 4; iid++ {
		e.milestone(iid, t0.AddDate(0, 0, -10), day)
	}
	e.finding("Missing test", t0.AddDate(0, 0, -9), 1, 2, 3)
	id := e.proposed(aiv1.LessonTargetRepo, "CLAUDE.md")
	landed := e.now
	e.event(shopKey, 500, "merged", landed, nil)
	before := lessons.Tally{Cases: 3, Total: 4}
	e.check("landed", id, landed.Add(time.Hour), lessons.TooEarly, before, lessons.Tally{})

	// 5 is done before the run, 6 after it.
	e.milestone(5, landed.Add(day), day)
	e.milestone(6, landed.Add(2*day), 0)
	e.finding("Untested code", landed.Add(3*day), 5, 6)
	d := e.request()
	e.answer(marks(id, refOf(t, d, "Untested code")))
	e.counts("marked, at once", id, lessons.TooEarly, before, lessons.Tally{Cases: 1, Total: 1})
	e.milestone(6, landed.Add(2*day), e.now.Sub(landed)-2*day)
	e.check("done after the run", id, e.now.Add(2*time.Hour), lessons.TooEarly, before, lessons.Tally{Cases: 1, Total: 1})

	// A run that marks nothing sees 6 as well; the first run's mark counts.
	e.request()
	e.answer(&aiv1.LessonsResult{})
	after := lessons.Tally{Cases: 2, Total: 2}
	e.counts("seen by a later run", id, lessons.TooEarly, before, after)

	// 7 waits for a run with a result.
	e.milestone(7, e.now.Add(time.Hour), day)
	e.request()
	e.answer(nil)
	e.check("a failed run", id, e.now.Add(2*time.Hour), lessons.TooEarly, before, after)
	storetest.Exec(t, "UPDATE review_findings SET milestone_iid = 1")
	e.now = e.status().NextRun.Time
	e.reconcile()
	if got := e.status().LastOutcome; got != lessons.ErrNotEnoughEvidence.Error() {
		t.Fatalf("outcome %q", got)
	}
	e.check("not enough evidence", id, e.now.Add(2*time.Hour), lessons.TooEarly, before, after)
	e.finding("Else", e.now, 1, 2, 3)
	e.request()
	e.answer(&aiv1.LessonsResult{})
	e.counts("the next run", id, lessons.TooEarly, before, lessons.Tally{Cases: 2, Total: 3})
}

// TestLessonCutDigest: a run has not seen a milestone that started before the
// oldest item it got, also when it marks it.
func TestLessonCutDigest(t *testing.T) {
	const day = 24 * time.Hour
	e := newLessonsEnv(t)
	for iid := int64(1); iid <= 3; iid++ {
		e.milestone(iid, t0.AddDate(0, 0, -10), day)
	}
	e.finding("Missing test", t0.AddDate(0, 0, -9), 1, 2, 3)
	id := e.proposed(aiv1.LessonTargetRepo, "CLAUDE.md")
	landed := e.now
	e.event(shopKey, 500, "merged", landed, nil)
	before := lessons.Tally{Cases: 3, Total: 3}
	e.check("landed", id, landed.Add(time.Hour), lessons.TooEarly, before, lessons.Tally{})

	e.milestone(4, landed.Add(day), 3*day)
	e.milestone(5, landed.Add(3*day), day)
	for i := range 200 {
		e.finding(fmt.Sprintf("%d %s", i, strings.Repeat("x", 380)), landed.Add(2*day+time.Duration(i)*time.Minute), 1, 2, 3)
	}
	e.finding("Untested code", landed.Add(4*day), 4, 5)
	d := e.request()
	if oldest := d.Items[len(d.Items)-1].At; !d.Cut || !oldest.After(landed.Add(day)) || oldest.After(landed.Add(3*day)) {
		t.Fatalf("cut %v, oldest item %v", d.Cut, oldest)
	}
	e.answer(marks(id, refOf(t, d, "Untested code")))
	e.counts("cut", id, lessons.TooEarly, before, lessons.Tally{Cases: 1, Total: 1})
}

// TestLessonSpecPromptHelped: a lesson for the spec prompt is live with the
// next release and helped once enough milestones went without the problem.
func TestLessonSpecPromptHelped(t *testing.T) {
	const day = 24 * time.Hour
	e := newLessonsEnv(t)
	e.restart(map[string]string{"spec": "A"})
	var first []int64
	for iid := int64(1); iid <= 8; iid++ {
		e.milestone(iid, t0.AddDate(0, 0, -10), day)
		first = append(first, iid)
	}
	e.finding("Missing test", t0.AddDate(0, 0, -9), first...)
	id := e.proposed(aiv1.LessonTargetOperator, "prompt:spec")
	e.event(shopKey, 500, "merged", e.now, nil)
	before := lessons.Tally{Cases: 8, Total: 8}
	e.check("merged", id, e.now.Add(time.Hour), lessons.NotLive, before, lessons.Tally{})
	e.restart(map[string]string{"spec": "B"})
	e.check("released", id, e.now.Add(time.Hour), lessons.TooEarly, before, lessons.Tally{})

	e.milestone(9, e.now.Add(time.Hour), day)
	e.milestone(10, e.now.Add(time.Hour), day)
	e.request()
	e.answer(&aiv1.LessonsResult{})
	e.counts("2 of 3 milestones", id, lessons.TooEarly, before, lessons.Tally{Total: 2})
	for iid := int64(11); iid <= 14; iid++ {
		e.milestone(iid, e.now.Add(time.Hour), day)
	}
	e.request()
	e.answer(&aiv1.LessonsResult{})
	e.counts("6 milestones", id, lessons.Helped, before, lessons.Tally{Total: 6})
}

package controller

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/lessons"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// farAhead is when the rows of these tests expire.
var farAhead = t0.AddDate(2, 0, 0)

var fiveJobs = []string{"build:wasm", "node:lint", "rust:lint", "rust:test", "test:coverage"}

// propose stores an open proposal and returns its ID.
func (e *lessonsEnv) propose(target aiv1.LessonTarget, files, jobs []string) int64 {
	e.t.Helper()
	if _, err := e.s.InsertLessons(e.ctx, []store.Lesson{{Namespace: ns, Project: "shop", Run: "r", CreatedAt: e.now, Title: "Lesson",
		Target: string(target), Files: files, Jobs: jobs, Change: "x", ExpiresAt: farAhead}}); err != nil {
		e.t.Fatal(err)
	}
	return e.open()[0].ID
}

// accept gives the proposal its issue #500 in project in.
func (e *lessonsEnv) accept(id int64, in store.ProjectKey) {
	e.t.Helper()
	if _, err := e.s.AcceptLesson(e.ctx, shopKey, id, "ada", nil, e.now); err != nil {
		e.t.Fatal(err)
	}
	if err := e.s.SetLessonIssue(e.ctx, shopKey, id, store.LessonIssue{URL: "https://gitlab.example/i/500", Project: in, IID: 500}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *lessonsEnv) event(p store.ProjectKey, issue int64, kind string, at time.Time, data map[string]any) {
	e.t.Helper()
	if _, err := e.s.InsertEvents(e.ctx, []store.Event{{Key: fmt.Sprintf("%s/%d/%s", p.Name, issue, kind), At: at, Namespace: p.Namespace,
		Project: p.Name, IssueIID: issue, Task: "t", Kind: kind, Data: data, ExpiresAt: farAhead}}); err != nil {
		e.t.Fatal(err)
	}
}

// issues stores n merged issues of the shop from IID first on, started at at;
// in the first ones, one of the jobs each failed.
func (e *lessonsEnv) issues(first, n int64, at time.Time, failed ...string) {
	e.t.Helper()
	var calls []store.Call
	for i := range n {
		iid := first + i
		calls = append(calls, store.Call{Key: fmt.Sprintf("c/%d", iid), At: at, Namespace: ns, Project: "shop", IssueIID: iid, Task: "t",
			Run: 1, Seq: iid, Kind: "implement", Role: "implement", Engine: "claude", CostSource: "unknown", ExpiresAt: farAhead})
		if i < int64(len(failed)) {
			e.event(shopKey, iid, "ci", at.Add(time.Minute), map[string]any{"state": "Failed", "failedJobs": []string{failed[i]}})
		}
		e.event(shopKey, iid, "merged", at.Add(2*time.Minute), nil)
	}
	if _, err := e.s.InsertCalls(e.ctx, calls); err != nil {
		e.t.Fatal(err)
	}
}

func (e *lessonsEnv) lesson(id int64) store.Lesson {
	e.t.Helper()
	l, err := e.s.GetLesson(e.ctx, shopKey, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

// check moves the clock to at, syncs, and compares the lesson's verdict and
// its counts before and after.
func (e *lessonsEnv) check(what string, id int64, at time.Time, verdict lessons.Verdict, before, after lessons.Tally) (store.Lesson, lessons.Counts) {
	e.t.Helper()
	e.now = at
	e.reconcile()
	l := e.lesson(id)
	var c lessons.Counts
	if l.Counts != nil {
		if err := json.Unmarshal(l.Counts, &c); err != nil {
			e.t.Fatal(err)
		}
	}
	if l.Verdict != string(verdict) || c.Before.Tally != before || c.After != after || l.CheckedAt == nil || !l.CheckedAt.Equal(at) {
		e.t.Fatalf("%s: verdict %q, counts %s, checked %v; want %q, %v before and %v after", what, l.Verdict, l.Counts, l.CheckedAt, verdict, before, after)
	}
	return l, c
}

func isAt(got *time.Time, want time.Time) bool { return got != nil && got.Equal(want) }

func TestLessonJobResults(t *testing.T) {
	e := newLessonsEnv(t)
	// Also while lessons are off.
	off := false
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Lessons.Enabled = &off })
	e.issues(1, 20, t0.AddDate(0, 0, -3), append(fiveJobs[:5:5], "other")...)
	before := lessons.Tally{Cases: 5, Total: 20}
	id := e.propose(aiv1.LessonTargetRepo, []string{"CLAUDE.md"}, fiveJobs)

	l, c := e.check("open", id, t0, "", before, lessons.Tally{})
	if c.Needed == nil || *c.Needed != 12 || c.Before.Days != 30 || l.LandedAt != nil || l.FinalAt != nil {
		t.Fatalf("open: %+v, %+v", c, l.LessonResult)
	}
	e.accept(id, shopKey)
	at := t0.Add(time.Hour)
	e.check("accepted", id, at, lessons.NotLive, before, lessons.Tally{})

	landed := at.Add(time.Minute)
	e.event(shopKey, 500, "merged", landed, nil)
	e.issues(100, 2, landed.Add(time.Minute), "rust:test")
	// Not twice within an hour.
	e.now = at.Add(time.Hour - time.Second)
	e.reconcile()
	if l := e.lesson(id); l.LandedAt != nil || !isAt(l.CheckedAt, at) {
		t.Fatalf("checked again within the hour: %+v", l.LessonResult)
	}
	l, c = e.check("landed", id, at.Add(time.Hour), lessons.TooEarly, before, lessons.Tally{Cases: 1, Total: 2})
	if !isAt(l.LandedAt, landed) || !isAt(l.LiveAt, landed) || *c.Needed != 10 || len(c.Weeks) != 9 {
		t.Fatalf("landed: %+v, %+v", l.LessonResult, c)
	}
	e.issues(200, 60, landed.AddDate(0, 0, 2))
	if l, _ = e.check("helped", id, t0.AddDate(0, 0, 3), lessons.Helped, before, lessons.Tally{Cases: 1, Total: 62}); l.FinalAt != nil {
		t.Fatal("final after three days")
	}
}

func TestLessonFinal(t *testing.T) {
	e := newLessonsEnv(t)
	e.issues(1, 20, t0.AddDate(0, 0, -3), fiveJobs...)
	id := e.propose(aiv1.LessonTargetRepo, []string{"CLAUDE.md"}, fiveJobs)
	e.accept(id, shopKey)
	e.event(shopKey, 500, "merged", t0, nil)
	e.issues(100, 60, t0.AddDate(0, 0, 1))
	before, after := lessons.Tally{Cases: 5, Total: 20}, lessons.Tally{Total: 60}
	end := t0.AddDate(0, 0, 90)
	if l, _ := e.check("last day", id, end.Add(-time.Hour), lessons.Helped, before, after); l.FinalAt != nil {
		t.Fatal("final before the end")
	}
	// The first check after the end counts until the end.
	e.issues(300, 5, end.Add(time.Hour), fiveJobs...)
	final, _ := e.check("final", id, end.AddDate(0, 0, 2), lessons.Helped, before, after)
	if !isAt(final.FinalAt, end) {
		t.Fatalf("final at %v, want %v", final.FinalAt, end)
	}
	storetest.Exec(t, `UPDATE history_events SET expires_at = $1`, e.now)
	e.issues(400, 5, t0.AddDate(0, 0, 5), fiveJobs...)
	e.now = e.now.AddDate(0, 0, 10)
	e.reconcile()
	if got := e.lesson(id); !reflect.DeepEqual(got, final) {
		t.Fatalf("changed after the end:\n%+v\nwant\n%+v", got, final)
	}
}

// TestLessonUndoLanded: the count stops when the undo issue lands.
func TestLessonUndoLanded(t *testing.T) {
	e := newLessonsEnv(t)
	operator := store.ProjectKey{Namespace: "ops", Name: "operator"}
	e.issues(1, 60, t0.AddDate(0, 0, -3), fiveJobs[0])
	id := e.propose(aiv1.LessonTargetRepo, []string{"CLAUDE.md"}, fiveJobs)
	e.accept(id, shopKey)
	e.event(shopKey, 500, "merged", t0, nil)
	e.issues(100, 10, t0.Add(time.Hour), fiveJobs...)
	before, after := lessons.Tally{Cases: 1, Total: 60}, lessons.Tally{Cases: 5, Total: 10}
	hour := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Hour) }
	e.check("worse", id, hour(2), lessons.GotWorse, before, after)

	if _, err := e.s.ClaimLessonUndo(e.ctx, shopKey, id, "ada", e.now); err != nil {
		t.Fatal(err)
	}
	if err := e.s.SetLessonUndo(e.ctx, shopKey, id, store.LessonIssue{URL: "https://gitlab.example/i/600", Project: operator, IID: 600}); err != nil {
		t.Fatal(err)
	}
	// The same number in the lesson's own project is another issue.
	e.event(shopKey, 600, "merged", hour(2), nil)
	if l, _ := e.check("not landed", id, hour(3), lessons.GotWorse, before, after); l.FinalAt != nil {
		t.Fatalf("final at %v before the undo landed", l.FinalAt)
	}
	landed := hour(3).Add(time.Minute)
	e.event(operator, 600, "merged", landed, nil)
	e.issues(200, 100, landed.Add(time.Minute))
	final, _ := e.check("landed", id, hour(5), lessons.GotWorse, before, after)
	if !isAt(final.FinalAt, landed) {
		t.Fatalf("final at %v, want %v", final.FinalAt, landed)
	}
	e.issues(300, 100, landed.Add(time.Hour))
	e.now = hour(48)
	e.reconcile()
	if got := e.lesson(id); !reflect.DeepEqual(got, final) {
		t.Fatalf("changed after the undo:\n%+v\nwant\n%+v", got, final)
	}
}

// restart is a start of the operator with these built-in prompts.
func (e *lessonsEnv) restart(prompts map[string]string) {
	e.r.BuiltInPrompts, e.r.promptsRecorded = prompts, false
}

func TestLessonOperatorLive(t *testing.T) {
	e := newLessonsEnv(t)
	operator := store.ProjectKey{Namespace: "ops", Name: "operator"}
	e.restart(map[string]string{"spec": "A", "plan": "A"})
	e.issues(1, 20, t0.AddDate(0, 0, -3), fiveJobs...)
	id := e.propose(aiv1.LessonTargetOperator, []string{"prompt:spec"}, fiveJobs)
	e.accept(id, operator)
	before := lessons.Tally{Cases: 5, Total: 20}
	hour := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Hour) }
	e.check("not landed", id, hour(0), lessons.NotLive, before, lessons.Tally{})

	landed := hour(0).Add(time.Minute)
	e.event(operator, 500, "merged", landed, nil)
	e.issues(100, 2, landed.Add(time.Minute), "rust:test")
	e.check("merged", id, hour(1), lessons.NotLive, before, lessons.Tally{})
	e.restart(map[string]string{"spec": "A", "plan": "B"})
	l, _ := e.check("another prompt changed", id, hour(2), lessons.NotLive, before, lessons.Tally{})
	if !isAt(l.LandedAt, landed) || l.LiveAt != nil {
		t.Fatalf("before the release: %+v", l.LessonResult)
	}
	e.restart(map[string]string{"spec": "B", "plan": "B"})
	e.check("released", id, hour(3), lessons.TooEarly, before, lessons.Tally{})
	// What started between the landing and the release counts nowhere.
	e.issues(200, 3, hour(3).Add(time.Minute), "rust:test")
	l, _ = e.check("counting", id, hour(4), lessons.TooEarly, before, lessons.Tally{Cases: 1, Total: 3})
	if !isAt(l.LiveAt, hour(3)) {
		t.Fatalf("live at %v, want %v", l.LiveAt, hour(3))
	}
}

// A lesson that landed before the first recorded prompt is live from then on,
// and one without job names counts milestones, none yet.
func TestLessonLandedBeforeTheFirstPrompt(t *testing.T) {
	e := newLessonsEnv(t)
	e.restart(map[string]string{"spec": "A"})
	id := e.propose(aiv1.LessonTargetOperator, []string{"prompt:spec"}, nil)
	e.accept(id, shopKey)
	e.event(shopKey, 500, "merged", t0.AddDate(0, 0, -4), nil)
	l, c := e.check("first start", id, t0, lessons.TooEarly, lessons.Tally{}, lessons.Tally{})
	if !isAt(l.LiveAt, t0) || c.Unit != lessons.Milestones || c.Before.Days != 90 || len(c.Weeks) != 0 {
		t.Fatalf("result %+v", l.LessonResult)
	}
}

func TestLessonCheckErrorStartsTheRun(t *testing.T) {
	e := newLessonsEnv(t)
	e.evidence(3)
	e.reconcile()
	e.now = e.status().NextRun.Time
	e.restart(map[string]string{"spec": "A"})
	storetest.Exec(t, "DROP TABLE builtin_prompts")
	ph := lessonsPhase{e.projectPoll()}
	ph.run(e.ctx)
	if len(ph.errs) != 1 || !strings.Contains(ph.errs[0].Error(), "lesson results: recording the built-in prompts") {
		t.Errorf("errs %v", ph.errs)
	}
	if got := e.task().Spec.RunRequest; got != 1 {
		t.Fatalf("run request %d, want the due run", got)
	}
	// It is tried again.
	if e.r.promptsRecorded {
		t.Error("the prompts count as recorded")
	}
}

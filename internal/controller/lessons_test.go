package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

const lessonsTaskName = "shop-lessons"

var shopKey = store.ProjectKey{Namespace: ns, Name: "shop"}

// lessonsEnv is a project with a research store and a clock the test moves.
type lessonsEnv struct {
	*projectEnv
	s   *store.Store
	now time.Time
}

func newLessonsEnv(t *testing.T) *lessonsEnv {
	t.Helper()
	e := &lessonsEnv{projectEnv: newProjectEnv(t), s: storetest.New(t), now: t0}
	e.r.Now = func() time.Time { return e.now }
	e.r.LessonsDB, e.r.HistoryRetention = chatDB{store: e.s}, history.DefaultRetention
	return e
}

// evidence stores a review finding in each of the milestones 1 to n, and an
// older failure of the CI job lint in milestone 1.
func (e *lessonsEnv) evidence(n int64) {
	e.t.Helper()
	var rows []store.Finding
	for i := int64(1); i <= n; i++ {
		rows = append(rows, store.Finding{Key: fmt.Sprintf("f%d", i), At: e.now.Add(-time.Hour), Namespace: ns, Project: "shop",
			MilestoneIID: i, IssueIID: 10 * i, Task: "t", Run: 1, Round: 1, Reviewer: "r", Severity: "major", Title: "Missing test",
			ExpiresAt: e.now.Add(history.DefaultRetention)})
	}
	if _, err := e.s.InsertFindings(e.ctx, rows); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.s.InsertEvents(e.ctx, []store.Event{{Key: "task/t/ci/1/Failed", Kind: "ci", At: e.now.Add(-2 * time.Hour), Namespace: ns,
		Project: "shop", MilestoneIID: 1, IssueIID: 10, Data: map[string]any{"state": "Failed", "failedJobs": []string{"lint"}},
		ExpiresAt: e.now.Add(history.DefaultRetention)}}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *lessonsEnv) status() aiv1.LessonsProjectStatus {
	e.t.Helper()
	st := e.project().Status.Lessons
	if st == nil {
		e.t.Fatal("no status.lessons")
	}
	return *st
}

func (e *lessonsEnv) task() aiv1.AgentTask {
	e.t.Helper()
	task, ok := e.tasks()[lessonsTaskName]
	if !ok {
		e.t.Fatal("no Lessons task")
	}
	return task
}

// startedLessons is an env whose first run is requested.
func startedLessons(t *testing.T) *lessonsEnv {
	t.Helper()
	e := newLessonsEnv(t)
	e.evidence(3)
	e.reconcile()
	e.now = e.status().NextRun.Time
	e.reconcile()
	if got := e.task().Spec.RunRequest; got != 1 {
		t.Fatalf("run request %d, want the first run", got)
	}
	return e
}

// end finishes the task's run with res, or as failed without one.
func (e *lessonsEnv) end(res *aiv1.LessonsResult) {
	e.t.Helper()
	request := e.task().Spec.RunRequest
	e.patchStatus(lessonsTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Run.ActiveRunRequest, s.Run.ObservedRunRequest = request, request
		if s.Run.LastResult = aiv1.RunResultSucceeded; res == nil {
			s.Run.LastResult, s.Run.Summary = aiv1.RunResultFailed, "no\nanswer"
			return
		}
		res.Request = request
		s.Lessons = res
	})
}

func oneProposal() *aiv1.LessonsResult {
	return &aiv1.LessonsResult{Proposals: []aiv1.LessonProposal{{Title: "Run the tests", Target: aiv1.LessonTargetRepo,
		Files: []string{"CLAUDE.md"}, Change: "Run the tests.", Why: "They fail.", Evidence: []string{"E1", "E2", "E9"},
		Problem: "The tests fail in CI.", Jobs: []string{"E2", "E1", "E9"}}},
		Dropped: []string{`"Other": it has no evidence`}}
}

func (e *lessonsEnv) open() []store.Lesson {
	e.t.Helper()
	open, err := e.s.OpenLessons(e.ctx, []store.ProjectKey{shopKey})
	if err != nil {
		e.t.Fatal(err)
	}
	return open
}

func TestFirstLessonsSpread(t *testing.T) {
	seen := map[time.Time]bool{}
	for i := range 50 {
		p := store.ProjectKey{Namespace: ns, Name: fmt.Sprintf("p%d", i)}
		at := firstLessons(p, nil, t0)
		if at.Before(t0) || !at.Before(t0.Add(24*time.Hour)) || !at.Equal(firstLessons(p, nil, t0)) {
			t.Fatalf("%s: first run at %s", p.Name, at)
		}
		seen[at] = true
	}
	if len(seen) < 45 {
		t.Errorf("50 projects start at only %d times", len(seen))
	}
	last := metav1.NewTime(t0.Add(-time.Hour))
	if at := firstLessons(shopKey, &last, t0); !at.Equal(last.Add(7 * 24 * time.Hour)) {
		t.Errorf("a run an hour ago: next at %s", at)
	}
}

func TestLessonsWeeklyRun(t *testing.T) {
	e := newLessonsEnv(t)
	e.r.LessonsOperatorProject = "group/operator"
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.LooseIssues.OwnerSubjects = []string{"ada@x"} })
	e.evidence(3)
	e.reconcile()
	first := e.status().NextRun.Time
	if !first.Equal(firstLessons(shopKey, nil, t0)) || e.task().Spec.RunRequest != 0 {
		t.Fatalf("next run %s, run request %d", first, e.task().Spec.RunRequest)
	}
	e.now = first.Add(-time.Second)
	e.reconcile()
	if e.task().Spec.RunRequest != 0 || !e.status().NextRun.Time.Equal(first) {
		t.Fatal("no run before its time, which stays")
	}
	e.now = first
	e.reconcile()
	task, st := e.task(), e.status()
	req := task.Spec.Lessons
	if task.Spec.RunRequest != 1 || req == nil || !strings.Contains(req.Digest, "Missing test") || !req.OperatorTarget || !req.RequestedAt.Time.Equal(first) {
		t.Fatalf("request: %+v", task.Spec)
	}
	if len(task.Spec.OwnerSubjects) != 1 || task.Spec.OwnerSubjects[0] != "ada@x" {
		t.Errorf("owner subjects %q", task.Spec.OwnerSubjects)
	}
	if !st.LastRun.Time.Equal(first) || !st.NextRun.Time.Equal(first.Add(7*24*time.Hour)) || st.LastOutcome != "" {
		t.Fatalf("status %+v", st)
	}
	e.end(oneProposal())
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.LooseIssues.OwnerSubjects = []string{"bob@x"} })
	e.now = first.Add(7*24*time.Hour - time.Second)
	e.reconcile()
	if task := e.task(); task.Spec.RunRequest != 1 || task.Spec.OwnerSubjects[0] != "bob@x" {
		t.Fatalf("before the week is over: %+v", task.Spec)
	}
	e.now = e.now.Add(time.Second)
	e.reconcile()
	if task := e.task(); task.Spec.RunRequest != 2 || len(task.Spec.Lessons.PastTitles) != 1 || task.Spec.Lessons.PastTitles[0] != "Run the tests" {
		t.Fatalf("second run: %+v", task.Spec)
	}
	// Overdue while the run goes on: none on top.
	e.now = e.now.Add(8 * 24 * time.Hour)
	e.reconcile()
	if got := e.task().Spec.RunRequest; got != 2 {
		t.Fatalf("run request %d while one is pending", got)
	}
}

// TestLessonsRequestNamesTheLiveLessons: a run gets the newest 20 lessons that
// are live, without job names and not final, and they go with the digest.
func TestLessonsRequestNamesTheLiveLessons(t *testing.T) {
	e := newLessonsEnv(t)
	e.evidence(3)
	e.reconcile()
	e.now = e.status().NextRun.Time
	add := func(title, problem string, final *time.Time, jobs ...string) {
		t.Helper()
		if _, err := e.s.InsertLessons(e.ctx, []store.Lesson{{Namespace: ns, Project: "shop", Run: "r", CreatedAt: e.now, Title: title,
			Target: "repo", Change: "x", Why: "Why " + title, Problem: problem, Jobs: jobs, ExpiresAt: farAhead}}); err != nil {
			t.Fatal(err)
		}
		id := e.open()[0].ID
		e.accept(id, shopKey)
		if err := e.s.SaveLessonResult(e.ctx, shopKey, id, store.LessonResult{LandedAt: &e.now, LiveAt: &e.now, CheckedAt: &e.now, FinalAt: final}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 21 {
		add(fmt.Sprintf("L%d", i), "", nil)
	}
	add("final", "", &e.now)
	add("with jobs", "", nil, "lint")
	add("newest", "Tests are missing.", nil)
	// Its issue has not landed, so the check of this sync leaves it not live.
	e.accept(e.propose(aiv1.LessonTargetRepo, []string{"CLAUDE.md"}, nil), shopKey)
	e.reconcile()
	live := e.task().Spec.Lessons.Live
	if len(live) != 20 {
		t.Fatalf("%d lessons: %+v", len(live), live)
	}
	if l := live[0]; l.Title != "newest" || l.Problem != "Tests are missing." || l.ID == 0 {
		t.Errorf("the newest: %+v", l)
	}
	for i, l := range live[1:] {
		if want := fmt.Sprintf("L%d", 20-i); l.Title != want || l.Problem != "Why "+want {
			t.Errorf("lesson %d: %+v, want %s with its why", i+1, l, want)
		}
	}
	e.end(oneProposal())
	e.reconcile()
	if req := e.task().Spec.Lessons; req.Digest != "" || req.Live != nil {
		t.Errorf("recorded, the request keeps %+v", req)
	}
}

func TestLessonsNotEnoughEvidence(t *testing.T) {
	e := newLessonsEnv(t)
	e.evidence(2)
	e.reconcile()
	e.now = e.status().NextRun.Time
	e.reconcile()
	st := e.status()
	if st.LastOutcome != "not enough evidence" || !st.LastRun.Time.Equal(e.now) || !st.NextRun.Time.Equal(e.now.Add(7*24*time.Hour)) {
		t.Fatalf("status %+v", st)
	}
	if task := e.task(); task.Spec.RunRequest != 0 || task.Spec.Lessons != nil {
		t.Fatalf("a run was requested: %+v", task.Spec)
	}
}

func TestLessonsWaitForTheUsageCap(t *testing.T) {
	e := newLessonsEnv(t)
	e.evidence(3)
	e.reconcile()
	e.now = e.status().NextRun.Time
	until := metav1.NewTime(e.now.Add(2 * time.Hour))
	other := otherProject(85)
	other.Status.EngineUsage[0].ObservedAt = metav1.NewTime(e.now)
	other.Status.EngineUsage[0].Windows[0].ResetsAt = &until
	if err := e.c.Create(e.ctx, other); err != nil {
		t.Fatal(err)
	}
	// The sync before the run is due sees the cap.
	due := e.now
	e.now = due.Add(-time.Minute)
	e.reconcile()
	e.now = due
	e.reconcile()
	if e.task().Spec.RunRequest != 0 || e.status().LastRun != nil {
		t.Fatal("a run started while the cap holds")
	}
	e.now = until.Time
	e.reconcile()
	if e.task().Spec.RunRequest != 1 || !e.status().LastRun.Time.Equal(e.now) {
		t.Fatalf("no run once the cap is lifted: %+v", e.status())
	}
}

func TestLessonsStoredOnce(t *testing.T) {
	e := startedLessons(t)
	before := e.task()
	e.end(oneProposal())
	e.now = e.now.Add(time.Hour)
	e.reconcile()
	const want = `1 proposal, 1 dropped: "Other": it has no evidence`
	if got := e.status().LastOutcome; got != want {
		t.Fatalf("outcome %q, want %q", got, want)
	}
	if req := e.task().Spec.Lessons; req == nil || req.Digest != "" || !req.RequestedAt.Equal(&before.Spec.Lessons.RequestedAt) {
		t.Fatalf("the digest is cleared, its time stays: %+v", req)
	}
	open := e.open()
	if len(open) != 1 {
		t.Fatalf("proposals %+v", open)
	}
	l := open[0]
	if l.Title != "Run the tests" || l.Run != string(before.UID)+"/1" || l.Target != "repo" || l.Metric != "" ||
		l.Problem != "The tests fail in CI." || !slices.Equal(l.Jobs, []string{"lint"}) || !l.ExpiresAt.Equal(e.now.Add(history.DefaultRetention)) {
		t.Errorf("proposal %+v", l)
	}
	if len(l.Evidence) != 2 || l.Evidence[0].Ref != "E1" || l.Evidence[0].Text != "Missing test" || len(l.Evidence[0].Milestones) != 3 {
		t.Errorf("evidence %+v", l.Evidence)
	}

	// A crash before the digest was cleared and before the status write.
	task := e.task()
	task.Spec.Lessons.Digest = before.Spec.Lessons.Digest
	if err := e.c.Update(e.ctx, &task); err != nil {
		t.Fatal(err)
	}
	e.loseStatus()
	e.reconcile()
	if n := len(e.open()); n != 1 || e.status().LastOutcome != want || e.task().Spec.Lessons.Digest != "" {
		t.Fatalf("%d proposals after a repeat, status %+v", n, e.status())
	}
}

// loseStatus takes status.lessons back to a run that is due.
func (e *lessonsEnv) loseStatus() {
	e.t.Helper()
	p := e.project()
	orig := p.DeepCopy()
	due := metav1.NewTime(e.now)
	p.Status.Lessons = &aiv1.LessonsProjectStatus{NextRun: &due}
	if err := e.c.Status().Patch(e.ctx, &p, client.MergeFrom(orig)); err != nil {
		e.t.Fatal(err)
	}
}

func TestLessonsLostStatusStartsNoSecondRun(t *testing.T) {
	for name, ended := range map[string]bool{"running": false, "recorded": true} {
		t.Run(name, func(t *testing.T) {
			e := startedLessons(t)
			want := e.status()
			if ended {
				e.end(oneProposal())
				e.reconcile()
				want = e.status()
			}
			e.now = e.now.Add(time.Hour)
			e.loseStatus()
			e.reconcile()
			got := e.status()
			if e.task().Spec.RunRequest != 1 || !got.LastRun.Equal(want.LastRun) || !got.NextRun.Equal(want.NextRun) || got.LastOutcome != want.LastOutcome {
				t.Fatalf("run request %d, status %+v, want %+v", e.task().Spec.RunRequest, got, want)
			}
		})
	}
}

func TestLessonsConflictWaitsForTheNextSync(t *testing.T) {
	e := newLessonsEnv(t)
	e.evidence(3)
	e.reconcile()
	e.now = e.status().NextRun.Time
	ph := lessonsPhase{e.projectPoll()}
	// The task changes after the poll read it.
	task := e.task()
	task.Labels["x"] = "y"
	if err := e.c.Update(e.ctx, &task); err != nil {
		t.Fatal(err)
	}
	ph.run(e.ctx)
	if len(ph.errs) != 0 || ph.project.Status.Lessons.LastRun != nil || e.task().Spec.RunRequest != 0 {
		t.Fatalf("errs %v, status %+v", ph.errs, ph.project.Status.Lessons)
	}
	e.reconcile()
	if got := e.task().Spec.RunRequest; got != 1 {
		t.Fatalf("run request %d on the next sync", got)
	}
}

func TestLessonsFailedRunWaitsAWeek(t *testing.T) {
	e := startedLessons(t)
	started := e.now
	e.end(nil)
	e.now = e.now.Add(time.Hour)
	e.reconcile()
	st := e.status()
	if st.LastOutcome != "failed: no answer" || !st.NextRun.Time.Equal(started.Add(7*24*time.Hour)) || e.task().Spec.RunRequest != 1 {
		t.Fatalf("status %+v", st)
	}
	if e.task().Spec.Lessons.Digest != "" || len(e.open()) != 0 {
		t.Fatal("a failed run is recorded without proposals")
	}
	run := aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{BlockReason: aiv1.BlockQuota}}}
	if got := lessonsOutcome(&run); got != "failed (quota)" {
		t.Errorf("outcome %q", got)
	}
}

func TestLessonsOffAndOn(t *testing.T) {
	e := startedLessons(t)
	started := e.now
	e.end(oneProposal())
	e.reconcile()
	set := func(on bool) {
		e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Lessons.Enabled = &on })
	}
	set(false)
	e.reconcile()
	if _, ok := e.tasks()[lessonsTaskName]; ok || e.status().NextRun != nil || e.status().LastRun == nil {
		t.Fatalf("off: task %v, status %+v", ok, e.status())
	}
	set(true)
	e.reconcile()
	if got := e.status().NextRun.Time; !got.Equal(started.Add(7 * 24 * time.Hour)) {
		t.Fatalf("on again: next run %s", got)
	}
	e.task()

	// Off, open proposals still expire.
	set(false)
	e.now = started.Add(30*24*time.Hour - time.Minute)
	e.reconcile()
	if len(e.open()) != 1 {
		t.Fatal("expired early")
	}
	e.now = started.Add(30 * 24 * time.Hour)
	e.reconcile()
	if n := len(e.open()); n != 0 {
		t.Fatalf("%d open proposals after 30 days", n)
	}
}

func TestLessonsWithoutADatabase(t *testing.T) {
	e := newProjectEnv(t)
	e.reconcile()
	if len(e.tasks()) != 0 || e.project().Status.Lessons != nil {
		t.Fatal("no lessons without a database")
	}
	// Not ready yet: an existing task stays, until lessons are off.
	e.r.LessonsDB = chatDB{}
	task, err := e.r.newTask(testProject(), lessonsTaskName, aiv1.TaskTypeLessons)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.c.Create(e.ctx, task); err != nil {
		t.Fatal(err)
	}
	e.reconcile()
	if _, ok := e.tasks()[lessonsTaskName]; !ok {
		t.Fatal("the task is kept while the database is not ready")
	}
	off := false
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Lessons.Enabled = &off })
	e.reconcile()
	if _, ok := e.tasks()[lessonsTaskName]; ok {
		t.Fatal("switched off, the task goes")
	}
}

func TestLessonsOutageHoldsUpNothingElse(t *testing.T) {
	e := startedLessons(t)
	e.end(oneProposal())
	e.gl.AddIssue(42, "Add PayPal button", "agent::ready")
	up := e.s
	down := storetest.New(t)
	down.Close()
	e.r.LessonsDB = chatDB{store: down}
	e.reconcileFailing()
	tasks := e.tasks()
	if _, ok := tasks["shop-42-add-paypal-button"]; !ok || tasks[lessonsTaskName].Spec.Lessons.Digest == "" {
		t.Fatalf("the rest of the sync ran and the run stays unrecorded: %v", keys(tasks))
	}
	// Back again, the result is stored.
	e.r.LessonsDB = chatDB{store: up}
	e.reconcile()
	if len(e.open()) != 1 {
		t.Fatal("the proposals are stored after the outage")
	}
}

func TestLessonsTaskWriteFails(t *testing.T) {
	e := newLessonsEnv(t)
	e.evidence(3)
	e.reconcile()
	e.now = e.status().NextRun.Time
	c := e.c.(client.WithWatch)
	e.r.Client = interceptor.NewClient(c, interceptor.Funcs{Patch: func(ctx context.Context, w client.WithWatch, obj client.Object, p client.Patch, opts ...client.PatchOption) error {
		if obj.GetName() == lessonsTaskName {
			return errors.New("boom")
		}
		return w.Patch(ctx, obj, p, opts...)
	}})
	ph := lessonsPhase{e.projectPoll()}
	ph.run(e.ctx)
	if len(ph.errs) != 1 || !strings.Contains(ph.errs[0].Error(), "lessons: updating the task: boom") || ph.project.Status.Lessons.LastRun != nil {
		t.Fatalf("errs %v, status %+v", ph.errs, ph.project.Status.Lessons)
	}
}

func TestLessonsDueMakesALightPollFull(t *testing.T) {
	e, clk, gl := newPollingEnv(t)
	s := storetest.New(t)
	l := &lessonsEnv{projectEnv: e, s: s, now: clk.Now()}
	l.evidence(3)
	poll := func(want bool, what string) {
		t.Helper()
		if got := e.poll(gl); got != want {
			t.Fatalf("%s: full sync %v, want %v", what, got, want)
		}
	}
	e.r.Deliveries.Record(shop)
	poll(F, "a delivery")
	poll(L, "no database")
	e.r.LessonsDB, e.r.HistoryRetention = chatDB{store: s}, history.DefaultRetention
	poll(F, "no task yet")
	poll(L, "scheduled")
	// Due before the fallback interval is over.
	p := e.project()
	orig := p.DeepCopy()
	due := metav1.NewTime(clk.Now())
	p.Status.Lessons.NextRun = &due
	p.Status.UsageCap = &aiv1.UsageCap{Until: metav1.NewTime(clk.Now().Add(time.Minute))}
	if err := e.c.Status().Patch(e.ctx, &p, client.MergeFrom(orig)); err != nil {
		t.Fatal(err)
	}
	poll(L, "due, but the cap holds")
	clk.Step(time.Minute)
	poll(F, "due")
	poll(L, "running")
	l.end(oneProposal())
	poll(F, "ended")
	poll(L, "recorded")
	l.command(1, "eve@x", `{"cmd":"lessons"}`)
	poll(F, "a Desk command")
	poll(L, "answered")
	if len(l.open()) != 1 {
		t.Fatal("the proposal is stored")
	}
}

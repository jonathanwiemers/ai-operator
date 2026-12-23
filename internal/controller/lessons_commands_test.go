package controller

import (
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// command delivers a Desk command onto the Lessons task.
func (e *lessonsEnv) command(id int64, author, body string) {
	e.t.Helper()
	task := e.task()
	task.Spec.Source.ChatMessages = append(task.Spec.Source.ChatMessages, aiv1.ChatMessage{ID: id, Kind: "command", Text: body, Author: author})
	if err := e.c.Update(e.ctx, &task); err != nil {
		e.t.Fatal(err)
	}
}

func (e *lessonsEnv) answers() []string {
	e.t.Helper()
	var out []string
	for _, a := range e.task().Spec.Source.ChatAnswers {
		out = append(out, a.Text)
	}
	return out
}

// newRunNowEnv is a synced env owned by ada@x, with evidence from n
// milestones and the first run not due yet.
func newRunNowEnv(t *testing.T, n int64) *lessonsEnv {
	t.Helper()
	e := newLessonsEnv(t)
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.LooseIssues.OwnerSubjects = []string{"ada@x"} })
	e.evidence(n)
	e.reconcile()
	if !e.status().NextRun.After(e.now) {
		t.Fatal("the first run is due already")
	}
	return e
}

const runNow = `{"cmd":"lessons"}`

func TestLessonsRunNow(t *testing.T) {
	e := newRunNowEnv(t, 3)
	e.command(5, "ada@x", runNow)
	e.reconcile()
	st := e.status()
	if e.task().Spec.RunRequest != 1 || !st.LastRun.Time.Equal(e.now) || !st.NextRun.Time.Equal(e.now.Add(7*24*time.Hour)) {
		t.Fatalf("run request %d, status %+v", e.task().Spec.RunRequest, st)
	}
	e.command(6, "ada@x", runNow)
	e.reconcile()
	e.reconcile()
	if got := e.answers(); !slices.Equal(got, []string{lessonsRequested, lessonsRunning}) || e.task().Spec.RunRequest != 1 {
		t.Fatalf("answers %q, run request %d", got, e.task().Spec.RunRequest)
	}
	if got := e.status().NextRun; !got.Equal(st.NextRun) {
		t.Errorf("a refused Run now moved the next run to %s", got)
	}
}

func TestLessonsRunNowRefusals(t *testing.T) {
	e := newRunNowEnv(t, 3)
	next := e.status().NextRun
	e.command(5, "eve@x", runNow)
	e.command(6, "ada@x", `{"cmd":"pause"}`)
	e.command(7, "ada@x", `{"cmd":"lessons","issue":3}`)
	e.reconcile()
	want := []string{notOwnerLessons, "pause is not a command of the Lessons task.", "lessons takes no arguments"}
	if got := e.answers(); !slices.Equal(got, want) || e.task().Spec.Source.LastChatCommandID != 7 {
		t.Fatalf("answers %q", got)
	}
	if e.task().Spec.RunRequest != 0 || !e.status().NextRun.Equal(next) {
		t.Fatal("a refused command starts nothing")
	}
}

func TestLessonsRunNowNotEnoughEvidence(t *testing.T) {
	e := newRunNowEnv(t, 2)
	e.command(5, "ada@x", runNow)
	e.reconcile()
	if got := e.answers(); len(got) != 1 || !strings.Contains(got[0], "at least 3 milestones of the last 90 days") {
		t.Fatalf("answers %q", got)
	}
	if e.task().Spec.RunRequest != 0 || e.status().LastOutcome != "not enough evidence" {
		t.Fatalf("status %+v", e.status())
	}
}

func TestLessonsRunNowWaitsForTheUsageCap(t *testing.T) {
	e := newRunNowEnv(t, 3)
	until := e.now.Add(time.Minute)
	p := e.project()
	orig := p.DeepCopy()
	p.Status.UsageCap = &aiv1.UsageCap{Engine: aiv1.EngineClaude, Window: "five_hour", Percent: 82, CapPercent: 80, Until: metav1.NewTime(until)}
	if err := e.c.Status().Patch(e.ctx, &p, client.MergeFrom(orig)); err != nil {
		t.Fatal(err)
	}
	e.command(5, "ada@x", runNow)
	e.reconcile()
	const want = "The usage cap holds new runs until 2026-10-01T12:01:00Z (claude five_hour at 82 %, usage cap 80 %). The lessons run starts after that."
	if got := e.answers(); !slices.Equal(got, []string{want}) || e.task().Spec.RunRequest != 0 || e.status().LastRun != nil {
		t.Fatalf("answers %q, run request %d", got, e.task().Spec.RunRequest)
	}
	e.now = until
	e.reconcile()
	if e.task().Spec.RunRequest != 1 || len(e.answers()) != 1 {
		t.Fatalf("the run starts once the cap is over: request %d, answers %q", e.task().Spec.RunRequest, e.answers())
	}
}

func TestLessonsCommandsKeepTheNewestAnswers(t *testing.T) {
	var c lessonsCommands
	for i := range int64(maxChatAnswers + 5) {
		c.answers = append(c.answers, aiv1.ChatReply{MessageID: i + 1})
	}
	var s aiv1.AgentTaskSpec
	c.answer(&s, "done")
	if a := s.Source.ChatAnswers; len(a) != maxChatAnswers || a[0].MessageID != 6 || a[0].Text != "done" || s.Source.LastChatCommandID != maxChatAnswers+5 {
		t.Fatalf("%d answers, mark %d", len(a), s.Source.LastChatCommandID)
	}
}

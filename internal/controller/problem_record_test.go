package controller

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// problems are the entries of task's status.problems as "iid:kind".
func (e *projectEnv) problems(task string) []string {
	e.t.Helper()
	var out []string
	for _, p := range e.tasks()[task].Status.Problems {
		out = append(out, fmt.Sprintf("%d:%s", p.IssueIID, p.Kind))
	}
	return out
}

func (e *projectEnv) wantProblems(what, task string, want ...string) {
	e.t.Helper()
	if got := e.problems(task); !slices.Equal(got, want) {
		e.t.Fatalf("%s: problems %v, want %v", what, got, want)
	}
}

// problemOn is task's entry for iid; it fails without one.
func (e *projectEnv) problemOn(task string, iid int64) aiv1.ProblemStatus {
	e.t.Helper()
	for _, p := range e.tasks()[task].Status.Problems {
		if p.IssueIID == iid {
			return p
		}
	}
	e.t.Fatalf("no problem of #%d: %v", iid, e.problems(task))
	return aiv1.ProblemStatus{}
}

// later polls d after the last poll.
func (e *projectEnv) later(d time.Duration) {
	e.t.Helper()
	e.gl.Clock = e.gl.Clock.Add(d)
	e.reconcile()
}

// moved polls 10 minutes later and reports whether iid's entry shows progress
// at that poll.
func (e *projectEnv) moved(task string, iid int64) bool {
	e.t.Helper()
	before := e.problemOn(task, iid)
	e.later(10 * time.Minute)
	p := e.problemOn(task, iid)
	if !p.OpenedAt.Equal(&before.OpenedAt) {
		e.t.Fatalf("openedAt moved: %v → %v", before.OpenedAt, p.OpenedAt)
	}
	return p.LastProgressAt.After(before.LastProgressAt.Time)
}

// heldLoose is the loose issues queue with #350 held for red CI.
func heldLoose(t *testing.T) (*projectEnv, int64) {
	t.Helper()
	e, tracking := newLooseRunEnv(t, 0)
	e.reconcile()
	e.redRun(350, "sha-350")
	e.reconcile()
	e.wantProblems("a held queue issue", queueTaskName, "350:ciRed")
	return e, tracking
}

func TestProblemOfAHeldQueueIssue(t *testing.T) {
	e, _ := heldLoose(t)
	p := e.problemOn(queueTaskName, 350)
	if p.OpenedAt.IsZero() || !p.OpenedAt.Equal(&p.LastProgressAt) || p.HandedOverAt != nil || p.ProgressHash == "" {
		t.Fatalf("a new entry: %+v", p)
	}
	e.reconcile() // the poll after the hold settles its own marks
	version := e.queue().ResourceVersion
	if e.moved(queueTaskName, 350) || e.moved(queueTaskName, 350) {
		t.Fatal("an unchanged held issue makes no progress")
	}
	if got := e.queue().ResourceVersion; got != version {
		t.Fatalf("nothing changed, but the task was written: %s → %s", version, got)
	}

	// The problem ends with the issue.
	e.gl.Issues[350].State = "closed"
	e.later(time.Minute)
	e.wantProblems("the issue is closed", queueTaskName)
}

func TestProblemProgress(t *testing.T) {
	e, _ := heldLoose(t)
	e.reconcile()
	task := e.taskOf(350)
	ci := func(state aiv1.CIState, pipeline int64) {
		e.patchStatus(task, func(s *aiv1.AgentTaskStatus) { s.CI.State, s.CI.PipelineID = state, pipeline })
	}
	want := func(what string, want bool) {
		t.Helper()
		if got := e.moved(queueTaskName, 350); got != want {
			t.Fatalf("%s: progress %v, want %v", what, got, want)
		}
	}
	ci(aiv1.CIStateFailed, 7)
	want("another pipeline", true)
	want("the same pipeline", false)
	e.patchStatus(task, func(s *aiv1.AgentTaskStatus) { s.Run.PushedSHA = "sha-351" })
	want("a push", true)
	want("the same head", false)

	// A run in progress moves it on every poll, until it stalls.
	request := e.implTaskOf(350).Spec.RunRequest
	e.patchStatus(task, func(s *aiv1.AgentTaskStatus) { s.Run.ActiveRunRequest, s.Run.ObservedRunRequest = request, request-1 })
	want("a run", true)
	want("the run goes on", true)
	e.patchStatus(task, func(s *aiv1.AgentTaskStatus) {
		meta.SetStatusCondition(&s.Conditions, metav1.Condition{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue, Reason: aiv1.StallReasonSilent})
	})
	want("the run is stalled", false)

	// The pilot's try.
	e.patchStatus(e.queuePilot().Name, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{Tries: map[string]aiv1.PilotTries{"350/ciRed": {Count: 1, Seq: 1}}}
	})
	want("a try", true)
	want("no other try", false)
}

func TestProblemOwnerActionsAndAnswers(t *testing.T) {
	e, _ := heldLoose(t)
	e.reconcile()
	at := metav1.NewTime(e.gl.Clock.Add(5 * time.Minute))
	answered := func(iid int64, by string, at metav1.Time) {
		e.patchStatus(queueTaskName, func(s *aiv1.AgentTaskStatus) {
			s.Prompts = append(s.Prompts, aiv1.Prompt{ID: fmt.Sprintf("Q%d", len(s.Prompts)+1), Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: iid},
				State: aiv1.PromptAnswered, MirroredState: aiv1.PromptAnswered, Answer: &aiv1.PromptAnswer{By: by, At: at}})
		})
	}
	answered(421, "bob", at)
	answered(350, "bob", metav1.NewTime(e.gl.Clock.Add(-time.Hour)))
	if e.moved(queueTaskName, 350) {
		t.Fatal("an answer about another issue, or from before the problem, is no progress")
	}
	answered(350, "", at) // the operator took it
	if !e.moved(queueTaskName, 350) || e.problemOn(queueTaskName, 350).OwnerActedAt != nil {
		t.Fatalf("an answer the operator took is progress, no owner's action: %+v", e.problemOn(queueTaskName, 350))
	}
	later := metav1.NewTime(e.gl.Clock.Add(5 * time.Minute))
	answered(350, "bob", later)
	e.later(10 * time.Minute)
	if p := e.problemOn(queueTaskName, 350); !p.LastProgressAt.Equal(&later) || p.OwnerActedAt == nil || !p.OwnerActedAt.Equal(&later) {
		t.Fatalf("an owner's answer is both: %+v", p)
	}

	// A command goes through ownerActed, also without a pilot.
	e.gl.Clock = e.gl.Clock.Add(10 * time.Minute)
	now := metav1.NewTime(e.gl.Clock.Truncate(time.Second))
	e.r.noteOwnerActed(e.ctx, e.queue(), 350)
	e.r.noteOwnerActed(e.ctx, e.queue(), 421) // has no entry
	e.r.noteOwnerActed(e.ctx, nil, 350)
	e.wantProblems("no entry is made for an action", queueTaskName, "350:ciRed")
	if p := e.problemOn(queueTaskName, 350); !p.LastProgressAt.Equal(&now) || !p.OwnerActedAt.Equal(&now) {
		t.Fatalf("an owner's action at %v: %+v", now, p)
	}
}

// A block has an entry, unless it is a wait that ends by itself.
func TestProblemOfABlockedIssue(t *testing.T) {
	newEnv := func(t *testing.T) *projectEnv {
		e, _ := newLooseRunEnv(t, 0)
		e.reconcile()
		return e
	}
	t.Run("usage limit", func(t *testing.T) {
		e := newEnv(t)
		e.deferred(350, e.gl.Clock)
		e.later(time.Minute)
		if b := e.implTaskOf(350).Status.Blocked; b == nil || b.Reason != aiv1.BlockQuota {
			t.Fatalf("blocked for the limit: %+v", b)
		}
		e.wantProblems("the run waits for the limit", queueTaskName)
	})
	t.Run("gave up on the limit", func(t *testing.T) {
		e := newEnv(t)
		e.ended(350, e.gl.Clock, aiv1.RunResultFailed, aiv1.BlockQuota)
		e.later(time.Minute)
		e.wantProblems("nothing starts the run again", queueTaskName, "350:blocked")
	})
	t.Run("infra", func(t *testing.T) {
		e := newEnv(t)
		e.ended(350, e.gl.Clock, aiv1.RunResultFailed, aiv1.BlockInfra)
		e.later(time.Minute)
		if b := e.implTaskOf(350).Status.Blocked; b == nil || b.Reason != aiv1.BlockInfra {
			t.Fatalf("blocked for infra: %+v", b)
		}
		e.wantProblems("the operator will retry the run", queueTaskName)
		request := e.implTaskOf(350).Spec.RunRequest
		e.later(24 * time.Hour)
		if got := e.implTaskOf(350).Spec.RunRequest; got != request+1 {
			t.Fatalf("retried: request %d → %d", request, got)
		}
		e.ended(350, e.gl.Clock, aiv1.RunResultFailed, aiv1.BlockInfra)
		e.later(time.Minute)
		e.wantProblems("no other retry comes", queueTaskName, "350:blocked")

		// CI is not followed while it is blocked: its last state says nothing.
		e.patchStatus(e.taskOf(350), func(s *aiv1.AgentTaskStatus) {
			s.Run.PushedSHA, s.CI = "sha", &aiv1.CIStatus{SHA: "sha", State: aiv1.CIStateRunning}
		})
		e.later(time.Minute)
		if e.moved(queueTaskName, 350) {
			t.Fatal("a pipeline of a blocked issue is no progress")
		}
	})
}

func TestProblemOfAMilestoneWhereNothingCanStart(t *testing.T) {
	e := newAutopilotEnv(t)
	e.reconcile()
	e.wantProblems("a running milestone", specTaskName)
	e.say(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent: skip #1")
	e.wantProblems("#2 waits for the skipped #1", specTaskName, "0:stuck")
	e.reconcile()
	if e.moved(specTaskName, 0) {
		t.Fatal("nothing moves")
	}
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) { s.Autopilot.Phase = aiv1.AutopilotOff })
	st := e.tasks()[specTaskName]
	rec := problemRecord{st: &st, now: metav1.Now()}
	if got := rec.next(); got != nil {
		t.Fatalf("no entries once the autopilot is off: %+v", got)
	}
}

func TestNoProblemForAnOwnersPause(t *testing.T) {
	e := newParallelEnv(t, 2, false)
	e.reconcile()
	e.reconcile()
	e.say(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent pause")
	e.reconcile()
	if ap := e.autopilot(); ap.Phase != aiv1.AutopilotPaused || ap.PauseKind != aiv1.PauseOwner {
		t.Fatalf("paused by the owner: %+v", ap)
	}
	e.wantProblems("an owner's pause", specTaskName)
}

func TestProblemsOfAMilestoneStuckOnHolds(t *testing.T) {
	stuck := func(e *projectEnv) {
		t.Helper()
		if ap := e.autopilot(); ap.Phase != aiv1.AutopilotPaused || ap.PauseKind != aiv1.PauseStuck {
			t.Fatalf("stuck: %+v", ap)
		}
	}
	e := newParallelEnv(t, 2, true) // #4 waits for #1 and #2
	e.reconcile()
	e.reconcile()
	e.redRun(1, "sha-1")
	e.redRun(2, "sha-2")
	e.reconcile()
	e.reconcile()
	stuck(e)
	e.wantProblems("two held issues, none for the milestone", specTaskName, "1:ciRed", "2:ciRed")

	e = newParallelEnv(t, 2, true)
	e.reconcile()
	e.reconcile()
	e.mergeItem(2)
	e.redRun(1, "sha-1")
	e.reconcile()
	e.reconcile()
	stuck(e)
	e.wantProblems("one held issue, one entry", specTaskName, "1:ciRed")
}

// A question about such a pause that waits for an owner is one of its own, so
// that they are told.
func TestAQuestionMakesAPauseOfHoldsAProblem(t *testing.T) {
	rec := recordFor(time.Now())
	ap := rec.st.Status.Autopilot
	ap.Phase, ap.PauseKind, ap.Items[0].Hold = aiv1.AutopilotPaused, aiv1.PauseStuck, &aiv1.ItemHold{Kind: aiv1.PauseCIRed}
	if !rec.noProblem(0, false) {
		t.Fatal("the hold has its own entry")
	}
	ahead := metav1.Now()
	for name, tc := range map[string]struct {
		q    aiv1.Prompt
		want bool
	}{
		"waits for an owner":   {aiv1.Prompt{State: aiv1.PromptOpen, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment}}, false},
		"the operator answers": {aiv1.Prompt{State: aiv1.PromptOpen, AnswerAt: &ahead, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment}}, true},
		"about the issue":      {aiv1.Prompt{State: aiv1.PromptOpen, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 1}}, true},
		"answered":             {aiv1.Prompt{State: aiv1.PromptAnswered, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment}}, true},
	} {
		if rec.st.Status.Prompts = []aiv1.Prompt{tc.q}; rec.noProblem(0, false) != tc.want {
			t.Errorf("%s: no problem is not %v", name, tc.want)
		}
	}
}

// recordFor is a queue with #1 active, its task and an entry opened an hour
// before now.
func recordFor(now time.Time) problemRecord {
	opened := metav1.NewTime(now.Add(-time.Hour))
	task := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{RunRequest: 2}, Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{ObservedRunRequest: 2, PushedSHA: "sha"}}}
	rec := problemRecord{now: metav1.NewTime(now), tasks: map[int64]*aiv1.AgentTask{1: task}, st: &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeQueue},
		Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{{IID: 1, State: active}}}}}}
	rec.st.Status.Problems = []aiv1.ProblemStatus{{IssueIID: 1, Kind: "blocked", OpenedAt: opened, LastProgressAt: opened, ProgressHash: rec.progressHash(1),
		HandedOverAt: &opened, HandedOverFor: aiv1.HandOverNoProgress, NoteURL: "https://gitlab.example/note"}}
	return rec
}

func TestProblemKeepsItsTimesWhenItsKindChanges(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	rec := recordFor(now)
	want := rec.st.Status.Problems[0]
	want.Kind = string(aiv1.PauseFindings)
	item := &rec.st.Status.Autopilot.Items[0]
	item.Hold = &aiv1.ItemHold{Kind: aiv1.PauseFindings, Reason: "1 blocking finding"}
	check := func(what string) {
		t.Helper()
		got := rec.next()
		if len(got) != 1 || fmt.Sprint(got[0].OpenedAt, got[0].LastProgressAt, got[0].Kind, got[0].HandedOverFor, got[0].NoteURL, got[0].HandedOverAt) !=
			fmt.Sprint(want.OpenedAt, want.LastProgressAt, want.Kind, want.HandedOverFor, want.NoteURL, want.HandedOverAt) {
			t.Fatalf("%s: %+v, want %+v", what, got, want)
		}
	}
	check("another kind")
	// Held, its next run waits for a limit: the entry stays, none is made.
	rec.tasks[1].Status.Blocked = &aiv1.BlockedStatus{Reason: aiv1.BlockQuota}
	rec.tasks[1].Spec.RunRequest = 3
	rec.st.Status.Problems[0].ProgressHash = rec.progressHash(1)
	check("a wait during the hold")
	rec.st.Status.Problems = nil
	if got := rec.next(); got != nil {
		t.Fatalf("a wait makes no entry: %+v", got)
	}
}

func TestProblemRunningPipelineIsProgress(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		change func(t *aiv1.AgentTask)
		want   bool
	}{
		"running":           {func(t *aiv1.AgentTask) { t.Status.CI.State = aiv1.CIStateRunning }, true},
		"red":               {func(t *aiv1.AgentTask) {}, false},
		"of an older head":  {func(t *aiv1.AgentTask) { t.Status.CI.State, t.Status.CI.SHA = aiv1.CIStateRunning, "old" }, false},
		"while a run waits": {func(t *aiv1.AgentTask) { t.Status.CI.State, t.Spec.RunRequest = aiv1.CIStateRunning, 3 }, false},
		"running in companion": {func(t *aiv1.AgentTask) {
			t.Status.CI.Companions = []aiv1.CompanionCI{{Project: "g/infra", State: aiv1.CIStateRunning}}
		}, true},
	} {
		rec := recordFor(now)
		rec.st.Status.Autopilot.Items[0].Hold = &aiv1.ItemHold{Kind: aiv1.PauseCIRed}
		rec.tasks[1].Status.CI = &aiv1.CIStatus{SHA: "sha", State: aiv1.CIStateFailed}
		tc.change(rec.tasks[1])
		rec.st.Status.Problems[0].ProgressHash = rec.progressHash(1) // seen before
		if got := rec.next()[0].LastProgressAt.Equal(&rec.now); got != tc.want {
			t.Errorf("%s: progress %v, want %v", name, got, tc.want)
		}
	}
}

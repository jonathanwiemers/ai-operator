package controller

import (
	"fmt"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// ranPilot ends the runs requested of the pilot name.
func (e *projectEnv) ranPilot(name string) {
	e.t.Helper()
	request := e.tasks()[name].Spec.RunRequest
	e.patchStatus(name, func(s *aiv1.AgentTaskStatus) { s.Run.ObservedRunRequest = request })
}

// explains are the events that asked the pilot name for an explanation.
func (e *projectEnv) explains(name string) (out []aiv1.PilotEvent) {
	e.t.Helper()
	for _, ev := range e.tasks()[name].Spec.Source.PilotEvents {
		if strings.HasPrefix(ev.Key, explainPrefix) {
			out = append(out, ev)
		}
	}
	return out
}

// explained records a summary of the pilot name now, as its runner does.
func (e *projectEnv) explained(name string, iid int64, key, what string) {
	e.t.Helper()
	at := metav1.NewTime(e.r.now())
	e.patchStatus(name, func(s *aiv1.AgentTaskStatus) {
		if s.Pilot == nil {
			s.Pilot = &aiv1.PilotStatus{}
		}
		s.Pilot.Summaries = append(s.Pilot.Summaries, aiv1.PilotSummary{IssueIID: iid, EventKey: key, At: at,
			Summary: aiv1.ProblemSummary{What: what, By: aiv1.SummaryByPilot, At: at}})
	})
}

// standstill is #1 of a milestone, handed over because nothing moved, with
// tries left and the pilot asked for the explanation.
func standstill(t *testing.T) (*projectEnv, aiv1.PilotEvent) {
	t.Helper()
	e := newManagedEnv(t)
	e.redRun(1, "sha1")
	e.reconcile()
	e.reconcile()
	e.ranPilot(pilotTaskName)
	e.later(2*time.Hour + time.Minute)
	e.wantHandOver("nothing moved", specTaskName, 1, aiv1.HandOverNoProgress)
	e.ranPilot(pilotTaskName) // its look at the stalled pause, without a summary
	e.later(time.Minute)
	evs := e.explains(pilotTaskName)
	if len(evs) != 1 {
		t.Fatalf("asked %d times", len(evs))
	}
	return e, evs[0]
}

func TestHandOverWithoutASummaryWakesThePilotOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		start         func(t *testing.T) *projectEnv
		holder, pilot string
		iid           int64
	}{
		"queue": {func(t *testing.T) *projectEnv { e, _ := heldLoose(t); return e }, queueTaskName, queuePilotName, 350},
		"milestone": {func(t *testing.T) *projectEnv {
			e := newManagedEnv(t)
			e.redRun(1, "sha1")
			e.reconcile()
			return e
		}, specTaskName, pilotTaskName, 1},
	} {
		t.Run(name, func(t *testing.T) {
			e := tc.start(t)
			e.reconcile()
			e.later(2*time.Hour + time.Minute)
			e.wantHandOver("nothing moved", tc.holder, tc.iid, aiv1.HandOverNoProgress)
			e.later(time.Minute)
			if evs := e.explains(tc.pilot); len(evs) != 0 {
				t.Fatalf("its look at the hold is not over: %+v", evs)
			}
			e.ranPilot(tc.pilot)
			e.later(time.Minute)
			p := e.problemOn(tc.holder, tc.iid)
			evs := e.explains(tc.pilot)
			if len(evs) != 1 || !evs[0].LastLook || evs[0].IssueIID != tc.iid || !strings.HasPrefix(evs[0].Key, fmt.Sprintf("explain/%d/%d/", tc.iid, p.HandedOverAt.Unix())) ||
				!strings.Contains(evs[0].Text, "nothing has moved") || !strings.Contains(evs[0].Text, p.Summary.What) {
				t.Fatalf("one last look: %+v", evs)
			}
			request := e.tasks()[tc.pilot].Spec.RunRequest
			for range 4 {
				e.ranPilot(tc.pilot) // it wrote none
				e.later(time.Hour)
			}
			if got := e.tasks()[tc.pilot].Spec.RunRequest; got != request {
				t.Fatalf("woken again: request %d, then %d: %+v", request, got, e.tasks()[tc.pilot].Spec.Source.PilotEvents)
			}
		})
	}
}

// Tries are left and the recommended retry could run on its own, but the
// owners are asked.
func TestExplanationNeverActs(t *testing.T) {
	e, ev := standstill(t)
	runs := e.toolEffect().runs
	source := fmt.Sprintf("event/%s@%d", ev.Key, ev.Request)
	e.assess(source, aiv1.PromptOption{Label: "Tell @bob's agent", Recommended: true,
		Actions: []aiv1.PilotAction{{Tool: "instruct", IssueIID: 1, Kind: "rerun", Note: "pin the clock"}}},
		aiv1.PromptOption{Label: "Order a runner", Steps: "Ask the admins."}, aiv1.PromptOption{Label: "Do nothing"})
	e.explained(pilotTaskName, 1, ev.Key, "The clock is not pinned.")
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot.ReleaseDecisions = []aiv1.PilotReleaseDecision{{Seq: 1, IssueIID: 1, Release: true, Why: "ship it", Source: source}}
	})
	e.ranPilot(pilotTaskName)
	at := e.problemOn(specTaskName, 1).HandedOverAt
	e.later(time.Minute)

	p := e.problemOn(specTaskName, 1)
	if p.Summary.What != "The clock is not pinned." || !p.HandedOverAt.Equal(at) || !problem.Due(p, e.r.now()) {
		t.Fatalf("explained and due: %+v %+v", p, p.Summary)
	}
	f := p.Summary.Fixes
	if len(f) != 2 || f[0].PromptID != "Q1" || f[0].OptionID != "A" || strings.Contains(f[0].Text, "@bob") || f[1].OptionID != "B" || f[1].Text != "Order a runner" {
		t.Fatalf("the options that fix it, inert: %+v", f)
	}
	if left := e.pilot().Status.Pilot.Summaries; len(left) != 0 {
		t.Fatalf("taken, yet still there: %+v", left)
	}
	for range 4 {
		e.later(3 * time.Hour) // past answerAfter
	}
	q := e.task(specTaskName).Status.Prompts[0]
	if e.toolEffect().runs != runs || q.State != aiv1.PromptOpen || q.AnswerAt != nil || len(e.pilot().Status.Pilot.Tries) != 0 {
		t.Fatalf("it ran without an owner: %d runs, was %d; %+v", e.toolEffect().runs, runs, q)
	}
	if ap := e.autopilot(); ap.LastPilotRelease != 1 || len(ap.Releases) != 0 {
		t.Fatalf("its release decision is ignored: %d %+v", ap.LastPilotRelease, ap.Releases)
	}

	// A new head: the prompt and the text are of the past.
	e.redRun(1, "sha2")
	e.later(time.Minute)
	e.later(time.Minute)
	if q := e.task(specTaskName).Status.Prompts[0]; !q.State.Closed() {
		t.Fatalf("still asked: %+v", q)
	}
	if p := e.problemOn(specTaskName, 1); p.Summary.By != aiv1.SummaryByOperator {
		t.Fatalf("the operator's explanation is used again: %+v", p.Summary)
	}
}

func TestLateSummaryReplacesTheText(t *testing.T) {
	e, ev := standstill(t)
	p := e.problemOn(specTaskName, 1)
	at := *p.HandedOverAt
	if problem.Due(p, at.Add(14*time.Minute)) {
		t.Fatal("due before the summary could come")
	}
	e.later(20 * time.Minute)
	if p := e.problemOn(specTaskName, 1); p.Summary.By != aiv1.SummaryByOperator || !problem.Due(p, e.r.now()) {
		t.Fatalf("due with the operator's facts: %+v", p.Summary)
	}
	e.explained(pilotTaskName, 1, ev.Key, "The clock is not pinned.")
	e.ranPilot(pilotTaskName)
	e.later(time.Minute)
	p = e.problemOn(specTaskName, 1)
	if p.Summary.What != "The clock is not pinned." || !p.HandedOverAt.Equal(&at) || len(p.Summary.Fixes) == 0 || p.Summary.Fixes[0].Command == "" {
		t.Fatalf("the text changes, the hand-over does not, the commands are its fixes: %+v %+v", p, p.Summary)
	}
}

// Milestone scenario 6.
func TestPilotBudgetUsedUpIsToldAtOnce(t *testing.T) {
	e := newManagedEnv(t)
	limit := e.project().Spec.WithDefaults().Pilot.MaxBudgetUSD
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) { s.Run.CostUSD = limit })
	e.redRun(1, "sha1")
	e.reconcile()
	e.wantHandOver("no budget", specTaskName, 1, aiv1.HandOverPilotUnavailable)
	if p := e.problemOn(specTaskName, 1); !problem.Due(p, p.HandedOverAt.Time) || !strings.Contains(p.Summary.Limits, "budget") {
		t.Fatalf("due at once, and says why: %+v", p.Summary)
	}
	e.ranPilot(pilotTaskName)
	e.later(time.Hour)
	if evs := e.explains(pilotTaskName); len(evs) != 0 {
		t.Fatalf("called without a budget: %+v", evs)
	}
}

func TestSummaryOfAnEndedProblemIsDropped(t *testing.T) {
	e := newManagedEnv(t)
	e.reconcile()
	e.explained(pilotTaskName, 1, "stuck/1/sha1", "Gone.")
	before := fmt.Sprint(e.task(specTaskName).Status.Problems)
	e.reconcile()
	if after := fmt.Sprint(e.task(specTaskName).Status.Problems); after != before || len(e.pilot().Status.Pilot.Summaries) != 0 {
		t.Fatalf("problems %s, then %s; left %+v", before, after, e.pilot().Status.Pilot.Summaries)
	}
}

func TestWhichSummaryIsUsed(t *testing.T) {
	sum := func(iid int64, key, what string, at *metav1.Time) aiv1.PilotSummary {
		return aiv1.PilotSummary{IssueIID: iid, EventKey: key, At: *at, Summary: aiv1.ProblemSummary{What: what, By: aiv1.SummaryByPilot, At: *at}}
	}
	for name, tc := range map[string]struct {
		set  func(*problemRecord, *aiv1.ProblemStatus)
		want string // "": the operator's
	}{
		"the newest":              {func(*problemRecord, *aiv1.ProblemStatus) {}, "new"},
		"an owner acted since":    {func(_ *problemRecord, e *aiv1.ProblemStatus) { e.OwnerActedAt = before(time.Minute) }, ""},
		"progress since":          {func(_ *problemRecord, e *aiv1.ProblemStatus) { e.ProgressHash = "x-y" }, ""},
		"another kind of trouble": {func(_ *problemRecord, e *aiv1.ProblemStatus) { e.Kind = string(aiv1.PauseFindings) }, ""},
		"the entry's is newer":    {func(_ *problemRecord, e *aiv1.ProblemStatus) { e.Summary.At = *before(time.Minute) }, "old"},
		"work that only goes on": {func(r *problemRecord, e *aiv1.ProblemStatus) {
			e.LastProgressAt = *before(time.Second)
			r.pilot.Status.Pilot = nil
		}, "old"},
		"written before the change": {func(_ *problemRecord, e *aiv1.ProblemStatus) { e.LastProgressAt, e.Summary = *before(time.Minute), nil }, ""},
		"a flaky job, a heads-up, another issue": {func(r *problemRecord, _ *aiv1.ProblemStatus) {
			r.pilot.Status.Pilot.Summaries = []aiv1.PilotSummary{sum(1, "flaky/9/1", "a", before(time.Minute)), sum(1, "budget-alert/1/5", "b", before(time.Minute)),
				sum(2, "stuck/2/sha", "c", before(time.Minute))}
		}, "old"},
	} {
		rec, e := heldRecord()
		e.ProgressHash = rec.progressHash(1)
		old := sum(1, "", "old", before(20*time.Minute)).Summary
		e.Summary = &old
		rec.pilot.Status.Pilot = &aiv1.PilotStatus{Summaries: []aiv1.PilotSummary{sum(1, "stuck/1/sha", "new", before(5*time.Minute))}}
		tc.set(rec, e)
		rec.st.Status.Problems = []aiv1.ProblemStatus{*e}
		s := rec.next()[0].Summary
		if (s.By == aiv1.SummaryByPilot) != (tc.want != "") || tc.want != "" && s.What != tc.want {
			t.Errorf("%s: %q by %s, want %q", name, s.What, s.By, tc.want)
		}
	}
}

// A milestone's explanation is asked for while its pause lasts, and a failed
// one is not waited for.
func TestExplanationOfAMilestone(t *testing.T) {
	st, _ := heldTwice(*new(time.Time), 0, 0)
	paused := before(3 * time.Hour)
	st.Status.Autopilot.PauseKind, st.Status.Autopilot.PausedAt, st.Status.Autopilot.PausedReason = aiv1.PauseCycle, paused, "a cycle"
	coord := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeCoordinate, Autopilot: true}}
	spec := aiv1.AgentProjectSpec{}.WithDefaults()
	st.Status.Problems = []aiv1.ProblemStatus{{Kind: string(aiv1.PauseCycle), OpenedAt: *paused, LastProgressAt: *paused, HandedOverAt: before(time.Minute), HandedOverFor: aiv1.HandOverNoProgress,
		Summary: &aiv1.ProblemSummary{What: "A cycle.", By: aiv1.SummaryByOperator, Fixes: []aiv1.ProblemFix{{Text: "Resume", Command: "/agent resume"}}}}}
	now := metav1.NewTime(handOverNow)
	evs := explainEvents(spec, st, coord, nil, nil, 0, now)
	if len(evs) != 1 || evs[0].Key != explainKey(st.Status.Problems[0]) || !strings.Contains(evs[0].Text, "the milestone") || !strings.Contains(evs[0].Text, "(`/agent resume`)") {
		t.Fatalf("events %+v", evs)
	}
	if evs := explainEvents(spec, st, coord, nil, []aiv1.PilotEvent{{Key: "stalled/1"}}, 0, now); len(evs) != 0 {
		t.Fatalf("another look of this poll explains it: %+v", evs)
	}
	q := aiv1.Prompt{PostedAt: &now, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, Key: "event/" + evs[0].Key + "@1"}}
	if pauseOver(q, st, nil) {
		t.Error("the pause lasts")
	}

	coord.Spec.RunRequest, coord.Status.Run = 1, aiv1.RunStatus{ObservedRunRequest: 1, LastResult: aiv1.RunResultFailed}
	evs[0].Request = 1
	coord.Spec.Source.PilotEvents = evs
	rec := problemRecord{spec: spec, st: st, pilot: coord, now: now}
	for _, e := range rec.next() {
		if e.IssueIID == 0 && (!problem.Due(e, now.Time) || !strings.Contains(e.Summary.Limits, "assessment failed")) {
			t.Errorf("the explanation failed: %+v %+v", e, e.Summary)
		}
	}
	st.Status.Autopilot.Phase = aiv1.AutopilotRunning
	if !pauseOver(q, st, nil) {
		t.Error("the pause is over")
	}
}

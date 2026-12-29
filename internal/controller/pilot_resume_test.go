package controller

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// The pilot's own resume over every kind of pause, on a milestone and on the
// loose issues queue: only a stuck one with news and a failed release. While
// the rest runs, only a held issue with news.
func TestRefuseOwnResumeOverEveryPause(t *testing.T) {
	since := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	hold := &aiv1.ItemHold{Kind: aiv1.PauseCIRed, Since: metav1.NewTime(since), StartHead: "sha1", StartRunRequest: 3}
	tasks := map[int64]*aiv1.AgentTask{ // #1 has a new head, #2 nothing new
		1: {Spec: aiv1.AgentTaskSpec{RunRequest: 3}, Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{PushedSHA: "sha1b"}}},
		2: {Spec: aiv1.AgentTaskSpec{RunRequest: 3}, Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{PushedSHA: "sha1"}}},
	}
	for _, kind := range aiv1.PauseKinds {
		ap := &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: kind, Items: []aiv1.AutopilotItem{
			{IID: 1, State: active, Hold: hold}, {IID: 2, State: active, Hold: hold}, {IID: 3, State: active}}}
		if kind.ItemKind() {
			ap.PausedFor = 3
		}
		for iid, want := range map[int64]bool{
			0: kind == aiv1.PauseStuck || kind == aiv1.PauseRelease,
			1: kind == aiv1.PauseStuck,
			2: false,
			3: false,
		} {
			for _, st := range []*aiv1.AgentTask{{}, {Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeQueue}}} {
				if err := refuseOwnResume(st, ap, tasks, iid); (err == nil) != want {
					t.Errorf("%s pause of a %q, #%d: %v, allowed %v", kind, st.Spec.Type, iid, err, want)
				}
			}
		}
	}
	ap := &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{
		{IID: 1, State: active, Hold: hold}, {IID: 2, State: active, Hold: hold}, {IID: 3, State: active}}}
	for iid, want := range map[int64]bool{0: false, 1: true, 2: false, 3: false} {
		if err := refuseOwnResume(&aiv1.AgentTask{}, ap, tasks, iid); (err == nil) != want {
			t.Errorf("while the milestone runs, #%d: %v, allowed %v", iid, err, want)
		}
	}
	ap.Phase = aiv1.AutopilotDone
	if refuseOwnResume(&aiv1.AgentTask{}, ap, tasks, 1) == nil {
		t.Error("allowed on a milestone that is done")
	}
}

func TestNewSinceHold(t *testing.T) {
	since := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	answered := func(at time.Time) []aiv1.Prompt {
		return []aiv1.Prompt{{State: aiv1.PromptAnswered, Answer: &aiv1.PromptAnswer{At: metav1.NewTime(at)}}}
	}
	for name, tc := range map[string]struct {
		kind    aiv1.PauseKind
		start   int64 // the hold's run request
		head    string
		request int64
		prompts []aiv1.Prompt
		want    bool
	}{
		"nothing":                          {aiv1.PauseCIRed, 3, "sha1", 3, nil, false},
		"another head":                     {aiv1.PauseCIRed, 3, "sha2", 3, nil, true},
		"a run asked for":                  {aiv1.PauseCIRed, 3, "sha1", 4, nil, true},
		"an answer after it":               {aiv1.PauseCIRed, 3, "sha1", 3, answered(since.Add(time.Minute)), true},
		"an answer before it":              {aiv1.PauseCIRed, 3, "sha1", 3, answered(since.Add(-time.Minute)), false},
		"an open question":                 {aiv1.PauseCIRed, 3, "sha1", 3, []aiv1.Prompt{{State: aiv1.PromptOpen}}, false},
		"start not recorded":               {aiv1.PauseCIRed, 0, "sha2", 4, nil, false},
		"not recorded, an answer":          {aiv1.PauseCIRed, 0, "sha2", 4, answered(since.Add(time.Minute)), true},
		"needsInput, its run brought none": {aiv1.PauseNeedsInput, 3, "sha1", 5, nil, false},
		"needsInput, a newer run":          {aiv1.PauseNeedsInput, 3, "sha1", 6, nil, true},
		"companionMissing":                 {aiv1.PauseCompanionMissing, 3, "sha2", 4, nil, false},
	} {
		h := &aiv1.ItemHold{Kind: tc.kind, Since: metav1.NewTime(since), StartHead: "sha1", StartRunRequest: tc.start, InputHead: "sha1", InputRunRequest: 5}
		task := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{RunRequest: tc.request},
			Status: aiv1.AgentTaskStatus{Prompts: tc.prompts, Run: aiv1.RunStatus{PushedSHA: tc.head, ObservedRunRequest: tc.request}}}
		if got := newSinceHold(h, task); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	if newSinceHold(&aiv1.ItemHold{Kind: aiv1.PauseCIRed}, nil) {
		t.Error("an issue without a task has nothing new")
	}
}

// newHeldStuckEnv is a managed milestone, stuck on #1 and #2 which are both held;
// news gives #1 another head than when its hold began.
func newHeldStuckEnv(t *testing.T, news bool) *projectEnv {
	t.Helper()
	e := newParallelEnv(t, 2, true) // #4 waits for both
	e.gl.Users = []gitlab.User{alice, mallory}
	e.gl.Milestones[0].Description += "\n/agent owners @alice"
	e.reconcile()
	e.reconcile()
	e.reconcile()
	for iid, sha := range map[int64]string{1: "sha1", 2: "sha2"} {
		e.patchStatus(e.taskOf(iid), func(s *aiv1.AgentTaskStatus) {
			s.Run.PushedSHA, s.Run.ObservedRunRequest = sha, e.implTaskOf(iid).Spec.RunRequest
		})
	}
	now := metav1.NewTime(e.r.now())
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
		ap := s.Autopilot
		ap.Phase, ap.PauseKind, ap.PausedReason, ap.PausedAt = aiv1.AutopilotPaused, aiv1.PauseStuck, "nothing can move", &now
		for i := range ap.Items[:2] {
			it := &ap.Items[i]
			// Not resumeWhenReady: only a resume ends it.
			it.Hold = &aiv1.ItemHold{Kind: aiv1.PauseCICanceled, Reason: "held", Since: now,
				StartHead: fmt.Sprintf("sha%d", it.IID), StartRunRequest: e.implTaskOf(it.IID).Spec.RunRequest}
			if news && it.IID == 1 {
				it.Hold.StartHead = "sha0"
			}
		}
	})
	return e
}

// assessStuck records the assessment of the stuck pause: recommended is the
// recommended option's actions.
func (e *projectEnv) assessStuck(recommended ...aiv1.PilotAction) {
	e.t.Helper()
	e.assessFor(0, fmt.Sprintf("event/%s%d@3", aiv1.StalledEventPrefix, e.autopilot().PausedAt.Unix()),
		aiv1.PromptOption{Label: "The way out", Recommended: true, Actions: recommended}, aiv1.PromptOption{Label: "Do nothing"})
}

func TestPilotManagedRunsTheRetryOfAStuckPause(t *testing.T) {
	e := newHeldStuckEnv(t, false)
	runs := e.toolEffect().runs
	e.assessStuck(aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.reconcile()
	if c := trackingComments(e); e.toolEffect().runs != runs+1 || !strings.Contains(c, "The pilot acted on its own") || promptStates(e.task(specTaskName)) != "" {
		t.Fatalf("the recommended retry runs, audited, without a prompt:\n%s", c)
	}
	if n := e.pilot().Status.Pilot.Tries["1/ciCanceled"].Count; n != 1 {
		t.Fatalf("it counts for #1: %+v", e.pilot().Status.Pilot.Tries)
	}
}

func TestPilotManagedAsksForAnUnsafeWayOut(t *testing.T) {
	for name, actions := range map[string][]aiv1.PilotAction{
		"skip":                  {{Tool: "skip", IssueIID: 1}},
		"retry and skip":        {{Tool: "retry", IssueIID: 1}, {Tool: "skip", IssueIID: 2}},
		"resume, nothing new":   {{Tool: "resume"}},
		"resume #2 without any": {{Tool: "resume", IssueIID: 2}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newHeldStuckEnv(t, name == "resume #2 without any")
			runs := e.toolEffect().runs
			e.assessStuck(actions...)
			e.reconcile()
			e.reconcile()
			q := e.prompt(specTaskName, "Q1")
			if optionLabels(q) != "A:The way out* B:Do nothing" || q.Quiet {
				t.Fatalf("the owners are asked: %+v", q)
			}
			if actions[0].Tool == "resume" && !strings.Contains(q.Context, "since it was held") {
				t.Fatalf("the prompt says why the pilot does not resume:\n%s", q.Context)
			}
			if e.toolEffect().runs != runs || e.autopilot().Phase != aiv1.AutopilotPaused || len(e.pilot().Status.Pilot.Tries) != 0 {
				t.Fatalf("nothing of it runs or counts: %+v", e.autopilot())
			}
		})
	}
}

func TestPilotManagedResumesAStuckPauseWithNews(t *testing.T) {
	for _, iid := range []int64{0, 1} {
		t.Run(fmt.Sprint(iid), func(t *testing.T) {
			e := newHeldStuckEnv(t, true)
			e.assessStuck(aiv1.PilotAction{Tool: "resume", IssueIID: iid})
			e.reconcile()
			e.reconcile()
			ap, c := e.autopilot(), trackingComments(e)
			if ap.Phase != aiv1.AutopilotRunning || e.heldOf(1) != nil || !strings.Contains(c, "ended by the pilot") {
				t.Fatalf("the milestone goes on with #1: %+v\n%s", ap, c)
			}
			if held := e.heldOf(2) != nil; held != (iid == 1) {
				t.Fatalf("a resume of #1 leaves #2 held, one of the milestone does not: %+v", ap.Items)
			}
			key := map[int64]string{0: "0/stuck", 1: "1/ciCanceled"}[iid]
			if tries := e.pilot().Status.Pilot.Tries; len(tries) != 1 || tries[key].Count != 1 {
				t.Fatalf("one try on %s: %+v", key, tries)
			}
		})
	}
}

// The pause changes, or an owner stops the pilot, after its resume was queued.
func TestPilotResumeIsCheckedAgainBeforeItRuns(t *testing.T) {
	for name, change := range map[string]func(e *projectEnv){
		"owner":   func(e *projectEnv) { e.gl.AddNote(e.tracking(), alice, "/agent pause") },
		"stopped": func(e *projectEnv) { e.gl.AddNote(e.tracking(), alice, "/pilot stop") },
		"budget": func(e *projectEnv) {
			e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) { s.Autopilot.PauseKind = aiv1.PauseBudget })
		},
		"mainRed": func(e *projectEnv) {
			e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) { s.Autopilot.PauseKind = aiv1.PauseMainRed })
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newHeldStuckEnv(t, true)
			e.assessStuck(aiv1.PilotAction{Tool: "resume", IssueIID: 1})
			e.reconcile()
			if e.autopilot().Phase != aiv1.AutopilotPaused {
				t.Fatal("the resume runs on the next poll")
			}
			change(e)
			e.reconcile()
			e.reconcile()
			e.reconcile()
			tracking := e.tracking()
			if e.heldOf(1) == nil || countComments(e, tracking, "The pilot's **resume** #1 was not run: ") != 1 || countComments(e, tracking, "ended by the pilot") != 0 {
				t.Fatalf("refused once, #1 stays held:\n%s", trackingComments(e))
			}
			if ap := e.autopilot(); ap.LastPilotCommand != 1 {
				t.Fatalf("not tried again: %+v", ap)
			}
		})
	}
}

// It is checked when it is accepted too, and its try given back.
func TestPilotResumeRefusedAsItIsAccepted(t *testing.T) {
	e := newHeldStuckEnv(t, false)
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{
			Accepted: []aiv1.PilotProposal{{Summary: "resume", Actions: []aiv1.PilotAction{{Tool: "resume"}}, Problems: []string{"0/stuck"}}},
			Tries:    map[string]aiv1.PilotTries{"0/stuck": {Count: 1, Seq: 1, Actions: []aiv1.PilotTriedAction{{Tool: "resume"}}}}}
	})
	e.reconcile()
	e.reconcile()
	if e.autopilot().Phase != aiv1.AutopilotPaused || e.pilot().Status.Pilot.Tries["0/stuck"].Count != 0 ||
		!strings.Contains(trackingComments(e), "**resume** autopilot (not run: no held issue has a new push, run or answer") {
		t.Fatalf("%+v\n%s", e.pilot().Status.Pilot, trackingComments(e))
	}
}

// A failed final release runs again once, also after a resume of a stuck
// pause; the second failure goes to the owners.
func TestPilotRunsAFailedFinalReleaseAgainOnce(t *testing.T) {
	e := newPilotEnv(t)
	failFinal(e)
	e.setTries(map[string]aiv1.PilotTries{"0/stuck": {Count: 1, Seq: 1, Actions: []aiv1.PilotTriedAction{{Tool: "resume"}}}})
	again := func(source string) {
		e.assessFor(0, source, aiv1.PromptOption{Label: "Run it again", Recommended: true, Actions: []aiv1.PilotAction{{Tool: "resume"}}},
			aiv1.PromptOption{Label: "Do nothing"})
		e.reconcile()
		e.reconcile()
	}
	again("event/pause-1/0/@1")
	if rec := finalRec(e); rec.State != aiv1.ReleaseRunning || e.autopilot().Phase != aiv1.AutopilotRunning || promptStates(e.task(specTaskName)) != "" {
		t.Fatalf("the release runs again without an owner: %+v\n%s", rec, trackingComments(e))
	}
	for range 2 {
		e.gl.SetPipelineStatus(e.gl.Releases[0].PipelineID, "failed")
		e.reconcile()
	}
	if ap := e.autopilot(); ap.PauseKind != aiv1.PauseRelease {
		t.Fatalf("it failed again: %+v", ap)
	}
	again("event/pause-1/0/~2@2")
	q := e.prompt(specTaskName, "Q1")
	if e.autopilot().Phase != aiv1.AutopilotPaused || finalRec(e).State != aiv1.ReleaseFailed || !strings.Contains(q.Context, "ran before for this problem") {
		t.Fatalf("the owners are asked: %+v", q)
	}
}

// On the loose issues queue the pilot resumes a held issue on its own once
// there is news about it; without news it asks.
func TestQueuePilotResumesAHeldIssueWithNews(t *testing.T) {
	e, tracking := newQueuePilotEnv(t)
	e.patchStatus(e.queue().Name, func(s *aiv1.AgentTaskStatus) {
		i := slices.IndexFunc(s.Autopilot.Items, func(it aiv1.AutopilotItem) bool { return it.IID == 350 })
		s.Autopilot.Items[i].Hold = &aiv1.ItemHold{Kind: aiv1.PauseCICanceled, Reason: "held", StartHead: "sha0", StartRunRequest: 1}
		// As if it had been queued before.
		s.Pilot = &aiv1.PilotStatus{Commands: []aiv1.PilotCommand{{Seq: 1, Action: aiv1.PilotAction{Tool: "resume", IssueIID: 350}}}}
	})
	held := func() bool { return heldItem(e.queue().Status.Autopilot, 350) != nil }
	e.reconcile()
	if !held() || countComments(e, tracking, "The pilot's **resume** #350 was not run: #350 has no new push, run or answer since it was held.") != 1 {
		t.Fatalf("a queued one is refused:\n%v", botComments(e, tracking))
	}
	e.proposeQueue(350, "event/stuck/350/sha@1", aiv1.PilotAction{Tool: "resume", IssueIID: 350})
	e.reconcile()
	e.reconcile()
	if q := e.queue().Status.Prompts; !held() || len(q) != 1 || !strings.Contains(q[0].Context, "no new push, run or answer") {
		t.Fatalf("a new one is put to the owners: %+v", q)
	}
	e.patchStatus(e.implTaskOf(350).Name, func(s *aiv1.AgentTaskStatus) { s.Run.PushedSHA = "sha1" })
	e.proposeQueue(350, "event/stuck/350/sha1@2", aiv1.PilotAction{Tool: "resume", IssueIID: 350})
	e.reconcile()
	e.reconcile()
	if held() {
		t.Fatalf("with a new push it goes on by itself:\n%v", botComments(e, tracking))
	}
}

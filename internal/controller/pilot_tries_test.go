package controller

import (
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// resetEnv is a managed milestone whose pilot used two tries on #1's red
// CI, with a clock of its own for the reset.
func resetEnv(t *testing.T) (*projectEnv, *time.Time) {
	e := newManagedEnv(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	e.r.Now = func() time.Time { return now }
	e.setTries(map[string]aiv1.PilotTries{"1/ciRed": twoTries()})
	return e, &now
}

func twoTries() aiv1.PilotTries {
	return aiv1.PilotTries{Count: 2, Seq: 2, Actions: []aiv1.PilotTriedAction{{Tool: "retry"}, {Tool: "retryJobs"}}}
}

func (e *projectEnv) setTries(tries map[string]aiv1.PilotTries) {
	e.t.Helper()
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) { s.Pilot = &aiv1.PilotStatus{Tries: tries} })
}

// reset runs the reset for the milestone with the open issues and returns
// the stored tries. The spec task's autopilot status is ap.
func (e *projectEnv) reset(ap *aiv1.AutopilotStatus, mh *aiv1.MainHealthStatus, issues map[int64]gitlab.Issue) map[string]aiv1.PilotTries {
	e.t.Helper()
	project, coord := e.project(), e.pilot()
	project.Status.MainHealth = mh
	st := e.task(specTaskName)
	st.Status.Autopilot = ap
	if err := e.r.resetTries(e.ctx, e.gl, &project, project.Spec.WithDefaults(), st, &coord, issues, nil); err != nil {
		e.t.Fatal(err)
	}
	return e.pilot().Status.Pilot.Tries
}

func heldBy(kind aiv1.PauseKind) *aiv1.AutopilotStatus {
	it := aiv1.AutopilotItem{IID: 1, State: aiv1.AutopilotItemActive}
	if kind != "" {
		it.Hold = &aiv1.ItemHold{Kind: kind}
	}
	return &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{it}}
}

func TestPilotTriesStartAgainADayAfterTheProblem(t *testing.T) {
	e, now := resetEnv(t)
	step := func(d time.Duration, kind aiv1.PauseKind) aiv1.PilotTries {
		*now = now.Add(d)
		return e.reset(heldBy(kind), nil, nil)["1/ciRed"]
	}
	if got := step(48*time.Hour, aiv1.PauseCIRed); got.Count != 2 || got.GoneAt != nil {
		t.Fatalf("a problem that stays keeps its tries: %+v", got)
	}
	if got := step(0, ""); got.Count != 2 || got.GoneAt == nil || !got.GoneAt.Time.Equal(*now) {
		t.Fatalf("it is over since now: %+v", got)
	}
	if got := step(23*time.Hour, aiv1.PauseCIRed); got.Count != 2 || got.GoneAt != nil {
		t.Fatalf("back within a day it goes on counting: %+v", got)
	}
	// Another kind of hold is another problem.
	step(time.Hour, aiv1.PauseFindings)
	if got := step(24*time.Hour-time.Second, ""); got.Count != 2 {
		t.Fatalf("not before a day: %+v", got)
	}
	got := step(time.Second, "")
	if got.Count != 0 || len(got.Actions) != 0 || got.Seq != 2 || got.GoneAt == nil {
		t.Fatalf("after a day the tries start again: %+v", got)
	}
	// Once: later polls write nothing, and a problem that returns is there.
	version := e.pilot().ResourceVersion
	if got = step(72*time.Hour, ""); got.Seq != 2 || e.pilot().ResourceVersion != version {
		t.Fatalf("the reset is written once: %+v", got)
	}
	if got = step(time.Hour, aiv1.PauseCIRed); got.GoneAt != nil || got.Count != 0 || got.Seq != 3 {
		t.Fatalf("the problem returned with all its tries, one step on: %+v", got)
	}
}

func TestPilotTriesGoWithTheIssue(t *testing.T) {
	item := func(state aiv1.AutopilotItemState) *aiv1.AutopilotStatus {
		return &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{{IID: 1, State: state}}}
	}
	for _, tc := range []struct {
		name string
		ap   *aiv1.AutopilotStatus
		edit func(e *projectEnv) map[int64]gitlab.Issue
		kept bool
	}{
		{"merged", item(aiv1.AutopilotItemMerged), nil, false},
		{"skipped", item(aiv1.AutopilotItemSkipped), nil, false},
		{"pending without a label", item(aiv1.AutopilotItemPending), nil, true},
		{"no queue, open", nil, nil, true},
		{"no queue, closed", nil, func(e *projectEnv) map[int64]gitlab.Issue { e.gl.Issues[1].State = "closed"; return nil }, false},
		{"no queue, gone", nil, func(e *projectEnv) map[int64]gitlab.Issue { delete(e.gl.Issues, 1); return nil }, false},
		{"moved to another milestone", nil, func(e *projectEnv) map[int64]gitlab.Issue {
			return map[int64]gitlab.Issue{1: {IID: 1, State: "opened", Milestone: &gitlab.Milestone{IID: 99}}}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := resetEnv(t)
			var issues map[int64]gitlab.Issue
			if tc.edit != nil {
				issues = tc.edit(e)
			}
			if _, kept := e.reset(tc.ap, nil, issues)["1/ciRed"]; kept != tc.kept {
				t.Fatalf("kept %v, want %v", kept, tc.kept)
			}
		})
	}
}

// The default branch's tries follow its health. Those of its issue go after
// the day, the next red branch gets another issue; the milestone's stay.
func TestPilotTriesOfTheDefaultBranch(t *testing.T) {
	e, now := resetEnv(t)
	e.setTries(map[string]aiv1.PilotTries{"0/mainRed": twoTries(), "40/mainRed": twoTries()})
	for _, state := range []aiv1.MainHealthState{aiv1.MainHealthRed, aiv1.MainHealthRetrying, aiv1.MainHealthFlaky} {
		got := e.reset(heldBy(""), &aiv1.MainHealthStatus{State: state}, nil)
		if len(got) != 2 || got["0/mainRed"].GoneAt != nil || got["40/mainRed"].GoneAt != nil {
			t.Fatalf("%s: the problem is there: %+v", state, got)
		}
	}
	green := &aiv1.MainHealthStatus{State: aiv1.MainHealthGreen}
	e.reset(heldBy(""), green, nil)
	*now = now.Add(24 * time.Hour)
	if got := e.reset(heldBy(""), green, nil); len(got) != 1 || got["0/mainRed"].Count != 0 || got["0/mainRed"].Seq != 2 {
		t.Fatalf("a day after green: %+v", got)
	}
}

func TestProblemHolds(t *testing.T) {
	stalled := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Blocked: &aiv1.BlockedStatus{},
		Conditions: []metav1.Condition{{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue}}}}
	paused := heldBy(aiv1.PauseCIRed)
	paused.Phase, paused.PauseKind = aiv1.AutopilotPaused, aiv1.PauseStuck
	for _, tc := range []struct {
		name string
		ap   *aiv1.AutopilotStatus
		task *aiv1.AgentTask
		iid  int64
		kind string
		asks bool
		want bool
	}{
		{"stalled beside another problem", heldBy(aiv1.PauseCIRed), stalled, 1, "stalled", false, true},
		{"held stalled", heldBy(aiv1.PauseStalled), nil, 1, "stalled", false, true},
		{"not stalled", heldBy(""), nil, 1, "stalled", false, false},
		{"blocked", heldBy(""), stalled, 1, "blocked", false, true},
		{"nothing known is no problem", heldBy(""), nil, 1, "stuck", false, false},
		{"needs input without a cause", heldBy(""), nil, 1, "stuck", true, true},
		{"the milestone, one issue held", paused, nil, 0, "stuck", false, true},
		{"the milestone goes on", heldBy(""), nil, 0, "stuck", false, false},
	} {
		st := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Autopilot: tc.ap}}
		if got := problemHolds(st, tc.task, nil, tc.iid, tc.kind, tc.asks); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// In the poll: a merge drops the tries of its issue.
func TestPilotTriesResetInThePoll(t *testing.T) {
	e := newManagedEnv(t)
	e.setTries(map[string]aiv1.PilotTries{"1/ciRed": twoTries()})
	e.reconcile()
	if got := e.pilot().Status.Pilot.Tries["1/ciRed"]; got.Count != 2 || got.GoneAt == nil {
		t.Fatalf("#1 is not held: its problem is over: %+v", got)
	}
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) { s.Autopilot.Items[0].State = aiv1.AutopilotItemMerged })
	e.reconcile()
	if got := e.pilot().Status.Pilot.Tries; len(got) != 0 {
		t.Fatalf("merged: %+v", got)
	}
}

// The issue of a red default branch is in no milestone and no item of the
// queue; its tries of any kind stay until its fix merges or the branch is
// green.
func TestPilotTriesOfTheMainRedFixStay(t *testing.T) {
	red := &aiv1.MainHealthStatus{State: aiv1.MainHealthRed, IssueIID: 40}
	fix := func(state aiv1.AutopilotItemState) *aiv1.AutopilotStatus {
		return &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseRunFailed, PausedFor: 40,
			MainRedFix: &aiv1.AutopilotItem{IID: 40, State: state}}
	}
	noFix := &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning}
	for _, tc := range []struct {
		name string
		ap   *aiv1.AutopilotStatus
		mh   *aiv1.MainHealthStatus
		kept bool
	}{
		{"driven", fix(aiv1.AutopilotItemActive), red, true},
		{"driven, main health stale", fix(aiv1.AutopilotItemActive), nil, true},
		{"red, not driven", noFix, red, true},
		{"merged", fix(aiv1.AutopilotItemMerged), red, false},
		{"green", noFix, &aiv1.MainHealthStatus{State: aiv1.MainHealthGreen}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := resetEnv(t)
			e.setTries(map[string]aiv1.PilotTries{"40/runFailed": twoTries(), "40/stalled": twoTries()})
			got := e.reset(tc.ap, tc.mh, map[int64]gitlab.Issue{40: {IID: 40, State: "opened"}})
			if want := map[bool]int{true: 2, false: 0}[tc.kept]; len(got) != want {
				t.Fatalf("%d entries, want %d: %+v", len(got), want, got)
			}
		})
	}
}

// A problem that returns on the same head after its tries started again
// wakes the pilot, once; before that it wakes nobody, also after a try.
func TestPilotWakesForAProblemThatReturnsAfterTheReset(t *testing.T) {
	e := newManagedEnv(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	e.r.Now = func() time.Time { return now }
	// #2 is pending: its label is the problem, no pause.
	e.gl.SetLabels(2, "agent::needs-input")
	e.reconcile()
	e.patchStatus(e.taskOf(2), func(s *aiv1.AgentTaskStatus) { s.Run.PushedSHA = "sha2" })
	e.reconcile()
	e.assessed()
	flap := func(quiet time.Duration) (woken bool) {
		_, before := e.pilotEventKeys()
		e.gl.SetLabels(2, "agent::review")
		e.reconcile()
		now = now.Add(quiet)
		e.reconcile()
		e.gl.SetLabels(2, "agent::needs-input")
		e.reconcile()
		e.reconcile()
		_, after := e.pilotEventKeys()
		e.assessed()
		return after != before
	}
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot.Tries = map[string]aiv1.PilotTries{"2/stuck": twoTries()}
	})
	e.reconcile() // the look after the second try
	e.assessed()
	if flap(23 * time.Hour) {
		t.Fatalf("back within a day it wakes nobody: %v", e.pilot().Status.Pilot.Events)
	}
	if woken, keys := flap(24*time.Hour), e.pilot().Status.Pilot.Events; !woken || !slices.Contains(keys, "stuck/2/sha2~3") {
		t.Fatalf("back after the reset it wakes the pilot, with the number of the reset: %v, %v", woken, keys)
	}
	if flap(time.Hour) {
		t.Fatalf("flapping it afterwards wakes nobody: %v", e.pilot().Status.Pilot.Events)
	}
}

// A prompt of a problem that returned closes with its pause or head, as
// before.
func TestPauseOverWithAResetKey(t *testing.T) {
	at := metav1.NewTime(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	st := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PausedAt: &at, PausedReason: "why"}}}
	tasks := map[int64]*aiv1.AgentTask{1: {Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{PushedSHA: "sha1"}}}}
	for key, want := range map[string]bool{
		"pause-" + hashString("why") + "/0/~3": false, "pause-" + hashString("other") + "/0/~3": true,
		"stuck/1/sha1~3": false, "stuck/1/sha0~3": true,
	} {
		p := aiv1.Prompt{Source: aiv1.PromptSource{Key: "event/" + key + "@2", IssueIID: 1}}
		if got := pauseOver(p, st, tasks); got != want {
			t.Errorf("%s: over %v, want %v", key, got, want)
		}
	}
}

// A restart that failed on GitLab restarted nothing: its try comes back, the
// stall is not past the pilot's help, and the restart may run later.
func TestPilotFailedRestartGivesItsTryBack(t *testing.T) {
	restart := aiv1.PilotAction{Tool: "restartRun", IssueIID: 1}
	source := "event/" + aiv1.RunStalledEventPrefix + "1/"
	for name, fail := range map[string]func(e *projectEnv, err error){
		"reading the notes": func(e *projectEnv, err error) { e.gl.ListNoteErrors = map[int64]error{1: err} },
		"posting the note":  func(e *projectEnv, err error) { e.gl.NoteErrors = map[int64]error{1: err} },
	} {
		t.Run(name, func(t *testing.T) {
			e := newManagedEnv(t)
			e.stallRun()
			e.proposeFor(1, source+"1", restart)
			fail(e, &gitlab.Error{StatusCode: 502, Method: "GET", Path: "notes"})
			_, _ = e.r.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "shop"}) // other steps read the notes too
			got := e.pilot().Status.Pilot
			if tries := got.Tries["1/stalled"]; !e.podOf1() || len(got.Accepted) != 0 || tries.Count != 0 || tries.Seq != 0 || len(tries.Actions) != 0 {
				t.Fatalf("nothing restarted, the try is back: %+v", got)
			}
			if c := trackingComments(e); !strings.Contains(c, "(not run: ") || !strings.Contains(c, "Tries left for #1 (`stalled`): 3 of 3.") {
				t.Fatalf("the audit says so:\n%s", c)
			}
			fail(e, nil)
			e.proposeFor(1, source+"2", restart)
			e.reconcile()
			if e.podOf1() || e.pilot().Status.Pilot.Tries["1/stalled"].Count != 1 {
				t.Fatalf("the restart runs once GitLab answers: %+v", e.pilot().Status.Pilot.Tries)
			}
		})
	}
}

// A retry whose run is requested ran, also when the label did not move.
func TestPilotRetryKeepsItsTryWhenOnlyTheLabelFailed(t *testing.T) {
	e := newManagedEnv(t)
	before := e.toolEffect()
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.gl.UpdateErrors = map[int64]error{1: &gitlab.Error{StatusCode: 502, Method: "PUT", Path: "issue"}}
	_, _ = e.r.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "shop"})
	if after, tries := e.toolEffect(), e.pilot().Status.Pilot.Tries["1/stuck"]; after.runs != before.runs+1 || tries.Count != 1 || len(tries.Actions) != 1 {
		t.Fatalf("the run is requested and counted: %+v → %+v, %+v", before, after, tries)
	}
}

// A try made while the problem counts as over is kept for a day of its own,
// whether the tries started again before it or were about to.
func TestPilotTryOnAProblemThatIsOverStaysADay(t *testing.T) {
	fix := aiv1.PilotAction{Tool: "fixFlaky", IssueIID: 40}
	green := &aiv1.MainHealthStatus{State: aiv1.MainHealthGreen}
	for name, gone := range map[string]time.Duration{"after the reset": 72 * time.Hour, "shortly before it": 23 * time.Hour} {
		t.Run(name, func(t *testing.T) {
			e, now := resetEnv(t)
			at := metav1.NewTime(now.Add(-gone))
			e.setTries(map[string]aiv1.PilotTries{"0/mainRed": addTry(aiv1.PilotTries{Seq: 3, GoneAt: &at}, fix, *now)})
			for _, d := range []time.Duration{0, 2 * time.Hour, 21 * time.Hour} {
				*now = now.Add(d)
				got := e.reset(heldBy(""), green, nil)["0/mainRed"]
				if got.Count != 1 || got.Seq != 4 || refuseTry(got, fix, 3) != "ran before for this problem" {
					t.Fatalf("the try is kept: %+v", got)
				}
			}
			*now = now.Add(time.Hour)
			if got := e.reset(heldBy(""), green, nil)["0/mainRed"]; got.Count != 0 || len(got.Actions) != 0 || got.Seq != 4 {
				t.Fatalf("a day after it the tries start again: %+v", got)
			}
		})
	}
}

package controller

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

// escalateEnv is a milestone paused stuck at *now over #1 (ciRed) and #2
// (findings), both held, with a pilot whose tries are used up for
// both.
type escalateEnv struct {
	t   *testing.T
	a   *autopilot
	gl  *gitlabfake.Fake
	now *time.Time
}

func newEscalateEnv(t *testing.T) *escalateEnv {
	gl := gitlabfake.New()
	gl.AddIssue(7, "Tracking")
	now := time.Date(2026, 11, 30, 3, 36, 0, 0, time.UTC)
	ap := &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseStuck, PausedReason: "nothing can move",
		PausedAt: &metav1.Time{Time: now}, TrackingIssueIID: 7, Items: []aiv1.AutopilotItem{
			{IID: 1, State: active, Hold: &aiv1.ItemHold{Kind: aiv1.PauseCIRed, Reason: "CI of !1 is red (web)"}},
			{IID: 2, State: active, Hold: &aiv1.ItemHold{Kind: aiv1.PauseFindings, Reason: "#2 has 1 blocking finding"}},
			{IID: 3, State: aiv1.AutopilotItemMerged},
		}}
	task := func(sha string) *aiv1.AgentTask {
		return &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{PushedSHA: sha}}}
	}
	pilot := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Pilot: &aiv1.PilotStatus{Tries: map[string]aiv1.PilotTries{
		"1/ciRed": {Count: 3}, "2/findings": {Count: 3}}}}}
	e := &escalateEnv{t: t, gl: gl, now: &now}
	e.a = &autopilot{r: &AgentProjectReconciler{Now: func() time.Time { return *e.now }}, gl: gl, spec: aiv1.AgentProjectSpec{}.WithDefaults(),
		st: &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Owners: []string{"ada"}}}, ap: ap,
		tasks: map[int64]*aiv1.AgentTask{1: task("sha-1"), 2: task("sha-2")}, pilotTask: pilot, log: logr.Discard()}
	return e
}

// tick moves the clock by d and runs the check; it returns the number of
// comments on the tracking issue.
func (e *escalateEnv) tick(d time.Duration) int {
	e.t.Helper()
	*e.now = e.now.Add(d)
	if err := e.a.escalate(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	return len(e.gl.IssueNotes[7])
}

// After 2h of a stuck pause with every held issue out of tries, one
// comment mentions the owners and lists each held issue with its reason and
// exits; later ticks add nothing.
func TestEscalateOnceAfterTwoHours(t *testing.T) {
	e := newEscalateEnv(t)
	if n := e.tick(119 * time.Minute); n != 0 {
		t.Fatalf("not before 2h: %d comments", n)
	}
	if n := e.tick(time.Minute); n != 1 {
		t.Fatalf("one comment at 2h: %d", n)
	}
	body := e.gl.IssueNotes[7][0].Body
	for _, want := range []string{
		"🚨 Autopilot is stuck for 2h0m and the pilot has nothing left to try.",
		"#1 (ciRed): CI of !1 is red (web)",
		"`/agent retryJobs #1` here",
		"#2 (findings): #2 has 1 blocking finding",
		"`/agent merge #2 sha-2` here",
		"@ada",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("want %q in:\n%s", want, body)
		}
	}
	if strings.Contains(body, "#3") {
		t.Fatalf("a merged issue is not listed:\n%s", body)
	}
	esc := e.a.ap.Escalation
	if esc == nil || !esc.PausedAt.Equal(e.a.ap.PausedAt) || esc.Heads == "" || !esc.At.Time.Equal(*e.now) ||
		!strings.HasSuffix(esc.NoteURL, "/-/issues/7#note_"+strconv.FormatInt(e.gl.IssueNotes[7][0].ID, 10)) {
		t.Fatalf("escalation recorded: %+v", esc)
	}
	if n := e.tick(time.Hour); n != 1 {
		t.Fatalf("nothing more on later ticks: %d", n)
	}
}

// One held issue with a try left: the pilot can still move it.
func TestEscalateNotWhileATryIsLeft(t *testing.T) {
	e := newEscalateEnv(t)
	e.a.pilotTask.Status.Pilot.Tries["2/findings"] = aiv1.PilotTries{Count: 2}
	if n := e.tick(3 * time.Hour); n != 0 {
		t.Fatalf("no escalation: %d comments", n)
	}
	// The tries of another kind do not count for the hold's.
	e.a.pilotTask.Status.Pilot.Tries = map[string]aiv1.PilotTries{"1/ciRed": {Count: 3}, "2/ciRed": {Count: 3}}
	if n := e.tick(time.Minute); n != 0 {
		t.Fatalf("no escalation for a kind without tries: %d comments", n)
	}
}

// A resume and a new stuck pause send it again after 2h; so does a new head
// on a held issue.
func TestEscalateRearms(t *testing.T) {
	e := newEscalateEnv(t)
	if n := e.tick(2 * time.Hour); n != 1 {
		t.Fatalf("first escalation: %d", n)
	}
	e.a.lift(aiv1.PauseResolver("@ada"), "")
	if e.a.ap.Escalation != nil {
		t.Fatalf("lift clears the escalation: %+v", e.a.ap.Escalation)
	}
	e.a.ap.Phase, e.a.ap.PauseKind, e.a.ap.PausedAt = aiv1.AutopilotPaused, aiv1.PauseStuck, &metav1.Time{Time: *e.now}
	if n := e.tick(time.Hour); n != 1 {
		t.Fatalf("not before 2h of the new pause: %d", n)
	}
	if n := e.tick(time.Hour); n != 2 {
		t.Fatalf("sent again for the new pause: %d", n)
	}
	e.a.tasks[1].Status.Run.PushedSHA = "sha-1b"
	if n := e.tick(time.Minute); n != 3 {
		t.Fatalf("sent again for a new head: %d", n)
	}
}

// escalateAfter: 0 switches it off.
func TestEscalateOffAtZero(t *testing.T) {
	e := newEscalateEnv(t)
	e.a.spec.Pilot.EscalateAfter = &metav1.Duration{}
	if n := e.tick(48 * time.Hour); n != 0 {
		t.Fatalf("never: %d comments", n)
	}
}

// Without a stuck pause nothing is sent: another pause kind, or running.
func TestEscalateOnlyOnAStuckPause(t *testing.T) {
	e := newEscalateEnv(t)
	e.a.ap.PauseKind = aiv1.PauseCIRed
	if n := e.tick(3 * time.Hour); n != 0 {
		t.Fatalf("not for another kind: %d", n)
	}
	e.a.ap.Phase, e.a.ap.PauseKind = aiv1.AutopilotRunning, aiv1.PauseStuck
	if n := e.tick(time.Hour); n != 0 {
		t.Fatalf("not while running: %d", n)
	}
	e.a.ap.Phase = aiv1.AutopilotPaused
	e.a.ap.Items[1].Hold = nil
	if n := e.tick(time.Hour); n != 0 {
		t.Fatalf("not with an unheld issue: %d", n)
	}
}

// With no pilot task the held issues count as out of tries.
func TestEscalateWithoutAPilot(t *testing.T) {
	e := newEscalateEnv(t)
	e.a.pilotTask = nil
	if n := e.tick(2 * time.Hour); n != 1 {
		t.Fatalf("one comment without a pilot: %d", n)
	}
}

// In the reconcile loop: a stuck milestone escalates once, 2h after the
// pause, once its pilot's tries are used up.
func TestEscalateFromTheReconcileLoop(t *testing.T) {
	now := time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)
	e := newParallelEnv(t, 2, true) // #4 waits for #1 and #2
	e.r.Now = func() time.Time { return now }
	e.reconcile()
	e.reconcile()
	e.redRun(1, "sha-1")
	e.redRun(2, "sha-2")
	e.reconcile()
	if ap := e.autopilot(); ap.Phase != aiv1.AutopilotPaused || ap.PauseKind != aiv1.PauseStuck {
		t.Fatalf("stuck: %+v", ap)
	}
	e.reconcile()
	if strings.Contains(trackingComments(e), "🚨") {
		t.Fatal("not before 2h")
	}
	now = now.Add(2 * time.Hour)
	e.reconcile()
	if strings.Contains(trackingComments(e), "🚨") {
		t.Fatal("not while the pilot has tries left")
	}
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{Tries: map[string]aiv1.PilotTries{"1/ciRed": {Count: 3}, "2/ciRed": {Count: 3}}}
	})
	e.reconcile()
	e.reconcile()
	if c := trackingComments(e); strings.Count(c, "🚨 Autopilot is stuck for 2h0m") != 1 {
		t.Fatalf("one escalation:\n%s", c)
	}
	if e.autopilot().Escalation == nil {
		t.Fatal("escalation recorded in status")
	}
}

// A run still stalled after its one restart is past the pilot's help with
// tries left, so it escalates; one restarted just now is not.
func TestEscalateAStalledRunItsRestartDidNotHelp(t *testing.T) {
	e := newEscalateEnv(t)
	e.a.ap.Items[0].Hold = &aiv1.ItemHold{Kind: aiv1.PauseStalled, Reason: "#1's run is stalled again"}
	meta.SetStatusCondition(&e.a.tasks[1].Status.Conditions, metav1.Condition{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue,
		Reason: aiv1.StallReasonSilent, Message: "no log line for 42m", LastTransitionTime: metav1.Time{Time: *e.now}})
	restarted := func(at time.Time) {
		e.a.pilotTask.Status.Pilot.Tries["1/stalled"] = aiv1.PilotTries{Count: 1,
			Actions: []aiv1.PilotTriedAction{{Tool: "restartRun", At: metav1.Time{Time: at}}}}
	}
	restarted(e.now.Add(2 * time.Hour))
	if n := e.tick(2 * time.Hour); n != 0 {
		t.Fatalf("the restart may still help: %d comments", n)
	}
	if n := e.tick(restartGrace); n != 1 {
		t.Fatalf("one escalation once the restart did not help: %d comments", n)
	}
	if n := e.tick(time.Hour); n != 1 {
		t.Fatalf("sent once: %d comments", n)
	}
}

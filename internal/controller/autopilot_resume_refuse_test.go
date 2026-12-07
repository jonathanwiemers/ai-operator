package controller

import (
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

const refusal = "⏸️ #1 stays held: no new push or instruction for #1 since it was held for input"

// holdForInput plays a run of iid that pushed sha and asked for input.
func (e *projectEnv) holdForInput(iid int64, sha string) string {
	e.t.Helper()
	name := e.finishRun(iid, sha, nil)
	e.gl.SetLabels(iid, "ai-generated", "agent::needs-input")
	return name
}

// heldForInput is a milestone at limit 2 with #1 held for input on sha-1.
func heldForInput(t *testing.T) (*projectEnv, string) {
	t.Helper()
	e := newParallelEnv(t, 2, false)
	e.reconcile()
	e.reconcile()
	name := e.holdForInput(1, "sha-1")
	e.reconcile()
	h := e.wantHeld("needs input holds #1", 1, aiv1.PauseNeedsInput)
	if h.InputHead != "sha-1" || h.InputRunRequest != e.tasks()[name].Spec.RunRequest || h.InputRunRequest == 0 {
		t.Fatalf("the hold records the head and run request: %+v", h)
	}
	return e, name
}

// resumeNotes posts each command on the tracking issue and syncs.
func (e *projectEnv) resumeNotes(cmds ...string) {
	e.t.Helper()
	for _, cmd := range cmds {
		e.gl.AddNote(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, cmd)
		e.reconcile()
	}
}

func TestAutopilotResumeRefusedOnAnUnchangedInputHold(t *testing.T) {
	e, _ := heldForInput(t)
	if h := e.heldOf(1); h.ResumeRefused == "" {
		t.Fatalf("the Desk is told why a resume is refused: %+v", h)
	}
	tracking := e.autopilot().TrackingIssueIID
	replies := len(commandReplies(e, tracking))
	for range 5 {
		e.resumeNotes("/agent resume #1", "/agent resume")
	}
	c := trackingComments(e)
	if strings.Count(c, refusal) != 1 || strings.Contains(c, "▶️") || strings.Count(c, "⏸️ #1 is held") != 1 || strings.Contains(c, "Autopilot paused") {
		t.Fatalf("one refusal, no resume or pause churn:\n%s", c)
	}
	for _, want := range []string{"(head sha-1)", "`/agent instruct <what to do>` on #1", "`/agent skip #1` here", "`agent::done`", "`/agent retry` on #1"} {
		if !strings.Contains(c, want) {
			t.Fatalf("the refusal misses %q:\n%s", want, c)
		}
	}
	if got := commandReplies(e, tracking); len(got) != replies {
		t.Fatalf("the refusal is not echoed per press: %q", got[replies:])
	}
	if h := e.heldOf(1); h == nil || h.Kind != aiv1.PauseNeedsInput || h.RefusedHead != "sha-1" {
		t.Fatalf("the hold stays: %+v", h)
	}
}

func TestAutopilotDeskResumeRefusedAnswersEveryPress(t *testing.T) {
	e, _ := heldForInput(t)
	st := e.tasks()[specTaskName]
	for id := int64(101); id <= 103; id++ {
		st.Spec.Source.ChatMessages = append(st.Spec.Source.ChatMessages,
			aiv1.ChatMessage{ID: id, Kind: "command", Text: `{"cmd":"resume","issue":1}`, Author: "ada@x", AuthorName: "Ada"})
	}
	if err := e.c.Update(e.ctx, &st); err != nil {
		t.Fatal(err)
	}
	e.reconcile()
	answers := e.tasks()[specTaskName].Spec.Source.ChatAnswers
	if len(answers) != 3 || slices.ContainsFunc(answers, func(a aiv1.ChatReply) bool { return !strings.HasPrefix(a.Text, "#1 stays held: ") }) {
		t.Fatalf("every press gets the refusal: %+v", answers)
	}
	if c := trackingComments(e); strings.Count(c, refusal) != 1 || e.heldOf(1) == nil {
		t.Fatalf("one refusal on the tracking issue, the hold stays:\n%s", c)
	}
}

func TestAutopilotResumeLiftsAnInputHoldAfterNewInput(t *testing.T) {
	for _, tc := range []struct {
		what   string
		change func(e *projectEnv, name string)
	}{
		{"an instruction", func(e *projectEnv, name string) {
			task := e.tasks()[name]
			task.Spec.RunRequest++
			if err := e.c.Update(e.ctx, &task); err != nil {
				t.Fatal(err)
			}
			e.gl.SetLabels(1, "ai-generated", "agent::working")
		}},
		{"a new push", func(e *projectEnv, name string) {
			e.patchStatus(name, func(s *aiv1.AgentTaskStatus) { s.Run.PushedSHA = "sha-1b" })
		}},
	} {
		t.Run(tc.what, func(t *testing.T) {
			e, name := heldForInput(t)
			tc.change(e, name)
			e.reconcile()
			if h := e.heldOf(1); h == nil || h.ResumeRefused != "" {
				t.Fatalf("still held, a resume is no longer refused: %+v", h)
			}
			e.resumeNotes("/agent resume #1")
			// The issue still has the needs-input label after a push: the
			// gate holds it again, with the new head as its snapshot.
			if c := trackingComments(e); strings.Count(c, "▶️ #1 goes on: resumed (ended by @") != 1 || strings.Contains(c, refusal) {
				t.Fatalf("%s: resume lifts the hold, no refusal:\n%s", tc.what, c)
			}
			if h := e.heldOf(1); h != nil && h.InputHead != "sha-1b" {
				t.Fatalf("%s: a new hold snapshots the new head: %+v", tc.what, h)
			}
		})
	}
}

// A later run that asks for input again on the same head confirms the hold:
// a resume is refused again, but the head's refusal is not posted twice.
func TestAutopilotResumeRefusedAfterALaterRunAsksAgain(t *testing.T) {
	e, name := heldForInput(t)
	e.resumeNotes("/agent resume #1")
	task := e.tasks()[name]
	task.Spec.RunRequest++
	if err := e.c.Update(e.ctx, &task); err != nil {
		t.Fatal(err)
	}
	e.reconcile()
	e.holdForInput(1, "sha-1")
	e.reconcile()
	if h := e.heldOf(1); h == nil || h.InputRunRequest != task.Spec.RunRequest || h.ResumeRefused == "" {
		t.Fatalf("the later run's request is the new snapshot: %+v", h)
	}
	e.resumeNotes("/agent resume #1")
	if c := trackingComments(e); strings.Count(c, refusal) != 1 || strings.Contains(c, "▶️") {
		t.Fatalf("still one refusal for sha-1, the hold stays:\n%s", c)
	}

	// A run that pushes a new head and asks again: one refusal for it.
	task = e.tasks()[name]
	task.Spec.RunRequest++
	if err := e.c.Update(e.ctx, &task); err != nil {
		t.Fatal(err)
	}
	e.reconcile()
	e.holdForInput(1, "sha-1c")
	e.reconcile()
	e.resumeNotes("/agent resume #1", "/agent resume #1")
	if c := trackingComments(e); strings.Count(c, refusal) != 2 || strings.Count(c, "(head sha-1c)") != 1 {
		t.Fatalf("one refusal per head:\n%s", c)
	}
}

func TestAutopilotResumeLiftsOtherHoldsNotTheRefusedOne(t *testing.T) {
	e, _ := heldForInput(t)
	e.holdItems(2)
	e.resumeNotes("/agent pause", "/agent resume")
	ap := e.autopilot()
	c := trackingComments(e)
	if ap.Phase != aiv1.AutopilotRunning || e.heldOf(2) != nil || e.heldOf(1) == nil || strings.Count(c, refusal) != 1 ||
		!strings.Contains(c, "▶️ Autopilot continues: resumed; #2 goes on (ended by @") {
		t.Fatalf("the pause and #2's hold end, #1 stays held: %+v\n%s", ap, c)
	}
}

func TestAutopilotResumeKeepsAStuckPauseOverRefusedHolds(t *testing.T) {
	e := newParallelEnv(t, 2, true) // #4 waits for #1 and #2
	e.reconcile()
	e.reconcile()
	e.holdForInput(1, "sha-1")
	e.holdForInput(2, "sha-2")
	e.reconcile()
	e.reconcile()
	if ap := e.autopilot(); ap.Phase != aiv1.AutopilotPaused || ap.PauseKind != aiv1.PauseStuck {
		t.Fatalf("every running issue is held: stuck: %+v", ap)
	}
	before := trackingComments(e)
	for range 3 {
		e.resumeNotes("/agent resume")
	}
	e.reconcile()
	ap := e.autopilot()
	c := strings.TrimPrefix(trackingComments(e), before)
	if ap.Phase != aiv1.AutopilotPaused || ap.PauseKind != aiv1.PauseStuck || strings.Count(c, "stays held") != 2 ||
		strings.Contains(c, "▶️") || strings.Contains(c, "Autopilot paused") {
		t.Fatalf("the stuck pause stays, one refusal per issue, no churn: %+v\n%s", ap, c)
	}
}

// At a limit of 1 needs input pauses the milestone over the issue; a resume
// of it is refused the same way.
func TestAutopilotResumeRefusedOverANeedsInputPause(t *testing.T) {
	e := newParallelEnv(t, 1, false)
	e.reconcile()
	e.reconcile()
	name := e.holdForInput(1, "sha-1")
	e.reconcile()
	ap := e.autopilot()
	if ap.Phase != aiv1.AutopilotPaused || ap.PauseKind != aiv1.PauseNeedsInput || ap.PauseInputHead != "sha-1" || ap.ResumeRefused == "" {
		t.Fatalf("paused for input over #1 with its snapshot: %+v", ap)
	}
	e.resumeNotes("/agent resume", "/agent resume #1", "/agent resume")
	ap = e.autopilot()
	c := trackingComments(e)
	if ap.Phase != aiv1.AutopilotPaused || strings.Count(c, refusal) != 1 || strings.Contains(c, "▶️") || ap.PauseRefusedHead != "sha-1" {
		t.Fatalf("the pause stays, one refusal: %+v\n%s", ap, c)
	}

	task := e.tasks()[name]
	task.Spec.RunRequest++
	if err := e.c.Update(e.ctx, &task); err != nil {
		t.Fatal(err)
	}
	e.gl.SetLabels(1, "ai-generated", "agent::working")
	e.reconcile()
	e.resumeNotes("/agent resume")
	if ap := e.autopilot(); ap.Phase != aiv1.AutopilotRunning || ap.ResumeRefused != "" || ap.PauseInputHead != "" ||
		!strings.Contains(trackingComments(e), "▶️ Autopilot continues: resumed (ended by @") {
		t.Fatalf("after an instruction resume lifts the pause: %+v\n%s", ap, trackingComments(e))
	}
}

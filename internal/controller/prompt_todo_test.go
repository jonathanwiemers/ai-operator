package controller

import (
	"fmt"
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// toDoEnv is a managed milestone that is paused for the red CI of #1, with a question
// about it that alice answered with the fix by hand. task is that of #1.
func toDoEnv(t *testing.T) (e *projectEnv, task string) {
	t.Helper()
	e = newAnswerEnv(t)
	task = e.redRun(1, "sha1")
	e.reconcile()
	st := e.task(specTaskName)
	e.addPrompt(st, st, aiv1.Prompt{Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 1, Key: "event/stuck/1/sha1@1"}, Question: "What now?",
		Options: []aiv1.PromptOption{
			{ID: "A", Label: "Raise the limit", Steps: "Set `memory: 2Gi`.", Recommended: true},
			{ID: "B", Label: "Do nothing"}}})
	if r := e.deskCommand(301, "alice@example.com", answerBody("Q1", "A")); !strings.Contains(r, "Nothing runs: you do it by hand") {
		t.Fatalf("the answer: %q", r)
	}
	if e.prompt(specTaskName, "Q1").ToDo() == nil {
		t.Fatal("the fix by hand is a to-do")
	}
	return e, task
}

// pilotEventsOf are the pilot's events about issue iid that say text.
func (e *projectEnv) pilotEventsOf(iid int64, text string) []aiv1.PilotEvent {
	var out []aiv1.PilotEvent
	for _, ev := range e.pilot().Spec.Source.PilotEvents {
		if ev.IssueIID == iid && strings.Contains(ev.Text, text) {
			out = append(out, ev)
		}
	}
	return out
}

func toDoBody(cmd, prompt string) string { return fmt.Sprintf(`{"cmd":%q,"prompt":%q}`, cmd, prompt) }

func TestFixByHandIsAToDoUntilTheOwnerSaysItIsDone(t *testing.T) {
	e, _ := toDoEnv(t)
	e.wantHandOver("the owner does it", specTaskName, 1, aiv1.HandOverToDo)
	e.later(5 * time.Hour)
	e.wantHandOver("nobody is asked again", specTaskName, 1, aiv1.HandOverToDo)
	if got := e.pilotEventsOf(1, "nothing changed"); len(got) != 0 {
		t.Fatalf("the unchanged pause wakes nobody meanwhile: %+v", got)
	}
	for _, c := range botComments(e, e.autopilot().TrackingIssueIID) {
		if strings.Contains(c, "ai-operator:handover=1/") {
			t.Fatalf("no comment asks about a to-do: %s", c)
		}
	}
	if r := e.deskCommand(302, "mallory@x", toDoBody("done", "Q1")); r != "Only the milestone's owners can answer prompts." {
		t.Fatalf("a non-owner: %q", r)
	}

	if r := e.deskCommand(303, "alice@example.com", toDoBody("done", "Q1")); r != "Q1: done by hand. If the problem is still there, the pilot looks at it again now." {
		t.Fatalf("done: %q", r)
	}
	p := e.prompt(specTaskName, "Q1")
	if d := p.Answer.StepsDone; p.ToDo() != nil || d == nil || d.By != "alice" {
		t.Fatalf("the to-do is over: %+v", p.Answer)
	}
	e.wantHandOver("the pilot has it again", specTaskName, 1, "")
	if got := e.pilotEventsOf(1, "did this by hand"); len(got) != 1 || !strings.Contains(got[0].Text, "memory: 2Gi") {
		t.Fatalf("the pilot looks again and knows what was done: %+v", e.pilot().Spec.Source.PilotEvents)
	}
	if r := e.deskCommand(304, "alice@example.com", toDoBody("done", "Q1")); r != "Q1 has nothing left to do by hand." {
		t.Fatalf("done twice: %q", r)
	}
	if r := e.deskCommand(305, "alice@example.com", toDoBody("reopen", "Q1")); r != "Q1 has nothing left to do by hand." {
		t.Fatalf("reopen after done: %q", r)
	}
}

func TestFixByHandGivenUpAsksAgain(t *testing.T) {
	e, _ := toDoEnv(t)
	posted := e.prompt(specTaskName, "Q1").PostedAt
	e.later(time.Hour)
	if r := e.deskCommand(302, "alice@example.com", toDoBody("reopen", "Q1")); r != "Q1 is open again: choose another answer." {
		t.Fatalf("reopen: %q", r)
	}
	p := e.prompt(specTaskName, "Q1")
	if p.State != aiv1.PromptOpen || p.Answer != nil || p.ClosedAt != nil || p.ClosedReason != "" || !p.PostedAt.After(posted.Time) {
		t.Fatalf("open as if it were new: %+v", p)
	}
	e.wantHandOver("its question waits for an owner", specTaskName, 1, aiv1.HandOverOwnersChoice)
	e.later(5 * time.Hour)
	if p := e.prompt(specTaskName, "Q1"); p.AnswerAt != nil || p.State != aiv1.PromptOpen {
		t.Fatalf("the operator never answers it: %+v", p)
	}
	if r := e.deskCommand(303, "alice@example.com", answerBody("Q1", "B")); r != "Q1 answered: Do nothing." {
		t.Fatalf("another answer: %q", r)
	}
	replies := 0
	for _, c := range botComments(e, 1) {
		if strings.HasPrefix(c, "✅ **Q1** answered by `@alice`") {
			replies++
		}
	}
	if replies != 2 {
		t.Fatalf("each answer has its reply on GitLab, got %d: %q", replies, botComments(e, 1))
	}
}

func TestToDoEndsWithItsProblem(t *testing.T) {
	e, task := toDoEnv(t)
	e.reconcile()
	if e.prompt(specTaskName, "Q1").ToDo() == nil {
		t.Fatal("the pause is still there, and so is the to-do")
	}
	e.patchStatus(task, func(s *aiv1.AgentTaskStatus) { s.CI.State = aiv1.CIStateSuccess })
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) { s.Autopilot.Phase = aiv1.AutopilotRunning })
	e.reconcile()
	p := e.prompt(specTaskName, "Q1")
	if d := p.Answer.StepsDone; p.State != aiv1.PromptAnswered || d == nil || d.By != "" {
		t.Fatalf("nothing is left to do: %+v", p.Answer)
	}
}

func TestToDoEndsWithANewerQuestion(t *testing.T) {
	e, _ := toDoEnv(t)
	st := e.task(specTaskName)
	next := stuckPrompt()
	next.Source.IssueIID = 1
	e.addPrompt(st, st, next)
	if p := e.prompt(specTaskName, "Q1"); p.ToDo() != nil || p.Answer.StepsDone.By != "" {
		t.Fatalf("one question per problem: %+v", p.Answer)
	}
}

func TestBoundPromptsKeepsToDos(t *testing.T) {
	var list []aiv1.Prompt
	for i := range aiv1.MaxPrompts + 1 {
		p := stuckPrompt()
		p.ID, p.State = fmt.Sprintf("Q%d", i+1), aiv1.PromptAnswered
		p.Options = []aiv1.PromptOption{{ID: "A", Label: "By hand", Steps: "Do it."}, {ID: "B", Label: "Do nothing"}}
		p.Answer = &aiv1.PromptAnswer{OptionID: map[bool]string{true: "A", false: "B"}[i == 0]}
		list = append(list, p)
	}
	kept, _ := boundPrompts(list, *before(0))
	if len(kept) != aiv1.MaxPrompts || kept[0].ID != "Q1" || kept[1].ID != "Q3" {
		t.Fatalf("the to-do stays, the oldest other goes: %s, %s of %d", kept[0].ID, kept[1].ID, len(kept))
	}
}

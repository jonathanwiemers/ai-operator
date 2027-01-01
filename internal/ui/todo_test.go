package ui

import (
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// byHand is a question about #12 that ada answered an hour ago with its fix by
// hand.
func byHand(kind aiv1.PromptKind, iid int64) aiv1.Prompt {
	return aiv1.Prompt{ID: "Q7", Source: aiv1.PromptSource{Kind: kind, IssueIID: iid, Key: "event/x"}, Question: "What now?", State: aiv1.PromptAnswered,
		PostedAt: ptrAgo(2 * time.Hour), ClosedAt: ptrAgo(time.Hour), ClosedReason: aiv1.ClosedAnswered, ClosedBy: aiv1.ResolvedByOwner,
		Options: []aiv1.PromptOption{{ID: "A", Label: "Raise the limit", Steps: "Set `memory: 2Gi`."}, {ID: "B", Label: "Do nothing"}},
		Answer:  &aiv1.PromptAnswer{OptionID: "A", By: "ada", At: ago(time.Hour), Via: "desk"}}
}

// A fix by hand stays in the Inbox as a to-do that notifies nobody.
func TestToDoStaysInTheInbox(t *testing.T) {
	tasks := heldQueue(func(e *aiv1.ProblemStatus) {
		e.HandedOverAt, e.HandedOverFor = ptrAgo(50*time.Minute), aiv1.HandOverToDo
	})
	tasks[0].Status.Prompts = []aiv1.Prompt{byHand(aiv1.PromptAssessment, 12)}
	s := desk(t, tasks...)
	if len(s.inbox.Items) != 1 || s.needsYou != 1 || len(s.inbox.Handling) != 0 {
		t.Fatalf("one item: %+v, handling %+v, needsYou %d", s.inbox.Items, s.inbox.Handling, s.needsYou)
	}
	if it := s.inbox.Items[0]; it.Kind != "problem" || it.IssueIID != 12 || it.ToDo != "Raise the limit" || it.Notify != "" || len(s.candidates) != 0 {
		t.Fatalf("a quiet to-do: %+v, candidates %+v", it, s.candidates)
	}
	prompts := func(s deskState) []HandledItem {
		return slices.DeleteFunc(s.inbox.Handled, func(h HandledItem) bool { return h.Kind != "prompt" })
	}
	if len(prompts(s)) != 0 {
		t.Fatalf("it is not handled yet: %+v", s.inbox.Handled)
	}

	// A newer cause asks again, like any problem.
	tasks[0].Status.Problems[0].HandedOverFor = aiv1.HandOverPilotUnavailable
	if it := desk(t, tasks...).asked(t); it.ToDo != "" {
		t.Fatalf("more than a to-do: %+v", it)
	}

	tasks[0].Status.Problems[0].HandedOverAt, tasks[0].Status.Problems[0].HandedOverFor = nil, ""
	tasks[0].Status.Prompts[0].Answer.StepsDone = &aiv1.PromptStepsDone{By: "ada", At: ago(time.Minute)}
	s = desk(t, tasks...)
	s.quiet(t, 1)
	if h := prompts(s); len(h) != 1 || h[0].PromptID != "Q7" || h[0].At.Before(time.Now().Add(-2*time.Minute)) {
		t.Fatalf("handled once it is done: %+v", s.inbox.Handled)
	}
}

// A to-do that is about no problem, a flaky job, is an item of its own.
func TestToDoWithoutAProblem(t *testing.T) {
	tasks := heldQueue(nil)
	tasks[0].Status.Prompts = []aiv1.Prompt{byHand(aiv1.PromptMainHealth, 40)}
	s := desk(t, tasks...)
	if len(s.inbox.Items) != 1 || s.inbox.Items[0].Kind != "prompt" || s.inbox.Items[0].PromptID != "Q7" || s.inbox.Items[0].ToDo != "Raise the limit" || len(s.candidates) != 0 {
		t.Fatalf("items %+v, candidates %+v", s.inbox.Items, s.candidates)
	}
}

func TestToDoView(t *testing.T) {
	holder := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{OwnerSubjects: []string{"ada"}}}
	for range maxClosedPrompts + 1 {
		p := byHand(aiv1.PromptAssessment, 12)
		p.Answer.OptionID = "B"
		holder.Status.Prompts = append(holder.Status.Prompts, p)
	}
	holder.Status.Prompts[0] = byHand(aiv1.PromptAssessment, 12)
	views := promptViews(holder, "pilot", "ada", true)
	if n := len(views); n != maxClosedPrompts+1 || !views[n-1].ToDo || !views[n-1].CanAnswer || views[0].ToDo || views[0].CanAnswer {
		t.Fatalf("the oldest is a to-do and stays, with its buttons: %+v", views)
	}
	if v := promptViews(holder, "pilot", "bob", true); v[len(v)-1].CanAnswer {
		t.Fatal("only an owner ends it")
	}
	holder.Status.Prompts[0].Answer.StepsDone = &aiv1.PromptStepsDone{By: "ada", At: metav1.Now()}
	v := promptView(holder.Status.Prompts[0], true, PromptTarget{})
	if v.ToDo || v.CanAnswer || v.Answer.StepsDone == nil || v.Answer.StepsDoneBy != "ada" {
		t.Fatalf("done: %+v", v)
	}
}

// The thread and the queue show the to-do where the question was.
func TestToDoIsTheThreadsPrompt(t *testing.T) {
	tasks := heldQueue(func(e *aiv1.ProblemStatus) {
		e.HandedOverAt, e.HandedOverFor = ptrAgo(50*time.Minute), aiv1.HandOverToDo
	})
	q := &tasks[0]
	q.Status.Prompts = []aiv1.Prompt{byHand(aiv1.PromptAssessment, 12)}
	s := &Server{}
	th := ProblemThread{Problem: ProblemView{IssueIID: 12, State: "open"}, Prompts: []PromptView{}}
	s.threadOfCRD(&th, &aiv1.AgentProject{}, q, tasks, "ada")
	if th.Prompt == nil || !th.Prompt.ToDo || len(th.Prompts) != 0 {
		t.Fatalf("thread: %+v %+v", th.Prompt, th.Prompts)
	}
	now := time.Now()
	state := looseStateOf(q, tasks, now)
	ps := looseProblems(&aiv1.AgentProject{}, q, nil, tasks, state, now)
	if len(ps) != 1 || ps[0].Section != LooseSectionNeedsYou || len(ps[0].Prompts) != 1 || problemStatus(q, nil, 12) != ProblemWaiting {
		t.Fatalf("queue: %+v", ps)
	}
}

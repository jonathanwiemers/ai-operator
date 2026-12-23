package controller

import (
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// lessonsTask is a pending Lessons task far over maxRunsPerTask.
func lessonsTask() *aiv1.AgentTask {
	t := newImplTask("shop-lessons", 100)
	t.Spec.Type, t.Spec.Issue = aiv1.TaskTypeLessons, nil
	t.Status.Run.RunCount = 99
	t.Status.Run.ObservedRunRequest = 99
	t.Status.Run.ActiveRunRequest = 99
	return t
}

func TestLessonsTaskIgnoresTheRunLimit(t *testing.T) {
	task := lessonsTask()
	if !wantsSlot(task, t0, aiv1.DefaultMaxRunsPerTask) {
		t.Error("a queued Lessons task over maxRunsPerTask wants its slot")
	}
	e := newTaskEnv(t, task)
	e.reconcile("shop-lessons")
	if got := e.task("shop-lessons").Status; got.Phase != aiv1.TaskPhaseRunning || !e.hasPod("shop-lessons") {
		t.Fatalf("phase %s: %s", got.Phase, got.Message)
	}
}

func TestLessonsTaskWaitsForTheUsageCap(t *testing.T) {
	e := newTaskEnv(t, lessonsTask())
	e.setUsageCap(fiveHourCap())
	e.reconcile("shop-lessons")
	if got := e.task("shop-lessons").Status; got.Phase != aiv1.TaskPhaseWaiting || e.hasPod("shop-lessons") {
		t.Fatalf("phase %s: %s", got.Phase, got.Message)
	}
}

func TestLessonsTaskGetsNoPodForChat(t *testing.T) {
	task := queuedChat("shop-lessons", 0, 0, "")
	task.Spec.Type, task.Spec.Issue = aiv1.TaskTypeLessons, nil
	if !task.HasChatTurns() {
		t.Fatal("the task needs an unanswered chat turn")
	}
	e := newTaskEnv(t, task)
	e.reconcile("shop-lessons")
	if e.hasPod("shop-lessons") {
		t.Fatal("a chat message must not start a pod")
	}
}

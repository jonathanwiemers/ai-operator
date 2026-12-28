package problem

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestIdleClock(t *testing.T) {
	noon := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *metav1.Time { return &metav1.Time{Time: noon.Add(d)} }
	spec := aiv1.AgentProjectSpec{}
	spec.Lifecycle.InfraRetryAfter.Duration = 30 * time.Minute

	deferred := func(pending bool) *aiv1.AgentTask {
		task := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{RunRequest: 2}, Status: aiv1.AgentTaskStatus{
			Run: aiv1.RunStatus{ObservedRunRequest: 2, DeferredUntil: at(5 * time.Hour)}}}
		if pending {
			task.Status.Run.ObservedRunRequest = 1
		}
		return task
	}
	failed := func(change func(*aiv1.AgentTask)) *aiv1.AgentTask {
		task := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, RunRequest: 2}, Status: aiv1.AgentTaskStatus{
			Run: aiv1.RunStatus{ObservedRunRequest: 2, LastResult: aiv1.RunResultFailed, BlockReason: aiv1.BlockInfra, LastActivityTime: at(time.Hour)}}}
		if change != nil {
			change(task)
		}
		return task
	}
	for name, tc := range map[string]struct {
		task *aiv1.AgentTask
		want time.Time
	}{
		"no task":                       {nil, time.Time{}},
		"nothing to wait for":           {&aiv1.AgentTask{}, time.Time{}},
		"deferred by a limit":           {deferred(true), noon.Add(5 * time.Hour)},
		"a limit of a run that is over": {deferred(false), time.Time{}},
		"failed for an outside reason":  {failed(nil), noon.Add(90 * time.Minute)},
		"retried already":               {failed(func(t *aiv1.AgentTask) { t.Spec.Source.InfraRetry = 2 }), time.Time{}},
		"failed for another reason":     {failed(func(t *aiv1.AgentTask) { t.Status.Run.BlockReason = "" }), time.Time{}},
		"without a time":                {failed(func(t *aiv1.AgentTask) { t.Status.Run.LastActivityTime = nil }), time.Time{}},
		"the pilot is not retried":      {failed(func(t *aiv1.AgentTask) { t.Spec.Type = aiv1.TaskTypeCoordinate }), time.Time{}},
	} {
		if got := WaitEnd(spec, tc.task); !got.Equal(tc.want) {
			t.Errorf("WaitEnd, %s: %v, want %v", name, got, tc.want)
		}
	}

	for name, tc := range map[string]struct {
		acted   *metav1.Time
		waiting []*aiv1.AgentTask
		want    time.Duration
	}{
		"the last progress":            {nil, nil, 0},
		"an owner acted later":         {at(time.Hour), nil, time.Hour},
		"an owner acted before":        {at(-time.Hour), nil, 0},
		"no wait of its tasks":         {nil, []*aiv1.AgentTask{nil, {}}, 0},
		"the end of a wait":            {at(time.Hour), []*aiv1.AgentTask{nil, deferred(true)}, 5 * time.Hour},
		"the latest of several waits":  {nil, []*aiv1.AgentTask{deferred(true), failed(nil)}, 5 * time.Hour},
		"an owner acted after a retry": {at(2 * time.Hour), []*aiv1.AgentTask{failed(nil)}, 2 * time.Hour},
	} {
		e := aiv1.ProblemStatus{LastProgressAt: *at(0), OwnerActedAt: tc.acted}
		if got := IdleSince(spec, e, tc.waiting); !got.Equal(noon.Add(tc.want)) {
			t.Errorf("IdleSince, %s: %v, want %v", name, got, noon.Add(tc.want))
		}
	}
}

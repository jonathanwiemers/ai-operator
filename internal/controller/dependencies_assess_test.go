package controller

import (
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// depState is the state of entry mr and the task's run request.
func (e *projectEnv) depState(mr int64) (aiv1.DependencyState, int64) {
	e.t.Helper()
	for _, en := range e.deps().Entries {
		if en.MR == mr {
			return en.State, e.tasks()[depsTaskName].Spec.RunRequest
		}
	}
	e.t.Fatalf("no entry !%d", mr)
	return "", 0
}

// endAssessRun ends the Dependencies task's runs as the runner does, after
// mutate changed the entries and the run status.
func (e *projectEnv) endAssessRun(mutate func(*aiv1.AgentTaskStatus)) {
	e.t.Helper()
	req := e.tasks()[depsTaskName].Spec.RunRequest
	e.patchStatus(depsTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Run.ActiveRunRequest, s.Run.ObservedRunRequest = req, req
		mutate(s)
	})
}

func TestDependenciesAssessFinishedPipeline(t *testing.T) {
	e := newDepsEnv(t, nil)
	mr := e.addMR(1, "renovate/x", "renovate-bot", "a1", false)
	mr.HeadPipeline = &gitlab.Pipeline{ID: 5, SHA: "a1", Status: "success"}
	e.reconcile()
	if st, req := e.depState(1); st != aiv1.DependencyAssessing || req != 1 {
		t.Fatalf("a finished pipeline is assessed: %s, runRequest %d", st, req)
	}
}

func TestDependenciesAssessRunningPipelineWaits(t *testing.T) {
	e := newDepsEnv(t, nil)
	mr := e.addMR(1, "renovate/x", "renovate-bot", "a1", false)
	mr.HeadPipeline = &gitlab.Pipeline{ID: 5, SHA: "a1", Status: "running"}
	e.reconcile()
	e.gl.Clock = e.gl.Clock.Add(10 * time.Minute)
	e.reconcile()
	if st, req := e.depState(1); st != aiv1.DependencyPending || req != 0 {
		t.Fatalf("a running pipeline at 10 min waits: %s, runRequest %d", st, req)
	}
	e.gl.Clock = e.gl.Clock.Add(21 * time.Minute)
	e.reconcile()
	if st, req := e.depState(1); st != aiv1.DependencyAssessing || req != 1 {
		t.Fatalf("at 31 min it is assessed: %s, runRequest %d", st, req)
	}
}

func TestDependenciesAssessRefreshesThePipeline(t *testing.T) {
	e := newDepsEnv(t, nil)
	mr := e.addMR(1, "renovate/x", "renovate-bot", "a1", false)
	mr.HeadPipeline = &gitlab.Pipeline{ID: 5, SHA: "a1", Status: "running"}
	e.reconcile()
	// No new listing: the sync reads the merge request again.
	mr.HeadPipeline = &gitlab.Pipeline{ID: 5, SHA: "a1", Status: "failed"}
	e.gl.Clock = e.gl.Clock.Add(2 * time.Minute)
	e.reconcile()
	if st, req := e.depState(1); st != aiv1.DependencyAssessing || req != 1 {
		t.Fatalf("a pipeline that finished since is assessed: %s, runRequest %d", st, req)
	}
	if got := e.deps().Entries[0].PipelineStatus; got != "failed" {
		t.Fatalf("pipelineStatus = %q", got)
	}
}

func TestDependenciesAssessOneAtATime(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.addMR(1, "renovate/x", "renovate-bot", "a1", false)
	e.addMR(2, "renovate/y", "renovate-bot", "b1", false)
	e.reconcile()
	e.reconcile()
	assessing := 0
	for _, en := range e.deps().Entries {
		if en.State == aiv1.DependencyAssessing {
			assessing++
		}
	}
	if req := e.tasks()[depsTaskName].Spec.RunRequest; assessing != 1 || req != 1 {
		t.Fatalf("one assessment at a time: %d assessing, runRequest %d", assessing, req)
	}

	// The run wrote its entry: the next one starts.
	e.endAssessRun(func(s *aiv1.AgentTaskStatus) {
		for i := range s.Dependencies.Entries {
			if en := &s.Dependencies.Entries[i]; en.State == aiv1.DependencyAssessing {
				en.State, en.AssessedSHA, en.Verdict = aiv1.DependencyAssessed, en.HeadSHA, aiv1.VerdictHarmless
			}
		}
	})
	e.reconcile()
	for _, en := range e.deps().Entries {
		if en.State == aiv1.DependencyPending {
			t.Fatalf("the second entry waits no longer: %+v", e.deps().Entries)
		}
	}
	if req := e.tasks()[depsTaskName].Spec.RunRequest; req != 2 {
		t.Fatalf("runRequest = %d, want 2", req)
	}
}

func TestDependenciesAssessCrashedRunEndsNotAssessed(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.addMR(1, "renovate/x", "renovate-bot", "a1", false)
	e.reconcile()
	e.endAssessRun(func(s *aiv1.AgentTaskStatus) {
		s.Run.LastResult, s.Run.Summary, s.Run.BlockReason = aiv1.RunResultFailed, "the agent pod\nwas lost", aiv1.BlockInfra
	})
	e.reconcile()
	got := e.deps().Entries[0]
	if got.State != aiv1.DependencyNotAssessed || !strings.Contains(got.Reason, "the agent pod was lost") || !strings.Contains(got.Reason, "infra") {
		t.Fatalf("a crashed run ends notAssessed with a reason: %+v", got)
	}
	if req := e.tasks()[depsTaskName].Spec.RunRequest; req != 1 {
		t.Fatalf("no new run for it: runRequest %d", req)
	}
}

func TestDependenciesWork(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	seen := metav1.NewTime(now.Add(-10 * time.Minute))
	task := func(run aiv1.RunStatus, req int64, entries ...aiv1.DependencyEntry) *aiv1.AgentTask {
		t := &aiv1.AgentTask{}
		t.Spec.RunRequest, t.Status.Run = req, run
		t.Status.Dependencies = &aiv1.DependenciesStatus{Entries: entries}
		return t
	}
	running := aiv1.DependencyEntry{MR: 1, State: aiv1.DependencyPending, PipelineStatus: "running", HeadSeenAt: &seen}
	done := aiv1.DependencyEntry{MR: 2, State: aiv1.DependencyPending, PipelineStatus: "manual", HeadSeenAt: &seen}
	assessing := aiv1.DependencyEntry{MR: 3, State: aiv1.DependencyAssessing}
	unposted := aiv1.DependencyEntry{MR: 4, State: aiv1.DependencyAssessed, HeadSHA: "a", AssessedSHA: "a"}
	for _, tc := range []struct {
		name string
		task *aiv1.AgentTask
		want bool
	}{
		{"nothing", &aiv1.AgentTask{}, false},
		{"running pipeline under 30 min", task(aiv1.RunStatus{}, 0, running), false},
		{"finished pipeline", task(aiv1.RunStatus{}, 0, running, done), true},
		{"due while one is assessing", task(aiv1.RunStatus{}, 1, assessing, done), false},
		{"assessing, the run ended", task(aiv1.RunStatus{ObservedRunRequest: 1}, 1, assessing), true},
		{"a note to post", task(aiv1.RunStatus{}, 1, assessing, unposted), true},
	} {
		if got := dependenciesWork(tc.task, now); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

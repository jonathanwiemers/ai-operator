package controller

import (
	"slices"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	clocktesting "k8s.io/utils/clock/testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/webhook"
)

const human = 5 // a GitLab user other than the bot (gitlabfake's is 999)

// withReady gives the reconciler a delivery store and the fake GitLab a
// pipeline list that shows the merge request pipelines it starts.
func (e *projectEnv) withReady() {
	e.r.Deliveries = webhook.NewDeliveries(clocktesting.NewFakeClock(e.gl.Clock))
	e.gl.ListMRPipelines = true
}

// readyMR adds an open, ready merge request with head sha, as a human just
// marked it ready, and records the webhook's report of it.
func (e *projectEnv) readyMR(sha string, by int64) int64 {
	e.t.Helper()
	mr, err := e.gl.CreateMergeRequest(e.ctx, "g/p", gitlab.CreateMergeRequestOptions{SourceBranch: "feature-" + sha, TargetBranch: "main", Title: "Feature"})
	if err != nil {
		e.t.Fatal(err)
	}
	e.gl.MRs[mr.IID].SHA = sha
	e.r.Deliveries.RecordReady(shop, webhook.ReadyMR{IID: mr.IID, UserID: by})
	return mr.IID
}

func TestMarkedReadyStartsOnePipeline(t *testing.T) {
	e := newProjectEnv(t)
	e.withReady()
	e.reconcile() // the bot's user ID is known from the first poll
	before := testutil.ToFloat64(readyPipelines.WithLabelValues(ns, "shop", "started"))
	iid := e.readyMR("sha-1", human)
	e.reconcile()
	if !slices.Equal(e.gl.MRPipelines, []int64{iid}) {
		t.Fatalf("a merge request a human marked ready must get a pipeline: %v", e.gl.MRPipelines)
	}
	if got := testutil.ToFloat64(readyPipelines.WithLabelValues(ns, "shop", "started")) - before; got != 1 {
		t.Errorf("started metric rose by %v, want 1", got)
	}
	e.reconcile()
	// Marked draft and ready again: the head has its pipeline.
	e.r.Deliveries.RecordReady(shop, webhook.ReadyMR{IID: iid, UserID: human})
	e.reconcile()
	if !slices.Equal(e.gl.MRPipelines, []int64{iid}) {
		t.Fatalf("one pipeline per head: %v", e.gl.MRPipelines)
	}
}

func TestMarkedReadyStartsNoPipeline(t *testing.T) {
	cases := []struct {
		name  string
		setup func(e *projectEnv, iid int64)
		by    int64
	}{
		{"head has a pipeline", func(e *projectEnv, _ int64) { e.gl.AddPipeline("sha-1", "feature-sha-1", "running") }, human},
		{"bot marked it ready", nil, 999},
		{"draft again", func(e *projectEnv, iid int64) { e.gl.MRs[iid].Draft = true }, human},
		{"closed", func(e *projectEnv, iid int64) { e.gl.MRs[iid].State = "closed" }, human},
		{"switched off", func(e *projectEnv, _ int64) {
			e.setCI(func(c *aiv1.CISpec) { f := false; c.PipelineOnReady = &f })
		}, human},
		{"CI disabled", func(e *projectEnv, _ int64) { e.setCI(func(c *aiv1.CISpec) { c.Disabled = true }) }, human},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newProjectEnv(t)
			e.withReady()
			e.reconcile()
			iid := e.readyMR("sha-1", c.by)
			if c.setup != nil {
				c.setup(e, iid)
			}
			e.reconcile()
			if slices.Contains(e.gl.MRPipelines, iid) {
				t.Fatalf("no pipeline expected: %v", e.gl.MRPipelines)
			}
		})
	}
}

// A human marks a checkpoint ready: the run that continues it moves the head
// on, so the checkpoint is never checked by CI.
func TestMarkedReadyCheckpointStartsNoPipeline(t *testing.T) {
	e := newAutopilotEnv(t)
	e.withReady()
	e.reconcile()
	e.reconcile()
	e.finishRun(1, "sha-cp", func(r *aiv1.RunStatus) { r.Checkpoint = &aiv1.CheckpointStatus{SHA: "sha-cp"} })
	e.gl.MRs[1].Title, e.gl.MRs[1].Draft = "issue", false
	e.r.Deliveries.RecordReady(shop, webhook.ReadyMR{IID: 1, UserID: human})
	e.reconcile()
	if len(e.gl.MRPipelines) != 0 {
		t.Fatalf("a checkpoint head must not get a pipeline: %v", e.gl.MRPipelines)
	}
}

func TestMarkedReadyIgnoresASkippedPipeline(t *testing.T) {
	e := newProjectEnv(t)
	e.withReady()
	e.reconcile()
	e.gl.AddPipeline("sha-1", "feature-sha-1", "skipped") // a push with ci.skip
	iid := e.readyMR("sha-1", human)
	e.reconcile()
	if !slices.Equal(e.gl.MRPipelines, []int64{iid}) {
		t.Fatalf("a skipped pipeline does not count: %v", e.gl.MRPipelines)
	}
}

// A human marks an agent's draft ready while CI found no pipeline for it:
// the ready step and the autopilot gate start one pipeline between them.
func TestMarkedReadyAndTheGateStartOnePipeline(t *testing.T) {
	e := newAutopilotEnv(t)
	e.withReady()
	e.reconcile()
	e.reconcile()
	name := e.finishRun(1, "sha-api", nil)
	e.patchStatus(name, func(s *aiv1.AgentTaskStatus) { s.CI = &aiv1.CIStatus{SHA: "sha-api", State: aiv1.CIStateNone} })
	e.gl.MRs[1].Title, e.gl.MRs[1].Draft, e.gl.MRs[1].DetailedMergeStatus = "issue", false, "mergeable"
	e.r.Deliveries.RecordReady(shop, webhook.ReadyMR{IID: 1, UserID: human})
	e.reconcile()
	if !slices.Equal(e.gl.MRPipelines, []int64{1}) || e.tasks()[name].Status.CI != nil || !e.gl.Issues[1].HasLabel("agent::working") {
		t.Fatalf("expected one pipeline, followed by the CI loop: pipelines %v, ci %+v, labels %v",
			e.gl.MRPipelines, e.tasks()[name].Status.CI, e.gl.Labels(1))
	}
}

func (e *projectEnv) setCI(f func(*aiv1.CISpec)) {
	e.t.Helper()
	var project aiv1.AgentProject
	if err := e.c.Get(e.ctx, shop, &project); err != nil {
		e.t.Fatal(err)
	}
	f(&project.Spec.CI)
	if err := e.c.Update(e.ctx, &project); err != nil {
		e.t.Fatal(err)
	}
}

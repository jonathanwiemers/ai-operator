package controller

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/metrics"

	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/webhook"
)

// readyPipelines counts the merge requests marked ready by result: started
// (a pipeline was started), exists (the head has one), bot (the operator
// marked it ready and starts CI itself), checkpoint, not_ready (closed or a
// draft again), off (ci.pipelineOnReady or ci.disabled),
// refused (GitLab refused a merge request pipeline) or failed.
var readyPipelines = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "ai_operator_ready_pipelines_total",
	Help: "Merge requests marked ready (draft to ready) by result: started, exists, bot, checkpoint, not_ready, off, refused, failed",
}, []string{"namespace", "project", "result"})

func init() {
	metrics.Registry.MustRegister(readyPipelines)
}

// readyPipelines starts a merge request pipeline for each merge request the
// webhook reported marked ready since the last sync, whose head has none:
// GitLab starts no pipeline when a draft is only marked ready, and projects
// may run none for drafts. It runs before the autopilot phase, in the same
// reconcile, so the gate's readyForCI sees the pipeline it started.
func (p *projectPoll) readyPipelines(ctx context.Context) {
	if p.r.Deliveries == nil {
		return
	}
	n := types.NamespacedName{Namespace: p.project.Namespace, Name: p.project.Name}
	ready := p.r.Deliveries.TakeReady(n)
	for _, m := range ready {
		readyPipelines.WithLabelValues(n.Namespace, n.Name, p.readyPipeline(ctx, m)).Inc()
	}
}

// readyPipeline handles one merge request marked ready and returns the
// result for the metric.
func (p *projectPoll) readyPipeline(ctx context.Context, m webhook.ReadyMR) string {
	spec, glProject := p.spec, p.spec.GitLab.Project
	logger := log.FromContext(ctx).WithValues("mr", m.IID)
	switch {
	case spec.CI.Disabled || !*spec.CI.PipelineOnReady:
		return "off"
	case m.UserID != 0 && m.UserID == p.project.Status.BotUserID:
		// The runner and the autopilot gate start CI for the MRs they mark
		// ready; a second start here could race the runner's.
		return "bot"
	}
	// Read again: the MR may be a draft again, closed, or have a new head.
	mr, err := p.gl.GetMergeRequest(ctx, glProject, m.IID)
	if err != nil {
		logger.Info("Merge request marked ready: reading it failed", "error", err.Error())
		return "failed"
	}
	if mr.State != "opened" || mr.Draft || mr.SHA == "" {
		return "not_ready"
	}
	for i := range p.tasks.Items {
		if run := p.tasks.Items[i].Status.Run; run.MergeRequestIID == mr.IID && run.CheckpointHead(mr.SHA) {
			return "checkpoint" // never checked by CI (see autopilot gate)
		}
	}
	// Right before the start: the runner, the gate or a push may have
	// started one. A failed check starts none, so no duplicate.
	has, err := gitlab.HeadHasPipeline(ctx, p.gl, glProject, mr.SHA)
	switch {
	case err != nil:
		logger.Info("Merge request marked ready: listing its pipelines failed", "error", err.Error())
		return "failed"
	case has:
		return "exists"
	}
	if err := p.gl.CreateMergeRequestPipeline(ctx, glProject, mr.IID); err != nil {
		if code := gitlab.StatusCode(err); code >= 400 && code < 500 {
			logger.Info("Merge request marked ready: no merge request pipeline possible", "error", err.Error())
			return "refused"
		}
		logger.Info("Merge request marked ready: starting a pipeline failed", "error", err.Error())
		return "failed"
	}
	logger.Info("Merge request marked ready: started a merge request pipeline", "sha", mr.SHA, "user", m.UserID)
	return "started"
}

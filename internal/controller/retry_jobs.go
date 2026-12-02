package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// Remedies a rebase of an active issue's MR runs (rebaseRemedy).
const (
	remedyRebase    = "rebase"
	remedyRetryJobs = "retryJobs"
)

// rebaseRemedy decides what a rebase of the active issue it's MR mr does,
// with head the head of the default branch base ("" when unknown). An MR
// behind it is rebased. On the head, a rebase would not change the MR: when
// the issue is held or paused for red CI on a red head pipeline (redHead),
// its failed jobs run again instead; else the rebase is refused with why.
// The autopilot and the pilot's proposal check both use it.
func rebaseRemedy(ap *aiv1.AutopilotStatus, it *aiv1.AutopilotItem, task *aiv1.AgentTask, mr *gitlab.MergeRequest, base, head string) (remedy, refused string) {
	switch {
	case head == "" || mr.DiffRefs == nil || mr.DiffRefs.BaseSHA != head:
		return remedyRebase, ""
	case ciRedFor(ap, it) && redHead(task, mr):
		return remedyRetryJobs, ""
	}
	return "", fmt.Sprintf("!%d is already on `%s` (%s): a rebase would not change it", mr.IID, base, short(head))
}

// ciRedFor reports whether the issue is held for red CI, or the milestone is
// paused for it.
func ciRedFor(ap *aiv1.AutopilotStatus, it *aiv1.AutopilotItem) bool {
	return it.Hold != nil && it.Hold.Kind == aiv1.PauseCIRed ||
		ap.Phase == aiv1.AutopilotPaused && ap.PausedFor == it.IID && ap.PauseKind == aiv1.PauseCIRed
}

// redHead reports whether the task's CI ended red on a pipeline of its pushed
// head, which is the head of the MR.
func redHead(task *aiv1.AgentTask, mr *gitlab.MergeRequest) bool {
	ci := task.Status.CI
	return ci != nil && ci.PipelineID != 0 && ci.SHA == task.Status.Run.PushedSHA && ci.SHA == mr.SHA &&
		(ci.State == aiv1.CIStateFailed || ci.State == aiv1.CIStateBaseFailing)
}

// branchHead returns the head commit of branch, "" if it does not exist.
func branchHead(ctx context.Context, gl gitlab.API, project, branch string) (string, error) {
	br, err := gl.GetBranch(ctx, project, branch)
	switch {
	case gitlab.IsNotFound(err):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("getting branch %s: %w", branch, err)
	}
	return br.Commit.ID, nil
}

// checkRebaseRemedy refuses a rebase of issue iid in the queue of st that
// would not change its MR and is no retry either (rebaseRemedy), so a
// pilot's rebase is refused before it runs and not counted. Whatever else
// is wrong with it, the queue answers when it runs (mrCommand).
func checkRebaseRemedy(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, st, task *aiv1.AgentTask, iid int64) error {
	ap := st.Status.Autopilot
	if ap == nil || task == nil {
		return nil
	}
	i := slices.IndexFunc(ap.Items, func(it aiv1.AutopilotItem) bool { return it.IID == iid })
	if i < 0 || ap.Items[i].MergeRequestIID == 0 {
		return nil
	}
	it := &ap.Items[i]
	mr, err := gl.GetMergeRequest(ctx, spec.GitLab.Project, it.MergeRequestIID)
	if err != nil || mr.DiffRefs == nil {
		return err
	}
	proj, err := gl.GetProject(ctx, spec.GitLab.Project)
	if err != nil {
		return err
	}
	head, err := branchHead(ctx, gl, spec.GitLab.Project, proj.DefaultBranch)
	if err != nil {
		return err
	}
	if _, refused := rebaseRemedy(ap, it, task, mr, proj.DefaultBranch, head); refused != "" {
		return errors.New(refused)
	}
	return nil
}

// defaultHead returns the default branch's head commit, read once per poll.
func (a *autopilot) defaultHead(ctx context.Context) (string, error) {
	if a.head != nil {
		return *a.head, nil
	}
	base, err := a.base(ctx)
	if err != nil {
		return "", err
	}
	head, err := branchHead(ctx, a.gl, a.spec.GitLab.Project, base)
	if err != nil {
		return "", err
	}
	a.head = &head
	return head, nil
}

// rebaseRemedy decides the remedy of a rebase of the active issue's MR, see
// rebaseRemedy; with the default branch's name.
func (a *autopilot) rebaseRemedy(ctx context.Context, it *aiv1.AutopilotItem, mr *gitlab.MergeRequest, task *aiv1.AgentTask) (remedy, refused, base string, err error) {
	if mr.DiffRefs == nil {
		return remedyRebase, "", "", nil
	}
	if base, err = a.base(ctx); err != nil {
		return "", "", "", err
	}
	head, err := a.defaultHead(ctx)
	if err != nil {
		return "", "", "", err
	}
	remedy, refused = rebaseRemedy(a.ap, it, task, mr, base, head)
	return remedy, refused, base, nil
}

// retryJobs runs the failed jobs of the red head pipeline of the active
// issue's MR again, records that on the item, and hands the pipeline back to
// the CI loop like after its own retry: CI pending (the gate waits for it,
// so the issue is not held again while the jobs run) and the issue back to
// working. Retried and PingedFor stay.
func (a *autopilot) retryJobs(ctx context.Context, it *aiv1.AutopilotItem, mr *gitlab.MergeRequest, task *aiv1.AgentTask) error {
	if !redHead(task, mr) {
		return fmt.Errorf("the head pipeline of !%d is not red on the pushed head", mr.IID)
	}
	ci := task.Status.CI.DeepCopy()
	if _, err := a.gl.RetryPipeline(ctx, a.spec.GitLab.Project, ci.PipelineID); err != nil {
		return fmt.Errorf("retrying pipeline %d: %w", ci.PipelineID, err)
	}
	a.log.Info("autopilot runs the failed jobs again", "issue", it.IID, "mr", mr.IID, "sha", mr.SHA, "pipeline", ci.PipelineID)
	it.JobsRetry = &aiv1.ItemJobsRetry{Head: mr.SHA, PipelineID: ci.PipelineID, At: metav1.Time{Time: a.r.now()}}
	ci.State, ci.FailedJobs = aiv1.CIStatePending, nil
	if err := a.r.patchCI(ctx, task, ci); err != nil {
		return err
	}
	// If this fails, the gate hands the unfinished CI back on the next poll.
	return a.r.backToWorking(ctx, a.gl, a.spec, it.IID)
}

package controller

import (
	"context"
	"maps"

	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// updateTask updates task, whose spec the sync changed since it read it. A
// conflict with a write of the status only, such as the recorder's jobs of a
// pipeline (ci_jobs.go), is no reason to fail the sync: it takes the new
// version and tries again. After any other change the conflict stands, since
// the sync decided on a spec that is gone.
func (r *AgentProjectReconciler) updateTask(ctx context.Context, task *aiv1.AgentTask) error {
	var conflict error
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		if conflict != nil {
			var fresh aiv1.AgentTask
			if err := r.Get(ctx, client.ObjectKeyFromObject(task), &fresh); err != nil {
				return err
			}
			if fresh.UID != task.UID || fresh.Generation != task.Generation ||
				!maps.Equal(fresh.Labels, task.Labels) || !maps.Equal(fresh.Annotations, task.Annotations) {
				return conflict
			}
			// The cache may still be behind: then the next try conflicts too.
			task.ResourceVersion = fresh.ResourceVersion
		}
		conflict = r.Update(ctx, task)
		return conflict
	})
}

// writeItems writes the autopilot items into the status of t. The lock keeps
// it from overwriting another writer's items; a conflict with a write that
// left them alone is tried again. A failed write leaves t as it was.
func (r *AgentProjectReconciler) writeItems(ctx context.Context, t *aiv1.AgentTask, items []aiv1.AutopilotItem) error {
	was := t.DeepCopy()
	var conflict error
	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		if conflict != nil {
			var fresh aiv1.AgentTask
			if err := r.Get(ctx, client.ObjectKeyFromObject(t), &fresh); err != nil {
				return err
			}
			if !equality.Semantic.DeepEqual(autopilotItems(&fresh), autopilotItems(was)) {
				return conflict
			}
			*t = fresh
		}
		orig := t.DeepCopy()
		if t.Status.Autopilot == nil {
			t.Status.Autopilot = &aiv1.AutopilotStatus{}
		}
		t.Status.Autopilot.Items = items
		conflict = r.Status().Patch(ctx, t, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
		return conflict
	})
	if err != nil {
		was.DeepCopyInto(t)
	}
	return err
}

func autopilotItems(t *aiv1.AgentTask) []aiv1.AutopilotItem {
	if t.Status.Autopilot == nil {
		return nil
	}
	return t.Status.Autopilot.Items
}

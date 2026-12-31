package controller

import (
	"context"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// raceOnce makes the reconciler's next write of an AgentTask (an update, or a
// status patch) lose against edit, a write another controller does between the
// sync's read and that write.
func (e *projectEnv) raceOnce(edit func(c client.Client, t *aiv1.AgentTask) error) *int {
	raced := 0
	race := func(ctx context.Context, c client.Client, obj client.Object) error {
		if _, ok := obj.(*aiv1.AgentTask); !ok || raced > 0 {
			return nil
		}
		raced++
		var t aiv1.AgentTask
		if err := c.Get(ctx, client.ObjectKeyFromObject(obj), &t); err != nil {
			return err
		}
		return edit(c, &t)
	}
	e.r.Client = interceptor.NewClient(e.c.(client.WithWatch), interceptor.Funcs{
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if err := race(ctx, c, obj); err != nil {
				return err
			}
			return c.Update(ctx, obj, opts...)
		},
		SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			if err := race(ctx, c, obj); err != nil {
				return err
			}
			return c.SubResource(sub).Patch(ctx, obj, patch, opts...)
		},
	})
	return &raced
}

func writeJobs(c client.Client, t *aiv1.AgentTask) error {
	orig := t.DeepCopy()
	if t.Status.CI != nil {
		t.Status.CI.Jobs = &aiv1.CIJobs{PipelineID: t.Status.CI.PipelineID, Failed: 1}
	}
	if ap := t.Status.Autopilot; ap != nil {
		ap.Releases = append(ap.Releases, aiv1.ReleaseRecord{ID: 1, State: aiv1.ReleaseRunning, Jobs: &aiv1.CIJobs{PipelineID: 5}})
	}
	return c.Status().Patch(context.Background(), t, client.MergeFrom(orig))
}

// A write of jobs between the sync's read and the request of a fix run
// neither fails the sync nor changes what it does.
func TestCIRedSurvivesAStatusWrite(t *testing.T) {
	e := newCIEnv(t, "sha1")
	pid := e.gl.AddPipeline("sha1", "agent/42", "failed", failedTest())
	e.reconcile() // the retry
	e.gl.SetPipelineStatus(pid, "failed")

	raced := e.raceOnce(writeJobs)
	e.reconcile()
	task := e.ciTask()
	if *raced != 1 {
		t.Fatalf("raced %d times", *raced)
	}
	if task.Spec.RunRequest != 1 || task.Spec.Source.CIFixPipelineID != pid || e.ciState() != aiv1.CIStateFixing {
		t.Fatalf("want one fix run: %+v, state %s", task.Spec, e.ciState())
	}
}

// Any change but the status keeps the conflict.
func TestUpdateTaskKeepsARealConflict(t *testing.T) {
	for name, edit := range map[string]func(*aiv1.AgentTask){
		"spec":       func(t *aiv1.AgentTask) { t.Spec.RunRequest, t.Generation = 7, t.Generation+1 },
		"label":      func(t *aiv1.AgentTask) { t.Labels["x"] = "y" },
		"annotation": func(t *aiv1.AgentTask) { t.Annotations = map[string]string{"x": "y"} },
	} {
		t.Run(name, func(t *testing.T) {
			e := newCIEnv(t, "sha1")
			e.raceOnce(func(c client.Client, t *aiv1.AgentTask) error { edit(t); return c.Update(e.ctx, t) })
			task := e.ciTask()
			before := task.Spec.RunRequest
			task.Spec.RunRequest = before + 1
			if err := e.r.updateTask(e.ctx, &task); !apierrors.IsConflict(err) {
				t.Fatalf("got %v, want a conflict", err)
			}
			if got := e.ciTask().Spec.RunRequest; got == before+1 {
				t.Fatal("the other write was overwritten")
			}
		})
	}
}

func TestWriteItemsAfterAStatusWrite(t *testing.T) {
	e := newCIEnv(t, "sha1")
	task := e.ciTask()
	task.Status.Autopilot = &aiv1.AutopilotStatus{Items: []aiv1.AutopilotItem{{IID: 1, State: aiv1.AutopilotItemPending}}}
	if err := e.c.Status().Update(e.ctx, &task); err != nil {
		t.Fatal(err)
	}
	next := append(task.DeepCopy().Status.Autopilot.Items, aiv1.AutopilotItem{IID: 2, State: aiv1.AutopilotItemPending})

	e.raceOnce(writeJobs)
	if err := e.r.writeItems(e.ctx, &task, next); err != nil {
		t.Fatal(err)
	}
	if ap := e.ciTask().Status.Autopilot; len(ap.Items) != 2 || len(ap.Releases) != 1 {
		t.Fatalf("want both writes: %+v", ap)
	}

	// Items someone else changed are not overwritten, and task stays as read.
	e.raceOnce(func(c client.Client, t *aiv1.AgentTask) error {
		t.Status.Autopilot.Items = t.Status.Autopilot.Items[:1]
		return c.Status().Update(e.ctx, t)
	})
	if err := e.r.writeItems(e.ctx, &task, append(next, aiv1.AutopilotItem{IID: 3, State: aiv1.AutopilotItemPending})); !apierrors.IsConflict(err) {
		t.Fatalf("got %v, want a conflict", err)
	}
	if got := e.ciTask().Status.Autopilot.Items; len(got) != 1 || len(task.Status.Autopilot.Items) != 2 {
		t.Fatalf("stored %+v, held %+v", got, task.Status.Autopilot.Items)
	}
}

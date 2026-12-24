package controller

import (
	"context"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/jobs"
)

const (
	// jobCallbackWorkers is how many callbacks are sent at once, so that a
	// slow app does not hold up the callbacks of the others.
	jobCallbackWorkers = 5
	// jobCallbackPatchTimeout limits writing the result of an attempt, which
	// also happens while the operator stops.
	jobCallbackPatchTimeout = 5 * time.Second
	// jobCallbackNotSent starts the error of a callback that is given up
	// without an attempt. A later start of the operator knows it by that.
	jobCallbackNotSent = "not sent: "
	// jobCallbackOpen is the error of an attempt until its result is written.
	// It stays when the operator stops in between.
	jobCallbackOpen = "no result of the attempt yet"
)

// jobCallbackDelays are the times from the start of an attempt to the next.
// One more attempt than there are delays is made.
var jobCallbackDelays = []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute}

// AgentJobCallbackReconciler tells apps that their jobs ended. It has its own
// queue, so a slow app holds up no job, and keeps its progress in
// status.callback, the only part of a job it writes.
type AgentJobCallbackReconciler struct {
	client.Client
	Callbacks *jobs.Callbacks
	Now       func() time.Time
}

// Reconcile makes the next attempt of a finished job's callback when it is
// due.
func (r *AgentJobCallbackReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var job aiv1.AgentJob
	if err := r.Get(ctx, req.NamespacedName, &job); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !job.DeletionTimestamp.IsZero() || !wantsCallback(&job) {
		return ctrl.Result{}, nil
	}
	orig := job.DeepCopy()
	if job.Status.Callback == nil {
		job.Status.Callback = &aiv1.JobCallbackStatus{}
	}
	cb, now := job.Status.Callback, nowOr(r.Now)
	if wait, more := nextCallback(cb, now); !more || wait > 0 {
		return ctrl.Result{RequeueAfter: wait}, nil
	}
	logger := log.FromContext(ctx).WithValues("client", job.Spec.Client)

	_, refused := r.Callbacks.Check(&job)
	if refused != nil {
		cb.Error = jobCallbackNotSent + refused.Error()
	} else {
		cb.Attempts++
		cb.LastAttemptAt, cb.Error = &metav1.Time{Time: now}, jobCallbackOpen
	}
	// The attempt is counted before it is made, and only on the newest copy
	// of the job: neither an old copy nor a restart leads to one too many.
	err := r.Status().Patch(ctx, &job, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
	switch {
	case apierrors.IsConflict(err):
		return ctrl.Result{RequeueAfter: time.Second}, nil
	case err != nil:
		return ctrl.Result{}, client.IgnoreNotFound(err)
	case refused != nil:
		logger.Info("job callback not sent", "reason", refused.Error())
		return ctrl.Result{}, nil
	}

	orig = job.DeepCopy()
	cb = job.Status.Callback
	if err := r.Callbacks.Send(ctx, &job, now); err != nil {
		cb.Error = err.Error()
	} else {
		cb.Error, cb.DeliveredAt = "", &metav1.Time{Time: nowOr(r.Now)}
	}
	logger.Info("job callback", "attempt", cb.Attempts, "delivered", cb.DeliveredAt != nil, "error", cb.Error)
	// Without a lock: only this controller writes the callback, and a
	// conflict would lose the result.
	patchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), jobCallbackPatchTimeout)
	defer cancel()
	if err := r.Status().Patch(patchCtx, &job, client.MergeFrom(orig)); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	wait, _ := nextCallback(job.Status.Callback, nowOr(r.Now))
	return ctrl.Result{RequeueAfter: wait}, nil
}

// wantsCallback reports whether job has ended and its app wants to know.
func wantsCallback(job *aiv1.AgentJob) bool { return job.Finished() && job.Spec.CallbackURL != "" }

// nextCallback returns how long to wait for the next attempt, and whether
// there is one at all.
func nextCallback(cb *aiv1.JobCallbackStatus, now time.Time) (wait time.Duration, more bool) {
	n := int(cb.Attempts)
	if cb.DeliveredAt != nil || n > len(jobCallbackDelays) || strings.HasPrefix(cb.Error, jobCallbackNotSent) {
		return 0, false
	}
	if n == 0 || cb.LastAttemptAt == nil {
		return 0, true
	}
	return max(0, cb.LastAttemptAt.Add(jobCallbackDelays[n-1]).Sub(now)), true
}

// SetupWithManager registers the controller.
func (r *AgentJobCallbackReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&aiv1.AgentJob{}, builder.WithPredicates(predicate.NewPredicateFuncs(func(obj client.Object) bool {
			job, ok := obj.(*aiv1.AgentJob)
			return ok && wantsCallback(job)
		}))).
		WithOptions(controller.Options{MaxConcurrentReconciles: jobCallbackWorkers}).
		Named("agentjob-callback").
		Complete(r)
}

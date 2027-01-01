package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/jobs"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/pricing"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const (
	// jobSlotRetry is how often a waiting job looks for a free slot.
	jobSlotRetry = 10 * time.Second
	// jobStaleRetry is how soon a job is looked at again after an old copy of it.
	jobStaleRetry = time.Second
	// jobSetupRetry is how often a job looks for what it needs to start, and
	// jobSetupGrace how long after its creation that may be missing.
	jobSetupRetry = 5 * time.Second
	jobSetupGrace = time.Minute
	// jobCancelGrace is how long the pod of a cancelled job has to stop.
	jobCancelGrace = 10 * time.Second
	// jobRunGrace is how long after its timeout a job without an end is ended
	// by the operator, e.g. when its pod never started.
	jobRunGrace = researchDeadlineSlack + researchRunGrace
	// jobRetention is how long a finished job is kept.
	jobRetention = 24 * time.Hour
	// jobCallsRetry is how often the calls of a finished job are tried again
	// while the database does not take them, and jobCallsTimeout how long one
	// try may hold up the other jobs.
	jobCallsRetry   = 30 * time.Second
	jobCallsTimeout = 10 * time.Second
)

// AgentJobReconciler runs AgentJobs, one pod per job:
//
//	Pending: the client has a free slot       -> the pod, then Running
//	runner reported                           -> Succeeded / Failed, pod deleted
//	cancel annotation                         -> pod deleted, Cancelled
//	pod ended or gone without a report        -> Failed
//	finished                                  -> calls to the history, deleted after a day
//
// Jobs are no issue runs: they take no slot of the project's limits.
type AgentJobReconciler struct {
	client.Client
	// APIReader reads without the cache, so a pod created or a job started
	// just now is not missed.
	APIReader client.Reader
	Scheme    *runtime.Scheme
	// Clients are the apps that may start jobs.
	Clients jobs.Config
	// DefaultAgentImage and DefaultAgentLogLevel are used for projects that
	// do not set agents.image and agents.logLevel.
	DefaultAgentImage    string
	DefaultAgentLogLevel aiv1.LogLevel
	// Broker issues agent-only OIDC pod credentials when enabled.
	Broker PodBroker
	// DB takes the calls of finished jobs. nil: jobs have no history.
	DB ResearchDB
	// HistoryRetention is how long the calls are kept, 0 means
	// history.DefaultRetention.
	HistoryRetention time.Duration
	// Pricing estimates the cost of calls that report none; nil estimates none.
	Pricing *pricing.Table
	Now     func() time.Time
}

// +kubebuilder:rbac:groups=ai.wiemers.me,resources=agentjobs,verbs=get;list;watch;create;patch;delete
// +kubebuilder:rbac:groups=ai.wiemers.me,resources=agentjobs/status,verbs=get;update;patch

// Reconcile is reconcile without the error of a write refused because the job
// has changed since it was read. That is common: the job's pod wakes the
// controller before the cache has what it just wrote to the job. The newer copy
// is looked at next.
func (r *AgentJobReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	res, err := r.reconcile(ctx, req)
	if apierrors.IsConflict(err) {
		log.FromContext(ctx).V(1).Info("the job changed since it was read, looking again")
		return ctrl.Result{RequeueAfter: jobStaleRetry}, nil
	}
	return res, err
}

func (r *AgentJobReconciler) reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var job aiv1.AgentJob
	if err := r.Get(ctx, req.NamespacedName, &job); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !job.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}
	pod, foreign, err := r.jobPod(ctx, &job)
	if err != nil {
		return ctrl.Result{}, err
	}
	st, now := &job.Status, nowOr(r.Now)
	switch {
	case job.Finished():
		if err := r.deletePod(ctx, pod); err != nil {
			return ctrl.Result{}, err
		}
		return r.afterEnd(ctx, &job, now)
	case st.Outcome != "":
		phase, msg := aiv1.JobPhaseSucceeded, "the agent run succeeded"
		if st.Outcome != aiv1.JobOutcomeSucceeded {
			phase, msg = aiv1.JobPhaseFailed, "the agent run failed"
		}
		return ctrl.Result{}, r.finish(ctx, &job, pod, phase, cmp.Or(st.Message, msg))
	case job.Annotations[aiv1.AnnotationJobCancel] == "true":
		// A report that comes first makes the patch in finish conflict, and
		// the retry finds it.
		if err := r.deletePod(ctx, pod, client.GracePeriodSeconds(int64(jobCancelGrace.Seconds()))); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, r.finish(ctx, &job, nil, aiv1.JobPhaseCancelled, "cancelled on request")
	case st.Phase == aiv1.JobPhaseRunning:
		deadline := now
		if st.StartedAt != nil {
			deadline = st.StartedAt.Add(job.Timeout() + jobRunGrace)
		}
		if pod == nil || podEnded(pod) || !now.Before(deadline) {
			return ctrl.Result{}, r.finish(ctx, &job, pod, aiv1.JobPhaseFailed, "no report from the runner: "+podEnd(pod))
		}
		return ctrl.Result{RequeueAfter: deadline.Sub(now) + time.Second}, nil
	}
	return r.start(ctx, &job, pod, foreign, now)
}

// start creates the pod of a pending job once its client has a free slot. pod
// is the job's own pod if it exists already: the operator stopped before it
// recorded the start. foreign says that another object's pod has the name.
func (r *AgentJobReconciler) start(ctx context.Context, job *aiv1.AgentJob, pod *corev1.Pod, foreign bool, now time.Time) (ctrl.Result, error) {
	fail := func(msg string) (ctrl.Result, error) {
		return ctrl.Result{}, r.finish(ctx, job, pod, aiv1.JobPhaseFailed, msg)
	}
	wait := func(msg string, retry time.Duration) (ctrl.Result, error) {
		orig := job.DeepCopy()
		job.Status.Phase, job.Status.Message = aiv1.JobPhasePending, msg
		return ctrl.Result{RequeueAfter: retry}, r.patchStatus(ctx, job, orig)
	}
	jobClient, spec, engine, problem, err := r.validate(ctx, job)
	if err != nil {
		return ctrl.Result{}, err
	}
	if problem != "" {
		return fail(problem)
	}
	if pod != nil && !foreign && brokerPodOutdated(pod, r.Broker.forAgents(spec.Agents), spec.GitLab.Project) {
		if err := r.Delete(ctx, pod); err != nil && !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
		pod = nil
	}

	started := metav1.NewTime(now)
	if pod != nil {
		if !pod.CreationTimestamp.IsZero() {
			started = pod.CreationTimestamp
		}
	} else {
		missing, err := r.missingSecret(ctx, job)
		if err != nil {
			return ctrl.Result{}, err
		}
		if missing == "" && foreign {
			missing = fmt.Sprintf("the pod %s exists and does not belong to this job", naming.JobPod(job.Name))
		}
		if missing != "" {
			if now.Sub(job.CreationTimestamp.Time) >= jobSetupGrace {
				return fail(missing)
			}
			return wait(missing, jobSetupRetry)
		}
		taken, current, err := r.slotsTaken(ctx, job)
		if err != nil {
			return ctrl.Result{}, err
		}
		if !current {
			return ctrl.Result{RequeueAfter: jobStaleRetry}, nil
		}
		if limit := jobClient.MaxConcurrent; taken >= limit {
			return wait(fmt.Sprintf("waiting for a free slot (%d of %d in use)", limit, limit), jobSlotRetry)
		}
		pod = buildJobPodWithBroker(job, spec, r.Broker)
		if err := brokerPodError(pod); err != nil {
			return ctrl.Result{}, err
		}
		if err := controllerutil.SetControllerReference(job, pod, r.Scheme); err != nil {
			return ctrl.Result{}, err
		}
		log.FromContext(ctx).Info("starting job", "pod", pod.Name, "client", job.Spec.Client, "engine", engine, "model", job.Spec.Model)
		if err := r.Create(ctx, pod); apierrors.IsInvalid(err) || apierrors.IsForbidden(err) {
			pod = nil
			return fail("creating the pod: " + err.Error())
		} else if err != nil {
			// Also when the pod exists after all: the retry takes it over.
			return ctrl.Result{}, err
		}
	}
	orig := job.DeepCopy()
	st := &job.Status
	st.Phase, st.Message, st.Engine, st.StartedAt = aiv1.JobPhaseRunning, "", engine, &started
	return ctrl.Result{RequeueAfter: job.Timeout() + jobRunGrace + time.Second}, r.patchStatus(ctx, job, orig)
}

// validate returns the job's client, the project's spec and the engine, or
// the problem that keeps the job from ever starting.
func (r *AgentJobReconciler) validate(ctx context.Context, job *aiv1.AgentJob) (c jobs.Client, spec aiv1.AgentProjectSpec, engine aiv1.Engine, problem string, err error) {
	c, ok := r.Clients.Client(job.Spec.Client)
	if !ok {
		return c, spec, "", fmt.Sprintf("the client %s is not registered", job.Spec.Client), nil
	}
	if c.Project != (jobs.ObjectRef{Namespace: job.Namespace, Name: job.Spec.ProjectRef}) {
		return c, spec, "", fmt.Sprintf("the client %s may not use the project %s/%s", c.Name, job.Namespace, job.Spec.ProjectRef), nil
	}
	var project aiv1.AgentProject
	if err := r.Get(ctx, types.NamespacedName{Namespace: job.Namespace, Name: job.Spec.ProjectRef}, &project); err != nil {
		if apierrors.IsNotFound(err) {
			return c, spec, "", fmt.Sprintf("the AgentProject %s does not exist", job.Spec.ProjectRef), nil
		}
		return c, spec, "", "", err
	}
	spec = project.Spec.WithDefaults()
	spec.Agents.Image = cmp.Or(spec.Agents.Image, r.DefaultAgentImage)
	spec.Agents.LogLevel = cmp.Or(spec.Agents.LogLevel, r.DefaultAgentLogLevel)
	if spec.Agents.Image == "" {
		return c, spec, "", "no agent image: set agents.image on the AgentProject or --default-agent-image on the operator", nil
	}
	model, err := spec.JobModel(job.Spec.Model)
	if err != nil {
		return c, spec, "", err.Error(), nil
	}
	return c, spec, model.Engine, "", nil
}

// missingSecret says what is missing of the Secret with the MCP token, which
// may be created a moment after the job.
func (r *AgentJobReconciler) missingSecret(ctx context.Context, job *aiv1.AgentJob) (string, error) {
	ref := job.Spec.MCP.TokenSecretRef
	var secret corev1.Secret
	if err := r.Get(ctx, types.NamespacedName{Namespace: job.Namespace, Name: ref.Name}, &secret); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Sprintf("the Secret %s with the MCP token does not exist", ref.Name), nil
		}
		return "", err
	}
	if len(secret.Data[ref.Key]) == 0 {
		return fmt.Sprintf("the Secret %s has no key %s with the MCP token", ref.Name, ref.Key), nil
	}
	return "", nil
}

// slotsTaken counts the jobs of the job's client that go before it: the
// running ones and the pending ones created earlier. It reads without the
// cache; the controller reconciles one job at a time, so no other job starts
// in between. current is false when job itself is an old copy, e.g. of a job
// that has ended since: starting that one would run it twice.
func (r *AgentJobReconciler) slotsTaken(ctx context.Context, job *aiv1.AgentJob) (taken int, current bool, err error) {
	var list aiv1.AgentJobList
	if err := r.APIReader.List(ctx, &list, client.InNamespace(job.Namespace)); err != nil {
		return 0, false, err
	}
	for i := range list.Items {
		o := &list.Items[i]
		if o.Name == job.Name {
			current = o.UID == job.UID && o.ResourceVersion == job.ResourceVersion
			continue
		}
		if o.Spec.Client != job.Spec.Client || o.Finished() {
			continue
		}
		// Creation times have whole seconds; the name breaks a tie.
		age := cmp.Or(o.CreationTimestamp.Compare(job.CreationTimestamp.Time), cmp.Compare(o.Name, job.Name))
		if o.Status.Phase == aiv1.JobPhaseRunning || o.DeletionTimestamp.IsZero() && age < 0 {
			taken++
		}
	}
	return taken, current, nil
}

// finish records the job's end, then deletes its pod.
func (r *AgentJobReconciler) finish(ctx context.Context, job *aiv1.AgentJob, pod *corev1.Pod, phase aiv1.JobPhase, msg string) error {
	orig := job.DeepCopy()
	job.Status.Phase, job.Status.Message = phase, msg
	job.Status.FinishedAt = &metav1.Time{Time: nowOr(r.Now)}
	if job.Status.StartedAt == nil && pod != nil {
		// The operator stopped before it recorded the start.
		job.Status.StartedAt = pod.CreationTimestamp.DeepCopy()
	}
	if err := r.patchStatus(ctx, job, orig); err != nil {
		return err
	}
	log.FromContext(ctx).Info("job finished", "client", job.Spec.Client, "phase", phase, "message", msg)
	return r.deletePod(ctx, pod)
}

// afterEnd writes a finished job and its calls to the history and deletes the
// job jobRetention after its end; its pod and Secret go with it. The job is
// written again on every change and before that: its callback, and the cost of
// a cancelled job, come after the end. A failed write is tried again soon only
// while the job is not in the history at all. A database that takes nothing
// never keeps the job longer.
func (r *AgentJobReconciler) afterEnd(ctx context.Context, job *aiv1.AgentJob, now time.Time) (ctrl.Result, error) {
	end := now
	if job.Status.FinishedAt != nil {
		end = job.Status.FinishedAt.Time
	}
	keep := end.Add(jobRetention).Sub(now)
	// Without calls nothing is marked: the runner of a cancelled job may
	// still report some while its pod stops.
	orig, unrecorded, lost := job.DeepCopy(), 0, false
	var down error
	if r.DB != nil {
		if down = r.recordJob(ctx, job, end); down != nil {
			log.FromContext(ctx).Error(down, "recording a finished job", "client", job.Spec.Client)
			lost = !job.Status.Recorded
		} else {
			job.Status.Recorded = true
		}
	}
	if r.DB != nil && !job.Status.CallsRecorded && len(job.Status.Calls) > 0 {
		// A database that hangs holds up the other jobs only once.
		if down != nil {
			unrecorded = len(job.Status.Calls)
		} else if err := r.recordCalls(ctx, job, end); err != nil {
			log.FromContext(ctx).Error(err, "recording the calls of a finished job", "client", job.Spec.Client)
			unrecorded = len(job.Status.Calls)
		} else {
			job.Status.CallsRecorded = true
		}
	}
	if keep > 0 {
		if err := r.patchStatus(ctx, job, orig); err != nil {
			return ctrl.Result{}, err
		}
		if lost || unrecorded > 0 {
			keep = min(keep, jobCallsRetry)
		}
		return ctrl.Result{RequeueAfter: keep}, nil
	}
	if err := r.Delete(ctx, job, client.Preconditions{UID: &job.UID}); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	log.FromContext(ctx).Info("deleted finished job", "client", job.Spec.Client, "lostCalls", unrecorded, "lost", lost)
	return ctrl.Result{}, nil
}

// recordJob writes the job without its prompt to the history, keyed by its
// UID.
func (r *AgentJobReconciler) recordJob(ctx context.Context, job *aiv1.AgentJob, end time.Time) error {
	return r.record(ctx, func(ctx context.Context) error {
		row := jobs.RecordOf(job)
		row.FinishedAt, row.ExpiresAt = end, end.Add(cmp.Or(r.HistoryRetention, history.DefaultRetention))
		return r.DB.PutJob(ctx, row)
	})
}

// recordCalls writes the job's calls to the history as task
// job/<client>/<name>, keyed by the job's UID and seq, so a repeated try
// writes none twice.
func (r *AgentJobReconciler) recordCalls(ctx context.Context, job *aiv1.AgentJob, end time.Time) error {
	return r.record(ctx, func(ctx context.Context) error {
		return insertCalls(ctx, r.DB, job.Status.Calls, store.Call{Key: jobs.CallKey(string(job.UID)), At: end,
			Namespace: job.Namespace, Project: job.Spec.ProjectRef, Task: jobs.CallTask(job.Spec.Client, job.Name), Run: 1},
			r.HistoryRetention, r.Pricing)
	})
}

// record calls write unless the database is not ready, and limits its time.
func (r *AgentJobReconciler) record(ctx context.Context, write func(context.Context) error) error {
	select {
	case <-r.DB.Ready():
	default:
		return errors.New("the research database is not ready")
	}
	ctx, cancel := context.WithTimeout(ctx, jobCallsTimeout)
	defer cancel()
	return write(ctx)
}

// deletePod deletes pod unless it is nil or on its way out.
func (r *AgentJobReconciler) deletePod(ctx context.Context, pod *corev1.Pod, opts ...client.DeleteOption) error {
	if pod == nil || !pod.DeletionTimestamp.IsZero() {
		return nil
	}
	return client.IgnoreNotFound(r.Delete(ctx, pod, opts...))
}

// jobPod returns the job's pod, nil if there is none; foreign says that a pod
// with its name belongs to something else.
func (r *AgentJobReconciler) jobPod(ctx context.Context, job *aiv1.AgentJob) (pod *corev1.Pod, foreign bool, err error) {
	pod, err = findPod(ctx, r.Client, r.APIReader, types.NamespacedName{Namespace: job.Namespace, Name: naming.JobPod(job.Name)})
	if pod == nil || err != nil {
		return nil, false, err
	}
	if !metav1.IsControlledBy(pod, job) {
		return nil, true, nil
	}
	return pod, false, nil
}

// patchStatus writes a changed status. It fails on a conflict, so a report
// the runner just wrote is not overwritten from a stale copy.
func (r *AgentJobReconciler) patchStatus(ctx context.Context, job, orig *aiv1.AgentJob) error {
	if equality.Semantic.DeepEqual(job.Status, orig.Status) {
		return nil
	}
	return client.IgnoreNotFound(r.Status().Patch(ctx, job, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{})))
}

// SetupWithManager registers the controller.
func (r *AgentJobReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&aiv1.AgentJob{}).
		Owns(&corev1.Pod{}).
		Named("agentjob").
		Complete(r)
}

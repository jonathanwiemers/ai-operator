package controller

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

// queueRetry is how often a queued task re-checks for free capacity.
const queueRetry = 30 * time.Second

// failedRunIdleTimeout is the minimum time a pod stays after a failed run, so
// its runner and agent logs can still be read.
const failedRunIdleTimeout = time.Hour

// AgentTaskReconciler manages the pod and workspace of an AgentTask:
//
//	run requested           -> workspace + pod exist             (Running / Queued)
//	no run pending          -> pod kept for follow-up requests    (Idle)
//	idle > IdleTimeout      -> pod deleted, workspace kept        (Hibernated)
//	idle > RetentionPeriod  -> workspace deleted                  (Archived)
//
// A new run request at any point brings the pod (and if needed a fresh
// workspace) back. Deleting the task garbage-collects everything.
type AgentTaskReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	Now    func() time.Time
	// DefaultAgentImage is used for projects that do not set agents.image.
	DefaultAgentImage string
	// APIReader reads without the cache; used to re-check a task before its
	// pod is stopped. Optional.
	APIReader client.Reader
	// DefaultAgentLogLevel is used for projects that do not set
	// agents.logLevel.
	DefaultAgentLogLevel aiv1.LogLevel
	// AgentLanguage is the operator's --agent-language, set as AI_AGENT_LANGUAGE
	// in the agent container; empty sets nothing (no language rule).
	AgentLanguage string
	// DeskURL is the Desk's base URL, handed to the runner as AI_DESK_URL.
	// Empty: no links.
	DeskURL string
	// CrossRepoAllowed is the cluster's allow-list of companion projects
	// (--cross-repo-allowed-projects): a task's companion gets its token in
	// the pod only while aiv1.ResolveCompanion grants it (crossRepoLists).
	CrossRepoAllowed []string
	// CrossRepoNever is the cluster's never-list (--cross-repo-never-projects).
	CrossRepoNever []string
	// CrossRepoPathLimits are the cluster's path limits of companions
	// (--cross-repo-path-limits), for aiv1.ResolveCompanion.
	CrossRepoPathLimits []aiv1.PathLimit
	// PilotRead is the pilot's read access to the cluster. Zero: off.
	PilotRead PilotClusterRead
	// Logs reads the agent pods' logs for the stall check. Nil: no checks.
	Logs containerLogs
	// NodeFit turns on the node fit check at admission: set when the
	// operator may list and watch nodes (NodeAccess).
	NodeFit bool
	// Broker issues agent-only OIDC pod credentials when the installation
	// enables the central broker. Zero value leaves pods unchanged.
	Broker PodBroker
	// roomFallbackLogged is set once a failed fit check was logged.
	roomFallbackLogged atomic.Bool
	// stallChecked holds the time of each task's last stall check by UID.
	stallChecked sync.Map
}

// +kubebuilder:rbac:groups=ai.wiemers.me,resources=agenttasks,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=ai.wiemers.me,resources=agenttasks/status,verbs=get;update;patch
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch;create;delete
// +kubebuilder:rbac:groups="",resources=nodes,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=pods/log,verbs=get
// +kubebuilder:rbac:groups="",resources=persistentvolumeclaims,verbs=get;list;watch;create;delete

func (r *AgentTaskReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var task aiv1.AgentTask
	if err := r.Get(ctx, req.NamespacedName, &task); err != nil {
		if apierrors.IsNotFound(err) {
			clearTaskStalled(req.Namespace, req.Name)
			clearQueuedForRoom(req.NamespacedName)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !task.DeletionTimestamp.IsZero() {
		clearTaskStalled(task.Namespace, task.Name)
		clearQueuedForRoom(req.NamespacedName)
		return ctrl.Result{}, nil
	}
	orig := task.DeepCopy()

	var project aiv1.AgentProject
	if err := r.Get(ctx, types.NamespacedName{Namespace: task.Namespace, Name: task.Spec.ProjectRef}, &project); err != nil {
		if apierrors.IsNotFound(err) {
			task.Status.Message = fmt.Sprintf("AgentProject %q not found", task.Spec.ProjectRef)
			return ctrl.Result{RequeueAfter: time.Minute}, r.patchStatus(ctx, &task, orig)
		}
		return ctrl.Result{}, err
	}
	spec := r.projectSpec(&project)
	lc := spec.Lifecycle

	pod, err := r.getPod(ctx, &task)
	if err != nil {
		return ctrl.Result{}, r.leaveQueue(ctx, &task, orig, err)
	}
	pvc, err := r.getClaim(ctx, &task)
	if err != nil {
		return ctrl.Result{}, err
	}
	if t := agentTermination(pod); t != nil {
		if task.Status.AgentTermination == nil || !equality.Semantic.DeepEqual(*task.Status.AgentTermination, *t) {
			logger.Info("agent container stopped", "pod", pod.Name, "reason", t.Reason, "exitCode", t.ExitCode, "restarts", t.Restarts, "memoryLimit", t.MemoryLimit)
			// Out of memory: the task's next pod gets more (agents.maxMemory).
			if q, err := resource.ParseQuantity(t.MemoryLimit); t.OOMKilled() && err == nil {
				if next, ok := spec.Agents.RaisedMemory(q); ok {
					logger.Info("raising the agent container's memory limit", "from", t.MemoryLimit, "to", next.String())
					task.Status.AgentMemoryLimit = next.String()
				}
			}
		}
		task.Status.AgentTermination = t
	}

	now := r.now()
	lastActivity := task.CreationTimestamp.Time
	if t := task.Status.Run.LastActivityTime; t != nil && t.After(lastActivity) {
		lastActivity = t.Time
	}
	idleFor := now.Sub(lastActivity)
	idleTimeout := lc.IdleTimeout.Duration
	// The usage cap holds a new autonomous run (deferredUntil, blockReason
	// quota): for the pod and the queue it is not pending, so chat turns and
	// warm requests still get a pod; the runner does not start the run.
	capHeld := holdForUsageCap(&task, project.Status, now)
	pending := task.RunPending()
	podPending := pending && !capHeld
	hasChat := task.HasChatTurns()
	// The runner bumps RunCount when a run finishes, so a run in progress is
	// never cut off by the limit.
	inProgress := task.Status.Run.ActiveRunRequest > task.Status.Run.ObservedRunRequest
	// A run stopped by the budget (spec.budgetStop) waits for it to be
	// raised without a pod; chat turns still get one.
	budgetWait := pending && !inProgress && task.Spec.BudgetStop
	// A warm task (spec.warmUntil, spec.warmRequestedAt) keeps or gets a pod
	// without a run: the pilot answers at once while a problem is open.
	warmUntil := task.WarmUntil(lc.ChatIdleTimeout.Duration)
	warm := now.Before(warmUntil)
	// The loose issues queue's task only holds state: no pod ever runs for
	// it, also not for a chat message sent to it. The Dependencies and
	// Lessons tasks get one for a run, never for chat.
	runsOnly := projectLevel(&task)
	needsPod := (podPending && !budgetWait || hasChat && !runsOnly) && task.Spec.Type != aiv1.TaskTypeQueue
	// The pilot answers many messages; pilot.maxBudgetUSD bounds it. Each
	// assessment and each lessons run has a budget of its own.
	blocked := pending && !inProgress && task.Status.Run.RunCount >= lc.MaxRunsPerTask && task.Spec.Type != aiv1.TaskTypeCoordinate && !runsOnly
	// A run deferred because of a usage limit waits until its retry time. In
	// the meantime the pod follows the normal idle / hibernate rules and the
	// task does not take one of the project's run slots.
	var waitFor time.Duration
	if d := task.Status.Run.DeferredUntil; pending && !inProgress && d != nil && d.After(now) {
		waitFor = d.Sub(now)
	}
	waiting := waitFor > 0

	// A pod that has terminated for good (evicted, node lost) is replaced.
	if pod != nil && (pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded) {
		logger.Info("removing terminated agent pod", "pod", pod.Name, "phase", pod.Status.Phase)
		if err := r.Delete(ctx, pod); client.IgnoreNotFound(err) != nil {
			return ctrl.Result{}, err
		}
		pod = nil
	}

	// A pod started with other agent resources (raised after an OOM kill),
	// companion token or service account is replaced between runs, so the next
	// run gets them.
	if pod != nil && !inProgress && podOutdatedWithBroker(pod, &task, spec, r.crossRepoLists(), r.PilotRead, r.Broker) {
		if busy, err := r.runInProgress(ctx, &task); err != nil {
			return ctrl.Result{}, err
		} else if !busy {
			logger.Info("replacing agent pod, its resources, companion token or service account changed", "pod", pod.Name)
			if err := r.Delete(ctx, pod); client.IgnoreNotFound(err) != nil {
				return ctrl.Result{}, err
			}
			pod = nil
		}
	}

	var result ctrl.Result
	// roomRefused is set when the fit check keeps the task waiting for room.
	roomRefused := false
	switch {
	case (needsPod || warm && pod == nil) && !blocked && (!waiting || capHeld) && !task.Spec.Suspend:
		if pvc == nil {
			pvc = buildWorkspaceClaim(&task, spec)
			if err := controllerutil.SetControllerReference(&task, pvc, r.Scheme); err != nil {
				return ctrl.Result{}, err
			}
			logger.Info("creating workspace", "pvc", pvc.Name)
			if err := r.Create(ctx, pvc); err != nil && !apierrors.IsAlreadyExists(err) {
				return ctrl.Result{}, r.leaveQueue(ctx, &task, orig, err)
			}
		}
		if pod == nil && spec.Agents.Image == "" {
			task.Status.Phase = aiv1.TaskPhaseQueued
			task.Status.Message = "no agent image: set agents.image on the AgentProject or --default-agent-image on the operator"
			result.RequeueAfter = time.Minute
			break
		}
		// A run that lost its pod keeps its place, and somebody is waiting
		// for a chat turn: they only need a free slot.
		keepsPlace := inProgress || (hasChat || warm) && !podPending
		if pod == nil {
			// Pilots are outside the run capacity: one per planned
			// milestone, light model, no builds or pushes, and an answer
			// on the Desk must not wait behind an implementer.
			if task.Spec.Type != aiv1.TaskTypeCoordinate {
				q, err := r.queueCheck(ctx, &task, lc.MaxRunsPerTask)
				if err != nil {
					return ctrl.Result{}, err
				}
				if keepsPlace {
					q.ahead = nil
				}
				if !q.admit(int(spec.MaxConcurrentRuns)) {
					task.Status.Phase = aiv1.TaskPhaseQueued
					task.Status.Message = queueMessage(q.running, spec.MaxConcurrentRuns, q.ahead)
					result.RequeueAfter = queueRetry
					break
				}
			}
			newPod := buildPodWithBroker(&task, spec, r.DeskURL, r.crossRepoLists(), r.AgentLanguage, projectGitIdentity(&project), r.PilotRead, r.Broker)
			if err := brokerPodError(newPod); err != nil {
				return ctrl.Result{}, err
			}
			// Pilots stay outside the fit check, as outside the queue.
			if task.Spec.Type != aiv1.TaskTypeCoordinate {
				if ok, msg, node := r.roomCheck(ctx, &task, pvc, newPod); !ok {
					setQueuedForRoom(req.NamespacedName, node)
					roomRefused = true
					// A task that keeps its place stays Running, so it still
					// holds its slot while it waits for room.
					task.Status.Phase = aiv1.TaskPhaseQueued
					if keepsPlace {
						task.Status.Phase = aiv1.TaskPhaseRunning
					}
					task.Status.Message = msg
					result.RequeueAfter = queueRetry
					break
				}
			}
			pod = newPod
			if err := controllerutil.SetControllerReference(&task, pod, r.Scheme); err != nil {
				return ctrl.Result{}, err
			}
			logger.Info("starting agent pod", "pod", pod.Name)
			if err := r.Create(ctx, pod); err != nil && !apierrors.IsAlreadyExists(err) {
				return ctrl.Result{}, r.leaveQueue(ctx, &task, orig, err)
			}
			// The tool call of the pod before (a restart) ended with it: it
			// must not look overdue until the new runner reports its own.
			task.Status.Run.Activity = nil
		}
		task.Status.Phase = aiv1.TaskPhaseRunning
		if podPending && !budgetWait {
			task.Status.Message = fmt.Sprintf("run %d requested", task.Spec.RunRequest)
		} else if hasChat {
			task.Status.Message = "answering chat"
		} else {
			task.Status.Message = "starting pod, kept warm until " + warmUntil.UTC().Format(time.RFC3339)
		}

	case pod != nil:
		// After a failed run the pod stays longer, so its logs can be read.
		if task.Status.Run.LastResult == aiv1.RunResultFailed && idleTimeout < failedRunIdleTimeout {
			idleTimeout = failedRunIdleTimeout
		}
		// After a chat turn the pod stays at least chatIdleTimeout from
		// lastTurnTime (instead of only idleTimeout from the last run).
		chatKeeps := false
		chatIdleFor, chatTimeout := time.Duration(0), time.Duration(0)
		if chat := task.Status.Chat; chat != nil && chat.LastTurnTime != nil {
			chatTimeout = lc.ChatIdleTimeout.Duration
			chatIdleFor = now.Sub(chat.LastTurnTime.Time)
			chatKeeps = chatIdleFor < chatTimeout
		}
		idleExpired := idleFor >= idleTimeout && !chatKeeps && !warm
		if !blocked && !task.Spec.Suspend && idleExpired {
			// The cache can lag behind a run request or chat message that
			// came in just now: check the API server before stopping the pod.
			if fresh, err := r.freshNeedsPod(ctx, &task, now, lc.ChatIdleTimeout.Duration, capHeld); err != nil {
				return ctrl.Result{}, err
			} else if fresh {
				return ctrl.Result{RequeueAfter: time.Second}, nil
			}
		}
		if blocked || task.Spec.Suspend || idleExpired {
			logger.Info("hibernating agent pod", "pod", pod.Name, "idleFor", idleFor.Round(time.Second))
			if err := r.Delete(ctx, pod); client.IgnoreNotFound(err) != nil {
				return ctrl.Result{}, err
			}
			pod = nil
			if inProgress {
				// Suspended mid-run on purpose: the run starts again when
				// resumed, but not as an interruption.
				task.Status.Run.ActiveRunRequest = task.Status.Run.ObservedRunRequest
			}
			task.Status.Phase = aiv1.TaskPhaseHibernated
			task.Status.Message = "pod stopped, workspace kept"
			result.RequeueAfter = remaining(lc.RetentionPeriod.Duration, idleFor)
		} else {
			task.Status.Phase = aiv1.TaskPhaseIdle
			task.Status.Message = "waiting for input"
			result.RequeueAfter = remaining(idleTimeout, idleFor)
			if chatKeeps {
				if d := remaining(chatTimeout, chatIdleFor); idleFor >= idleTimeout || d < result.RequeueAfter {
					result.RequeueAfter = d
				}
			}
			// Requeue at warmUntil, so the pod hibernates once it passes.
			if d := warmUntil.Sub(now) + time.Second; warm && (idleFor >= idleTimeout && !chatKeeps || d < result.RequeueAfter) {
				result.RequeueAfter = d
			}
		}

	case pvc != nil:
		if idleFor >= lc.RetentionPeriod.Duration {
			logger.Info("archiving workspace", "pvc", pvc.Name, "idleFor", idleFor.Round(time.Second))
			if err := r.Delete(ctx, pvc); client.IgnoreNotFound(err) != nil {
				return ctrl.Result{}, err
			}
			pvc = nil
			task.Status.Phase = aiv1.TaskPhaseArchived
			task.Status.Message = "workspace deleted; the next run starts from a fresh clone"
		} else {
			task.Status.Phase = aiv1.TaskPhaseHibernated
			task.Status.Message = "pod stopped, workspace kept"
			result.RequeueAfter = remaining(lc.RetentionPeriod.Duration, idleFor)
		}

	default:
		if task.Status.Run.RunCount > 0 {
			task.Status.Phase = aiv1.TaskPhaseArchived
		} else {
			task.Status.Phase = aiv1.TaskPhasePending
		}
	}
	// Only the runner sets the current step and the activity; a run cut off
	// together with its pod (suspend, eviction) would leave them behind.
	if pod == nil {
		task.Status.Run.CurrentStep = ""
		task.Status.Run.CurrentStepSince = nil
		task.Status.Run.Activity = nil
	}

	if waiting && !blocked && !task.Spec.Suspend {
		task.Status.Phase = aiv1.TaskPhaseWaiting
		reason := "agent ran out of memory, more memory"
		if task.Status.Run.BlockReason == aiv1.BlockGitLab {
			reason = "GitLab rate limit"
		} else if l, limited := task.Status.Run.DeferringLimit(); limited {
			reason = fmt.Sprintf("%s usage limit", l.Engine)
		}
		task.Status.Message = fmt.Sprintf("%s; retrying at %s", reason, task.Status.Run.DeferredUntil.UTC().Format(time.RFC3339))
		if c, held := project.Status.UsageCapHold(now); capHeld && held {
			task.Status.Message = usageCapMessage(c)
		}
		if retry := waitFor + time.Second; result.RequeueAfter == 0 || retry < result.RequeueAfter {
			result.RequeueAfter = retry
		}
	}
	if budgetWait && !hasChat && !blocked && !task.Spec.Suspend {
		task.Status.Phase = aiv1.TaskPhaseWaiting
		task.Status.Message = "the budget is used; the run continues once it is raised"
	}
	if blocked {
		task.Status.Phase = aiv1.TaskPhaseBlocked
		task.Status.Message = fmt.Sprintf("reached maxRunsPerTask (%d); raise the limit or reset the task", lc.MaxRunsPerTask)
	}
	// Stall check. An overdue tool call is looked for on every reconcile; the
	// logs are read once per stallCheckInterval, only for runs older than
	// lifecycle.stallAfter.
	if !inProgress {
		meta.RemoveStatusCondition(&task.Status.Conditions, aiv1.ConditionStalled)
		r.stallChecked.Delete(task.UID)
	} else if r.Logs != nil {
		if c := meta.FindStatusCondition(task.Status.Conditions, aiv1.ConditionStalled); c != nil && c.LastTransitionTime.Time.Before(lastActivity) {
			// Found before the run started again (a restart): a stall of the
			// new attempt is a new one, with its own start.
			meta.RemoveStatusCondition(&task.Status.Conditions, aiv1.ConditionStalled)
		}
		next := lc.StallCheckInterval.Duration
		if task.Status.Phase == aiv1.TaskPhaseRunning && pod != nil {
			overdue, in := checkOverdue(&task, pod, now)
			if in > 0 {
				next = min(next, in)
			}
			if !overdue && idleFor >= lc.StallAfter.Duration && r.stallCheckDue(task.UID, now, lc.StallCheckInterval.Duration) {
				r.checkStall(ctx, &task, pod, lastActivity, now, lc.StallAfter.Duration)
			}
		}
		if result.RequeueAfter == 0 || next < result.RequeueAfter {
			result.RequeueAfter = next
		}
	}
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:    "Blocked",
		Status:  boolCondition(blocked),
		Reason:  map[bool]string{true: "MaxRunsReached", false: "WithinLimits"}[blocked],
		Message: fmt.Sprintf("%d of %d runs used", task.Status.Run.RunCount, lc.MaxRunsPerTask),
	})

	if pod != nil && pod.Status.Phase == corev1.PodPending {
		// A raised memory request may fit no node: say so instead of waiting
		// silently.
		for _, c := range pod.Status.Conditions {
			if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse && c.Reason == corev1.PodReasonUnschedulable {
				task.Status.Message = "agent pod cannot be scheduled: " + c.Message
			}
		}
	}
	task.Status.PodName = ""
	if pod != nil {
		task.Status.PodName = pod.Name
	}
	task.Status.WorkspaceClaimName = ""
	if pvc != nil {
		task.Status.WorkspaceClaimName = pvc.Name
	}
	if !roomRefused {
		clearQueuedForRoom(req.NamespacedName)
	}
	if task.Status.Phase != aiv1.TaskPhaseQueued {
		task.Status.QueuedAt = nil
	} else if task.Status.QueuedAt == nil {
		task.Status.QueuedAt = &metav1.Time{Time: now}
	}
	return result, r.patchStatus(ctx, &task, orig)
}

// projectSpec is the project's spec with defaults and the operator's agent image
// and log level filled in.
func (r *AgentTaskReconciler) projectSpec(project *aiv1.AgentProject) aiv1.AgentProjectSpec {
	spec := project.Spec.WithDefaults()
	if spec.Agents.Image == "" {
		spec.Agents.Image = r.DefaultAgentImage
	}
	if spec.Agents.LogLevel == "" {
		spec.Agents.LogLevel = r.DefaultAgentLogLevel
	}
	return spec
}

func (r *AgentTaskReconciler) now() time.Time { return nowOr(r.Now) }

// nowOr is now (a clock that tests set), or the wall clock if now is nil.
func nowOr(now func() time.Time) time.Time {
	if now != nil {
		return now()
	}
	return time.Now()
}

// remaining returns how long until limit is reached, with a small floor so the
// controller never spins.
func remaining(limit, elapsed time.Duration) time.Duration {
	d := max(limit-elapsed, 5*time.Second)
	return d + time.Second
}

func boolCondition(b bool) metav1.ConditionStatus {
	if b {
		return metav1.ConditionTrue
	}
	return metav1.ConditionFalse
}

func (r *AgentTaskReconciler) patchStatus(ctx context.Context, task, orig *aiv1.AgentTask) error {
	err := r.Status().Patch(ctx, task, client.MergeFrom(orig))
	if apierrors.IsNotFound(err) {
		clearTaskStalled(task.Namespace, task.Name)
		return nil
	}
	if err != nil {
		// stallCheckDue already counted this reconcile; clear so a retry can
		// re-check instead of waiting a full StallCheckInterval.
		r.stallChecked.Delete(task.UID)
		return err
	}
	syncTaskStalledMetric(task)
	return nil
}

func (r *AgentTaskReconciler) getPod(ctx context.Context, task *aiv1.AgentTask) (*corev1.Pod, error) {
	var pod corev1.Pod
	err := r.Get(ctx, types.NamespacedName{Namespace: task.Namespace, Name: task.Name}, &pod)
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !metav1.IsControlledBy(&pod, task) {
		return nil, fmt.Errorf("pod %s exists but is not owned by task %s", pod.Name, task.Name)
	}
	if !pod.DeletionTimestamp.IsZero() {
		return nil, nil
	}
	return &pod, nil
}

func (r *AgentTaskReconciler) getClaim(ctx context.Context, task *aiv1.AgentTask) (*corev1.PersistentVolumeClaim, error) {
	var pvc corev1.PersistentVolumeClaim
	err := r.Get(ctx, types.NamespacedName{Namespace: task.Namespace, Name: naming.Workspace(task.Name)}, &pvc)
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !pvc.DeletionTimestamp.IsZero() {
		return nil, nil
	}
	return &pvc, nil
}

// freshNeedsPod reports whether the task, read from the API server, needs its
// pod for a pending run, an in-progress run, or unanswered chat messages. A
// run the usage cap holds (capHeld) needs no pod.
func (r *AgentTaskReconciler) freshNeedsPod(ctx context.Context, task *aiv1.AgentTask, now time.Time, chatIdleTimeout time.Duration, capHeld bool) (bool, error) {
	if r.APIReader == nil {
		return false, nil
	}
	var fresh aiv1.AgentTask
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(task), &fresh); err != nil {
		return false, client.IgnoreNotFound(err)
	}
	return fresh.RunPending() && !fresh.Spec.BudgetStop && !capHeld ||
		fresh.Status.Run.ActiveRunRequest > fresh.Status.Run.ObservedRunRequest ||
		fresh.HasChatTurns() ||
		now.Before(fresh.WarmUntil(chatIdleTimeout)), nil
}

// runInProgress checks with the API server whether the runner is in a run;
// the cache can lag behind the runner starting one.
func (r *AgentTaskReconciler) runInProgress(ctx context.Context, task *aiv1.AgentTask) (bool, error) {
	if r.APIReader == nil {
		return task.Status.Run.ActiveRunRequest > task.Status.Run.ObservedRunRequest, nil
	}
	var fresh aiv1.AgentTask
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(task), &fresh); err != nil {
		return false, client.IgnoreNotFound(err)
	}
	return fresh.Status.Run.ActiveRunRequest > fresh.Status.Run.ObservedRunRequest, nil
}

// tasksOfProject maps an AgentProject to its tasks, so changes to the project
// (limits, suspend, images) take effect without waiting for a task event.
func (r *AgentTaskReconciler) tasksOfProject(ctx context.Context, obj client.Object) []reconcile.Request {
	return tasksOfProject(ctx, r.Client, obj)
}

func tasksOfProject(ctx context.Context, c client.Client, obj client.Object) []reconcile.Request {
	var tasks aiv1.AgentTaskList
	if err := c.List(ctx, &tasks, client.InNamespace(obj.GetNamespace()), client.MatchingLabels{LabelProject: obj.GetName()}); err != nil {
		log.FromContext(ctx).Error(err, "listing tasks of project", "project", obj.GetName())
		return nil
	}
	reqs := make([]reconcile.Request, 0, len(tasks.Items))
	for _, t := range tasks.Items {
		reqs = append(reqs, reconcile.Request{Namespace: t.Namespace, Name: t.Name})
	}
	return reqs
}

// SetupWithManager registers the controller.
func (r *AgentTaskReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// The fit check reads the pods of a node (and the unbound ones, "").
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &corev1.Pod{}, podNodeNameField, indexPodNodeName); err != nil {
		return err
	}
	return ctrl.NewControllerManagedBy(mgr).
		For(&aiv1.AgentTask{}).
		Owns(&corev1.Pod{}).
		Owns(&corev1.PersistentVolumeClaim{}).
		Watches(&aiv1.AgentProject{}, handler.EnqueueRequestsFromMapFunc(r.tasksOfProject),
			builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("agenttask").
		Complete(r)
}

// agentTermination returns how the agent container of pod last stopped, if
// it did.
func agentTermination(pod *corev1.Pod) *aiv1.ContainerTermination {
	if pod == nil {
		return nil
	}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name != AgentContainer {
			continue
		}
		term := cs.State.Terminated
		if term == nil {
			term = cs.LastTerminationState.Terminated
		}
		if term == nil {
			return nil
		}
		t := &aiv1.ContainerTermination{Reason: term.Reason, ExitCode: term.ExitCode, Restarts: cs.RestartCount}
		if !term.FinishedAt.IsZero() {
			t.FinishedAt = &metav1.Time{Time: term.FinishedAt.Time}
		}
		for _, c := range pod.Spec.Containers {
			if q, ok := c.Resources.Limits[corev1.ResourceMemory]; ok && c.Name == AgentContainer {
				t.MemoryLimit = q.String()
			}
		}
		return t
	}
	return nil
}

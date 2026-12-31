package controller

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/source"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/webhook"
)

const (
	// ciJobsEvery is the least time between two writes of one AgentTask.
	ciJobsEvery = 5 * time.Second
	// ciJobsRetry is when a write that lost a race is tried again.
	ciJobsRetry = 500 * time.Millisecond
	// ciJobsWait is how long the jobs of a pipeline no task has are kept.
	ciJobsWait = 10 * time.Minute
	// ciJobsListTimeout bounds a listing: one worker does all the writes.
	ciJobsListTimeout = 15 * time.Second
	// The bounds on pipelines no task has: anyone with a hook's secret can
	// name new ones. Those of tasks are bounded by the tasks.
	// Both bounds of a namespace are a fifth of those in all, so one cannot
	// take the room of the others.
	ciJobsUnknownPerNamespace     = 100
	ciJobsUnknownJobsPerNamespace = 4000
	ciJobsUnknown                 = 500
	ciJobsUnknownJobs             = 20000
)

// ciJobWrites counts the recorder's status patches of AgentTasks by result.
var ciJobWrites = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "ai_operator_ci_job_writes_total",
	Help: "Writes of a pipeline's jobs to an AgentTask by result (written, conflict, failed)",
}, []string{"result"})

func init() {
	metrics.Registry.MustRegister(ciJobWrites)
}

// ciPipeline names a pipeline as one namespace knows it: an event counts only
// for the tasks of the namespace whose webhook secret signed it.
type ciPipeline struct {
	namespace, project string // project normalized
	id                 int64
}

// CIJobsReconciler records the jobs of the pipelines of AgentTasks (their
// own, their companions' and their releases') from GitLab's job events. It
// writes jobs and nothing else of the status, with an optimistic lock, so it
// gives way to the CI loop; and it runs on every change of a task, so jobs a
// patch of the CI loop overwrote with an older list come back.
//
// The jobs are for people to look at: nothing decides by them.
type CIJobsReconciler struct {
	client.Client
	// GitLab makes the client of an AgentProject, for the listings.
	GitLab func(ctx context.Context, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec) (gitlab.API, error)
	Now    func() time.Time

	wakes chan event.GenericEvent

	mu        sync.Mutex
	started   time.Time
	pipelines map[ciPipeline]*ciPipelineJobs
	// owners are the tasks that have a pipeline; tasks is the way back, with
	// whether the task saw the pipeline ended.
	owners  map[ciPipeline]map[types.NamespacedName]bool
	tasks   map[types.NamespacedName]map[ciPipeline]bool
	written map[types.NamespacedName]time.Time
}

var _ webhook.JobSink = (*CIJobsReconciler)(nil)

// NewCIJobsReconciler returns a recorder that lists jobs with the GitLab
// clients of projects.
func NewCIJobsReconciler(c client.Client, projects *AgentProjectReconciler) *CIJobsReconciler {
	return &CIJobsReconciler{Client: c, GitLab: projects.gitlabClient, Now: projects.Now,
		wakes:     make(chan event.GenericEvent, 1024),
		pipelines: map[ciPipeline]*ciPipelineJobs{}, owners: map[ciPipeline]map[types.NamespacedName]bool{},
		tasks: map[types.NamespacedName]map[ciPipeline]bool{}, written: map[types.NamespacedName]time.Time{}}
}

// SetupWithManager registers the controller. One worker (the default) is
// enough, and only the leader runs it, like the receiver.
func (r *CIJobsReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&aiv1.AgentTask{}).
		Watches(&aiv1.AgentProject{}, handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []ctrl.Request {
			return tasksOfProject(ctx, r.Client, obj)
		}), builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		WatchesRawSource(source.Channel(r.wakes, &handler.EnqueueRequestForObject{})).
		Named("cijobs").
		Complete(r)
}

// start returns the time since which the recorder sees the events, setting it
// at its first use: a replica may wait long to lead.
func (r *CIJobsReconciler) start(now time.Time) time.Time {
	if r.started.IsZero() {
		r.started = now
	}
	return r.started
}

// RecordJob takes a job event and wakes the tasks that have its pipeline. It
// never blocks: the receiver answers GitLab after it.
func (r *CIJobsReconciler) RecordJob(namespace, project string, ev webhook.JobEvent) webhook.JobResult {
	now := nowOr(r.Now)
	key := ciPipeline{namespace, project, ev.PipelineID}
	r.mu.Lock()
	defer r.mu.Unlock()
	started, owners := r.start(now), r.owners[key]
	if len(owners) == 0 {
		r.sweep(now)
	}
	p := r.pipelines[key]
	if len(owners) == 0 && !r.room(key, p, ev.ID) {
		return webhook.JobDropped
	}
	if p == nil {
		p = &ciPipelineJobs{}
		r.pipelines[key] = p
	}
	result := p.event(ev, now, started)
	for n := range owners {
		select {
		case r.wakes <- event.GenericEvent{Object: &aiv1.AgentTask{Namespace: n.Namespace, Name: n.Name}}:
		default: // the next event or change of the task writes it
		}
	}
	if len(owners) == 0 && result == webhook.JobRecorded {
		return webhook.JobWaiting
	}
	return result
}

// sweep forgets the pipelines no task has got in ciJobsWait.
func (r *CIJobsReconciler) sweep(now time.Time) {
	for key, p := range r.pipelines {
		if len(r.owners[key]) == 0 && now.Sub(p.first) >= ciJobsWait {
			delete(r.pipelines, key)
		}
	}
}

// room reports whether job id of the pipeline key, which no task has and
// whose jobs are p (nil: new), stays within the bounds.
func (r *CIJobsReconciler) room(key ciPipeline, p *ciPipelineJobs, id int64) bool {
	if p != nil {
		if _, known := p.jobs[id]; known {
			return true
		}
	}
	pipelines, jobs := 0, 0       // in all
	ownPipelines, ownJobs := 0, 0 // of the namespace
	for k, o := range r.pipelines {
		if len(r.owners[k]) > 0 {
			continue
		}
		pipelines++
		jobs += len(o.jobs)
		if k.namespace == key.namespace {
			ownPipelines++
			ownJobs += len(o.jobs)
		}
	}
	ok := ownJobs < ciJobsUnknownJobsPerNamespace && jobs < ciJobsUnknownJobs
	if p == nil {
		return ok && ownPipelines < ciJobsUnknownPerNamespace && pipelines < ciJobsUnknown
	}
	p.missed = p.missed || !ok
	return ok
}

// ciJobsSlot is where a task keeps the jobs of one of its pipelines.
type ciJobsSlot struct {
	key   ciPipeline
	jobs  **aiv1.CIJobs
	ended bool
}

// ciJobsSlots are the places for jobs in task, whose project is home. Jobs
// that have no place are removed: those of a pipeline the object no longer
// has, and those of a release that did not fail but ended.
func ciJobsSlots(task *aiv1.AgentTask, home string) []ciJobsSlot {
	var out []ciJobsSlot
	add := func(project string, id int64, jobs **aiv1.CIJobs, ended bool) {
		*jobs = (*jobs).Of(id)
		if id != 0 {
			out = append(out, ciJobsSlot{ciPipeline{task.Namespace, aiv1.NormalizeProject(project), id}, jobs, ended})
		}
	}
	over := func(s aiv1.CIState) bool { return s.Final() || s == aiv1.CIStateFixing }
	if ci := task.Status.CI; ci != nil {
		add(home, ci.PipelineID, &ci.Jobs, over(ci.State))
		for i := range ci.Companions {
			c := &ci.Companions[i]
			add(c.Project, c.PipelineID, &c.Jobs, over(c.State))
		}
	}
	if ap := task.Status.Autopilot; ap != nil {
		for i := range ap.Releases {
			rec := &ap.Releases[i]
			if rec.State.Ended() && rec.State != aiv1.ReleaseFailed {
				rec.Jobs = nil
				continue
			}
			add(home, rec.PipelineID, &rec.Jobs, rec.State == aiv1.ReleaseFailed)
		}
	}
	return out
}

// own notes which pipelines task n has, and forgets those no task has now.
func (r *CIJobsReconciler) own(n types.NamespacedName, slots []ciJobsSlot, now time.Time) {
	had, has := r.tasks[n], map[ciPipeline]bool{}
	for _, s := range slots {
		has[s.key] = has[s.key] || s.ended
		if r.owners[s.key] == nil {
			r.owners[s.key] = map[types.NamespacedName]bool{}
		}
		r.owners[s.key][n] = true
	}
	for key, ended := range has {
		p := r.pipelines[key]
		if p == nil {
			continue
		}
		// Only this task's own turn back counts: another task can be slower
		// to see the same end.
		if ended || had[key] {
			p.setEnded(ended, now)
		}
	}
	for key := range had {
		if _, still := has[key]; still {
			continue
		}
		delete(r.owners[key], n)
		if len(r.owners[key]) == 0 {
			delete(r.owners, key)
			delete(r.pipelines, key)
		}
	}
	if len(has) == 0 {
		delete(r.tasks, n)
		return
	}
	r.tasks[n] = has
}

// Reconcile brings the jobs in the status of one AgentTask up to date.
func (r *CIJobsReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	n := req.NamespacedName
	var task aiv1.AgentTask
	if err := r.Get(ctx, n, &task); err != nil {
		if apierrors.IsNotFound(err) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.own(n, nil, nowOr(r.Now))
			delete(r.written, n)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	var project aiv1.AgentProject
	if err := r.Get(ctx, types.NamespacedName{Namespace: task.Namespace, Name: task.Spec.ProjectRef}, &project); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	spec := project.Spec.WithDefaults()
	orig := task.DeepCopy()
	var slots []ciJobsSlot
	if spec.Webhook.WantsJobEvents() {
		slots = ciJobsSlots(&task, spec.GitLab.Project)
	} else {
		task.Status.DropJobs()
	}

	next := r.update(n, slots, func(key ciPipeline) ([]gitlab.Job, error) { return r.listJobs(ctx, &project, spec, key) })
	now := nowOr(r.Now)
	if equality.Semantic.DeepEqual(orig.Status, task.Status) {
		return requeueAt(next, now), nil
	}
	if due := r.written[n].Add(ciJobsEvery); now.Before(due) {
		return requeueAt(earliest(next, due), now), nil
	}
	err := r.Status().Patch(ctx, &task, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
	switch {
	case err == nil:
		ciJobWrites.WithLabelValues("written").Inc()
		r.written[n] = now
		return requeueAt(next, now), nil
	case apierrors.IsConflict(err):
		ciJobWrites.WithLabelValues("conflict").Inc()
		return ctrl.Result{RequeueAfter: ciJobsRetry}, nil
	case apierrors.IsNotFound(err):
		return ctrl.Result{}, nil
	}
	ciJobWrites.WithLabelValues("failed").Inc()
	return ctrl.Result{}, err
}

// update sets the jobs of slots, those of task n, to what the recorder knows,
// with a listing where one is due, and returns when to look again.
func (r *CIJobsReconciler) update(n types.NamespacedName, slots []ciJobsSlot, list func(ciPipeline) ([]gitlab.Job, error)) (next time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := nowOr(r.Now)
	r.start(now)
	r.sweep(now)
	for _, s := range slots {
		if p := r.pipelines[s.key]; p != nil {
			p.seed(*s.jobs, now)
		} else if j := *s.jobs; j != nil && j.Running+j.Waiting > 0 {
			// After a restart. A list without an open job stays as it is until
			// an event comes, so finished tasks take no memory.
			p = &ciPipelineJobs{}
			p.seed(j, now)
			r.pipelines[s.key] = p
		}
	}
	r.own(n, slots, now)
	for _, s := range slots {
		p := r.pipelines[s.key]
		if p == nil {
			continue
		}
		due, again := p.tick(now)
		if due {
			r.mu.Unlock() // the events go on meanwhile
			jobs, err := list(s.key)
			r.mu.Lock()
			asked := now
			now = nowOr(r.Now)
			if err == nil {
				p.listed(jobs, asked, now)
			} else {
				code := gitlab.StatusCode(err)
				p.listFailed(now, code == http.StatusForbidden || code == http.StatusNotFound)
			}
			_, again = p.tick(now)
		}
		*s.jobs = p.list(s.key.id)
		next = earliest(next, again)
	}
	return next
}

// listJobs asks GitLab for the jobs of a pipeline, as the project's bot.
func (r *CIJobsReconciler) listJobs(ctx context.Context, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec, key ciPipeline) ([]gitlab.Job, error) {
	ctx, cancel := context.WithTimeout(gitlab.WithPriority(ctx, gitlab.Background), ciJobsListTimeout)
	defer cancel()
	logger := log.FromContext(ctx).WithValues("project", key.project, "pipeline", key.id)
	gl, err := r.GitLab(ctx, project, spec)
	if err != nil {
		logger.Info("No GitLab client to list a pipeline's jobs", "error", err.Error())
		return nil, err
	}
	defer countGitLabRequests(project.Name, gl)
	jobs, err := gl.ListPipelineJobs(ctx, key.project, key.id, "")
	if err != nil {
		logger.Info("Listing a pipeline's jobs failed", "error", err.Error())
	}
	return jobs, err
}

// earliest is the earlier of two times, of which a zero one is none.
func earliest(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

func requeueAt(at, now time.Time) ctrl.Result {
	if at.IsZero() {
		return ctrl.Result{}
	}
	return ctrl.Result{RequeueAfter: max(at.Sub(now), time.Millisecond)}
}

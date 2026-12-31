package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/prometheus/client_golang/prometheus/testutil"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/webhook"
)

// recorderEnv is a project env with a webhook receiver and the recorder
// behind it. run plays the controller: changed tasks, wakes and requeues.
type recorderEnv struct {
	*projectEnv
	rec    *CIJobsReconciler
	hook   *webhook.Receiver
	now    time.Time
	due    map[types.NamespacedName]time.Time
	seen   map[types.NamespacedName]string
	writes []time.Time // of the recorder
	woken  int
}

func newRecorderEnv(t *testing.T) *recorderEnv {
	t.Helper()
	e := &recorderEnv{projectEnv: newCIEnv(t, "sha1"), now: ciT0}
	e.r.Now = func() time.Time { return e.now }
	for _, namespace := range []string{ns, "other"} {
		secret := &corev1.Secret{Name: "hook", Namespace: namespace, Data: map[string][]byte{"token": []byte("secret-" + namespace)}}
		if err := e.c.Create(e.ctx, secret); err != nil {
			t.Fatal(err)
		}
	}
	e.setWebhook(func(w *aiv1.WebhookSpec) { w.SecretRef = &corev1.SecretKeySelector{Name: "hook", Key: "token"} })
	e.restart()
	return e
}

// restart is a new operator on the same objects.
func (e *recorderEnv) restart() {
	e.rec = NewCIJobsReconciler(e.c, e.r)
	e.hook = &webhook.Receiver{Reader: e.c, Jobs: e.rec, Log: logr.Discard(), Wake: func(types.NamespacedName) { e.woken++ }}
	e.due, e.seen = map[types.NamespacedName]time.Time{}, map[types.NamespacedName]string{}
	e.run(0)
}

// run lets seconds pass, at least the present moment.
func (e *recorderEnv) run(seconds int) {
	e.t.Helper()
	for s := 0; ; s++ {
		for busy := true; busy; {
			busy = false
			for len(e.rec.wakes) > 0 {
				ev := <-e.rec.wakes
				e.due[client.ObjectKeyFromObject(ev.Object)] = e.now
			}
			var list aiv1.AgentTaskList
			if err := e.c.List(e.ctx, &list); err != nil {
				e.t.Fatal(err)
			}
			for i := range list.Items {
				if n := client.ObjectKeyFromObject(&list.Items[i]); e.seen[n] != list.Items[i].ResourceVersion {
					e.seen[n], e.due[n] = list.Items[i].ResourceVersion, e.now
				}
			}
			for n, at := range e.due {
				if at.After(e.now) {
					continue
				}
				busy = true
				delete(e.due, n)
				before := testutil.ToFloat64(ciJobWrites.WithLabelValues("written"))
				res, err := e.rec.Reconcile(e.ctx, ctrl.Request{NamespacedName: n})
				if err != nil {
					e.t.Fatal(err)
				}
				if testutil.ToFloat64(ciJobWrites.WithLabelValues("written")) > before {
					e.writes = append(e.writes, e.now)
				}
				if res.RequeueAfter > 0 {
					e.due[n] = e.now.Add(res.RequeueAfter)
				}
			}
		}
		if s == seconds {
			return
		}
		e.now = e.now.Add(time.Second)
	}
}

// deliver sends the job event of a job that got its status now to the
// receiver, signed by namespace.
func (e *recorderEnv) deliver(namespace, project string, pipeline, id int64, name, status string) {
	e.t.Helper()
	at := e.now.Format(time.RFC3339Nano)
	m := map[string]any{"object_kind": "build", "pipeline_id": pipeline, "build_id": id, "build_name": name, "build_stage": "test",
		"build_status": status, "build_created_at": at, "build_status_changed_at": at, "runner": nil, "project": map[string]any{"path_with_namespace": project}}
	if status == "running" || status == "success" || status == "failed" {
		m["build_started_at"] = at
	}
	if status == "success" || status == "failed" {
		m["build_finished_at"] = at
	}
	b, _ := json.Marshal(m)
	req := httptest.NewRequest(http.MethodPost, webhook.Path, strings.NewReader(string(b)))
	req.Header.Set("X-Gitlab-Event", "Job Hook")
	req.Header.Set("X-Gitlab-Token", "secret-"+namespace)
	rec := httptest.NewRecorder()
	e.hook.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		e.t.Fatalf("status %d", rec.Code)
	}
}

func (e *recorderEnv) job(pipeline, id int64, name, status string) {
	e.t.Helper()
	e.deliver(ns, "group/app", pipeline, id, name, status)
}

// pipeline is a running pipeline of the pushed commit the CI loop follows.
func (e *recorderEnv) pipeline(jobs ...gitlab.Job) int64 {
	e.t.Helper()
	id := e.gl.AddPipeline("sha1", "agent/42", "running", jobs...)
	e.reconcile()
	if ci := e.ciTask().Status.CI; ci == nil || ci.PipelineID != id {
		e.t.Fatalf("CI %+v", ci)
	}
	e.gl.JobLists = nil
	e.run(1)
	return id
}

func (e *recorderEnv) setStatus(name string, edit func(*aiv1.AgentTaskStatus)) {
	e.t.Helper()
	t := e.tasks()[name]
	edit(&t.Status)
	if err := e.c.Status().Update(e.ctx, &t); err != nil {
		e.t.Fatal(err)
	}
}

func (e *recorderEnv) jobs() string { return showCounts(e.ciTask().Status.CI.Jobs) }

func showCounts(j *aiv1.CIJobs) string { c, _, _ := strings.Cut(showJobs(j), " |"); return c }

func (e *recorderEnv) want(what, got, want string) {
	e.t.Helper()
	if got != want {
		e.t.Fatalf("%s: jobs %q, want %q", what, got, want)
	}
}

func (e *recorderEnv) wantLists(want ...string) {
	e.t.Helper()
	if !slices.Equal(e.gl.JobLists, want) {
		e.t.Fatalf("listings %v, want %v", e.gl.JobLists, want)
	}
}

// A pipeline of 12 jobs, from the receiver to the stored task: no request to
// GitLab but one at its end, for the job that has no event, no sync, and at
// most one write in 5 seconds.
func TestCIJobsOfAPipeline(t *testing.T) {
	e := newRecorderEnv(t)
	pid := e.pipeline()
	state := e.ciTask().Status.CI
	for id := range int64(12) {
		e.job(pid, id+1, fmt.Sprint("job", id+1), "created")
	}
	e.run(6)
	e.want("created", e.jobs(), "Waiting:12")
	for id := range int64(11) {
		for _, status := range []string{"pending", "running", "success"} {
			if status == "success" && id == 4 {
				status = "failed"
			}
			e.job(pid, id+1, fmt.Sprint("job", id+1), status)
			e.run(1)
		}
		if id == 5 {
			e.run(5)
			e.want("in the middle", e.jobs(), "Failed:1 Waiting:6 Passed:5")
		}
	}
	e.run(6)
	e.want("before the end", e.jobs(), "Failed:1 Waiting:1 Passed:10")
	e.wantLists()
	if now := e.ciTask().Status.CI; now.State != state.State || now.SHA != state.SHA {
		t.Fatalf("the recorder changed the CI state: %+v", now)
	}

	var end []gitlab.Job
	for id := range int64(12) {
		j := gitlab.Job{ID: id + 1, Name: fmt.Sprint("job", id+1), Status: "success", StartedAt: new(ciAt(float64(id))), FinishedAt: new(ciAt(float64(id + 1)))}
		if id == 11 {
			j = gitlab.Job{ID: 12, Name: "job12", Status: "manual"}
		}
		end = append(end, j)
	}
	e.gl.Jobs[pid] = end
	e.gl.SetPipelineStatus(pid, "success")
	e.reconcile()
	e.run(60)
	e.want("the end", e.jobs(), "Passed:11 NotRun:1")
	e.wantLists(fmt.Sprint(pid))
	if e.woken != 0 {
		t.Fatalf("job events woke the project %d times", e.woken)
	}
	for i := range e.writes[1:] {
		if gap := e.writes[i+1].Sub(e.writes[i]); gap < ciJobsEvery {
			t.Fatalf("two writes within %s", gap)
		}
	}
	// Nothing changes, nothing is written.
	n, now := len(e.writes), e.now
	e.now = ciAt(0.5) // an event of long ago comes late
	e.job(pid, 1, "job1", "running")
	e.now = now
	e.run(30)
	if len(e.writes) != n {
		t.Fatal("a write without a change")
	}
}

// After a restart in the middle, the next job event corrects the list.
func TestCIJobsAfterARestart(t *testing.T) {
	e := newRecorderEnv(t)
	pid := e.pipeline()
	for id := range int64(3) {
		e.job(pid, id+1, fmt.Sprint("job", id+1), "created")
	}
	e.job(pid, 1, "job1", "running")
	e.run(6)
	e.want("before", e.jobs(), "Running:1 Waiting:2")
	e.now = e.now.Add(time.Minute) // job1 and the start of job2 are missed
	e.restart()
	e.run(20)
	e.want("no event yet", e.jobs(), "Running:1 Waiting:2")
	e.wantLists()
	e.gl.Jobs[pid] = []gitlab.Job{{ID: 1, Name: "job1", Status: "success"}, {ID: 2, Name: "job2", Status: "success", FinishedAt: &e.now}, {ID: 3, Name: "job3", Status: "created"}}
	e.job(pid, 2, "job2", "success")
	e.run(6)
	e.want("after the next event", e.jobs(), "Waiting:1 Passed:2")
	e.wantLists(fmt.Sprint(pid))
}

// Companions and releases get theirs, and so do two tasks with one pipeline.
func TestCIJobsOfCompanionsAndReleases(t *testing.T) {
	e := newRecorderEnv(t)
	pid := e.pipeline()
	e.gl.AddIssue(43, "Other", "agent::working")
	e.reconcile()
	const other = "shop-43-other"
	e.setStatus(other, func(s *aiv1.AgentTaskStatus) {
		s.CI = &aiv1.CIStatus{SHA: "sha1", State: aiv1.CIStateRunning, PipelineID: pid, Companions: []aiv1.CompanionCI{
			{Project: "Acme/Infra", SHA: "c", State: aiv1.CIStateRunning, PipelineID: 900}}}
		s.Autopilot = &aiv1.AutopilotStatus{Releases: []aiv1.ReleaseRecord{{ID: 1, State: aiv1.ReleaseReleased, PipelineID: 800,
			Jobs: &aiv1.CIJobs{PipelineID: 800, Passed: 1}}, {ID: 2, State: aiv1.ReleaseRunning, PipelineID: 901}}}
	})
	infra := testProject()
	infra.Name, infra.Spec.GitLab.Project = "infra", "acme/infra"
	infra.Spec.Webhook.SecretRef = &corev1.SecretKeySelector{Name: "hook", Key: "token"}
	if err := e.c.Create(e.ctx, infra); err != nil {
		t.Fatal(err)
	}
	e.run(6)
	e.job(pid, 1, "a", "created")
	e.deliver(ns, "acme/infra", 900, 2, "b", "created")
	e.job(900, 9, "not the companion's", "created")
	e.job(901, 3, "tag", "created")
	e.run(6)
	st := e.tasks()[other].Status
	e.want("own", showJobs(st.CI.Jobs), "Waiting:1 | a#1=Waiting")
	e.want("the other task", e.jobs(), "Waiting:1")
	e.want("companion", showJobs(st.CI.Companions[0].Jobs), "Waiting:1 | b#2=Waiting")
	e.want("released", showJobs(st.Autopilot.Releases[0].Jobs), "")
	e.want("release", showJobs(st.Autopilot.Releases[1].Jobs), "Waiting:1 | tag#3=Waiting")

	// The CI loop writes an older companion list and drops the jobs of a new
	// status: the recorder brings them back.
	e.setStatus(other, func(s *aiv1.AgentTaskStatus) { s.CI.Companions[0].Jobs, s.CI.Jobs = nil, nil })
	e.run(6)
	st = e.tasks()[other].Status
	e.want("companion again", showJobs(st.CI.Companions[0].Jobs), "Waiting:1 | b#2=Waiting")
	e.want("own again", showJobs(st.CI.Jobs), "Waiting:1 | a#1=Waiting")

	// A failed release lists what is open; a successful one drops its jobs.
	e.setStatus(other, func(s *aiv1.AgentTaskStatus) { s.Autopilot.Releases[1].State = aiv1.ReleaseFailed })
	e.gl.Jobs[901] = []gitlab.Job{{ID: 3, Name: "tag", Status: "failed"}}
	e.run(20)
	e.want("failed release", showCounts(e.tasks()[other].Status.Autopilot.Releases[1].Jobs), "Failed:1")
	e.wantLists("901")
	e.setStatus(other, func(s *aiv1.AgentTaskStatus) { s.Autopilot.Releases[1].State = aiv1.ReleaseReleased })
	e.run(20)
	e.want("released", showCounts(e.tasks()[other].Status.Autopilot.Releases[1].Jobs), "")
	e.wantLists("901")
}

// Events before the pipeline is known wait, for 10 minutes.
func TestCIJobsEarlyEvents(t *testing.T) {
	for wait, want := range map[int]string{60: "Waiting:1", 601: ""} {
		e := newRecorderEnv(t)
		pid := e.gl.AddPipeline("sha1", "agent/42", "running")
		e.run(1)
		e.job(pid, 1, "a", "created")
		e.run(wait)
		e.reconcile()
		e.run(1)
		e.want(fmt.Sprint(wait, "s"), e.jobs(), want)
	}
}

// A new push starts an empty list, and jobs of a pipeline the status no
// longer has are removed.
func TestCIJobsNewPush(t *testing.T) {
	e := newRecorderEnv(t)
	pid := e.pipeline()
	e.job(pid, 1, "a", "created")
	e.run(1)
	e.agentPushed("sha2", 0, 0)
	e.reconcile()
	e.run(6)
	e.want("a new push", e.jobs(), "")
	e.setStatus(ciTask, func(s *aiv1.AgentTaskStatus) {
		s.CI.PipelineID, s.CI.Jobs = 77, &aiv1.CIJobs{PipelineID: pid, Passed: 1}
	})
	e.run(6)
	e.want("another pipeline", e.jobs(), "")
	if len(e.rec.pipelines) != 0 {
		t.Fatalf("pipelines without a task: %v", e.rec.pipelines)
	}
}

// An event signed in one namespace changes no task of another.
func TestCIJobsStayInTheirNamespace(t *testing.T) {
	e := newRecorderEnv(t)
	pid := e.pipeline()
	foreign := testProject()
	foreign.Namespace = "other"
	foreign.Spec.Webhook.SecretRef = &corev1.SecretKeySelector{Name: "hook", Key: "token"}
	if err := e.c.Create(e.ctx, foreign); err != nil {
		t.Fatal(err)
	}
	e.deliver("other", "group/app", pid, 1, "forged", "failed")
	e.run(30)
	e.want("a foreign event", e.jobs(), "")
	e.wantLists()
}

func TestCIJobsOff(t *testing.T) {
	e := newRecorderEnv(t)
	pid := e.pipeline()
	e.job(pid, 1, "a", "created")
	e.run(6)
	e.want("on", e.jobs(), "Waiting:1")
	e.setWebhook(func(w *aiv1.WebhookSpec) { w.JobEvents = new(false) })
	e.due[types.NamespacedName{Namespace: ns, Name: ciTask}] = e.now // the watch on the project
	e.run(6)
	e.want("off", e.jobs(), "")
	e.job(pid, 1, "a", "running")
	e.run(6)
	e.want("an event while off", e.jobs(), "")
}

// A write that loses a race changes nothing of the other's and comes later.
func TestCIJobsConflict(t *testing.T) {
	e := newRecorderEnv(t)
	pid := e.pipeline()
	e.raceOnce(func(c client.Client, t *aiv1.AgentTask) error {
		t.Status.CI.State = aiv1.CIStateFailed
		return c.Status().Update(e.ctx, t)
	})
	e.rec.Client = e.r.Client
	conflicts, written := testutil.ToFloat64(ciJobWrites.WithLabelValues("conflict")), testutil.ToFloat64(ciJobWrites.WithLabelValues("written"))
	e.job(pid, 1, "a", "created")
	e.job(pid, 1, "a", "success")
	e.run(2)
	e.want("after the conflict", e.jobs(), "Passed:1")
	if e.ciState() != aiv1.CIStateFailed {
		t.Fatalf("the CI state was overwritten: %s", e.ciState())
	}
	if c, w := testutil.ToFloat64(ciJobWrites.WithLabelValues("conflict"))-conflicts, testutil.ToFloat64(ciJobWrites.WithLabelValues("written"))-written; c != 1 || w != 1 {
		t.Fatalf("%v conflicts, %v writes counted", c, w)
	}
}

// The bounds on pipelines no task has.
func TestCIJobsBounds(t *testing.T) {
	r := NewCIJobsReconciler(nil, &AgentProjectReconciler{Now: func() time.Time { return ciT0 }})
	record := func(namespace string, pipeline int64) webhook.JobResult {
		ev := jobEvent(1, "a", "created", 1)
		ev.PipelineID = pipeline
		return r.RecordJob(namespace, "g/p", ev)
	}
	for i := range int64(ciJobsUnknownPerNamespace) {
		if got := record("a", i+1); got != webhook.JobWaiting {
			t.Fatalf("pipeline %d: %s", i, got)
		}
	}
	if got := record("a", 9999); got != webhook.JobDropped {
		t.Fatalf("over the namespace's bound: %s", got)
	}
	if got := record("a", 1); got != webhook.JobStale {
		t.Fatalf("a known job: %s", got)
	}
	for i := range int64(ciJobsUnknown) {
		record(fmt.Sprint("n", i), 1)
	}
	if got := record("z", 1); got != webhook.JobDropped || len(r.pipelines) != ciJobsUnknown {
		t.Fatalf("over the bound in all: %s, %d pipelines", got, len(r.pipelines))
	}
	// A pipeline of a task is never refused.
	n := types.NamespacedName{Namespace: "z", Name: "t"}
	r.own(n, []ciJobsSlot{{key: ciPipeline{"z", "g/p", 1}}}, ciT0)
	if got := record("z", 1); got != webhook.JobRecorded || len(r.wakes) != 1 {
		t.Fatalf("a task's pipeline: %s, %d wakes", got, len(r.wakes))
	}
	r.own(n, nil, ciT0)
	r.sweep(ciT0.Add(ciJobsWait))
	if len(r.pipelines)+len(r.owners)+len(r.tasks) != 0 {
		t.Fatal("something is kept")
	}
}

// The jobs of one namespace's unknown pipelines leave the others their room.
func TestCIJobsBoundOfANamespace(t *testing.T) {
	r := NewCIJobsReconciler(nil, &AgentProjectReconciler{Now: func() time.Time { return ciT0 }})
	record := func(namespace string, pipeline, id int64) webhook.JobResult {
		ev := jobEvent(id, fmt.Sprint("job", id), "created", 1)
		ev.PipelineID = pipeline
		return r.RecordJob(namespace, "g/p", ev)
	}
	waiting := 0
	for pipeline := range int64(20) {
		for id := range int64(400) {
			if record("greedy", pipeline+1, id+1) == webhook.JobWaiting {
				waiting++
			}
		}
	}
	if waiting != ciJobsUnknownJobsPerNamespace {
		t.Fatalf("%d jobs kept, want %d", waiting, ciJobsUnknownJobsPerNamespace)
	}
	if got := record("greedy", 1, 401); got != webhook.JobDropped || !r.pipelines[ciPipeline{"greedy", "g/p", 1}].missed {
		t.Fatalf("one more job of a known pipeline: %s", got)
	}
	if got := record("modest", 1, 1); got != webhook.JobWaiting {
		t.Fatalf("another namespace: %s", got)
	}
}

// Events go on while the worker reads, lists and writes (go test -race).
func TestCIJobsConcurrentEvents(t *testing.T) {
	e := newRecorderEnv(t)
	pid := e.pipeline()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range int64(200) {
			for _, status := range []string{"running", "success"} {
				ev := jobEvent(i%40+1, fmt.Sprint("job", i%40), status, float64(i))
				ev.PipelineID = pid
				e.rec.RecordJob(ns, "group/app", ev)
			}
		}
	}()
	for busy := true; busy; {
		select {
		case <-done:
			busy = false
		default:
		}
		if _, err := e.rec.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: ciTask}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range int64(40) {
		e.gl.Jobs[pid] = append(e.gl.Jobs[pid], gitlab.Job{ID: i + 1, Name: fmt.Sprint("job", i), Status: "success"})
	}
	e.run(20)
	e.want("all", e.jobs(), "Passed:40")
}

// The controller registers with a manager.
func TestCIJobsSetup(t *testing.T) {
	mgr, err := ctrl.NewManager(&rest.Config{Host: "http://127.0.0.1:1"}, ctrl.Options{Scheme: testScheme(t), Metrics: metricsserver.Options{BindAddress: "0"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := NewCIJobsReconciler(mgr.GetClient(), &AgentProjectReconciler{Client: mgr.GetClient()}).SetupWithManager(mgr); err != nil {
		t.Fatal(err)
	}
}

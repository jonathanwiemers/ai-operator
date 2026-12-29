package controller

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/jobs"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

type jobEnv struct {
	t   *testing.T
	c   client.WithWatch
	r   *AgentJobReconciler
	now time.Time
	ctx context.Context
}

func mcpSecret() *corev1.Secret {
	return &corev1.Secret{Name: "mcp", Namespace: ns, Data: map[string][]byte{"token": []byte("t0ken")}}
}

// newJobEnv has the clients paintbox (2 jobs at once) and other (1) on the
// project shop.
func newJobEnv(t *testing.T, objs ...client.Object) *jobEnv {
	s := testScheme(t)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).
		WithStatusSubresource(&aiv1.AgentProject{}, &aiv1.AgentJob{}, &corev1.Pod{}).Build()
	e := &jobEnv{t: t, c: c, now: t0, ctx: context.Background()}
	shop := jobs.ObjectRef{Namespace: ns, Name: "shop"}
	e.r = &AgentJobReconciler{Client: c, APIReader: c, Scheme: s, Now: func() time.Time { return e.now },
		Clients: jobs.Config{Clients: []jobs.Client{
			{Name: "paintbox", Project: shop, MaxConcurrent: 2}, {Name: "other", Project: shop, MaxConcurrent: 1}}}}
	return e
}

func (e *jobEnv) reconcile(name string) ctrl.Result {
	e.t.Helper()
	res, err := e.r.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: name})
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *jobEnv) job(name string) *aiv1.AgentJob {
	e.t.Helper()
	return mustGet[aiv1.AgentJob](e.t, e.c, types.NamespacedName{Namespace: ns, Name: name})
}

// pod returns the pod with the job's pod name, nil if there is none.
func (e *jobEnv) pod(job string) *corev1.Pod {
	e.t.Helper()
	pod, err := findPod(e.ctx, e.c, nil, types.NamespacedName{Namespace: ns, Name: naming.JobPod(job)})
	if err != nil {
		e.t.Fatal(err)
	}
	return pod
}

// report simulates the runner's report.
func (e *jobEnv) report(name string, outcome aiv1.JobOutcome, msg string) {
	e.t.Helper()
	j := e.job(name)
	orig := j.DeepCopy()
	j.Status.Outcome, j.Status.Message, j.Status.CostUSD = outcome, msg, "0.12"
	if err := e.c.Status().Patch(e.ctx, j, client.MergeFrom(orig)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *jobEnv) cancel(name string) {
	e.t.Helper()
	j := e.job(name)
	j.Annotations = map[string]string{aiv1.AnnotationJobCancel: "true"}
	if err := e.c.Update(e.ctx, j); err != nil {
		e.t.Fatal(err)
	}
}

func (e *jobEnv) endPod(job string, st corev1.PodStatus) {
	e.t.Helper()
	pod := e.pod(job)
	pod.Status = st
	if err := e.c.Status().Update(e.ctx, pod); err != nil {
		e.t.Fatal(err)
	}
}

// wantPhase checks the phase, a part of the message, and that exactly an
// ended job has finishedAt and no pod.
func (e *jobEnv) wantPhase(name string, phase aiv1.JobPhase, msg string) {
	e.t.Helper()
	j := e.job(name)
	if j.Status.Phase != phase || !strings.Contains(j.Status.Message, msg) || (msg == "") != (j.Status.Message == "") {
		e.t.Errorf("%s: %s %q, want %s %q", name, j.Status.Phase, j.Status.Message, phase, msg)
	}
	if j.Finished() != (j.Status.FinishedAt != nil) {
		e.t.Errorf("%s: %s with finishedAt %v", name, j.Status.Phase, j.Status.FinishedAt)
	}
	if hasPod := e.pod(name) != nil; hasPod != (phase == aiv1.JobPhaseRunning) {
		e.t.Errorf("%s: %s, pod exists: %v", name, phase, hasPod)
	}
}

func startedJob(t *testing.T) *jobEnv {
	t.Helper()
	e := newJobEnv(t, testProject(), mcpSecret(), newJob("a", "paintbox"))
	if res := e.reconcile("a"); res.RequeueAfter < 10*time.Minute {
		t.Errorf("requeue %v", res.RequeueAfter)
	}
	e.wantPhase("a", aiv1.JobPhaseRunning, "")
	return e
}

func TestJobRunsAndReports(t *testing.T) {
	for _, tc := range []struct {
		outcome  aiv1.JobOutcome
		msg      string
		phase    aiv1.JobPhase
		wantText string
	}{
		{aiv1.JobOutcomeSucceeded, "", aiv1.JobPhaseSucceeded, "succeeded"},
		{aiv1.JobOutcomeFailed, "budget spent", aiv1.JobPhaseFailed, "budget spent"},
		{aiv1.JobOutcomeFailed, "", aiv1.JobPhaseFailed, "failed"},
	} {
		e := startedJob(t)
		j := e.job("a")
		if !metav1.IsControlledBy(e.pod("a"), j) || j.Status.Engine != aiv1.EngineClaude || !j.Status.StartedAt.Time.Equal(t0) {
			t.Errorf("status %+v", j.Status)
		}
		e.now = t0.Add(time.Minute)
		e.reconcile("a")
		e.wantPhase("a", aiv1.JobPhaseRunning, "")

		e.report("a", tc.outcome, tc.msg)
		e.reconcile("a")
		e.wantPhase("a", tc.phase, tc.wantText)
		if st := e.job("a").Status; !st.FinishedAt.Time.Equal(e.now) || st.CostUSD != "0.12" {
			t.Errorf("status %+v", st)
		}
		// A finished job stays as it is, also when cancelled.
		e.cancel("a")
		e.now = t0.Add(time.Hour)
		if res := e.reconcile("a"); res.RequeueAfter != 23*time.Hour+time.Minute {
			t.Errorf("requeue %v", res.RequeueAfter)
		}
		e.wantPhase("a", tc.phase, tc.wantText)
	}
}

func TestJobEndsWithoutReport(t *testing.T) {
	for name, tc := range map[string]struct {
		do   func(e *jobEnv)
		want string
	}{
		"gone": {func(e *jobEnv) {
			if err := e.c.Delete(e.ctx, e.pod("a")); err != nil {
				e.t.Fatal(err)
			}
		}, "the pod is gone"},
		"deadline exceeded": {func(e *jobEnv) {
			e.endPod("a", corev1.PodStatus{Phase: corev1.PodFailed, Reason: "DeadlineExceeded", Message: "too long"})
		}, "DeadlineExceeded: too long"},
		"runner exited": {func(e *jobEnv) {
			e.endPod("a", corev1.PodStatus{Phase: corev1.PodFailed, ContainerStatuses: []corev1.ContainerStatus{{Name: RunnerContainer,
				State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 3, Reason: "Error"}}}}})
		}, "exited with code 3"},
		"never started": {func(e *jobEnv) {
			e.now = t0.Add(17*time.Minute - time.Second)
			e.reconcile("a")
			e.wantPhase("a", aiv1.JobPhaseRunning, "")
			e.now = t0.Add(17 * time.Minute)
		}, "did not end in time"},
	} {
		t.Run(name, func(t *testing.T) {
			e := startedJob(t)
			tc.do(e)
			e.reconcile("a")
			e.wantPhase("a", aiv1.JobPhaseFailed, tc.want)
		})
	}
}

func TestJobCancel(t *testing.T) {
	// Pending: it never gets a pod, and repeating changes nothing.
	e := newJobEnv(t, testProject(), mcpSecret(), newJob("a", "paintbox"))
	e.cancel("a")
	e.reconcile("a")
	e.wantPhase("a", aiv1.JobPhaseCancelled, "cancelled")
	version := e.job("a").ResourceVersion
	e.reconcile("a")
	if e.job("a").ResourceVersion != version {
		t.Error("a repeated cancel changed the job")
	}

	// Only "true" cancels.
	e = startedJob(t)
	j := e.job("a")
	j.Annotations = map[string]string{aiv1.AnnotationJobCancel: "false"}
	if err := e.c.Update(e.ctx, j); err != nil {
		t.Fatal(err)
	}
	e.reconcile("a")
	e.wantPhase("a", aiv1.JobPhaseRunning, "")

	// Running: the pod gets 10 seconds.
	var grace *int64
	e.r.Client = interceptor.NewClient(e.c, interceptor.Funcs{
		Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			grace = (&client.DeleteOptions{}).ApplyOptions(opts).GracePeriodSeconds
			return c.Delete(ctx, obj, opts...)
		}})
	e.cancel("a")
	e.reconcile("a")
	e.wantPhase("a", aiv1.JobPhaseCancelled, "cancelled")
	if grace == nil || *grace != 10 {
		t.Errorf("grace period %v", grace)
	}
}

func TestJobReportWinsOverCancel(t *testing.T) {
	e := startedJob(t)
	e.cancel("a")
	// The runner reports while the operator cancels.
	e.r.Client = interceptor.NewClient(e.c, interceptor.Funcs{
		Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			e.report("a", aiv1.JobOutcomeSucceeded, "")
			return c.Delete(ctx, obj, opts...)
		}})
	if res := e.reconcile("a"); res.RequeueAfter != jobStaleRetry {
		t.Fatalf("the report is looked at next: %+v", res)
	}
	if st := e.job("a").Status; st.Phase != aiv1.JobPhaseRunning || st.Outcome != aiv1.JobOutcomeSucceeded {
		t.Fatalf("the report is kept: %+v", st)
	}
	e.reconcile("a")
	e.wantPhase("a", aiv1.JobPhaseSucceeded, "succeeded")
}

func TestJobLimit(t *testing.T) {
	at := func(name, client string, sec int) *aiv1.AgentJob {
		j := newJob(name, client)
		j.CreationTimestamp = metav1.NewTime(t0.Add(time.Duration(sec) * time.Second))
		return j
	}
	// d and c were created in the same second.
	e := newJobEnv(t, testProject(), mcpSecret(), at("z", "paintbox", 0), at("b", "paintbox", 1),
		at("d", "paintbox", 2), at("c", "paintbox", 2), at("o", "other", 3))
	const waiting = "waiting for a free slot (2 of 2 in use)"
	waits := func(name string) {
		t.Helper()
		if res := e.reconcile(name); res.RequeueAfter != 10*time.Second {
			t.Errorf("%s: requeue %v", name, res.RequeueAfter)
		}
		e.wantPhase(name, aiv1.JobPhasePending, waiting)
	}
	// The older pending jobs go first, even before they run.
	waits("d")
	waits("c")
	e.reconcile("b")
	e.reconcile("z")
	e.wantPhase("b", aiv1.JobPhaseRunning, "")
	e.wantPhase("z", aiv1.JobPhaseRunning, "")
	waits("c")
	// Another client has its own slots.
	e.reconcile("o")
	e.wantPhase("o", aiv1.JobPhaseRunning, "")

	e.report("z", aiv1.JobOutcomeSucceeded, "")
	e.reconcile("z")
	waits("d")
	e.reconcile("c")
	e.wantPhase("c", aiv1.JobPhaseRunning, "")
	waits("d")
}

func TestJobRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		job     func(*aiv1.AgentJob)
		project func(*aiv1.AgentProject)
		want    string
	}{
		"client":  {func(j *aiv1.AgentJob) { j.Spec.Client = "stranger" }, nil, "the client stranger is not registered"},
		"project": {func(j *aiv1.AgentJob) { j.Spec.ProjectRef = "bank" }, nil, "may not use the project " + ns + "/bank"},
		"missing": {nil, func(p *aiv1.AgentProject) { p.Name = "renamed" }, "the AgentProject shop does not exist"},
		"image":   {nil, func(p *aiv1.AgentProject) { p.Spec.Agents.Image = "" }, "no agent image"},
		"unknown": {func(j *aiv1.AgentJob) { j.Spec.Model = "x" }, nil, "the project does not allow the model x"},
		"cursor": {func(j *aiv1.AgentJob) { j.Spec.Model = "auto" }, func(p *aiv1.AgentProject) {
			p.Spec.Agents.Models = []aiv1.ModelOption{{Engine: aiv1.EngineCursor, Model: "auto"}}
		}, "the model auto runs on the engine cursor; jobs run on claude only"},
	} {
		t.Run(name, func(t *testing.T) {
			job, project := newJob("a", "paintbox"), testProject()
			if tc.job != nil {
				tc.job(job)
			}
			if tc.project != nil {
				tc.project(project)
			}
			e := newJobEnv(t, project, mcpSecret(), job)
			e.reconcile("a")
			e.wantPhase("a", aiv1.JobPhaseFailed, tc.want)
		})
	}
}

func TestJobWaitsForSecret(t *testing.T) {
	e := newJobEnv(t, testProject(), newJob("a", "paintbox"), newJob("b", "paintbox"))
	e.now = t0.Add(59 * time.Second)
	if res := e.reconcile("a"); res.RequeueAfter != jobSetupRetry {
		t.Errorf("requeue %v", res.RequeueAfter)
	}
	e.wantPhase("a", aiv1.JobPhasePending, "the Secret mcp with the MCP token does not exist")
	e.now = t0.Add(time.Minute)
	e.reconcile("a")
	e.wantPhase("a", aiv1.JobPhaseFailed, "the Secret mcp with the MCP token does not exist")

	e.now = t0.Add(30 * time.Second)
	secret := mcpSecret()
	secret.Data = nil
	if err := e.c.Create(e.ctx, secret); err != nil {
		t.Fatal(err)
	}
	e.reconcile("b")
	e.wantPhase("b", aiv1.JobPhasePending, "has no key token")
	secret.Data = mcpSecret().Data
	if err := e.c.Update(e.ctx, secret); err != nil {
		t.Fatal(err)
	}
	e.reconcile("b")
	e.wantPhase("b", aiv1.JobPhaseRunning, "")
}

// The operator stopped after it created the pod and before it recorded the
// start: the job keeps its pod.
func TestJobRestartBetweenPodAndStatus(t *testing.T) {
	job := newJob("a", "other")
	pod := buildJobPod(job, testProject().Spec.WithDefaults())
	pod.UID, pod.CreationTimestamp = "first", metav1.NewTime(t0.Add(time.Second))
	if err := controllerutil.SetControllerReference(job, pod, testScheme(t)); err != nil {
		t.Fatal(err)
	}
	objs := []client.Object{testProject(), mcpSecret(), job, pod}

	e := newJobEnv(t, objs...)
	e.now = t0.Add(5 * time.Minute)
	e.reconcile("a")
	e.wantPhase("a", aiv1.JobPhaseRunning, "")
	if got := e.pod("a").UID; got != "first" {
		t.Errorf("pod %s replaced the first one", got)
	}
	if st := e.job("a").Status; !st.StartedAt.Time.Equal(t0.Add(time.Second)) || st.Engine != aiv1.EngineClaude {
		t.Errorf("status %+v", st)
	}

	// The runner reported in the meantime.
	e = newJobEnv(t, objs...)
	e.report("a", aiv1.JobOutcomeSucceeded, "")
	e.reconcile("a")
	e.wantPhase("a", aiv1.JobPhaseSucceeded, "succeeded")
	if st := e.job("a").Status; st.StartedAt == nil || !st.StartedAt.Time.Equal(t0.Add(time.Second)) {
		t.Errorf("startedAt %v", st.StartedAt)
	}
}

// A pod of something else with the job's pod name is never touched.
func TestJobForeignPod(t *testing.T) {
	foreign := &corev1.Pod{Name: naming.JobPod("a"), Namespace: ns}
	for _, cancel := range []bool{false, true} {
		e := newJobEnv(t, testProject(), mcpSecret(), newJob("a", "paintbox"), foreign.DeepCopy())
		e.reconcile("a")
		if st := e.job("a").Status; st.Phase != aiv1.JobPhasePending || !strings.Contains(st.Message, "does not belong") {
			t.Errorf("status %+v", st)
		}
		want := aiv1.JobPhaseFailed
		if cancel {
			want = aiv1.JobPhaseCancelled
			e.cancel("a")
		}
		e.now = t0.Add(time.Minute)
		e.reconcile("a")
		if st := e.job("a").Status; st.Phase != want || e.pod("a") == nil {
			t.Errorf("status %+v, want %s and the pod untouched", st, want)
		}
	}
}

func TestJobPodCreateErrors(t *testing.T) {
	e := newJobEnv(t, testProject(), mcpSecret(), newJob("a", "paintbox"))
	createErr := errors.New("timeout")
	e.r.Client = interceptor.NewClient(e.c, interceptor.Funcs{
		Create: func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error { return createErr }})
	if _, err := e.r.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "a"}); !errors.Is(err, createErr) {
		t.Errorf("a passing error is retried, got %v", err)
	}
	createErr = apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "job-a", errors.New("exceeded quota"))
	e.reconcile("a")
	e.wantPhase("a", aiv1.JobPhaseFailed, "exceeded quota")
}

// The cache still has the job as pending although it ended: it does not run
// again.
func TestJobStaleCopyDoesNotStart(t *testing.T) {
	e := newJobEnv(t, testProject(), mcpSecret(), newJob("a", "paintbox"))
	stale := e.job("a")
	e.cancel("a")
	e.reconcile("a")
	e.r.Client = interceptor.NewClient(e.c, interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			if j, ok := obj.(*aiv1.AgentJob); ok {
				stale.DeepCopyInto(j)
				return nil
			}
			return c.Get(ctx, key, obj, opts...)
		}})
	if res := e.reconcile("a"); res.RequeueAfter == 0 {
		t.Error("a stale copy is looked at again")
	}
	e.wantPhase("a", aiv1.JobPhaseCancelled, "cancelled")
}

// The pod wakes the controller before the cache has the job's own change: that
// is no error, and the newer job stays as it is.
func TestJobStaleCopyAfterAChangeIsNoError(t *testing.T) {
	for _, name := range []string{"started", "ended"} {
		e := newJobEnv(t, testProject(), mcpSecret(), newJob("a", "paintbox"))
		if name == "ended" {
			e = startedJob(t)
			e.report("a", aiv1.JobOutcomeSucceeded, "")
		}
		stale := e.job("a")
		e.reconcile("a")
		want := e.job("a")
		e.r.Client = interceptor.NewClient(e.c, interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if j, ok := obj.(*aiv1.AgentJob); ok {
					stale.DeepCopyInto(j)
					return nil
				}
				return c.Get(ctx, key, obj, opts...)
			}})
		if res := e.reconcile("a"); res.RequeueAfter != jobStaleRetry {
			t.Errorf("%s: looked at again: %+v", name, res)
		}
		if got := e.job("a"); got.ResourceVersion != want.ResourceVersion {
			t.Errorf("%s: the stale copy changed the job: %+v", name, got.Status)
		}
	}
}

// reportCalls simulates the runner reporting success with two calls, the
// second without a known cost.
func (e *jobEnv) reportCalls(name string) {
	e.t.Helper()
	j := e.job(name)
	orig := j.DeepCopy()
	j.Status.Outcome = aiv1.JobOutcomeSucceeded
	j.Status.Calls = []aiv1.AgentCall{
		{Seq: 1, At: metav1.NewTime(t0), Kind: aiv1.CallKindJob, Role: "job", Engine: aiv1.EngineClaude,
			InputTokens: 10, CostUSD: "0.1200", CostSource: aiv1.CostReported},
		{Seq: 2, Kind: aiv1.CallKindJob, Role: "job", Engine: aiv1.EngineClaude, CostSource: aiv1.CostUnknown},
	}
	if err := e.c.Status().Patch(e.ctx, j, client.MergeFrom(orig)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *jobEnv) exists(name string) bool {
	e.t.Helper()
	err := e.c.Get(e.ctx, types.NamespacedName{Namespace: ns, Name: name}, &aiv1.AgentJob{})
	if client.IgnoreNotFound(err) != nil {
		e.t.Fatal(err)
	}
	return err == nil
}

func TestJobCallsAreRecordedOnce(t *testing.T) {
	e := startedJob(t)
	db := newFakeResearchDB(false)
	e.r.DB, e.r.HistoryRetention = db, 30*24*time.Hour
	e.reportCalls("a")
	e.reconcile("a")
	e.wantPhase("a", aiv1.JobPhaseSucceeded, "succeeded")

	// Neither a database that is not ready nor one that fails is an error.
	if res := e.reconcile("a"); res.RequeueAfter != jobCallsRetry || e.job("a").Status.CallsRecorded {
		t.Errorf("not ready: requeue %v, status %+v", res.RequeueAfter, e.job("a").Status)
	}
	close(db.ready)
	db.callsErr = errors.New("connection reset")
	if res := e.reconcile("a"); res.RequeueAfter != jobCallsRetry || e.job("a").Status.CallsRecorded {
		t.Errorf("insert error: requeue %v, status %+v", res.RequeueAfter, e.job("a").Status)
	}
	e.wantPhase("a", aiv1.JobPhaseSucceeded, "succeeded")

	db.callsErr = nil
	e.now = t0.Add(time.Hour)
	for range 2 {
		if res := e.reconcile("a"); res.RequeueAfter != 23*time.Hour || !e.job("a").Status.CallsRecorded {
			t.Errorf("recorded: requeue %v, status %+v", res.RequeueAfter, e.job("a").Status)
		}
	}
	if len(db.calls) != 2 || db.inserted != 2 {
		t.Fatalf("inserted %d, calls %+v", db.inserted, db.calls)
	}
	c := db.calls["job/uid-a/1"]
	if c.Namespace != ns || c.Project != "shop" || c.Task != "job/paintbox/a" || c.Run != 1 || c.Seq != 1 ||
		c.Kind != aiv1.CallKindJob || c.CostUSD == nil || *c.CostUSD != 0.12 || !c.ExpiresAt.Equal(t0.Add(30*24*time.Hour)) {
		t.Errorf("call 1: %+v", c)
	}
	// The call without a time gets the job's end.
	if c := db.calls["job/uid-a/2"]; c.CostUSD != nil || c.CostSource != aiv1.CostUnknown || !c.At.Equal(t0) {
		t.Errorf("call 2: %+v", c)
	}
}

// The runner of a cancelled job may report its calls while the pod stops.
func TestJobLateCallsAreRecorded(t *testing.T) {
	e := startedJob(t)
	db := newFakeResearchDB(true)
	e.r.DB = db
	e.cancel("a")
	e.reconcile("a")
	e.reconcile("a")
	e.reportCalls("a")
	e.reconcile("a")
	if e.job("a").Status.Phase != aiv1.JobPhaseCancelled || len(db.calls) != 2 {
		t.Errorf("phase %s, calls %+v", e.job("a").Status.Phase, db.calls)
	}
}

// The ended job is written until the history has it, and again when it changes:
// the callback and the cost of a cancelled job come after the end.
func TestJobIsRecorded(t *testing.T) {
	e := startedJob(t)
	db := newFakeResearchDB(true)
	e.r.DB, e.r.HistoryRetention = db, 30*24*time.Hour
	e.reconcile("a")
	if db.puts != 0 {
		t.Fatalf("a running job is in the history: %+v", db.jobs)
	}
	e.now = t0.Add(time.Minute)
	e.cancel("a")
	e.reconcile("a")
	db.jobsErr = errors.New("connection reset")
	if res := e.reconcile("a"); res.RequeueAfter != jobCallsRetry || e.job("a").Status.Recorded {
		t.Errorf("write error: requeue %v, status %+v", res.RequeueAfter, e.job("a").Status)
	}
	db.jobsErr = nil
	if res := e.reconcile("a"); res.RequeueAfter != jobRetention || !e.job("a").Status.Recorded {
		t.Errorf("written: requeue %v, status %+v", res.RequeueAfter, e.job("a").Status)
	}
	got := db.jobs["uid-a"]
	if got.Phase != "Cancelled" || got.Client != "paintbox" || got.CostUSD != nil || got.Callback != "" ||
		!got.FinishedAt.Equal(e.now) || !got.ExpiresAt.Equal(e.now.Add(30*24*time.Hour)) {
		t.Errorf("job %+v", got)
	}

	e.report("a", aiv1.JobOutcomeFailed, "stopped")
	e.reconcile("a")
	if got := db.jobs["uid-a"]; got.CostUSD == nil || *got.CostUSD != 0.12 {
		t.Errorf("a late cost: %+v", got)
	}
	// A failed write of a job that the history has waits for the next change.
	db.jobsErr = errors.New("connection reset")
	if res := e.reconcile("a"); res.RequeueAfter != jobRetention || !e.job("a").Status.Recorded {
		t.Errorf("write error of a recorded job: requeue %v, status %+v", res.RequeueAfter, e.job("a").Status)
	}
	e.now = e.now.Add(jobRetention)
	e.reconcile("a")
	if e.exists("a") {
		t.Error("a failed write kept the job")
	}
}

func TestJobCallbackIsRecorded(t *testing.T) {
	job := newJob("a", "paintbox")
	job.Spec.CallbackURL = "https://paintbox.example.com/cb"
	e := newJobEnv(t, testProject(), mcpSecret(), job)
	db := newFakeResearchDB(true)
	e.r.DB = db
	e.reconcile("a")
	e.report("a", aiv1.JobOutcomeSucceeded, "")
	e.reconcile("a")
	e.reconcile("a")
	if got := db.jobs["uid-a"]; got.Callback != store.JobCallbackPending {
		t.Errorf("after the end: %+v", got)
	}
	j := e.job("a")
	j.Status.Callback = &aiv1.JobCallbackStatus{Attempts: 1, DeliveredAt: &metav1.Time{Time: t0}}
	if err := e.c.Status().Update(e.ctx, j); err != nil {
		t.Fatal(err)
	}
	e.reconcile("a")
	if got := db.jobs["uid-a"]; got.Callback != store.JobCallbackDelivered {
		t.Errorf("after the callback: %+v", got)
	}
}

// A database that hangs holds up the other jobs for one write, not for two.
func TestJobCallsWaitForTheRecord(t *testing.T) {
	e := startedJob(t)
	db := newFakeResearchDB(true)
	e.r.DB, db.jobsErr = db, errors.New("timeout")
	e.reportCalls("a")
	e.reconcile("a")
	if res := e.reconcile("a"); res.RequeueAfter != jobCallsRetry || len(db.calls) != 0 {
		t.Errorf("requeue %v, calls %+v", res.RequeueAfter, db.calls)
	}
	db.jobsErr = nil
	e.reconcile("a")
	if len(db.calls) != 2 || !e.job("a").Status.CallsRecorded {
		t.Errorf("calls %+v, status %+v", db.calls, e.job("a").Status)
	}
}

func TestJobCallbackAttemptsMatchTheRecord(t *testing.T) {
	if n := len(jobCallbackDelays) + 1; n != jobs.MaxCallbackAttempts {
		t.Errorf("%d attempts, the record gives up after %d", n, jobs.MaxCallbackAttempts)
	}
}

func TestJobDeletedAfterADay(t *testing.T) {
	for name, db := range map[string]*fakeResearchDB{"no database": nil, "database down": newFakeResearchDB(false), "database": newFakeResearchDB(true)} {
		t.Run(name, func(t *testing.T) {
			e := startedJob(t)
			if db != nil {
				e.r.DB = db
			}
			e.reportCalls("a")
			e.reconcile("a")
			e.now = t0.Add(jobRetention - time.Minute)
			want := time.Minute
			if name == "database down" {
				want = jobCallsRetry
			}
			if res := e.reconcile("a"); res.RequeueAfter != want || !e.exists("a") {
				t.Errorf("after 23h59m: requeue %v, exists %v", res.RequeueAfter, e.exists("a"))
			}
			e.now = t0.Add(jobRetention)
			if e.reconcile("a"); e.exists("a") {
				t.Error("the job must be deleted after 24h")
			}
		})
	}
}

// The day counts from the end of a job, not from its start.
func TestJobRunningIsNotDeleted(t *testing.T) {
	j := newJob("a", "paintbox")
	j.Spec.TimeoutSeconds = 86400
	e := newJobEnv(t, testProject(), mcpSecret(), j)
	e.reconcile("a")
	e.now = t0.Add(jobRetention)
	e.reconcile("a")
	e.wantPhase("a", aiv1.JobPhaseRunning, "")
	e.report("a", aiv1.JobOutcomeSucceeded, "")
	e.reconcile("a")
	if e.reconcile("a"); !e.exists("a") {
		t.Error("deleted at its end")
	}
}

package runner

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// scriptedActivity is an agent that answers with what the test set last.
type scriptedActivity struct {
	Agent
	answer func() (*aiv1.RunActivity, error)
	asked  int // read by the test only when no question is under way
}

func (a *scriptedActivity) Activity(context.Context) (*aiv1.RunActivity, error) {
	a.asked++
	return a.answer()
}

// activityEnv is a runner whose watcher ticks when the test says so. writes
// counts the status patches; failWrites makes them fail.
type activityEnv struct {
	*Runner
	at         time.Time
	ticks      chan time.Time
	agent      *scriptedActivity
	writes     atomic.Int32
	failWrites atomic.Bool
}

func newActivityEnv(t *testing.T) *activityEnv {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = aiv1.AddToScheme(scheme)
	e := &activityEnv{at: time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC), ticks: make(chan time.Time), agent: &scriptedActivity{}}
	k8s := fake.NewClientBuilder().WithScheme(scheme).WithObjects(&aiv1.AgentTask{Name: "t", Namespace: "ns"}).
		WithStatusSubresource(&aiv1.AgentTask{}).WithInterceptorFuncs(interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, p client.Patch, opts ...client.SubResourcePatchOption) error {
			e.writes.Add(1)
			if e.failWrites.Load() {
				return errors.New("no")
			}
			return c.SubResource(sub).Patch(ctx, obj, p, opts...)
		}}).Build()
	e.Runner = &Runner{K8s: k8s, Namespace: "ns", TaskName: "t", Log: logr.Discard(), Agent: e.agent,
		activityTicks: e.ticks}
	return e
}

// tick lets 30 seconds pass and the watcher ask once; the question before is
// done by then.
func (e *activityEnv) tick() { e.at = e.at.Add(activityPoll); e.ticks <- e.at }

func (e *activityEnv) current(t *testing.T) *aiv1.RunActivity {
	t.Helper()
	var task aiv1.AgentTask
	if err := e.K8s.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "t"}, &task); err != nil {
		t.Fatal(err)
	}
	return task.Status.Run.Activity
}

func bashSince(at time.Time, command string) *aiv1.RunActivity {
	return &aiv1.RunActivity{Tool: "Bash", Input: command, Since: seconds(at), SampledAt: seconds(at), ProgressAt: seconds(at)}
}

func TestWatchActivityWrites(t *testing.T) {
	t.Setenv("RUNNER_TEST_TOKEN", "hunter2-secret")
	for name, tc := range map[string]struct {
		answer func(e *activityEnv) (*aiv1.RunActivity, error)
		ticks  int
		want   int32 // writes before the clear
		last   string
	}{
		"many short calls: one write per question": {func(e *activityEnv) (*aiv1.RunActivity, error) {
			return bashSince(time.Unix(int64(1000+e.agent.asked), 0), fmt.Sprintf("echo %d", e.agent.asked)), nil
		}, 10, 10, "echo 10"},
		"one long call: once a minute": {func(e *activityEnv) (*aiv1.RunActivity, error) {
			return bashSince(time.Unix(1000, 0), "make"), nil
		}, 10, 5, "make"},
		"thinking: once a minute": {func(e *activityEnv) (*aiv1.RunActivity, error) {
			at := seconds(time.Unix(int64(1000+e.agent.asked), 0))
			return &aiv1.RunActivity{SampledAt: at, ProgressAt: at}, nil
		}, 10, 5, ""},
		"no engine call yet": {func(*activityEnv) (*aiv1.RunActivity, error) { return nil, nil }, 3, 0, "-"},
		"a failed question":  {func(*activityEnv) (*aiv1.RunActivity, error) { return nil, errors.New("no") }, 3, 0, "-"},
		"a secret of the runner": {func(e *activityEnv) (*aiv1.RunActivity, error) {
			return bashSince(time.Unix(1000, 0), "curl hunter2-secret "+strings.Repeat("ä", 2000)), nil
		}, 2, 1, "curl [redacted] ä"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newActivityEnv(t)
			// The extra tick below is only there to wait for the one before.
			e.agent.answer = func() (*aiv1.RunActivity, error) {
				if e.agent.asked > tc.ticks {
					return nil, nil
				}
				return tc.answer(e)
			}
			stop := e.watchActivity(context.Background())
			for range tc.ticks + 1 {
				e.tick()
			}
			got := e.current(t)
			if tc.last == "-" && got != nil || tc.last != "-" && (got == nil || !strings.HasPrefix(got.Input, tc.last) || len(got.Input) > 1000) {
				t.Fatalf("status.run.activity: %+v, want input %q", got, tc.last)
			}
			if n := e.writes.Load(); n != tc.want {
				t.Fatalf("%d writes, want %d", n, tc.want)
			}
			stop()
			if got := e.current(t); got != nil {
				t.Fatalf("must be cleared when the call ends: %+v", got)
			}
			if clears := e.writes.Load() - tc.want; clears != min(tc.want, 1) {
				t.Fatalf("%d writes to clear", clears)
			}
		})
	}
}

func TestWatchActivityOlderAgentImage(t *testing.T) {
	e := newActivityEnv(t)
	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	client := &AgentClient{http: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		r.URL.Host = strings.TrimPrefix(old.URL, "http://")
		return http.DefaultTransport.RoundTrip(r)
	})}}
	e.agent.answer = func() (*aiv1.RunActivity, error) { return client.Activity(context.Background()) }
	stop := e.watchActivity(context.Background())
	e.tick()
	select {
	case e.ticks <- e.at:
		t.Fatal("must stop asking after a 404")
	case <-time.After(20 * time.Millisecond):
	}
	stop()
	if e.agent.asked != 1 || e.writes.Load() != 0 {
		t.Fatalf("asked %d times, %d writes", e.agent.asked, e.writes.Load())
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A failed write is tried again with the next question.
func TestWatchActivityFailedWrite(t *testing.T) {
	e := newActivityEnv(t)
	e.agent.answer = func() (*aiv1.RunActivity, error) { return bashSince(time.Unix(1000, 0), "make"), nil }
	e.failWrites.Store(true)
	stop := e.watchActivity(context.Background())
	e.tick()
	e.tick() // the first write failed by now
	e.failWrites.Store(false)
	e.tick()
	e.tick()
	if got := e.current(t); got == nil || got.Input != "make" {
		t.Fatalf("written once it works again: %+v", got)
	}
	stop()
	if got := e.current(t); got != nil {
		t.Fatalf("cleared: %+v", got)
	}
}

// Reviewers call engines in parallel: the field stays until the last ends.
func TestWatchActivityParallelCalls(t *testing.T) {
	e := newActivityEnv(t)
	e.agent.answer = func() (*aiv1.RunActivity, error) { return bashSince(time.Unix(1000, 0), "make"), nil }
	ctx, cancel := context.WithCancel(context.Background())
	first := e.watchActivity(ctx)
	second := e.watchActivity(context.Background())
	e.tick()
	cancel()
	first()
	e.tick()
	if got := e.current(t); got == nil {
		t.Fatal("the second call still runs")
	}
	second()
	if got := e.current(t); got != nil {
		t.Fatalf("cleared with the last call: %+v", got)
	}
}

func TestActivityParallelEngineCalls(t *testing.T) {
	c := newActivityClock(t)
	other := c.open()
	other.line(c.log(), []byte(claudeUse("b1", "m9", "", "Bash", `{"command":"make b"}`)))
	c.at = c.at.Add(time.Minute)
	c.eng.line(c.log(), []byte(claudeUse("a1", "m1", "", "Bash", `{"command":"make a"}`)))
	c.want(t, "Bash", "make b", time.Minute)
	other.close()
	c.want(t, "Bash", "make a", 0)
}

// Acceptance 2: the pod is deleted while a command runs. The next one saves
// the edits and forgets the command.
func TestLostPodDuringToolCallKeepsEdits(t *testing.T) {
	e, engine := lostPodEnv(t, quietEngine{})
	e.interrupt()
	task := e.task()
	orig := task.DeepCopy()
	task.Status.Run.Activity = bashSince(e.now.Add(-16*time.Minute), "make")
	if err := e.k8s.Status().Patch(context.Background(), &task, client.MergeFrom(orig)); err != nil {
		t.Fatal(err)
	}
	if !e.step() {
		t.Fatal("the run should start again")
	}
	e.checkpointCommit("chore(wip): checkpoint #42 step 3 (pod-lost)")
	if !engine.sawWip {
		t.Fatal("the new run must have the uncommitted edits")
	}
	if run := e.task().Status.Run; run.Activity != nil || run.LastResult != aiv1.RunResultSucceeded {
		t.Fatalf("after the restart: %+v", run)
	}
}

// invokeOn writes during the call and clears after it, also when it failed.
func TestInvokeClearsTheActivity(t *testing.T) {
	e := newActivityEnv(t)
	engine := &activityEngine{a: &LocalAgent{}}
	r := newTestRunner(t, t.TempDir(), e.K8s, nil, engine, "t")
	r.Namespace, r.activityTicks = "ns", e.ticks
	engine.hold = func() { e.ticks <- e.at; e.ticks <- e.at }
	_, _ = r.invokeOn(context.Background(), aiv1.RoleSpec{Engine: aiv1.EngineClaude}, Invocation{Prompt: "x"}, "x")
	if e.writes.Load() == 0 {
		t.Fatal("nothing written during the call")
	}
	if got := e.current(t); got != nil {
		t.Fatalf("after the call: %+v", got)
	}
}

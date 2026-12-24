package controller

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/jobs"
)

const jobCallbackKey = "paintbox-callback-key-0123456789abcdef"

func callbackSecret(value string) *corev1.Secret {
	return &corev1.Secret{Name: "signing", Namespace: ns, Data: map[string][]byte{"key": []byte(value)}}
}

// callbackEnv is a jobEnv whose client paintbox has an app that takes
// callbacks. The app answers with the statuses in turn, then with 200.
type callbackEnv struct {
	*jobEnv
	srv      *httptest.Server
	cr       *AgentJobCallbackReconciler
	statuses []int
	bodies   []string
}

func newCallbackEnv(t *testing.T, objs ...client.Object) *callbackEnv {
	t.Helper()
	e := &callbackEnv{jobEnv: newJobEnv(t, append(objs, testProject(), mcpSecret(), callbackSecret(jobCallbackKey))...)}
	e.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		e.bodies = append(e.bodies, string(body))
		if got := r.Header.Get("X-Job-Signature"); got != jobs.SignCallback([]byte(jobCallbackKey), r.Header.Get("X-Job-Timestamp"), body) {
			t.Errorf("signature %q", got)
		}
		if len(e.statuses) > 0 {
			w.WriteHeader(e.statuses[0])
			e.statuses = e.statuses[1:]
		}
	}))
	t.Cleanup(e.srv.Close)
	c := &e.r.Clients.Clients[0]
	c.CallbackHosts = []string{e.srv.Listener.Addr().String()}
	c.CallbackSecret = &jobs.SecretKey{Namespace: ns, Name: "signing", Key: "key"}
	e.restart()
	return e
}

// restart replaces the reconciler, as a new start of the operator does.
func (e *callbackEnv) restart() {
	e.cr = &AgentJobCallbackReconciler{Client: e.c, Callbacks: jobs.NewCallbacks(e.r.Clients, e.c, e.srv.Client()),
		Now: func() time.Time { return e.now }}
}

// finished adds a finished job of paintbox with a callback.
func (e *callbackEnv) finished(name string, phase aiv1.JobPhase) {
	e.t.Helper()
	j := newJob(name, "paintbox")
	j.Spec.CallbackURL = aiv1.JobURL(e.srv.URL + "/done?ticket=hidden")
	j.Status = aiv1.AgentJobStatus{Phase: phase, Message: "the end", CostUSD: "0.12", FinishedAt: &metav1.Time{Time: t0}}
	if err := e.c.Create(e.ctx, j); err != nil {
		e.t.Fatal(err)
	}
	if err := e.c.Status().Update(e.ctx, j); err != nil {
		e.t.Fatal(err)
	}
}

// step reconciles the callback and checks the wait for the next attempt, the
// requests so far and the status. The outcome of the job must never change.
func (e *callbackEnv) step(name string, wait time.Duration, requests, attempts int, delivered bool, errText string) {
	e.t.Helper()
	before := e.job(name).Status
	res, err := e.cr.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: name})
	if err != nil || res.RequeueAfter != wait {
		e.t.Errorf("requeue %v, error %v; want %v", res.RequeueAfter, err, wait)
	}
	after := e.job(name).Status
	cb := after.Callback
	if cb == nil {
		e.t.Fatal("no callback in the status")
	}
	if len(e.bodies) != requests || int(cb.Attempts) != attempts || (cb.DeliveredAt != nil) != delivered || cb.Error != errText {
		e.t.Errorf("%d requests, status %+v; want %d requests, %d attempts, delivered %v, error %q",
			len(e.bodies), cb, requests, attempts, delivered, errText)
	}
	before.Callback, after.Callback = nil, nil
	if !reflect.DeepEqual(before, after) {
		e.t.Errorf("the callback changed the job from %+v to %+v", before, after)
	}
}

func TestJobCallbackEveryEnd(t *testing.T) {
	e := newCallbackEnv(t)
	for i, phase := range []aiv1.JobPhase{aiv1.JobPhaseSucceeded, aiv1.JobPhaseFailed, aiv1.JobPhaseCancelled} {
		name := strings.ToLower(string(phase))
		e.finished(name, phase)
		e.step(name, 0, i+1, 1, true, "")
		e.step(name, 0, i+1, 1, true, "") // once is enough
		var got map[string]any
		if err := json.Unmarshal([]byte(e.bodies[i]), &got); err != nil || got["phase"] != string(phase) || got["id"] != name || got["costUSD"] != "0.12" {
			t.Errorf("body %s, error %v", e.bodies[i], err)
		}
	}
}

func TestJobCallbackNotWanted(t *testing.T) {
	e := newCallbackEnv(t, newJob("silent", "paintbox"))
	e.finished("running", aiv1.JobPhaseRunning)
	j := e.job("silent")
	j.Status.Phase = aiv1.JobPhaseSucceeded
	if err := e.c.Status().Update(e.ctx, j); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"silent", "running", "missing"} {
		if res, err := e.cr.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: name}); err != nil || res != (ctrl.Result{}) {
			t.Errorf("%s: %v, %v", name, res, err)
		}
	}
	if len(e.bodies) != 0 || e.job("silent").Status.Callback != nil || e.job("running").Status.Callback != nil {
		t.Errorf("callbacks %v", e.bodies)
	}
}

func TestJobCallbackRetries(t *testing.T) {
	e := newCallbackEnv(t)
	e.statuses = []int{500, 500}
	e.finished("a", aiv1.JobPhaseSucceeded)
	const failed = "the app answered with status 500"
	e.step("a", 30*time.Second, 1, 1, false, failed)
	e.now = t0.Add(20 * time.Second)
	e.step("a", 10*time.Second, 1, 1, false, failed) // too early
	e.restart()
	e.step("a", 10*time.Second, 1, 1, false, failed)
	e.now = t0.Add(30 * time.Second)
	e.step("a", time.Minute, 2, 2, false, failed)
	e.now = t0.Add(90 * time.Second)
	e.step("a", 0, 3, 3, true, "")
}

func TestJobCallbackGivesUp(t *testing.T) {
	e := newCallbackEnv(t)
	e.statuses = []int{500, 302, 404, 503, 500, 500}
	e.finished("a", aiv1.JobPhaseFailed)
	waits := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 0}
	for i, status := range []string{"500", "302", "404", "503", "500"} {
		e.step("a", waits[i], i+1, i+1, false, "the app answered with status "+status)
		e.now = e.now.Add(waits[i])
	}
	if took := e.now.Sub(t0); took != 8*time.Minute+30*time.Second {
		t.Errorf("the attempts took %v", took)
	}
	e.now = t0.Add(time.Hour)
	e.restart()
	e.step("a", 0, 5, 5, false, "the app answered with status 500")
}

// A missing key is a failed attempt, and the next one finds the repaired
// Secret.
func TestJobCallbackKeyRepaired(t *testing.T) {
	e := newCallbackEnv(t)
	if err := e.c.Delete(e.ctx, callbackSecret("")); err != nil {
		t.Fatal(err)
	}
	e.finished("a", aiv1.JobPhaseSucceeded)
	e.step("a", 30*time.Second, 0, 1, false, "the client's callbackSecret does not exist")
	if err := e.c.Create(e.ctx, callbackSecret(jobCallbackKey)); err != nil {
		t.Fatal(err)
	}
	e.now = t0.Add(30 * time.Second)
	e.step("a", 0, 1, 2, true, "")
}

// A refusal is final, also after a restart with a registry that would allow
// the callback, and also after an attempt.
func TestJobCallbackRefusedForGood(t *testing.T) {
	const refused = "not sent: the host of callbackURL is not in the client's callbackHosts"
	e := newCallbackEnv(t)
	hosts := e.r.Clients.Clients[0].CallbackHosts
	e.statuses = []int{500}
	e.finished("tried", aiv1.JobPhaseSucceeded)
	e.finished("new", aiv1.JobPhaseSucceeded)
	e.step("tried", 30*time.Second, 1, 1, false, "the app answered with status 500")

	e.now = t0.Add(time.Minute)
	e.r.Clients.Clients[0].CallbackHosts = []string{"elsewhere.example.com"}
	e.restart()
	e.step("tried", 0, 1, 1, false, refused)
	e.step("new", 0, 1, 0, false, refused)

	e.r.Clients.Clients[0].CallbackHosts = hosts
	e.restart()
	e.step("tried", 0, 1, 1, false, refused)
	e.step("new", 0, 1, 0, false, refused)
}

// An old copy of the job, as the cache may have it, sends nothing.
func TestJobCallbackStaleCopy(t *testing.T) {
	e := newCallbackEnv(t)
	e.finished("a", aiv1.JobPhaseSucceeded)
	old := e.job("a")
	e.step("a", 0, 1, 1, true, "")
	e.cr.Client = interceptor.NewClient(e.c, interceptor.Funcs{
		Get: func(_ context.Context, _ client.WithWatch, _ client.ObjectKey, obj client.Object, _ ...client.GetOption) error {
			old.DeepCopyInto(obj.(*aiv1.AgentJob))
			return nil
		}})
	e.step("a", time.Second, 1, 1, true, "")
	// The job is gone by now: nothing is sent either.
	if err := e.c.Delete(e.ctx, e.job("a")); err != nil {
		t.Fatal(err)
	}
	if res, err := e.cr.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "a"}); err != nil || res != (ctrl.Result{}) || len(e.bodies) != 1 {
		t.Errorf("%v, %v, %d requests", res, err, len(e.bodies))
	}
}

// The operator stops after the attempt and before its result is written: the
// attempt counts, and the next one comes when it is due.
func TestJobCallbackResultLost(t *testing.T) {
	e := newCallbackEnv(t)
	e.finished("a", aiv1.JobPhaseSucceeded)
	patches := 0
	e.cr.Client = interceptor.NewClient(e.c, interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			if patches++; patches == 2 {
				return errors.New("down")
			}
			return c.SubResource(sub).Patch(ctx, obj, patch, opts...)
		}})
	if _, err := e.cr.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "a"}); err == nil {
		t.Error("no error")
	}
	e.restart()
	e.step("a", 30*time.Second, 1, 1, false, "no result of the attempt yet")
	e.now = t0.Add(30 * time.Second)
	e.step("a", 0, 2, 2, true, "")
}

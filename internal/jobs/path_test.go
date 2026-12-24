package jobs_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/controller"
	"github.com/jonathanwiemers/ai-operator/internal/jobs"
)

// TestJobPath goes from the request of an app to its callback, for both ways
// to log in. The login token that started the job is worthless by the time
// the job ends.
func TestJobPath(t *testing.T) {
	const rotated = "rotated-token-0123456789-0123456789"
	for name, tc := range map[string]struct {
		first func(*jobs.PathTest) string
		// expire makes the first token worthless, renew returns another.
		expire func(*testing.T, *jobs.PathTest)
		renew  func(*jobs.PathTest) string
	}{
		"paintbox": {(*jobs.PathTest).AccessToken,
			func(_ *testing.T, p *jobs.PathTest) { p.Advance(2 * time.Hour); p.SetProviderDown(true) },
			func(p *jobs.PathTest) string { p.SetProviderDown(false); return p.AccessToken() }},
		"gallery": {func(*jobs.PathTest) string { return jobs.FixedToken },
			func(t *testing.T, p *jobs.PathTest) { p.RotateFixedToken(t, rotated) },
			func(*jobs.PathTest) string { return rotated }},
	} {
		t.Run(name, func(t *testing.T) {
			var bodies []string
			app := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				bodies = append(bodies, string(b))
				if r.Header.Get("X-Job-Signature") != jobs.SignCallback([]byte(jobs.CallbackKey), r.Header.Get("X-Job-Timestamp"), b) {
					t.Errorf("headers %v", r.Header)
				}
			}))
			defer app.Close()
			p := jobs.NewPathTest(t, app.Listener.Addr().String())
			runs := &controller.AgentJobReconciler{Client: p.Kube, APIReader: p.Kube, Scheme: p.Kube.Scheme(),
				Clients: p.Registry, DefaultAgentImage: "agent:1", Now: p.Now}
			callbacks := &controller.AgentJobCallbackReconciler{Client: p.Kube, Now: p.Now,
				Callbacks: jobs.NewCallbacks(p.Registry, p.Kube, app.Client())}

			first := tc.first(p)
			key := types.NamespacedName{Namespace: "agents", Name: p.Start(t, first, name, app.URL+"/done")}
			var job aiv1.AgentJob
			reconcile := func(r reconcile.Reconciler, phase aiv1.JobPhase) {
				t.Helper()
				if _, err := r.Reconcile(log.IntoContext(t.Context(), p.Log), ctrl.Request{NamespacedName: key}); err != nil {
					t.Fatal(err)
				}
				if err := p.Kube.Get(t.Context(), key, &job); err != nil || job.Status.Phase != phase {
					t.Fatalf("status %+v, error %v; want %s", job.Status, err, phase)
				}
			}
			reconcile(runs, aiv1.JobPhaseRunning)
			reconcile(callbacks, aiv1.JobPhaseRunning)
			if len(bodies) != 0 {
				t.Errorf("a callback before the end: %v", bodies)
			}

			orig := job.DeepCopy()
			job.Status.Outcome, job.Status.CostUSD = aiv1.JobOutcomeSucceeded, "0.12"
			if err := p.Kube.Status().Patch(t.Context(), &job, client.MergeFrom(orig)); err != nil {
				t.Fatal(err)
			}
			tc.expire(t, p)
			reconcile(runs, aiv1.JobPhaseSucceeded)
			reconcile(callbacks, aiv1.JobPhaseSucceeded)
			if len(bodies) != 1 || job.Status.Callback == nil || job.Status.Callback.DeliveredAt == nil {
				t.Fatalf("callbacks %v, status %+v", bodies, job.Status.Callback)
			}

			if code, _ := p.Get(first, key.Name); code != http.StatusUnauthorized {
				t.Errorf("the first token still works: %d", code)
			}
			renewed := tc.renew(p)
			if code, body := p.Get(renewed, key.Name); code != http.StatusOK || body != bodies[0] || !strings.Contains(body, `"costUSD":"0.12"`) {
				t.Errorf("GET: %d %s, the callback had %s", code, body, bodies[0])
			}

			stored, _ := json.Marshal(job)
			for where, text := range map[string]string{"logs": p.Logs(), "job": string(stored)} {
				if !strings.Contains(text, key.Name) {
					t.Errorf("the %s do not have the job: %s", where, text)
				}
				for _, secret := range append(strings.Split(first+"."+renewed, "."), jobs.CallbackKey, jobs.MCPToken) {
					if strings.Contains(text, secret) {
						t.Errorf("the %s have a secret: %s", where, text)
					}
				}
			}
		})
	}
}

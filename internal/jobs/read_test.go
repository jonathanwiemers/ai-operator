package jobs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// call sends a request about the job id and checks the status and the whole
// answer.
func (at *apiTest) call(t *testing.T, method, token, id string, status int, body string) {
	t.Helper()
	r := httptest.NewRequest(method, Path+"/"+id, nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	at.api.ServeHTTP(w, r)
	if got := strings.TrimSpace(w.Body.String()); w.Code != status || got != body {
		t.Errorf("%s %s: %d %s; want %d %s", method, id, w.Code, got, status, body)
	}
}

// change changes the job id in the cluster and returns it.
func (at *apiTest) change(t *testing.T, id string, change func(*aiv1.AgentJob)) *aiv1.AgentJob {
	t.Helper()
	var job aiv1.AgentJob
	if err := at.kube.Get(t.Context(), client.ObjectKey{Namespace: "agents", Name: id}, &job); err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(&job)
		if err := at.kube.Update(t.Context(), &job); err != nil {
			t.Fatal(err)
		}
	}
	return &job
}

func TestReadOwnJob(t *testing.T) {
	at := newAPITest(t)
	login := at.token(nil)
	at.want(t, login, "k", startBody("model", "sonnet"), 201, "")
	id := jobID("paintbox", "k")
	pending := `{"id":"` + id + `","phase":"Pending"}`
	at.call(t, http.MethodGet, login, id, 200, pending)

	at.clock = at.clock.Add(2 * time.Hour)
	at.call(t, http.MethodGet, login, id, 401, `{"error":"unauthorized"}`)
	at.call(t, http.MethodGet, "", id, 401, `{"error":"unauthorized"}`)
	at.call(t, http.MethodDelete, "", id, 401, `{"error":"unauthorized"}`)
	renewed := at.token(nil)
	at.call(t, http.MethodGet, renewed, id, 200, pending)

	// A failed job without a known cost has no cost, not 0.
	now := metav1.NewTime(at.clock)
	at.change(t, id, func(j *aiv1.AgentJob) {
		j.Status = aiv1.AgentJobStatus{Phase: aiv1.JobPhaseFailed, Message: "no", StartedAt: &now, FinishedAt: &now}
	})
	at.call(t, http.MethodGet, renewed, id, 200,
		`{"id":"`+id+`","phase":"Failed","message":"no","startedAt":"2026-12-24T14:00:00Z","finishedAt":"2026-12-24T14:00:00Z"}`)
}

func TestReadProviderDown(t *testing.T) {
	at := newAPITest(t)
	at.provider.set(func(p *fakeProvider) { p.down = true })
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		at.call(t, method, at.token(nil), "x", 503, `{"error":"the login provider is not available, try again"}`)
	}
}

// Whatever is not a job of the client gets one and the same answer, and
// malformed IDs cause no lookup.
func TestReadNotFound(t *testing.T) {
	at := newAPITest(t)
	at.want(t, fixedToken, "k", startBody("model", "sonnet"), 201, "")
	foreign := jobID("gallery", "k")
	elsewhere := &aiv1.AgentJob{Name: "elsewhere", Namespace: "other"}
	elsewhere.Spec.Client = "paintbox"
	if err := at.kube.Create(t.Context(), elsewhere); err != nil {
		t.Fatal(err)
	}
	lookups := 0
	at.api.Reader = interceptor.NewClient(at.kube, interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			lookups++
			return c.Get(ctx, key, obj, opts...)
		}})
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		for _, id := range []string{foreign, "elsewhere", jobID("paintbox", "unknown")} {
			at.call(t, method, at.token(nil), id, 404, `{"error":"not found"}`)
		}
		for _, id := range []string{"", "UPPER", "a/b", "..", "a%2Fb", "a%00", "%20", strings.Repeat("a", 254)} {
			at.call(t, method, at.token(nil), id, 404, `{"error":"not found"}`)
		}
	}
	if lookups != 6 {
		t.Errorf("%d lookups, want 6", lookups)
	}
	if j := at.change(t, foreign, nil); len(j.Annotations) != 0 {
		t.Errorf("another client's job was changed: %v", j.Annotations)
	}
	at.call(t, http.MethodPut, at.token(nil), foreign, 405, `{"error":"method not allowed"}`)
}

func TestCancel(t *testing.T) {
	at := newAPITest(t)
	at.want(t, at.token(nil), "k", startBody("model", "sonnet"), 201, "")
	id := jobID("paintbox", "k")
	answer := func(phase aiv1.JobPhase) string { return `{"id":"` + id + `","phase":"` + string(phase) + `"}` }
	for _, tc := range []struct {
		phase     aiv1.JobPhase
		annotated string
	}{
		{aiv1.JobPhasePending, "true"}, {aiv1.JobPhaseRunning, "true"},
		{aiv1.JobPhaseSucceeded, ""}, {aiv1.JobPhaseCancelled, ""},
	} {
		at.change(t, id, func(j *aiv1.AgentJob) { j.Annotations, j.Status.Phase = map[string]string{"keep": "me"}, tc.phase })
		at.call(t, http.MethodDelete, at.token(nil), id, 200, answer(tc.phase))
		first := at.change(t, id, nil)
		if first.Annotations[aiv1.AnnotationJobCancel] != tc.annotated || first.Annotations["keep"] != "me" {
			t.Errorf("%s: annotations %v", tc.phase, first.Annotations)
		}
		at.call(t, http.MethodDelete, at.token(nil), id, 200, answer(tc.phase))
		if again := at.change(t, id, nil); again.ResourceVersion != first.ResourceVersion {
			t.Errorf("%s: a repeated cancel changed the job", tc.phase)
		}
	}
}

func TestReadKubernetesErrors(t *testing.T) {
	at := newAPITest(t)
	at.want(t, at.token(nil), "k", startBody("model", "sonnet"), 201, "")
	id := jobID("paintbox", "k")
	patchErr := error(apierrors.NewServiceUnavailable("detail"))
	at.api.Client = interceptor.NewClient(at.kube, interceptor.Funcs{
		Patch: func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
			return patchErr
		}})
	at.call(t, http.MethodDelete, at.token(nil), id, 503, `{"error":"the request could not be completed right now, try again"}`)
	patchErr = apierrors.NewNotFound(aiv1.GroupVersion.WithResource("agentjobs").GroupResource(), id)
	at.call(t, http.MethodDelete, at.token(nil), id, 404, `{"error":"not found"}`)
	at.api.Reader = interceptor.NewClient(at.kube, interceptor.Funcs{
		Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
			return apierrors.NewServiceUnavailable("detail")
		}})
	at.call(t, http.MethodGet, at.token(nil), id, 503, `{"error":"the request could not be completed right now, try again"}`)
}

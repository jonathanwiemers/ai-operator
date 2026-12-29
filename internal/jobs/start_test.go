package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// apiTest is the API with paintbox (OIDC) and gallery (fixed token), both
// with the limits of limitedClient.
type apiTest struct {
	*loginTest
	api  *API
	kube client.WithWatch
}

func newAPITest(t *testing.T) *apiTest {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = aiv1.AddToScheme(scheme)
	project := &aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "cards"}}
	project.Spec.Agents.Models = []aiv1.ModelOption{
		{Engine: aiv1.EngineClaude, Model: "sonnet"}, {Engine: aiv1.EngineCursor, Model: "composer"}}
	at := &apiTest{loginTest: newLoginTest(t)}
	for i := range at.clients {
		c := limitedClient()
		c.Models = []string{"sonnet", "composer", "haiku"}
		c.Name, c.TokenSecret, c.OIDC = at.clients[i].Name, at.clients[i].TokenSecret, at.clients[i].OIDC
		at.clients[i] = c
	}
	at.kube = fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).Build()
	at.api = &API{Login: at.Login, Client: at.kube, Reader: at.kube, Log: at.log}
	return at
}

func (at *apiTest) post(token, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Idempotency-Key", key)
	w := httptest.NewRecorder()
	at.api.ServeHTTP(w, r)
	return w
}

// want posts and checks the status and a part of the answer.
func (at *apiTest) want(t *testing.T, token, key, body string, status int, part string) {
	t.Helper()
	if w := at.post(token, key, body); w.Code != status || !strings.Contains(w.Body.String(), part) {
		t.Errorf("%d %s; want %d with %q", w.Code, w.Body, status, part)
	}
}

// objects are the jobs and their Secrets.
func (at *apiTest) objects(t *testing.T) ([]aiv1.AgentJob, []corev1.Secret) {
	t.Helper()
	var jobs aiv1.AgentJobList
	var secrets corev1.SecretList
	if err := errors.Join(at.kube.List(t.Context(), &jobs), at.kube.List(t.Context(), &secrets)); err != nil {
		t.Fatal(err)
	}
	return jobs.Items, secrets.Items
}

func (at *apiTest) wantObjects(t *testing.T, jobs, secrets int) {
	t.Helper()
	if j, s := at.objects(t); len(j) != jobs || len(s) != secrets {
		t.Errorf("%d jobs and %d Secrets, want %d and %d", len(j), len(s), jobs, secrets)
	}
}

func TestStartCreatesJobAndSecret(t *testing.T) {
	at := newAPITest(t)
	login := at.token(nil)
	w := at.post(login, "order-4711", startBody("maxCostUSD", "0.50"))
	jobs, secrets := at.objects(t)
	if w.Code != 201 || len(jobs) != 1 || len(secrets) != 1 {
		t.Fatalf("%d %s, %d jobs, %d Secrets", w.Code, w.Body, len(jobs), len(secrets))
	}
	job, secret := jobs[0], secrets[0]
	if !regexp.MustCompile(`^paintbox-[0-9a-f]{32}$`).MatchString(job.Name) || job.Namespace != "agents" ||
		strings.TrimSpace(w.Body.String()) != `{"id":"`+job.Name+`","phase":"Pending"}` {
		t.Errorf("job %s/%s, answer %s", job.Namespace, job.Name, w.Body)
	}
	want := aiv1.AgentJobSpec{ProjectRef: "cards", Client: "paintbox", Prompt: "Design a postcard", Model: "sonnet", TimeoutSeconds: 300,
		MaxCostUSD: "0.50", CallbackURL: "https://paintbox.example.com/jobs/done",
		MCP: aiv1.JobMCPServer{Name: "paintbox", URL: "https://paintbox.example.com/mcp", TokenSecretRef: corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: job.Name}, Key: "token"}}}
	if job.Spec != want {
		t.Errorf("spec %+v, want %+v", job.Spec, want)
	}
	if secret.Name != job.Name || secret.Namespace != "agents" || !metav1.IsControlledBy(&secret, &job) ||
		len(secret.Data) != 1 || string(secret.Data["token"]) != mcpToken {
		t.Errorf("Secret %+v", secret)
	}

	at.want(t, login, "order-4711", startBody("prompt", "another"), 409, "Idempotency-Key")
	jobJSON, _ := json.Marshal(job)
	secretJSON, _ := json.Marshal(secret)
	secretText := string(secretJSON) + string(secret.Data["token"])
	at.mu.Lock()
	logs := at.logs.String()
	at.mu.Unlock()
	if !strings.Contains(logs, `"client"="paintbox" "method"="POST" "status"=201 "job"="`+job.Name+`"`) {
		t.Errorf("logs\n%s", logs)
	}
	for where, text := range map[string]string{"job": string(jobJSON), "Secret": secretText, "answer": w.Body.String(), "logs": logs} {
		for _, part := range append(strings.Split(login, "."), testSubject) {
			if strings.Contains(text, part) {
				t.Errorf("the %s has a part of the login token", where)
			}
		}
		if where != "Secret" && strings.Contains(text, mcpToken) {
			t.Errorf("the %s has the MCP token", where)
		}
		if strings.Contains(text, "order-4711") || where != "job" && strings.Contains(text, "postcard") {
			t.Errorf("the %s has the key or the prompt", where)
		}
	}
}

// The title and the link are kept for the owners. No answer and no log line has
// them.
func TestStartTitleAndLink(t *testing.T) {
	at := newAPITest(t)
	body := strings.Replace(startBody("title", "Birthday card for Ida"), "{", `{"link":"https://paintbox.example.com/projects/7",`, 1)
	w := at.post(at.token(nil), "k", body)
	jobs, _ := at.objects(t)
	if w.Code != 201 || len(jobs) != 1 || jobs[0].Spec.Title != "Birthday card for Ida" || jobs[0].Spec.Link != "https://paintbox.example.com/projects/7" {
		t.Fatalf("%d %s, jobs %+v", w.Code, w.Body, jobs)
	}
	at.mu.Lock()
	defer at.mu.Unlock()
	meta, _ := json.Marshal(jobs[0].ObjectMeta)
	for where, text := range map[string]string{"answer": w.Body.String(), "logs": at.logs.String(), "metadata": string(meta)} {
		if strings.Contains(text, "Ida") || strings.Contains(text, "projects/7") {
			t.Errorf("the %s has the title or the link: %s", where, text)
		}
	}
}

func TestStartRepeated(t *testing.T) {
	at := newAPITest(t)
	body := startBody("model", "sonnet")
	first := at.token(nil)
	at.want(t, first, "k", body, 201, jobID("paintbox", "k"))
	at.want(t, first, "k", body, 200, jobID("paintbox", "k"))
	at.clock = at.clock.Add(2 * time.Hour)
	at.want(t, first, "k", body, 401, "unauthorized")
	renewed := at.token(nil)
	at.want(t, renewed, "k", body, 200, jobID("paintbox", "k"))
	for path, value := range map[string]any{"prompt": "another", "mcp.token": mcpToken + "x", "callbackUrl": nil, "timeoutSeconds": 301,
		"title": "Postcard", "link": "https://paintbox.example.com/7"} {
		at.want(t, renewed, "k", startBody(path, value), 409, "Idempotency-Key")
	}
	at.wantObjects(t, 1, 1)

	at.want(t, fixedToken, "k", body, 201, jobID("gallery", "k")) // another client's key is another job
	const rotated = "rotated-token-0123456789-0123456789"
	if err := at.secrets.Update(t.Context(), tokenSecret("gallery", rotated)); err != nil {
		t.Fatal(err)
	}
	at.want(t, rotated, "k", body, 200, jobID("gallery", "k"))
	at.wantObjects(t, 2, 2)

	// The answer shows the job as it is now.
	var job aiv1.AgentJob
	if err := at.kube.Get(t.Context(), client.ObjectKey{Namespace: "agents", Name: jobID("paintbox", "k")}, &job); err != nil {
		t.Fatal(err)
	}
	now := metav1.NewTime(at.clock)
	job.Status = aiv1.AgentJobStatus{Phase: aiv1.JobPhaseFailed, Message: "no", CostUSD: "0.12", StartedAt: &now, FinishedAt: &now}
	if err := at.kube.Update(t.Context(), &job); err != nil {
		t.Fatal(err)
	}
	at.want(t, renewed, "k", body, 200, `"phase":"Failed","message":"no","costUSD":"0.12","startedAt":"2026-12-24T14:00:00Z","finishedAt":"2026-12-24T14:00:00Z"}`)
}

func TestStartWebSearch(t *testing.T) {
	at := newAPITest(t)
	for i := range at.clients {
		at.clients[i].WebSearch = true
	}
	login, plain, search := at.token(nil), startBody("webSearch", nil), startBody("webSearch", true)
	at.want(t, login, "plain", plain, 201, "Pending")
	at.want(t, login, "search", search, 201, "Pending")
	jobs, _ := at.objects(t)
	for _, job := range jobs {
		if want := job.Name == jobID("paintbox", "search"); job.Spec.WebSearch != want {
			t.Errorf("job %s: webSearch %v, want %v", job.Name, job.Spec.WebSearch, want)
		}
	}
	at.want(t, login, "plain", startBody("webSearch", false), 200, "Pending")
	at.want(t, login, "plain", search, 409, "Idempotency-Key")
	at.want(t, login, "search", search, 200, "Pending")
	at.want(t, login, "search", plain, 409, "Idempotency-Key")
}

func TestStartParallel(t *testing.T) {
	at := newAPITest(t)
	tokens := []string{at.token(nil), at.token(map[string]any{"jti": "2"})}
	var mu sync.Mutex
	codes := map[int]int{}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			w := at.post(tokens[i%2], "k", startBody("model", "sonnet"))
			mu.Lock()
			defer mu.Unlock()
			codes[w.Code]++
			if !strings.Contains(w.Body.String(), jobID("paintbox", "k")) {
				t.Errorf("answer %s", w.Body)
			}
		})
	}
	wg.Wait()
	if codes[201] != 1 || codes[200] != 7 {
		t.Errorf("status codes %v, want one 201", codes)
	}
	at.wantObjects(t, 1, 1)
}

func TestStartHealsMissingSecret(t *testing.T) {
	at := newAPITest(t)
	body, broken := startBody("model", "sonnet"), true
	at.api.Client = interceptor.NewClient(at.kube, interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if _, ok := obj.(*corev1.Secret); ok && broken {
				return apierrors.NewServiceUnavailable("down")
			}
			return c.Create(ctx, obj, opts...)
		}})
	at.want(t, at.token(nil), "k", body, 503, "try again")
	at.wantObjects(t, 1, 0)
	broken = false
	at.want(t, at.token(nil), "k", startBody("prompt", "another"), 409, "")
	at.wantObjects(t, 1, 0)
	at.want(t, at.token(nil), "k", body, 200, "Pending")
	at.wantObjects(t, 1, 1)
}

// The Secret of a deleted job with the same key is neither used nor compared.
func TestStartLeftoverSecret(t *testing.T) {
	at := newAPITest(t)
	yes := true
	left := tokenSecret(jobID("paintbox", "k"), mcpToken)
	left.Namespace = "agents"
	left.OwnerReferences = []metav1.OwnerReference{{APIVersion: "ai.wiemers.me/v1alpha1", Kind: "AgentJob", Name: left.Name, UID: "old", Controller: &yes}}
	if err := at.kube.Create(t.Context(), left); err != nil {
		t.Fatal(err)
	}
	body := startBody("model", "sonnet")
	if w := at.post(at.token(nil), "k", body); w.Code != 503 || w.Header().Get("Retry-After") != "10" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if err := at.kube.Delete(t.Context(), left); err != nil {
		t.Fatal(err)
	}
	at.want(t, at.token(nil), "k", body, 200, "Pending")
	at.wantObjects(t, 1, 1)
}

func TestStartRefused(t *testing.T) {
	at := newAPITest(t)
	login := at.token(nil)
	at.want(t, login, "", startBody("model", "sonnet"), 400, "Idempotency-Key")
	at.want(t, login, "k", startBody("maxCostUSD", "2.00"), 422, "maxCostUSD 2.00 is over this client's limit of 1.00")
	at.want(t, login, "k", startBody("model", "composer"), 422, "jobs run on claude only")
	at.want(t, login, "k", startBody("model", "haiku"), 422, "the project does not allow the model haiku")
	for method, status := range map[string]int{http.MethodGet: 405, http.MethodPost: 404} {
		path := Path
		if status == 404 {
			path = "/metrics"
		}
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+login)
		w := httptest.NewRecorder()
		if at.api.ServeHTTP(w, r); w.Code != status || !strings.Contains(w.Body.String(), `{"error":`) {
			t.Errorf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
	}
	at.wantObjects(t, 0, 0)
}

func TestStartKubernetesErrors(t *testing.T) {
	gr := schema.GroupResource{Group: "ai.wiemers.me", Resource: "agentjobs"}
	exists, down := apierrors.NewAlreadyExists(gr, "x"), apierrors.NewServiceUnavailable("secret-detail")
	for name, tc := range map[string]struct {
		get, createJob, createSecret, read error
		status                             int
	}{
		"no project":        {get: apierrors.NewNotFound(gr, "secret-detail"), status: 500},
		"forbidden":         {createJob: apierrors.NewForbidden(gr, "x", errors.New("secret-detail")), status: 500},
		"invalid":           {createJob: apierrors.NewInvalid(schema.GroupKind{Kind: "AgentJob"}, "postcard", nil), status: 500},
		"timeout":           {createJob: context.DeadlineExceeded, status: 503},
		"job unreadable":    {createJob: exists, read: down, status: 503},
		"job gone":          {createJob: exists, read: apierrors.NewNotFound(gr, "x"), status: 503},
		"Secret unreadable": {createSecret: exists, read: down, status: 503},
	} {
		t.Run(name, func(t *testing.T) {
			at := newAPITest(t)
			at.api.Client = interceptor.NewClient(at.kube, interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if tc.get != nil {
						return tc.get
					}
					return c.Get(ctx, key, obj, opts...)
				},
				Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
					err := tc.createJob
					if _, ok := obj.(*corev1.Secret); ok {
						err = tc.createSecret
					}
					if err != nil {
						return err
					}
					return c.Create(ctx, obj, opts...)
				}})
			at.api.Reader = interceptor.NewClient(at.kube, interceptor.Funcs{
				Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
					return tc.read
				}})
			w := at.post(at.token(nil), "k", startBody("model", "sonnet"))
			if w.Code != tc.status || strings.Contains(w.Body.String(), "secret-detail") {
				t.Errorf("%d %s, want %d without details", w.Code, w.Body, tc.status)
			}
			at.mu.Lock()
			defer at.mu.Unlock()
			if logs := at.logs.String(); !strings.Contains(logs, "Job API request failed") || strings.Contains(logs, "postcard") {
				t.Errorf("logs\n%s", logs)
			}
		})
	}
}

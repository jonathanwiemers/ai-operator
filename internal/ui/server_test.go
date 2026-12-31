package ui

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/claims"
)

// fakeIdP is a minimal OpenID provider: discovery, keys, token, userinfo.
type fakeIdP struct {
	srv  *httptest.Server
	key  *rsa.PrivateKey
	user map[string]any // claims of the ID token
	info map[string]any // extra claims of the userinfo response

	mu    sync.Mutex
	codes map[string]pendingCode
}

type pendingCode struct {
	nonce, challenge string
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeIdP{key: key, codes: map[string]pendingCode{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		iss := idp.srv.URL
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                iss,
			"authorization_endpoint":                iss + "/authorize",
			"token_endpoint":                        iss + "/token",
			"jwks_uri":                              iss + "/keys",
			"userinfo_endpoint":                     iss + "/userinfo",
			"end_session_endpoint":                  iss + "/logout",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
			{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"},
		}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		idp.mu.Lock()
		pc, ok := idp.codes[r.Form.Get("code")]
		delete(idp.codes, r.Form.Get("code"))
		idp.mu.Unlock()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != pc.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		claims := map[string]any{
			"iss": idp.srv.URL, "aud": "ui-client", "nonce": pc.nonce,
			"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		}
		maps.Copy(claims, idp.user)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "at", "token_type": "Bearer", "expires_in": 3600, "id_token": idp.sign(t, claims),
		})
	})
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer at" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		out := map[string]any{"sub": idp.user["sub"]}
		maps.Copy(out, idp.info)
		_ = json.NewEncoder(w).Encode(out)
	})
	idp.srv = httptest.NewServer(mux)
	t.Cleanup(idp.srv.Close)
	return idp
}

func (idp *fakeIdP) sign(t *testing.T, claims map[string]any) string {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: idp.key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(claims)
	obj, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	s, err := obj.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// authorize plays the provider's login page: it accepts the authorization
// request and returns the redirect back to the app.
func (idp *fakeIdP) authorize(t *testing.T, authURL string) string {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil || !strings.HasPrefix(authURL, idp.srv.URL+"/authorize") {
		t.Fatalf("not an authorization URL: %s", authURL)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "ui-client" {
		t.Fatalf("authorization request: %v", q)
	}
	code := rand.Text()
	idp.mu.Lock()
	idp.codes[code] = pendingCode{nonce: q.Get("nonce"), challenge: q.Get("code_challenge")}
	idp.mu.Unlock()
	return q.Get("redirect_uri") + "?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
}

func testObjects() []client.Object {
	project := func(ns, name string) *aiv1.AgentProject {
		return &aiv1.AgentProject{
			Namespace: ns, Name: name,
			Spec: aiv1.AgentProjectSpec{GitLab: aiv1.GitLabSpec{URL: "https://gitlab.example.com", Project: "acme/" + name}},
		}
	}
	return []client.Object{
		project("team-a", "shop"),
		project("team-b", "billing"),
		&aiv1.AgentTask{
			Namespace: "team-a", Name: "shop-spec-m3-checkout",
			Spec: aiv1.AgentTaskSpec{
				ProjectRef: "shop", Type: aiv1.TaskTypeSpec, RunRequest: 1,
				Milestone: &aiv1.MilestoneRef{ID: 30, IID: 3, Title: "Checkout"},
			},
			Status: aiv1.AgentTaskStatus{
				Run:  aiv1.RunStatus{ObservedRunRequest: 1, LastResult: aiv1.RunResultSucceeded, CostUSD: "1.25"},
				Plan: []aiv1.PlannedIssue{{Key: "a", IID: 42, Title: "Add PayPal"}},
			},
		},
		&aiv1.AgentTask{
			Namespace: "team-a", Name: "shop-42-add-paypal",
			Spec: aiv1.AgentTaskSpec{
				ProjectRef: "shop", Type: aiv1.TaskTypeImplement, RunRequest: 2,
				Milestone: &aiv1.MilestoneRef{ID: 30, IID: 3, Title: "Checkout"},
				Issue:     &aiv1.IssueRef{IID: 42, Title: "Add PayPal"},
			},
			Status: aiv1.AgentTaskStatus{
				Phase: aiv1.TaskPhaseRunning,
				// Only says a pod exists: the pod read is the task's own.
				PodName: "billing-7-invoice",
				Run:     aiv1.RunStatus{ObservedRunRequest: 1, ActiveRunRequest: 2, CurrentStep: "10 run implementer", CostUSD: "0.50"},
			},
		},
		&aiv1.AgentTask{
			Namespace: "team-b", Name: "billing-7-invoice",
			Spec: aiv1.AgentTaskSpec{ProjectRef: "billing", Type: aiv1.TaskTypeImplement, Issue: &aiv1.IssueRef{IID: 7}},
		},
	}
}

type testEnv struct {
	idp    *fakeIdP
	srv    *httptest.Server
	hub    *Hub
	client *http.Client
	server *Server
	reader client.Client
}

func newTestEnv(t *testing.T, cfg *Config) *testEnv {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := aiv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	// Plans have the status subresource: the UI patches their drafts there.
	reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(testObjects()...).WithStatusSubresource(&aiv1.AgentPlan{}).Build()
	env := &testEnv{hub: NewHub(), reader: reader}
	if cfg.Auth.Mode != AuthNone {
		env.idp = newFakeIdP(t)
		cfg.OIDC.IssuerURL = env.idp.srv.URL
	}
	static := fstest.MapFS{
		"index.html":      {Data: []byte("<!doctype html><div id=app></div>")},
		"assets/app-1.js": {Data: []byte("console.log(1)")},
	}
	var handler http.Handler
	env.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	t.Cleanup(env.srv.Close)
	if cfg.ExternalURL == "" {
		cfg.ExternalURL = env.srv.URL
	}
	cfg.Default()
	if err := cfg.Validate("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(cfg, reader, env.hub, static, logr.Discard())
	if err != nil {
		t.Fatal(err)
	}
	handler = s.Handler()
	env.server = s
	jar, _ := cookiejar.New(nil)
	env.client = &http.Client{
		Jar: jar,
		// Follow redirects within the app, stop at the provider.
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			if env.idp != nil && strings.HasPrefix(req.URL.String(), env.idp.srv.URL) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	return env
}

// get fetches the team-a object name from env's fake client, or fails the test.
func get[T any, P interface {
	*T
	client.Object
}](t *testing.T, env *testEnv, name string) P {
	t.Helper()
	obj := P(new(T))
	if err := env.reader.Get(context.Background(), client.ObjectKey{Namespace: "team-a", Name: name}, obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

// update gets the team-a object name, runs mutate, then Update, or fails the test.
func update[T any, P interface {
	*T
	client.Object
}](t *testing.T, env *testEnv, name string, mutate func(P)) P {
	t.Helper()
	obj := get[T, P](t, env, name)
	mutate(obj)
	if err := env.reader.Update(context.Background(), obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

// updateStatus gets the team-a object name, runs mutate, then Status().Update, or fails the test.
func updateStatus[T any, P interface {
	*T
	client.Object
}](t *testing.T, env *testEnv, name string, mutate func(P)) P {
	t.Helper()
	obj := get[T, P](t, env, name)
	mutate(obj)
	if err := env.reader.Status().Update(context.Background(), obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

func oidcConfig(rules ...Rule) *Config {
	return &Config{
		OIDC: OIDCConfig{
			ClientID: "ui-client",
			Claims:   claims.Claims{Roles: `claims["urn:zitadel:iam:org:project:roles"]`},
		},
		Authorization: AuthorizationConfig{Rules: rules},
		SessionKey:    strings.Repeat("s", 32),
	}
}

func (e *testEnv) get(t *testing.T, path string, out any) int {
	t.Helper()
	resp, err := e.client.Get(e.srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode
}

// login runs the whole login flow and returns where the app sent the
// browser at the end.
func (e *testEnv) login(t *testing.T, returnTo string) string {
	t.Helper()
	resp, err := e.client.Get(e.srv.URL + pathLogin + "?return=" + url.QueryEscape(returnTo))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("login: status %d", resp.StatusCode)
	}
	callback := e.idp.authorize(t, resp.Header.Get("Location"))
	resp, err = e.client.Get(callback)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.Request.URL.RequestURI()
}

func TestLoginAndAccess(t *testing.T) {
	env := newTestEnv(t, oidcConfig(Rule{Roles: []string{"shop-devs"}, Projects: []string{"team-a/*"}}))
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	// Zitadel returns the roles from userinfo unless told otherwise.
	env.idp.info = map[string]any{"urn:zitadel:iam:org:project:roles": map[string]any{"shop-devs": map[string]any{"1": "acme"}}}

	if code := env.get(t, "/api/v1/projects", nil); code != http.StatusUnauthorized {
		t.Fatalf("before login: status %d", code)
	}
	if got := env.login(t, "/projects/team-a/shop"); got != "/projects/team-a/shop" {
		t.Errorf("after login the browser is at %q", got)
	}

	var me struct {
		Username string   `json:"username"`
		Roles    []string `json:"roles"`
	}
	env.get(t, "/api/v1/me", &me)
	if me.Username != "ada@example.com" || len(me.Roles) != 1 || me.Roles[0] != "shop-devs" {
		t.Errorf("me = %+v", me)
	}

	var projects []ProjectSummary
	env.get(t, "/api/v1/projects", &projects)
	if len(projects) != 1 || projects[0].Name != "shop" {
		t.Fatalf("projects = %+v", projects)
	}
	p := projects[0]
	if p.Tasks != 2 || p.Stages[StageWorking] != 1 || p.Stages[StagePlanned] != 1 {
		t.Errorf("summary = %+v", p)
	}
	if p.GitLab.WebURL != "https://gitlab.example.com/acme/shop" {
		t.Errorf("gitlab = %+v", p.GitLab)
	}

	var d ProjectDetail
	if code := env.get(t, "/api/v1/projects/team-a/shop", &d); code != http.StatusOK {
		t.Fatalf("project: status %d", code)
	}
	if len(d.Milestones) != 1 || d.Milestones[0].Spec == nil || len(d.Milestones[0].Tasks) != 1 {
		t.Fatalf("milestones = %+v", d.Milestones)
	}
	if d.Milestones[0].WebURL != "https://gitlab.example.com/acme/shop/-/milestones/3" {
		t.Errorf("milestone URL = %s", d.Milestones[0].WebURL)
	}

	var task struct {
		Task Task `json:"task"`
	}
	if code := env.get(t, "/api/v1/projects/team-a/shop/tasks/shop-42-add-paypal", &task); code != http.StatusOK {
		t.Fatalf("task: status %d", code)
	}
	if task.Task.Stage != StageWorking || task.Task.Status.Run.CurrentStep != "10 run implementer" {
		t.Errorf("task = %+v", task.Task)
	}

	// Other projects do not exist for this user.
	for _, path := range []string{
		"/api/v1/projects/team-b/billing",
		"/api/v1/projects/team-b/billing/tasks/billing-7-invoice",
		"/api/v1/projects/team-a/shop/tasks/billing-7-invoice",
		"/api/v1/projects/team-a/nope",
	} {
		if code := env.get(t, path, nil); code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, code)
		}
	}
}

func TestLoginWithoutAccess(t *testing.T) {
	env := newTestEnv(t, oidcConfig(Rule{Roles: []string{"admin"}}))
	env.idp.user = map[string]any{"sub": "u2", "email": "bob@example.com"}
	env.login(t, "/")
	var projects []ProjectSummary
	if code := env.get(t, "/api/v1/projects", &projects); code != http.StatusOK || len(projects) != 0 {
		t.Fatalf("status %d, projects %+v", code, projects)
	}
}

func TestLoginFailures(t *testing.T) {
	env := newTestEnv(t, oidcConfig())
	env.idp.user = map[string]any{"sub": "u1"} // no email: the default username falls back to sub

	// A callback without a login started here.
	resp, err := env.client.Get(env.srv.URL + pathCallback + "?code=x&state=y")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Request.URL.Query().Get("login_error"); got != errExpired {
		t.Errorf("callback without login ended at %s", resp.Request.URL)
	}

	// A wrong state.
	resp, err = env.client.Get(env.srv.URL + pathLogin)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	cb, _ := url.Parse(env.idp.authorize(t, resp.Header.Get("Location")))
	q := cb.Query()
	q.Set("state", "forged")
	cb.RawQuery = q.Encode()
	resp, err = env.client.Get(cb.String())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Request.URL.Query().Get("login_error"); got != errState {
		t.Errorf("forged state ended at %s", resp.Request.URL)
	}
	if code := env.get(t, "/api/v1/me", nil); code != http.StatusUnauthorized {
		t.Errorf("a failed login left a session: status %d", code)
	}
}

func TestLogout(t *testing.T) {
	env := newTestEnv(t, oidcConfig(Rule{Roles: []string{"*"}}))
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	env.login(t, "/")

	// Another site cannot log the user out.
	req, _ := http.NewRequest(http.MethodPost, env.srv.URL+pathLogout, nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := env.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site logout: status %d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, env.srv.URL+pathLogout, nil)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err = env.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Redirect string `json:"redirect"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if !strings.HasPrefix(out.Redirect, env.idp.srv.URL+"/logout?") || !strings.Contains(out.Redirect, "client_id=ui-client") {
		t.Errorf("logout redirect = %q", out.Redirect)
	}
	if code := env.get(t, "/api/v1/me", nil); code != http.StatusUnauthorized {
		t.Errorf("after logout: status %d", code)
	}
}

func TestEvents(t *testing.T) {
	env := newTestEnv(t, oidcConfig(Rule{Roles: []string{"*"}, Projects: []string{"team-a/*"}}))
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	env.login(t, "/")

	ctx := t.Context()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, env.srv.URL+"/api/v1/events", nil)
	resp, err := env.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	lines := bufio.NewReader(resp.Body)
	readUntil := func(prefix string) string {
		for {
			l, err := lines.ReadString('\n')
			if err != nil {
				t.Fatalf("stream ended: %v", err)
			}
			if after, ok := strings.CutPrefix(l, prefix); ok {
				return strings.TrimSpace(after)
			}
		}
	}
	readUntil(": connected")

	// The subscription is registered before "connected" is written, so
	// all events reach the hub's filter; only the visible one comes out, and
	// a write of jobs is for the live map's stream alone.
	env.hub.Publish(Event{Kind: EventCI, Namespace: "team-a", Name: "shop-42-add-paypal", Project: "shop"})
	env.hub.Publish(Event{Kind: "task", Namespace: "team-b", Name: "billing-7-invoice", Project: "billing"})
	env.hub.Publish(Event{Kind: "task", Namespace: "team-a", Name: "shop-42-add-paypal", Project: "shop"})
	var e Event
	if err := json.Unmarshal([]byte(readUntil("data: ")), &e); err != nil {
		t.Fatal(err)
	}
	if e.Kind != "task" || e.Namespace != "team-a" || e.Name != "shop-42-add-paypal" {
		t.Errorf("event = %+v", e)
	}
}

func TestAuthNone(t *testing.T) {
	env := newTestEnv(t, &Config{Auth: AuthConfig{Mode: AuthNone}})
	var projects []ProjectSummary
	if code := env.get(t, "/api/v1/projects", &projects); code != http.StatusOK || len(projects) != 2 {
		t.Fatalf("status %d, projects %d", code, len(projects))
	}
	var me Me
	env.get(t, "/api/v1/me", &me)
	if me.Renewing || me.IdleUntil != nil {
		t.Errorf("auth mode none: me = %+v", me)
	}
	if code := env.get(t, pathLogin, nil); code != http.StatusNotFound {
		t.Errorf("login in auth mode none: status %d", code)
	}
}

// Anonymous access needs auth mode none: a config that skipped Default and
// Validate, with an empty or unknown mode, must not serve without login.
func TestNewServerRefusesUnknownAuthMode(t *testing.T) {
	for _, mode := range []AuthMode{"", "basic"} {
		cfg := &Config{Auth: AuthConfig{Mode: mode}}
		if s, err := NewServer(cfg, nil, NewHub(), fstest.MapFS{}, logr.Discard()); err == nil || s != nil {
			t.Errorf("auth mode %q: server %v, error %v", mode, s, err)
		}
	}
	cfg := oidcConfig()
	cfg.OIDC.Claims.Roles = "claims[" // does not compile
	cfg.Default()
	if _, err := NewServer(cfg, nil, NewHub(), fstest.MapFS{}, logr.Discard()); err == nil {
		t.Error("oidc with a broken roles claim must fail, not fall back to anonymous")
	}
}

func TestApp(t *testing.T) {
	env := newTestEnv(t, &Config{Auth: AuthConfig{Mode: AuthNone}})
	for path, want := range map[string]string{
		"/":                     "<!doctype html>",
		"/projects/team-a/shop": "<!doctype html>",
		"/assets/app-1.js":      "console.log(1)",
	} {
		resp, err := env.client.Get(env.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), want) {
			t.Errorf("%s: status %d body %q", path, resp.StatusCode, body)
		}
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
			t.Errorf("%s: CSP %q", path, csp)
		}
	}
	for _, path := range []string{"/assets/missing.js", "/api/v1/nope"} {
		if code := env.get(t, path, nil); code != http.StatusNotFound {
			t.Errorf("%s: status %d", path, code)
		}
	}
}

// The Desk's browser checks (web/e2e) serve the app with the CSP of
// web/e2e/csp.txt, so it must be the one the server sends.
func TestCSPMatchesBrowserChecks(t *testing.T) {
	b, err := os.ReadFile("../../web/e2e/csp.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(b)); got != contentSecurityPolicy {
		t.Errorf("web/e2e/csp.txt differs from contentSecurityPolicy:\n got  %q\n want %q", got, contentSecurityPolicy)
	}
}

func TestReturnAfterLoginStaysOnHost(t *testing.T) {
	env := newTestEnv(t, oidcConfig(Rule{Roles: []string{"*"}}))
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	if got := env.login(t, "/\t/evil.example.com"); got != "/" {
		t.Errorf("after login the browser is at %q", got)
	}
}

func TestAuthNoneOnlyForLocalhost(t *testing.T) {
	env := newTestEnv(t, &Config{Auth: AuthConfig{Mode: AuthNone}})
	for host, want := range map[string]int{
		"":                         http.StatusOK, // the test server's 127.0.0.1
		"localhost:9080":           http.StatusOK,
		"[::1]:9080":               http.StatusOK,
		"rebind.attacker.tld:9080": http.StatusMisdirectedRequest,
	} {
		req, _ := http.NewRequest(http.MethodGet, env.srv.URL+"/api/v1/projects", nil)
		if host != "" {
			req.Host = host
		}
		resp, err := env.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("Host %q: status %d, want %d", host, resp.StatusCode, want)
		}
	}
}

func TestEventStreamsPerUser(t *testing.T) {
	env := newTestEnv(t, oidcConfig(Rule{Roles: []string{"*"}}))
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	env.login(t, "/")
	ctx := t.Context()
	open := func() *http.Response {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, env.srv.URL+"/api/v1/events", nil)
		resp, err := env.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	for i := range maxStreamsPerUser {
		resp := open()
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("stream %d: status %d", i, resp.StatusCode)
		}
	}
	resp := open()
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("stream over the limit: status %d", resp.StatusCode)
	}
}

func TestOfflineAccessWarning(t *testing.T) {
	for _, tc := range []struct {
		scopes []string
		warned bool
	}{{[]string{"openid", "email"}, true}, {nil, false}} {
		cfg := oidcConfig()
		cfg.ExternalURL = "https://ai.example.com"
		cfg.OIDC.IssuerURL = "https://idp.example.com"
		cfg.OIDC.Scopes = tc.scopes
		cfg.Default()
		var lines []string
		log := funcr.New(func(_, args string) { lines = append(lines, args) }, funcr.Options{})
		if _, err := NewServer(cfg, nil, NewHub(), fstest.MapFS{}, log); err != nil {
			t.Fatal(err)
		}
		got := strings.Contains(strings.Join(lines, "\n"), "offline_access")
		if got != tc.warned {
			t.Errorf("scopes %v: warned = %v, want %v (%v)", tc.scopes, got, tc.warned, lines)
		}
	}
}

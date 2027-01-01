package oidcbroker

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testClientID = "broker-test-client"

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type fakeProvider struct {
	srv   *httptest.Server
	key   *rsa.PrivateKey
	clock *testClock

	mu            sync.Mutex
	refresh       string
	subject       string
	calls         int
	tokenCalls    int
	delay         time.Duration
	tokenStatus   int
	jwksFailures  int
	omitIDToken   int
	accessExpiry  int
	idTokenTTL    time.Duration
	requireHeader string
	lastIDToken   string
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeProvider{
		key:          key,
		clock:        &testClock{now: time.Now()},
		refresh:      "bootstrap",
		subject:      "user-1",
		accessExpiry: 3600,
		idTokenTTL:   time.Hour,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", f.discovery)
	mux.HandleFunc("GET /keys", f.jwks)
	mux.HandleFunc("POST /token", f.token)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeProvider) issuer() string { return f.srv.URL }

func (f *fakeProvider) discovery(w http.ResponseWriter, _ *http.Request) {
	iss := f.issuer()
	writeTestJSON(w, http.StatusOK, map[string]any{
		"issuer":                                iss,
		"authorization_endpoint":                iss + "/authorize",
		"token_endpoint":                        iss + "/token",
		"jwks_uri":                              iss + "/keys",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"grant_types_supported":                 []string{"refresh_token"},
	})
}

func (f *fakeProvider) jwks(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	failures := f.jwksFailures
	if failures > 0 {
		f.jwksFailures--
	}
	f.mu.Unlock()
	if failures > 0 {
		writeTestJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "temporarily_unavailable"})
		return
	}
	pub := f.key.PublicKey
	writeTestJSON(w, http.StatusOK, map[string]any{"keys": []map[string]string{{
		"kty": "RSA",
		"use": "sig",
		"alg": "RS256",
		"kid": "test-key",
		"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}}})
}

func (f *fakeProvider) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeTestJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	f.mu.Lock()
	delay := f.delay
	status := f.tokenStatus
	requireHeader := f.requireHeader
	f.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	if requireHeader != "" && r.Header.Get("X-Test-HTTP-Client") != requireHeader {
		writeTestJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokenCalls++
	if status != 0 {
		writeTestJSON(w, status, map[string]string{"error": "temporarily_unavailable"})
		return
	}
	if r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != f.refresh {
		writeTestJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	f.calls++
	f.refresh = fmt.Sprintf("refresh-%d", f.calls)
	now := f.clock.Now()
	idToken := f.sign(f.subject, now, now.Add(f.idTokenTTL))
	f.lastIDToken = idToken
	accessExpiry := f.accessExpiry
	omit := f.omitIDToken > 0
	if omit {
		f.omitIDToken--
	}
	response := map[string]any{
		"access_token":  fmt.Sprintf("access-token-%d", f.calls),
		"token_type":    "Bearer",
		"expires_in":    accessExpiry,
		"refresh_token": f.refresh,
	}
	if !omit {
		response["id_token"] = idToken
	}
	writeTestJSON(w, http.StatusOK, response)
}

func (f *fakeProvider) sign(subject string, issued, expiry time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT","kid":"test-key"}`))
	claims, err := json.Marshal(map[string]any{
		"iss": f.issuer(),
		"aud": testClientID,
		"sub": subject,
		"jti": fmt.Sprintf("%s-%d", subject, f.calls),
		"iat": issued.Unix(),
		"exp": expiry.Unix(),
	})
	if err != nil {
		panic(err)
	}
	payload := base64.RawURLEncoding.EncodeToString(claims)
	input := header + "." + payload
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	if err != nil {
		panic(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func (f *fakeProvider) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeProvider) tokenCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tokenCalls
}

func (f *fakeProvider) idToken() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastIDToken
}

func (f *fakeProvider) setDelay(d time.Duration) {
	f.mu.Lock()
	f.delay = d
	f.mu.Unlock()
}

func (f *fakeProvider) setSubject(subject string) {
	f.mu.Lock()
	f.subject = subject
	f.mu.Unlock()
}

func (f *fakeProvider) setRefresh(refresh string) {
	f.mu.Lock()
	f.refresh = refresh
	f.mu.Unlock()
}

func (f *fakeProvider) setTokenStatus(status int) {
	f.mu.Lock()
	f.tokenStatus = status
	f.mu.Unlock()
}

func (f *fakeProvider) setJWKSFailures(failures int) {
	f.mu.Lock()
	f.jwksFailures = failures
	f.mu.Unlock()
}

func (f *fakeProvider) setOmitIDToken(count int) {
	f.mu.Lock()
	f.omitIDToken = count
	f.mu.Unlock()
}

func (f *fakeProvider) setAccessExpiry(seconds int) {
	f.mu.Lock()
	f.accessExpiry = seconds
	f.mu.Unlock()
}

func (f *fakeProvider) setRequireHeader(header string) {
	f.mu.Lock()
	f.requireHeader = header
	f.mu.Unlock()
}

func writeTestJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func testConfig(f *fakeProvider, dir string) Config {
	return Config{
		Issuer:         f.issuer(),
		ClientID:       testClientID,
		OrganizationID: "org-1",
		WorkspaceID:    "workspace-1",
		RefreshToken:   "bootstrap",
		EncryptionKey:  bytes.Repeat([]byte{7}, 32),
		CredentialKey:  bytes.Repeat([]byte{9}, 32),
		MetricsToken:   "test-metrics-token",
		StatePath:      filepath.Join(dir, "state.json"),
		HTTPClient:     f.srv.Client(),
		Now:            f.clock.Now,
	}
}

func TestBrokerReturnsIDTokenAndCachesByIDTokenExpiry(t *testing.T) {
	provider := newFakeProvider(t)
	provider.setAccessExpiry(1)
	broker, err := New(testConfig(provider, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	first, err := broker.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.Token != provider.idToken() || first.Token == "access-token-1" {
		t.Fatalf("broker returned the wrong token type: %q", first.Token)
	}
	provider.clock.Advance(2 * time.Minute)
	cached, err := broker.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cached.Token != first.Token || provider.callCount() != 1 {
		t.Fatalf("ID token was not cached by its own expiry: calls = %d", provider.callCount())
	}
	provider.clock.Advance(2 * time.Hour)
	refreshed, err := broker.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Token == first.Token || provider.callCount() != 2 {
		t.Fatalf("expired ID token was not refreshed: calls = %d", provider.callCount())
	}
}

func TestBrokerPersistsRotationBeforeJWKSFailure(t *testing.T) {
	provider := newFakeProvider(t)
	provider.setJWKSFailures(1)
	dir := t.TempDir()
	cfg := testConfig(provider, dir)
	broker, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broker.Token(context.Background()); !errors.Is(err, ErrRefreshRejected) {
		t.Fatalf("error = %v, want ErrRefreshRejected", err)
	}
	// The exchange rotated the refresh token before JWKS failed. A restart
	// must use that rotated token, not the dead bootstrap token.
	cfg.RefreshToken = ""
	restarted, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	if provider.callCount() != 2 {
		t.Fatalf("refresh calls = %d, want 2", provider.callCount())
	}
}

func TestBrokerMissingIDTokenDoesNotLoseRotation(t *testing.T) {
	provider := newFakeProvider(t)
	provider.setOmitIDToken(1)
	cfg := testConfig(provider, t.TempDir())
	broker, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broker.Token(context.Background()); !errors.Is(err, ErrRefreshRejected) {
		t.Fatalf("error = %v, want ErrRefreshRejected", err)
	}
	cfg.RefreshToken = ""
	restarted, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	if provider.callCount() != 2 {
		t.Fatalf("refresh calls = %d, want 2", provider.callCount())
	}
}

func TestBrokerSingleFlightSharesFailure(t *testing.T) {
	provider := newFakeProvider(t)
	provider.setTokenStatus(http.StatusServiceUnavailable)
	provider.setDelay(300 * time.Millisecond)
	broker, err := New(testConfig(provider, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	const callers = 5
	errs := make(chan error, callers)
	for range callers {
		go func() {
			_, err := broker.Token(context.Background())
			errs <- err
		}()
	}
	for range callers {
		if err := <-errs; !errors.Is(err, ErrProviderUnavailable) {
			t.Fatalf("error = %v, want ErrProviderUnavailable", err)
		}
	}
	if got := provider.tokenCallCount(); got != 1 {
		t.Fatalf("token endpoint calls = %d, want one shared attempt", got)
	}
}

func TestBrokerRejectsSubjectChange(t *testing.T) {
	provider := newFakeProvider(t)
	broker, err := New(testConfig(provider, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broker.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	provider.setSubject("user-2")
	provider.clock.Advance(2 * time.Hour)
	if _, err := broker.Token(context.Background()); !errors.Is(err, ErrRefreshRejected) {
		t.Fatalf("error = %v, want ErrRefreshRejected", err)
	}
}

func TestBrokerRejectsInvalidGrant(t *testing.T) {
	provider := newFakeProvider(t)
	provider.setRefresh("some-other-token")
	broker, err := New(testConfig(provider, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broker.Token(context.Background()); !errors.Is(err, ErrRefreshRejected) {
		t.Fatalf("error = %v, want ErrRefreshRejected", err)
	}
}

func TestBrokerStateRejectsWrongKeyAndTenantChange(t *testing.T) {
	provider := newFakeProvider(t)
	cfg := testConfig(provider, t.TempDir())
	broker, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broker.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	wrongKey := cfg
	wrongKey.EncryptionKey = bytes.Repeat([]byte{8}, 32)
	if _, err := New(wrongKey); !errors.Is(err, ErrState) {
		t.Fatalf("wrong-key error = %v, want ErrState", err)
	}
	wrongTenant := cfg
	wrongTenant.OrganizationID = "org-2"
	if _, err := New(wrongTenant); !errors.Is(err, ErrState) {
		t.Fatalf("tenant-change error = %v, want ErrState", err)
	}
}

func TestBrokerFailedSaveRetainsRotatedState(t *testing.T) {
	provider := newFakeProvider(t)
	dir := t.TempDir()
	cfg := testConfig(provider, dir)
	broker, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Make the state directory temporarily unusable after initialization.
	if err := os.Remove(cfg.StatePath); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := broker.Token(context.Background()); !errors.Is(err, ErrState) {
		t.Fatalf("error = %v, want ErrState", err)
	}
	// Restore the directory. The next call must retry the pending write and
	// use the rotated refresh token retained in memory.
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := broker.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	if provider.callCount() != 2 {
		t.Fatalf("refresh calls = %d, want 2", provider.callCount())
	}
}

func TestBrokerStateSaveRecoveryRestoresReadiness(t *testing.T) {
	provider := newFakeProvider(t)
	broker, err := New(testConfig(provider, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	now := provider.clock.Now()
	broker.mu.Lock()
	broker.state = State{
		RefreshToken:   "refresh-1",
		IDToken:        "cached-id-token",
		Expiry:         now.Add(time.Hour),
		OrganizationID: "org-1",
		WorkspaceID:    "workspace-1",
		Subject:        "user-1",
	}
	broker.persisted = false
	broker.mu.Unlock()
	broker.statsMu.Lock()
	broker.lastRefreshErr = ErrState
	broker.lastRefreshError = "state_error"
	broker.statsMu.Unlock()

	if !broker.Ready() {
		t.Fatal("broker did not recover readiness after the state write succeeded")
	}
	token, err := broker.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token.Token != "cached-id-token" || broker.Health().Status != "ok" {
		t.Fatalf("state recovery did not restore readiness: token = %q, health = %+v", token.Token, broker.Health())
	}
}

func TestBrokerReadyKeepsUsableTokenDuringProviderFailure(t *testing.T) {
	provider := newFakeProvider(t)
	broker, err := New(testConfig(provider, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broker.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	broker.recordRefresh(ErrProviderUnavailable)
	if !broker.Ready() {
		t.Fatal("broker with a usable cached token became unready")
	}
	if broker.Health().Status != "degraded" {
		t.Fatal("health did not retain the provider failure")
	}
}

func TestBrokerRejectTokenForcesFreshIDToken(t *testing.T) {
	provider := newFakeProvider(t)
	broker, err := New(testConfig(provider, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	first, err := broker.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := broker.RejectToken(context.Background(), first.Token)
	if err != nil {
		t.Fatal(err)
	}
	if second.Token == first.Token || provider.callCount() != 2 {
		t.Fatalf("rejected token was not replaced: calls = %d", provider.callCount())
	}
	cached, err := broker.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cached.Token != second.Token || provider.callCount() != 2 {
		t.Fatalf("replacement was not cached: calls = %d", provider.callCount())
	}
}

func TestBrokerRejectTokenHashOnlyRotatesMatchingToken(t *testing.T) {
	provider := newFakeProvider(t)
	broker, err := New(testConfig(provider, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	first, err := broker.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	mismatch, err := broker.RejectTokenHash(context.Background(), strings.Repeat("0", 64))
	if err != nil {
		t.Fatal(err)
	}
	if mismatch.Token != first.Token || provider.callCount() != 1 {
		t.Fatalf("mismatched digest rotated the token: calls = %d", provider.callCount())
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(first.Token)))
	second, err := broker.RejectTokenHash(context.Background(), digest)
	if err != nil {
		t.Fatal(err)
	}
	if second.Token == first.Token || provider.callCount() != 2 {
		t.Fatalf("matching digest did not replace the token: calls = %d", provider.callCount())
	}
	if _, err := broker.RejectTokenHash(context.Background(), "not-a-digest"); err == nil {
		t.Fatal("invalid digest was accepted")
	}
}

type testRoundTripper struct {
	base http.RoundTripper
}

func (t testRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	request.Header.Set("X-Test-HTTP-Client", "configured")
	return t.base.RoundTrip(request)
}

func TestBrokerUsesConfiguredHTTPClientForExchange(t *testing.T) {
	provider := newFakeProvider(t)
	provider.setRequireHeader("configured")
	cfg := testConfig(provider, t.TempDir())
	cfg.HTTPClient = provider.srv.Client()
	cfg.HTTPClient.Transport = testRoundTripper{base: cfg.HTTPClient.Transport}
	broker, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broker.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestCredentialsSurviveRestartAndRejectTampering(t *testing.T) {
	key := bytes.Repeat([]byte{4}, 32)
	credentials, err := NewCredentials(key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	credentials.now = func() time.Time { return now }
	credential, err := credentials.Issue("project-a", "agents", "pod-a", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := NewCredentials(key)
	if err != nil {
		t.Fatal(err)
	}
	restarted.now = credentials.now
	if grant, err := restarted.Authenticate(credential.Token); err != nil || grant.Project != "project-a" || grant.Operator {
		t.Fatalf("restart authentication = %+v, %v", grant, err)
	}
	operatorCredential, err := credentials.IssueOperator(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if grant, err := restarted.Authenticate(operatorCredential.Token); err != nil || !grant.Operator || grant.Project != OperatorProject {
		t.Fatalf("operator authentication = %+v, %v", grant, err)
	}
	wrongKey, err := NewCredentials(bytes.Repeat([]byte{5}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrongKey.Authenticate(credential.Token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong-key error = %v, want ErrUnauthorized", err)
	}
	parts := strings.Split(credential.Token, ".")
	parts[0] = parts[0][:len(parts[0])-1] + "A"
	if _, err := restarted.Authenticate(strings.Join(parts, ".")); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("tampering error = %v, want ErrUnauthorized", err)
	}
	restarted.now = func() time.Time { return now.Add(2 * time.Hour) }
	if _, err := restarted.Authenticate(credential.Token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expiry error = %v, want ErrUnauthorized", err)
	}
}

func TestHandlerAcceptsOperatorCredentialAfterBrokerRestart(t *testing.T) {
	provider := newFakeProvider(t)
	cfg := testConfig(provider, t.TempDir())
	if _, err := New(cfg); err != nil {
		t.Fatal(err)
	}
	credentials, err := NewCredentials(cfg.CredentialKey)
	if err != nil {
		t.Fatal(err)
	}
	credential, err := credentials.Issue("project-a", "agents", "pod-a", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// Recreate both processes' verification state. The operator-issued
	// credential must remain valid without a registry or reissue.
	restartedBroker, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	restartedCredentials, err := NewCredentials(cfg.CredentialKey)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(restartedBroker, restartedCredentials)
	req := httptest.NewRequest(http.MethodGet, "/token?project=project-a", nil)
	req.Header.Set("Authorization", "Bearer "+credential.Token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("restart request status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestHandlerAuthenticatesScopesAndRejectsTokens(t *testing.T) {
	provider := newFakeProvider(t)
	cfg := testConfig(provider, t.TempDir())
	broker, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := NewCredentials(cfg.CredentialKey)
	if err != nil {
		t.Fatal(err)
	}
	credential, err := credentials.Issue("project-a", "agents", "pod-a", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(broker, credentials)

	request := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var reader *bytes.Reader
		if body == nil {
			reader = bytes.NewReader(nil)
		} else {
			data, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(data)
		}
		req := httptest.NewRequest(method, path, reader)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		return recorder
	}

	response := request(http.MethodGet, "/token?project=project-a", credential.Token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("valid request status = %d, body = %s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
	var token Token
	if err := json.Unmarshal(responseBody(t, response), &token); err != nil {
		t.Fatal(err)
	}
	if token.Token != provider.idToken() || token.Project != "project-a" || token.OrganizationID != "org-1" || token.WorkspaceID != "workspace-1" {
		t.Fatalf("unexpected token response: %+v", token)
	}
	if response := request(http.MethodGet, "/token?project=project-b", credential.Token, nil); response.Code != http.StatusForbidden {
		t.Fatalf("cross-project status = %d, want 403", response.Code)
	}
	if response := request(http.MethodGet, "/token?project=project-a", "", nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("missing credential status = %d, want 401", response.Code)
	}

	rejected := request(http.MethodPost, "/token/reject", credential.Token, map[string]string{
		"project": "project-a",
		"token":   token.Token,
	})
	if rejected.Code != http.StatusOK {
		t.Fatalf("reject status = %d, body = %s", rejected.Code, rejected.Body.String())
	}
	var replacement Token
	if err := json.Unmarshal(responseBody(t, rejected), &replacement); err != nil {
		t.Fatal(err)
	}
	if replacement.Token == token.Token || provider.callCount() != 2 {
		t.Fatalf("rejected token was not replaced: calls = %d", provider.callCount())
	}
	if response := request(http.MethodPost, "/token/reject", credential.Token, map[string]string{
		"project": "project-a",
		"token":   replacement.Token,
	}); response.Code != http.StatusTooManyRequests {
		t.Fatalf("repeated rejection status = %d, want 429", response.Code)
	}
	if response := request(http.MethodPost, "/token/reject", credential.Token, map[string]string{
		"project": "project-b",
		"token":   replacement.Token,
	}); response.Code != http.StatusForbidden {
		t.Fatalf("cross-project reject status = %d, want 403", response.Code)
	}

	credentials.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if response := request(http.MethodGet, "/token?project=project-a", credential.Token, nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("expired credential status = %d, want 401", response.Code)
	}
}

func TestHandlerRejectsTokenBySHA256(t *testing.T) {
	provider := newFakeProvider(t)
	cfg := testConfig(provider, t.TempDir())
	broker, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := NewCredentials(cfg.CredentialKey)
	if err != nil {
		t.Fatal(err)
	}
	credential, err := credentials.Issue("project-a", "agents", "pod-a", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	current, err := broker.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(broker, credentials)
	body := fmt.Sprintf(`{"project":"project-a","tokenSha256":%q}`, fmt.Sprintf("%x", sha256.Sum256([]byte(current.Token))))
	req := httptest.NewRequest(http.MethodPost, "/token/reject", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+credential.Token)
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("hash rejection status = %d, body = %s", response.Code, response.Body.String())
	}
	var replacement Token
	if err := json.Unmarshal(responseBody(t, response), &replacement); err != nil {
		t.Fatal(err)
	}
	if replacement.Token == current.Token || provider.callCount() != 2 {
		t.Fatalf("hash rejection did not replace the token: calls = %d", provider.callCount())
	}

	req = httptest.NewRequest(http.MethodPost, "/token/reject", strings.NewReader(`{"project":"project-a","tokenSha256":"bad"}`))
	req.Header.Set("Authorization", "Bearer "+credential.Token)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid hash status = %d, want 400", response.Code)
	}
}

func TestHandlerHealthAndMetrics(t *testing.T) {
	provider := newFakeProvider(t)
	provider.setTokenStatus(http.StatusServiceUnavailable)
	cfg := testConfig(provider, t.TempDir())
	broker, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := NewCredentials(cfg.CredentialKey)
	if err != nil {
		t.Fatal(err)
	}
	credential, err := credentials.Issue("project-a", "", "", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	operatorCredential, err := credentials.IssueOperator(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(broker, credentials)
	request := func(path string) *httptest.ResponseRecorder {
		return requestWithToken(handler, path, credential.Token)
	}
	operatorRequest := func(path string) *httptest.ResponseRecorder {
		return requestWithToken(handler, path, operatorCredential.Token)
	}
	if response := request("/token?project=project-a"); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("token status = %d, want 503", response.Code)
	}
	if response := request("/healthz"); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "degraded") {
		t.Fatalf("health = %d %s", response.Code, response.Body.String())
	}
	if response := request("/readyz"); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready status = %d, want 503", response.Code)
	}
	if response := requestWithToken(handler, "/metrics", ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("missing metrics credential status = %d, want 401", response.Code)
	}
	if response := request("/metrics"); response.Code != http.StatusForbidden {
		t.Fatalf("pod metrics status = %d, want 403", response.Code)
	}
	metrics := operatorRequest("/metrics")
	if metrics.Code != http.StatusOK || !strings.Contains(metrics.Body.String(), "oidc_broker_refresh_failures_total 1") {
		t.Fatalf("metrics = %d %s", metrics.Code, metrics.Body.String())
	}
	if response := requestWithToken(handler, "/metrics", "test-metrics-token"); response.Code != http.StatusOK {
		t.Fatalf("metrics token status = %d, want 200", response.Code)
	}
	if strings.Contains(metrics.Body.String(), "access-token") ||
		(provider.idToken() != "" && strings.Contains(metrics.Body.String(), provider.idToken())) {
		t.Fatal("metrics contain token material")
	}
	provider.setTokenStatus(0)
	provider.clock.Advance(2 * time.Second)
	if response := request("/token?project=project-a"); response.Code != http.StatusOK {
		t.Fatalf("recovery status = %d, body = %s", response.Code, response.Body.String())
	}
	if response := request("/readyz"); response.Code != http.StatusOK {
		t.Fatalf("ready status after recovery = %d", response.Code)
	}
}

func TestRejectionLimiterBoundsCredentialAndProject(t *testing.T) {
	limiter := newRejectionLimiter()
	now := time.Now()
	limiter.now = func() time.Time { return now }
	if !limiter.Allow("pod-a", "project-a") {
		t.Fatal("first rejection was limited")
	}
	if limiter.Allow("pod-a", "project-a") {
		t.Fatal("same credential was allowed to force another refresh")
	}
	if limiter.Allow("pod-b", "project-a") {
		t.Fatal("project was allowed to force another refresh")
	}
	now = now.Add(6 * time.Second)
	if !limiter.Allow("pod-b", "project-a") {
		t.Fatal("project limit did not expire")
	}
	now = now.Add(31 * time.Second)
	if !limiter.Allow("pod-a", "project-a") {
		t.Fatal("credential limit did not expire")
	}
}

func requestWithToken(handler http.Handler, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func responseBody(t *testing.T, recorder *httptest.ResponseRecorder) []byte {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	return recorder.Body.Bytes()
}

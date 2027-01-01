package jobs

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr/funcr"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

const (
	testAudience = "312345678901234567"
	testSubject  = "298765432109876543"
	fixedToken   = "gallery-token-0123456789-0123456789"
)

// testKeys are made once: RSA keys are slow to generate.
var testKeys = sync.OnceValue(func() [2]*rsa.PrivateKey {
	var keys [2]*rsa.PrivateKey
	for i := range keys {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		keys[i] = k
	}
	return keys
})

// fakeProvider serves discovery and one key, and counts the requests.
type fakeProvider struct {
	srv *httptest.Server

	mu          sync.Mutex
	kid         string
	key         *rsa.PrivateKey
	down        bool   // everything answers 503
	keysStatus  int    // of the keys, 0 is 200
	keysBody    string // instead of the keys
	discoveries int
	keyFetches  int
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	p := &fakeProvider{kid: "one", key: testKeys()[0]}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.discoveries++
		if p.down {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": p.srv.URL, "jwks_uri": p.srv.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.keyFetches++
		switch {
		case p.down:
			w.WriteHeader(http.StatusServiceUnavailable)
		case p.keysStatus != 0:
			w.WriteHeader(p.keysStatus)
		case p.keysBody != "":
			_, _ = io.WriteString(w, p.keysBody)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
				"kty": "RSA", "use": "sig", "alg": "RS256", "kid": p.kid,
				"n": base64.RawURLEncoding.EncodeToString(p.key.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(p.key.E)).Bytes()),
			}}})
		}
	})
	p.srv = httptest.NewUnstartedServer(mux)
	p.srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	p.srv.StartTLS()
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakeProvider) set(change func(*fakeProvider)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change(p)
}

// requests are the discoveries and key fetches so far.
func (p *fakeProvider) requests() [2]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return [2]int{p.discoveries, p.keyFetches}
}

func jwt(header, claims map[string]any, key *rsa.PrivateKey) string {
	h, _ := json.Marshal(header)
	c, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(c)
	if key == nil {
		return input + "."
	}
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// loginTest has paintbox, which logs in with the provider, and gallery and
// museum with fixed tokens.
type loginTest struct {
	*Login
	provider *fakeProvider
	secrets  client.Client
	clock    time.Time

	mu   sync.Mutex
	logs strings.Builder
}

func newLoginTest(t *testing.T) *loginTest {
	t.Helper()
	lt := &loginTest{provider: newFakeProvider(t), clock: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)}
	lt.secrets = fake.NewClientBuilder().WithObjects(
		tokenSecret("gallery", fixedToken), tokenSecret("museum", "museum-token-0123456789-0123456789\n"),
	).Build()
	registry := &Config{Clients: []Client{
		{Name: "gallery", TokenSecret: &SecretKey{Namespace: "ns", Name: "gallery", Key: "token"}},
		{Name: "paintbox", OIDC: &OIDCLogin{Issuer: lt.provider.srv.URL, Audience: testAudience, Subject: testSubject}},
		{Name: "museum", TokenSecret: &SecretKey{Namespace: "ns", Name: "museum", Key: "token"}},
	}}
	logger := funcr.New(func(prefix, args string) {
		lt.mu.Lock()
		defer lt.mu.Unlock()
		lt.logs.WriteString(prefix + args + "\n")
	}, funcr.Options{Verbosity: 10})
	lt.Login = NewLogin(registry, lt.secrets, lt.provider.srv.Client(), logger)
	lt.now = func() time.Time { return lt.clock }
	return lt
}

func tokenSecret(name, token string) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: name}, Data: map[string][]byte{"token": []byte(token)}}
}

// token is a valid access token of paintbox, changed by the claims; nil
// removes one.
func (lt *loginTest) token(changes map[string]any) string {
	claims := map[string]any{
		"iss": lt.provider.srv.URL, "aud": []string{testAudience, "another"}, "sub": testSubject,
		"iat": lt.clock.Unix(), "exp": lt.clock.Add(time.Hour).Unix(),
	}
	for k, v := range changes {
		if claims[k] = v; v == nil {
			delete(claims, k)
		}
	}
	return jwt(map[string]any{"alg": "RS256", "typ": "JWT", "kid": "one"}, claims, testKeys()[0])
}

// want logs in with the token and checks the client ("" for none), the error
// and the reason in the log. No token or claim may be logged or returned.
func (lt *loginTest) want(t *testing.T, token, name string, wantErr error, reason string) {
	t.Helper()
	lt.mu.Lock()
	lt.logs.Reset()
	lt.mu.Unlock()
	c, err := lt.Client(context.Background(), token)
	if c.Name != name || err != wantErr {
		t.Errorf("client %q, error %v; want %q, %v", c.Name, err, name, wantErr)
	}
	lt.mu.Lock()
	defer lt.mu.Unlock()
	logs := lt.logs.String()
	if reason != "" && !strings.Contains(logs, reason) {
		t.Errorf("log %q, want the reason %q", logs, reason)
	}
	secrets := []string{testSubject, testAudience, "stranger"}
	for _, part := range append(strings.Split(token, "."), token) {
		if len(part) > 8 {
			secrets = append(secrets, part)
		}
	}
	for _, s := range secrets {
		if strings.Contains(logs, s) {
			t.Errorf("the log has %q:\n%s", s, logs)
		}
	}
}

// wantSoon is want for a login that depends on a change of the provider's keys.
// go-oidc answers a login before it has stored the keys it fetched for it, so the
// next one may still get those from before the change.
func (lt *loginTest) wantSoon(t *testing.T, token, name string, wantErr error, reason string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if c, err := lt.Client(context.Background(), token); c.Name == name && err == wantErr {
			break
		}
	}
	lt.want(t, token, name, wantErr, reason)
}

func TestLoginOIDC(t *testing.T) {
	lt := newLoginTest(t)
	if got := lt.provider.requests(); got != [2]int{} {
		t.Fatalf("the provider was asked at start: %v", got)
	}
	first, renewed := lt.token(nil), lt.token(map[string]any{"exp": lt.clock.Add(2 * time.Hour).Unix(), "jti": "2"})
	lt.want(t, first, "paintbox", nil, "")
	lt.want(t, renewed, "paintbox", nil, "")
	a, _ := lt.Client(context.Background(), first)
	b, _ := lt.Client(context.Background(), renewed)
	if first == renewed || !reflect.DeepEqual(a, b) || !reflect.DeepEqual(a, lt.clients[1]) {
		t.Errorf("clients %+v and %+v differ from the registered one", a, b)
	}
	if got := lt.provider.requests(); got != [2]int{1, 1} {
		t.Errorf("%v discoveries and key fetches, want one each", got)
	}

	claims := map[string]any{"iss": lt.provider.srv.URL, "aud": testAudience, "sub": testSubject, "exp": lt.clock.Add(time.Hour).Unix()}
	for name, tc := range map[string]struct{ token, reason string }{
		"wrong signature":  {jwt(map[string]any{"alg": "RS256", "kid": "one"}, claims, testKeys()[1]), `"invalid signature"`},
		"wrong audience":   {lt.token(map[string]any{"aud": "stranger"}), `"wrong audience"`},
		"audience's claim": {lt.token(map[string]any{"aud": "failed to verify signature: fetching keys stranger"}), `"wrong audience"`},
		"expired":          {lt.token(map[string]any{"exp": lt.clock.Add(-time.Second).Unix()}), `"expired"`},
		"no expiry":        {lt.token(map[string]any{"exp": nil}), `"expired"`},
		"not yet valid":    {lt.token(map[string]any{"nbf": lt.clock.Add(time.Hour).Unix()}), `"invalid token"`},
		"alg none":         {jwt(map[string]any{"alg": "none"}, claims, nil), `"invalid token"`},
	} {
		t.Run(name, func(t *testing.T) {
			lt.want(t, tc.token, "", errUnauthorized, tc.reason)
			lt.want(t, tc.token, "", errUnauthorized, `"client"="paintbox"`)
		})
	}
}

// Without a registered account in the token no provider is asked.
func TestLoginStrangers(t *testing.T) {
	lt := newLoginTest(t)
	for name, token := range map[string]string{
		"wrong subject":     lt.token(map[string]any{"sub": "stranger"}),
		"wrong issuer":      lt.token(map[string]any{"iss": "https://stranger.example.com"}),
		"issuer with slash": lt.token(map[string]any{"iss": lt.provider.srv.URL + "/"}),
		"no claims":         "e30.e30.e30",
		"subject no text":   lt.token(map[string]any{"sub": 1}),
		"opaque":            "opaque-access-token-0123456789-0123456789",
		"garbage":           "a.%%%.c",
		"empty":             "",
	} {
		t.Run(name, func(t *testing.T) {
			lt.want(t, token, "", errUnauthorized, "no client has this login")
		})
	}
	lt.want(t, fixedToken, "gallery", nil, "")
	if got := lt.provider.requests(); got != [2]int{} {
		t.Errorf("the provider was asked: %v", got)
	}
}

// The account is compared again on the verified token: go-oidc and the
// unverified reading may disagree on a token.
func TestLoginComparesVerifiedAccount(t *testing.T) {
	lt := newLoginTest(t)
	c := lt.clients[1]
	if err := lt.verify(context.Background(), c, lt.token(map[string]any{"sub": "stranger"})); err != errUnauthorized {
		t.Errorf("another account's token: error %v", err)
	}
	if err := lt.verify(context.Background(), c, lt.token(map[string]any{"iss": "https://stranger.example.com"})); err != errUnauthorized {
		t.Errorf("another issuer's token: error %v", err)
	}
}

func TestLoginProviderDownBeforeDiscovery(t *testing.T) {
	lt := newLoginTest(t)
	lt.provider.set(func(p *fakeProvider) { p.down = true })
	lt.want(t, lt.token(nil), "", errProviderUnavailable, `"provider unavailable"`)
	lt.want(t, fixedToken, "gallery", nil, "")
	lt.provider.set(func(p *fakeProvider) { p.down = false })

	lt.clock = lt.clock.Add(discoveryPause - time.Second)
	lt.want(t, lt.token(nil), "", errProviderUnavailable, `"provider unavailable"`)
	if got := lt.provider.requests(); got != [2]int{1, 0} {
		t.Errorf("requests during the pause: %v", got)
	}
	lt.clock = lt.clock.Add(time.Second)
	lt.want(t, lt.token(nil), "paintbox", nil, "")
}

// A caller that has hung up does not start the pause for the others.
func TestLoginDiscoveryOutlivesCaller(t *testing.T) {
	lt := newLoginTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = lt.Client(ctx, lt.token(nil))
	lt.want(t, lt.token(nil), "paintbox", nil, "")
}

// Cached keys work while the provider is down; unknown ones cannot be judged.
func TestLoginProviderDownAfterDiscovery(t *testing.T) {
	lt := newLoginTest(t)
	lt.want(t, lt.token(nil), "paintbox", nil, "")
	lt.provider.set(func(p *fakeProvider) { p.down = true })
	lt.want(t, lt.token(nil), "paintbox", nil, "")

	claims := map[string]any{"iss": lt.provider.srv.URL, "aud": testAudience, "sub": testSubject, "exp": lt.clock.Add(time.Hour).Unix()}
	rotated := jwt(map[string]any{"alg": "RS256", "kid": "two"}, claims, testKeys()[1])
	lt.wantSoon(t, rotated, "", errProviderUnavailable, `"provider unavailable"`)
	lt.provider.srv.Close() // no connection at all
	lt.want(t, rotated, "", errProviderUnavailable, `"provider unavailable"`)
	lt.want(t, lt.token(nil), "paintbox", nil, "")
}

func TestLoginKeysBroken(t *testing.T) {
	for name, change := range map[string]func(*fakeProvider){
		"500":     func(p *fakeProvider) { p.keysStatus = http.StatusInternalServerError },
		"garbage": func(p *fakeProvider) { p.keysBody = "<html>" },
	} {
		t.Run(name, func(t *testing.T) {
			lt := newLoginTest(t)
			lt.provider.set(change)
			lt.want(t, lt.token(nil), "", errProviderUnavailable, `"provider unavailable"`)
			lt.provider.set(func(p *fakeProvider) { p.keysStatus, p.keysBody = 0, "" })
			lt.wantSoon(t, lt.token(nil), "paintbox", nil, "")
		})
	}
}

func TestLoginRotatedKey(t *testing.T) {
	lt := newLoginTest(t)
	old := lt.token(nil)
	lt.want(t, old, "paintbox", nil, "")
	lt.provider.set(func(p *fakeProvider) { p.kid, p.key = "two", testKeys()[1] })
	claims := map[string]any{"iss": lt.provider.srv.URL, "aud": testAudience, "sub": testSubject, "exp": lt.clock.Add(time.Hour).Unix()}
	lt.wantSoon(t, jwt(map[string]any{"alg": "RS256", "kid": "two"}, claims, testKeys()[1]), "paintbox", nil, "")
	lt.wantSoon(t, old, "", errUnauthorized, `"invalid signature"`)
}

// A slow provider holds up neither fixed tokens nor other providers.
func TestLoginSlowProvider(t *testing.T) {
	lt := newLoginTest(t)
	lt.issuers["https://slow.example.com"] = &issuer{}
	lt.issuers["https://slow.example.com"].mu.Lock() // a discovery that hangs
	lt.want(t, fixedToken, "gallery", nil, "")
	lt.want(t, lt.token(nil), "paintbox", nil, "")
	if got := lt.issuers[lt.provider.srv.URL].http.Timeout; got != providerTimeout {
		t.Errorf("requests to the provider may take %v", got)
	}
}

func TestLoginFixedTokens(t *testing.T) {
	ctx := context.Background()
	lt := newLoginTest(t)
	const museum, rotated = "museum-token-0123456789-0123456789", "rotated-token-0123456789-0123456789"
	lt.want(t, fixedToken, "gallery", nil, "")
	lt.want(t, museum, "museum", nil, "")
	lt.want(t, fixedToken+"x", "", errUnauthorized, "")

	set := func(token string) {
		t.Helper()
		if err := lt.secrets.Update(ctx, tokenSecret("gallery", token)); err != nil {
			t.Fatal(err)
		}
	}
	set(rotated)
	lt.want(t, rotated, "gallery", nil, "")
	lt.want(t, fixedToken, "", errUnauthorized, "")

	set(museum) // the same value in two Secrets
	lt.want(t, museum, "", errUnauthorized, `"client"="gallery" "other"="museum"`)

	short := strings.Repeat("s", minTokenLength-1)
	set(short + "\n")
	lt.want(t, short, "", errUnauthorized, `too short" "client"="gallery"`)
	set(short + "s")
	lt.want(t, short+"s", "gallery", nil, "")

	if err := lt.secrets.Delete(ctx, tokenSecret("gallery", "")); err != nil {
		t.Fatal(err)
	}
	lt.want(t, "", "", errUnauthorized, `"client"="gallery"`)
	lt.want(t, museum, "museum", nil, "")
	lt.want(t, lt.token(nil), "paintbox", nil, "")
}

func TestLoginParallel(t *testing.T) {
	lt := newLoginTest(t)
	token := lt.token(nil)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if c, err := lt.Client(context.Background(), token); err != nil || c.Name != "paintbox" {
				t.Errorf("client %q, error %v", c.Name, err)
			}
		})
	}
	wg.Wait()
	if got := lt.provider.requests(); got[0] != 1 {
		t.Errorf("%d discoveries, want 1", got[0])
	}
}

// Text that go-oidc does not have today is no reason to try again.
func TestRefusalReasonDefault(t *testing.T) {
	if got := refusalReason(errors.New("fetching keys failed")); got != reasonInvalid {
		t.Errorf("reason %q", got)
	}
}

package jobs

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

const (
	callbackKey  = "paintbox-callback-key-0123456789abcdef"
	callbackBody = `{"id":"paintbox-0123456789abcdef0123456789abcdef","phase":"Succeeded","message":"the agent run succeeded","costUSD":"0.12"}`
	callbackTime = "1798114500"
	// callbackSignature was calculated outside the code (in one line):
	//
	//	printf '%s' '1798114500.{"id":"paintbox-0123456789abcdef0123456789abcdef","phase":"Succeeded","message":"the agent run succeeded","costUSD":"0.12"}'
	//	  | openssl dgst -sha256 -hmac 'paintbox-callback-key-0123456789abcdef'
	callbackSignature = "sha256=7d7ad448cc484100541d2e7dd2e29ecff98dd82cd9bb2d875a58a955350c50c7"
)

func TestSignCallback(t *testing.T) {
	if got := SignCallback([]byte(callbackKey), callbackTime, []byte(callbackBody)); got != callbackSignature {
		t.Errorf("signature %s, want %s", got, callbackSignature)
	}
}

// callbackTest has an app that answers with answer, and a finished job of
// paintbox with a callback to it.
type callbackTest struct {
	*Callbacks
	secrets client.WithWatch
	job     *aiv1.AgentJob
	answer  http.HandlerFunc
	// The last request and how many there were. mu guards them: the app may
	// still be answering when Send gives up.
	mu     sync.Mutex
	header http.Header
	body   string
	calls  int
}

func (ct *callbackTest) requests() int {
	ct.mu.Lock()
	defer ct.mu.Unlock()
	return ct.calls
}

func newCallbackTest(t *testing.T) *callbackTest {
	t.Helper()
	ct := &callbackTest{answer: func(http.ResponseWriter, *http.Request) {}}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ct.mu.Lock()
		ct.header, ct.body = r.Header, string(b)
		ct.calls++
		ct.mu.Unlock()
		ct.answer(w, r)
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	c := limitedClient()
	c.CallbackHosts = []string{srv.Listener.Addr().String()}
	c.CallbackSecret = &SecretKey{Namespace: "ns", Name: "signing", Key: "token"}
	c.TokenSecret = &SecretKey{Namespace: "ns", Name: "login", Key: "token"}
	ct.secrets = fake.NewClientBuilder().WithObjects(tokenSecret("signing", callbackKey), tokenSecret("login", fixedToken)).Build()
	ct.job = &aiv1.AgentJob{Name: "paintbox-0123456789abcdef0123456789abcdef", Namespace: "agents"}
	ct.job.Spec.Client, ct.job.Spec.CallbackURL = "paintbox", aiv1.JobURL(srv.URL+"/done?ticket=hidden")
	ct.job.Status = aiv1.AgentJobStatus{Phase: aiv1.JobPhaseSucceeded, Message: "the agent run succeeded", CostUSD: "0.12"}
	ct.Callbacks = NewCallbacks(Config{Clients: []Client{c}}, ct.secrets, srv.Client())
	return ct
}

// send makes one attempt and checks its error ("" for delivered) and how many
// requests reached the app.
func (ct *callbackTest) send(t *testing.T, want string, calls int) {
	t.Helper()
	before, got := ct.requests(), ""
	if err := ct.Send(t.Context(), ct.job, time.Unix(1798114500, 0)); err != nil {
		got = err.Error()
	}
	if n := ct.requests() - before; got != want || n != calls {
		t.Errorf("error %q after %d requests, want %q after %d", got, n, want, calls)
	}
}

func TestCallbackDelivered(t *testing.T) {
	ct := newCallbackTest(t)
	ct.answer = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, strings.Repeat("x", 1<<20))
	}
	ct.send(t, "", 1)
	if ct.body != callbackBody || ct.header.Get("X-Job-Timestamp") != callbackTime || ct.header.Get("X-Job-Signature") != callbackSignature ||
		ct.header.Get("Content-Type") != "application/json" || ct.header.Get("Authorization") != "" {
		t.Errorf("body %s, header %v", ct.body, ct.header)
	}
}

func TestCallbackFailedAttempts(t *testing.T) {
	ct := newCallbackTest(t)
	ct.answer = func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "hidden", http.StatusInternalServerError) }
	ct.send(t, "the app answered with status 500", 1)
	// The one request is the redirect itself, not its target.
	ct.answer = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/target", http.StatusTemporaryRedirect)
	}
	ct.send(t, "the app answered with status 307", 1)
	ct.answer = func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
	ct.send(t, "the connection to the app failed", 1)

	if ct.http.Timeout != 10*time.Second {
		t.Errorf("timeout %v", ct.http.Timeout)
	}
	ct.answer = func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	// The timeout covers the TLS handshake too, which takes long on a busy
	// runner: it grows until the request reaches the app.
	before := ct.requests()
	for d := 500 * time.Millisecond; ct.requests() == before && d < time.Minute; d *= 2 {
		ct.http.Timeout = d
		if err := ct.Send(t.Context(), ct.job, time.Unix(1798114500, 0)); err == nil || err.Error() != "the app did not answer in time" {
			t.Fatalf("error %v after %v, want a timeout", err, d)
		}
	}
	if ct.requests() == before {
		t.Error("no request reached the app")
	}

	ct.http = NewCallbacks(ct.registry, ct.secrets, &http.Client{}).http // does not trust the test server
	ct.send(t, "the certificate of the app is not valid", 0)
}

func TestCallbackRefused(t *testing.T) {
	ct := newCallbackTest(t)
	good := ct.job.DeepCopy()
	for want, change := range map[string]func(){
		"the client is not registered":                                  func() { ct.job.Spec.Client = "stranger" },
		"the job is not in the namespace of the client's project":       func() { ct.job.Namespace = "other" },
		"callbackURL is not an https URL without user info or fragment": func() { ct.job.Spec.CallbackURL = "http://127.0.0.1/" },
		"the host of callbackURL is not in the client's callbackHosts":  func() { ct.registry.Clients[0].CallbackHosts = []string{"127.0.0.1"} },
	} {
		ct.job = good.DeepCopy()
		change()
		ct.send(t, want, 0)
	}
}

func TestCallbackKey(t *testing.T) {
	const short = "the key in the client's callbackSecret is missing or shorter than 32 characters"
	ct := newCallbackTest(t)
	set := func(key, value string) {
		t.Helper()
		s := tokenSecret("signing", "")
		s.Data = map[string][]byte{key: []byte(value)}
		if err := ct.secrets.Update(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	set("token", callbackKey[:31]+"\n")
	ct.send(t, short, 0)
	set("other", callbackKey)
	ct.send(t, short, 0)
	const rotated = "rotated-callback-key-0123456789abcdef"
	set("token", rotated+"\n")
	ct.send(t, "", 1)
	if got := ct.header.Get("X-Job-Signature"); got != SignCallback([]byte(rotated), callbackTime, []byte(callbackBody)) {
		t.Errorf("signature %s is not made with the rotated key", got)
	}
	// Another login token changes no signature.
	set("token", callbackKey)
	if err := ct.secrets.Update(t.Context(), tokenSecret("login", "rotated-login-0123456789-0123456789")); err != nil {
		t.Fatal(err)
	}
	ct.send(t, "", 1)
	if got := ct.header.Get("X-Job-Signature"); got != callbackSignature {
		t.Errorf("signature %s", got)
	}

	ct.Callbacks.secrets = interceptor.NewClient(ct.secrets, interceptor.Funcs{
		Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
			return errors.New("detail")
		}})
	ct.send(t, "the client's callbackSecret could not be read", 0)
	ct.Callbacks.secrets = ct.secrets
	if err := ct.secrets.Delete(t.Context(), &corev1.Secret{ObjectMeta: tokenSecret("signing", "").ObjectMeta}); err != nil {
		t.Fatal(err)
	}
	ct.send(t, "the client's callbackSecret does not exist", 0)
	ct.registry.Clients[0].CallbackSecret = nil
	ct.send(t, "the client has no callbackSecret", 0)
}

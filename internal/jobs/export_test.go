package jobs

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// What path_test.go needs of this package's test helpers. It is an external
// test because it runs the controllers, which import this package.

const (
	FixedToken  = fixedToken
	MCPToken    = mcpToken
	CallbackKey = callbackKey
)

// PathTest is the API with a cluster that has the status subresource and the
// callback key of every client.
type PathTest struct {
	at       *apiTest
	Kube     client.WithWatch
	Registry Config
	Log      logr.Logger
}

// NewPathTest returns a PathTest whose clients may ask for callbacks to host.
func NewPathTest(t *testing.T, host string) *PathTest {
	t.Helper()
	at := newAPITest(t)
	var project aiv1.AgentProject
	if err := at.kube.Get(t.Context(), client.ObjectKey{Namespace: "agents", Name: "cards"}, &project); err != nil {
		t.Fatal(err)
	}
	project.ResourceVersion = ""
	at.kube = fake.NewClientBuilder().WithScheme(at.kube.Scheme()).WithStatusSubresource(&aiv1.AgentJob{}).
		WithObjects(&project, tokenSecret("signing", callbackKey)).Build()
	at.api.Client, at.api.Reader = at.kube, at.kube
	for i := range at.clients {
		at.clients[i].CallbackHosts = []string{host}
		at.clients[i].CallbackSecret = &SecretKey{Namespace: "ns", Name: "signing", Key: "token"}
	}
	return &PathTest{at: at, Kube: at.kube, Registry: Config{Clients: at.clients}, Log: at.log}
}

// AccessToken is a token of paintbox that is valid for an hour.
func (p *PathTest) AccessToken() string { return p.at.token(nil) }

// Now is the time of the login.
func (p *PathTest) Now() time.Time { return p.at.clock }

// Advance moves the time of the login.
func (p *PathTest) Advance(d time.Duration) { p.at.clock = p.at.clock.Add(d) }

// SetProviderDown stops or starts the login provider.
func (p *PathTest) SetProviderDown(down bool) {
	p.at.provider.set(func(f *fakeProvider) { f.down = down })
}

// RotateFixedToken gives gallery another fixed token.
func (p *PathTest) RotateFixedToken(t *testing.T, token string) {
	t.Helper()
	if err := p.at.secrets.Update(t.Context(), tokenSecret("gallery", token)); err != nil {
		t.Fatal(err)
	}
}

// Start posts a job with the callback and returns its ID.
func (p *PathTest) Start(t *testing.T, token, client, callbackURL string) string {
	t.Helper()
	p.at.want(t, token, "k", startBody("callbackUrl", callbackURL), 201, jobID(client, "k"))
	return jobID(client, "k")
}

// Get reads the job id and returns the status and the answer.
func (p *PathTest) Get(token, id string) (int, string) {
	r := httptest.NewRequest("GET", Path+"/"+id, nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	p.at.api.ServeHTTP(w, r)
	return w.Code, strings.TrimSpace(w.Body.String())
}

// Logs are all log lines so far.
func (p *PathTest) Logs() string {
	p.at.mu.Lock()
	defer p.at.mu.Unlock()
	return p.at.logs.String()
}

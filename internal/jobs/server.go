package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jonathanwiemers/ai-operator/internal/httpserver"
)

// Path is where the job API is served.
const Path = "/api/v1/jobs"

const (
	// workTimeout limits a request after its login: reading the body and the
	// calls to Kubernetes.
	workTimeout = 10 * time.Second
	// writeTimeout has room for a login that asks the provider twice
	// (discovery and keys), for the work and for the answer.
	writeTimeout = 2*providerTimeout + workTimeout + 5*time.Second
)

// Server is the manager runnable that serves the job API on Addr until its
// context ends.
type Server struct {
	Addr    string
	Handler http.Handler
}

// NeedLeaderElection is true: the replica that runs the jobs serves the API.
func (s *Server) NeedLeaderElection() bool { return true }

// Start listens on Addr and serves until ctx ends, then shuts down gracefully.
func (s *Server) Start(ctx context.Context) error {
	return httpserver.Start(ctx, s.Addr, s.Handler, writeTimeout)
}

func (s *Server) serve(ctx context.Context, ln net.Listener) error {
	return httpserver.Serve(ctx, ln, s.Handler, writeTimeout)
}

// API answers the requests of the registered clients.
type API struct {
	Login *Login
	// Client creates the jobs and their Secrets, cancels jobs, and reads projects.
	Client client.Client
	// Reader reads without the cache, so that a job created just now is found.
	Reader client.Reader
	Log    logr.Logger
}

// reply is the answer to a request: a status and a JSON body, and the ID of
// the job it is about, for the log.
type reply struct {
	status int
	body   any
	job    string
}

// refusal is an answer with an error. The message must hold no token.
func refusal(status int, message string) reply {
	return reply{status: status, body: map[string]string{"error": message}}
}

// ServeHTTP logs the request in, answers it and logs one line about it. The
// line has no text of the request but its method.
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c, err := a.login(r)
	var rep reply
	switch {
	case errors.Is(err, ErrProviderUnavailable):
		rep = refusal(http.StatusServiceUnavailable, "the login provider is not available, try again")
	case err != nil:
		w.Header().Set("WWW-Authenticate", "Bearer")
		rep = refusal(http.StatusUnauthorized, "unauthorized")
	default:
		// A slow login must not eat up the server's time to read the body.
		// Writers without deadlines (in tests) have nothing to extend.
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(workTimeout))
		ctx, cancel := context.WithTimeout(r.Context(), workTimeout)
		defer cancel()
		// The handlers get the client only, never its login token.
		r = r.Clone(ctx)
		r.Header.Del("Authorization")
		rep = a.route(w, r, c)
	}
	if rep.status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "10")
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(rep.status)
	_ = json.NewEncoder(w).Encode(rep.body) // the client may have hung up
	a.Log.Info("Job API request", "client", c.Name, "method", r.Method, "status", rep.status, "job", rep.job)
}

// login returns the client of the request's bearer token. It does not read
// the body.
func (a *API) login(r *http.Request) (Client, error) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	token = strings.TrimSpace(token)
	if !strings.EqualFold(scheme, "Bearer") || token == "" {
		return Client{}, ErrUnauthorized
	}
	return a.Login.Client(r.Context(), token)
}

// route answers a request of the client c.
func (a *API) route(w http.ResponseWriter, r *http.Request, c Client) reply {
	id, oneJob := strings.CutPrefix(r.URL.Path, Path+"/")
	switch {
	case r.URL.Path == Path && r.Method == http.MethodPost:
		return a.start(w, r, c)
	case oneJob && r.Method == http.MethodGet:
		return a.read(r.Context(), c, id)
	case oneJob && r.Method == http.MethodDelete:
		return a.cancel(r.Context(), c, id)
	case r.URL.Path == Path:
		w.Header().Set("Allow", http.MethodPost)
	case oneJob:
		w.Header().Set("Allow", http.MethodGet+", "+http.MethodDelete)
	default:
		return refusal(http.StatusNotFound, "not found")
	}
	return refusal(http.StatusMethodNotAllowed, "method not allowed")
}

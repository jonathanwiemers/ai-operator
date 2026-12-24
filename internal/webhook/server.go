package webhook

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/httpserver"
)

const writeTimeout = 10 * time.Second

// Server is the manager runnable that serves only POST Path on Addr until
// its context ends.
type Server struct {
	Addr    string
	Handler http.Handler
}

// NeedLeaderElection is true: only the leader runs the controller that acts
// on a wake, so other replicas do not listen and GitLab retries the delivery.
func (s *Server) NeedLeaderElection() bool { return true }

// Start listens on Addr and serves until ctx ends, then shuts down gracefully.
func (s *Server) Start(ctx context.Context) error {
	return httpserver.Start(ctx, s.Addr, s.mux(), writeTimeout)
}

func (s *Server) serve(ctx context.Context, ln net.Listener) error {
	return httpserver.Serve(ctx, ln, s.mux(), writeTimeout)
}

func (s *Server) mux() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST "+Path, s.Handler)
	return mux
}

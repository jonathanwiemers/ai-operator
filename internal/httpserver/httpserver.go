// Package httpserver runs the operator's HTTP servers: listen, serve until a
// context ends, then stop gracefully.
package httpserver

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// Start listens on addr and serves h like Serve.
func Start(ctx context.Context, addr string, h http.Handler, writeTimeout time.Duration) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return Serve(ctx, ln, h, writeTimeout)
}

// Serve serves h on ln until ctx ends, then shuts down gracefully.
// writeTimeout runs from the end of a request's header to the end of its
// answer.
func Serve(ctx context.Context, ln net.Listener, h http.Handler, writeTimeout time.Duration) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      writeTimeout,
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		return err
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

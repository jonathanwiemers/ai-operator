package httpserver

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

// The rest of Serve is tested by its users, internal/webhook and internal/jobs.
func TestStartReportsAnAddressInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	if err := Start(t.Context(), ln.Addr().String(), http.NotFoundHandler(), time.Second); err == nil {
		t.Error("started on an address in use")
	}
}

func TestStartStopsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Start(ctx, "127.0.0.1:0", http.NotFoundHandler(), time.Second); err != nil {
		t.Errorf("Start = %v after the context ended", err)
	}
}

func TestServeReportsABrokenListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
	if err := Serve(t.Context(), ln, http.NotFoundHandler(), time.Second); err == nil {
		t.Error("served on a closed listener")
	}
}

package jobs

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/manager"

	"github.com/jonathanwiemers/ai-operator/internal/httpserver"
)

var _ manager.LeaderElectionRunnable = &Server{}

func TestServerServesUntilContextEnds(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	lt := newLoginTest(t)
	s := &Server{Addr: ln.Addr().String(), Handler: &API{Login: lt.Login, Log: lt.log}}
	if !s.NeedLeaderElection() {
		t.Error("the job API must run on the leader only")
	}
	if err := s.Start(t.Context()); err == nil {
		t.Error("Start ignored Addr, which is in use")
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- httpserver.Serve(ctx, ln, s.Handler, writeTimeout) }()

	hc := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	url := "http://" + ln.Addr().String() + Path
	resp, err := hc.Post(url, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status %d without a login", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve returned %v after the context ended", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not stop when the context ended")
	}
	if _, err := hc.Post(url, "application/json", strings.NewReader("{}")); err == nil {
		t.Error("still listening after shutdown")
	}
}

// unreadBody fails the test when it is read.
type unreadBody struct{ t *testing.T }

func (b unreadBody) Read([]byte) (int, error) {
	b.t.Error("the body was read before the login")
	return 0, io.EOF
}

func TestAPILogin(t *testing.T) {
	const unauthorized = `{"error":"unauthorized"}`
	lt := newLoginTest(t)
	api := &API{Login: lt.Login, Log: lt.log}
	send := func(header string, body io.Reader) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, Path, body)
		if header != "" {
			r.Header.Set("Authorization", header)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	refused := func(name, header string, status int, body, retry string) {
		t.Helper()
		w := send(header, unreadBody{t})
		if got := strings.TrimSpace(w.Body.String()); w.Code != status || got != body || w.Header().Get("Retry-After") != retry {
			t.Errorf("%s: %d %s, Retry-After %q", name, w.Code, got, w.Header().Get("Retry-After"))
		}
	}

	lt.provider.set(func(p *fakeProvider) { p.down = true })
	refused("provider down", "Bearer "+lt.token(nil), 503, `{"error":"the login provider is not available, try again"}`, "10")
	lt.provider.set(func(p *fakeProvider) { p.down = false })
	lt.clock = lt.clock.Add(discoveryPause)

	refused("no header", "", 401, unauthorized, "")
	refused("no token", "Bearer ", 401, unauthorized, "")
	refused("another scheme", "Basic "+fixedToken, 401, unauthorized, "")
	refused("wrong token", "Bearer "+fixedToken+"x", 401, unauthorized, "")
	refused("another audience", "Bearer "+lt.token(map[string]any{"aud": "stranger"}), 401, unauthorized, "")
	refused("another account", "Bearer "+lt.token(map[string]any{"sub": "stranger"}), 401, unauthorized, "")

	for name, header := range map[string]string{
		"gallery": "bearer " + fixedToken, "paintbox": "Bearer " + lt.token(nil),
	} {
		if w := send(header, strings.NewReader("{}")); w.Code == 401 || w.Code == 503 {
			t.Errorf("%s: status %d", name, w.Code)
		}
		lt.mu.Lock()
		if logs := lt.logs.String(); !strings.Contains(logs, `"Job API request" "client"="`+name+`" "method"="POST"`) || strings.Contains(logs, header[7:]) {
			t.Errorf("%s: logs\n%s", name, logs)
		}
		lt.mu.Unlock()
	}
}

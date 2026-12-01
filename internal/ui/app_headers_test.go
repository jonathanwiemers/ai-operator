package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// TestAppServiceWorkerAndManifest: the service worker is revalidated on
// every load, the manifest has its media type, and the CSP allows both from
// the app's origin.
func TestAppServiceWorkerAndManifest(t *testing.T) {
	s := &Server{static: fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html>")},
		"sw.js":                {Data: []byte("self.addEventListener('notificationclick', () => {})")},
		"manifest.webmanifest": {Data: []byte(`{"name":"ai-operator Desk"}`)},
		"logo.svg":             {Data: []byte("<svg/>")},
	}}
	h := securityHeaders(false, http.HandlerFunc(s.app))
	get := func(path string) http.Header {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d", path, rec.Code)
		}
		return rec.Header()
	}
	if sw := get("/sw.js"); sw.Get("Cache-Control") != "no-cache" || !strings.Contains(sw.Get("Content-Type"), "javascript") {
		t.Errorf("sw.js headers: %v", sw)
	}
	m := get("/manifest.webmanifest")
	if m.Get("Content-Type") != "application/manifest+json" || m.Get("Cache-Control") != "" {
		t.Errorf("manifest headers: %v", m)
	}
	for _, d := range []string{"worker-src 'self'", "manifest-src 'self'"} {
		if !strings.Contains(m.Get("Content-Security-Policy"), d) {
			t.Errorf("CSP lacks %q: %s", d, m.Get("Content-Security-Policy"))
		}
	}
	if logo := get("/logo.svg"); logo.Get("Cache-Control") != "" {
		t.Errorf("other files keep their headers: %v", logo)
	}
}

// TestAppServesVersionMeta: index.html, whichever path asks for it, carries
// the server's version escaped; other files are untouched.
func TestAppServesVersionMeta(t *testing.T) {
	const idx = `<head><meta name="desk-version" content="" /></head>`
	s := &Server{static: fstest.MapFS{
		"index.html":    {Data: []byte(idx)},
		"sw.js":         {Data: []byte("sw")},
		"assets/a-1.js": {Data: []byte(`<meta name="desk-version" content="" />`)},
	}, version: `2026.11.5"<`}
	get := func(path string) (string, http.Header) {
		rec := httptest.NewRecorder()
		s.app(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Body.String(), rec.Header()
	}
	want := `<meta name="desk-version" content="2026.11.5&#34;&lt;" />`
	for _, p := range []string{"/", "/index.html", "/projects/x"} {
		b, h := get(p)
		if !strings.Contains(b, want) || h.Get("Cache-Control") != "no-cache" {
			t.Errorf("GET %s: %q %v", p, b, h)
		}
	}
	if b, _ := get("/sw.js"); b != "sw" {
		t.Errorf("sw.js changed: %q", b)
	}
	if b, _ := get("/assets/a-1.js"); strings.Contains(b, "2026") {
		t.Errorf("asset changed: %q", b)
	}
	s2 := &Server{static: fstest.MapFS{"index.html": {Data: []byte(idx)}}}
	rec := httptest.NewRecorder()
	s2.app(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Body.String() != idx {
		t.Errorf("empty version changed the page: %q", rec.Body.String())
	}
}

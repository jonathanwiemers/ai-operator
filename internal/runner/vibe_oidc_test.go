package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVibeOIDCTokenUsesHashOnlyStateAndRejectsSameToken(t *testing.T) {
	const credential = "signed-pod-credential"
	var rejects int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+credential {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/token":
			if r.URL.Query().Get("project") != "project-a" {
				t.Errorf("project = %q", r.URL.Query().Get("project"))
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "id-token-one"})
		case "/token/reject":
			rejects++
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body["tokenSha256"] != vibeOIDCHash("id-token-one") || body["token"] != "" {
				t.Errorf("reject body = %+v", body)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "id-token-two"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	base := filepath.Join(t.TempDir(), "private", "token.sha256")
	t.Setenv("AI_OIDC_BROKER_URL", server.URL)
	t.Setenv("AI_OIDC_PROJECT", "project-a")
	t.Setenv("AI_OIDC_POD_CREDENTIAL", credential)
	t.Setenv("AI_OIDC_HELPER_STATE", base)
	t.Setenv("AI_VIBE_RUN_ID", "run-one")
	state := vibeOIDCStatePath()

	var first bytes.Buffer
	if err := VibeOIDCToken(context.Background(), &first); err != nil {
		t.Fatal(err)
	}
	if first.String() != "id-token-one\n" || rejects != 0 {
		t.Fatalf("first output = %q, rejects = %d", first.String(), rejects)
	}
	data, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "id-token-one") || strings.TrimSpace(string(data)) != vibeOIDCHash("id-token-one") {
		t.Fatalf("state contains raw token or wrong hash: %q", data)
	}
	info, err := os.Stat(state)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("state mode = %v", info.Mode().Perm())
	}

	var second bytes.Buffer
	if err := VibeOIDCToken(context.Background(), &second); err != nil {
		t.Fatal(err)
	}
	if second.String() != "id-token-two\n" || rejects != 1 {
		t.Fatalf("second output = %q, rejects = %d", second.String(), rejects)
	}
	data, err = os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != vibeOIDCHash("id-token-two") {
		t.Fatalf("replacement hash was not saved: %q", data)
	}
}

func TestVibeOIDCTokenDoesNotRejectForNewRun(t *testing.T) {
	var rejects int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token/reject" {
			rejects++
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "id-token"})
	}))
	defer server.Close()
	t.Setenv("AI_OIDC_BROKER_URL", server.URL)
	t.Setenv("AI_OIDC_PROJECT", "project-a")
	t.Setenv("AI_OIDC_POD_CREDENTIAL", "credential")
	t.Setenv("AI_OIDC_HELPER_STATE", filepath.Join(t.TempDir(), "state"))
	for _, runID := range []string{"run-one", "run-two"} {
		t.Setenv("AI_VIBE_RUN_ID", runID)
		var output bytes.Buffer
		if err := VibeOIDCToken(context.Background(), &output); err != nil {
			t.Fatal(err)
		}
		if output.String() != "id-token\n" {
			t.Fatalf("output = %q", output.String())
		}
	}
	if rejects != 0 {
		t.Fatalf("new runs triggered %d rejections", rejects)
	}
}

func TestVibeOIDCTokenHonorsRetryAfter(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "id-token"})
	}))
	defer server.Close()
	t.Setenv("AI_OIDC_BROKER_URL", server.URL)
	t.Setenv("AI_OIDC_PROJECT", "project-a")
	t.Setenv("AI_OIDC_POD_CREDENTIAL", "credential")
	t.Setenv("AI_OIDC_HELPER_STATE", filepath.Join(t.TempDir(), "state"))
	oldSleep := vibeOIDCSleep
	var slept time.Duration
	vibeOIDCSleep = func(_ context.Context, d time.Duration) error {
		slept = d
		return nil
	}
	defer func() { vibeOIDCSleep = oldSleep }()
	var output bytes.Buffer
	if err := VibeOIDCToken(context.Background(), &output); err != nil {
		t.Fatal(err)
	}
	if requests != 2 || slept != 0 || output.String() != "id-token\n" {
		t.Fatalf("requests = %d, slept = %v, output = %q", requests, slept, output.String())
	}
}

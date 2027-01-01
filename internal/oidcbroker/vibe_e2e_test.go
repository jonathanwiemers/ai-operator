package oidcbroker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/runner"
)

// TestVibeE2EHelperProcess is the fake Vibe process. The fake executable in
// the journey below re-executes this test binary, so the helper uses the real
// VibeOIDCToken implementation without requiring a Python installation.
func TestVibeE2EHelperProcess(t *testing.T) {
	if os.Getenv("VIBE_E2E_HELPER") != "1" {
		return
	}
	args := os.Args
	for i, arg := range args {
		if arg == "--" {
			args = args[i+1:]
			break
		}
	}
	outputDir := ""
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--output-dir" {
			outputDir = args[i+1]
			break
		}
	}
	if outputDir == "" {
		fmt.Fprintln(os.Stderr, "fake Vibe did not receive --output-dir")
		os.Exit(2)
	}
	token, err := vibeE2EToken()
	if err == nil {
		var status int
		status, err = vibeE2EMistralRequest(token)
		if err == nil && status == http.StatusUnauthorized {
			// Vibe reruns credential_command after a provider refusal. The
			// per-run helper state must turn that into a fresh broker token.
			token, err = vibeE2EToken()
			if err == nil {
				status, err = vibeE2EMistralRequest(token)
			}
		}
		if err == nil && status != http.StatusOK {
			err = fmt.Errorf("fake Mistral returned %d", status)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	export := map[string]any{
		"outcome": "finished", "session_id": testVibeSessionForE2E,
		"usage":    map[string]any{"input_tokens": 3, "output_tokens": 2, "total_tokens": 5},
		"cost_usd": 0.01, "steps": 1, "exit_code": 0,
	}
	data, _ := json.Marshal(export)
	if err := os.MkdirAll(outputDir, 0o700); err == nil {
		err = os.WriteFile(filepath.Join(outputDir, "export.json"), data, 0o600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Println("fake Vibe answer")
	os.Exit(0)
}

const testVibeSessionForE2E = "123e4567-e89b-12d3-a456-426614174000"

func vibeE2EToken() (string, error) {
	var output bytes.Buffer
	if err := runner.VibeOIDCToken(context.Background(), &output); err != nil {
		return "", err
	}
	return strings.TrimSpace(output.String()), nil
}

func vibeE2EMistralRequest(token string) (int, error) {
	req, err := http.NewRequest(http.MethodPost, os.Getenv("FAKE_MISTRAL_URL")+"/v1/chat/completions", strings.NewReader(`{}`))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-External-Organization-Id", os.Getenv("AI_OIDC_ORGANIZATION_ID"))
	req.Header.Set("X-External-Workspace-Id", os.Getenv("AI_OIDC_WORKSPACE_ID"))
	req.Header.Set("X-Test-Pod", os.Getenv("FAKE_POD_ID"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

func TestVibeEngineEndToEndWithFakeProviders(t *testing.T) {
	provider := newFakeProvider(t)
	cfg := testConfig(provider, t.TempDir())
	credentials, err := NewCredentials(cfg.CredentialKey)
	if err != nil {
		t.Fatal(err)
	}
	startBroker := func() (*Broker, *httptest.Server) {
		broker, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return broker, httptest.NewServer(NewHandler(broker, credentials))
	}
	broker, brokerHTTP := startBroker()
	defer func() { brokerHTTP.Close() }()

	var mu sync.Mutex
	rejectedPodA := false
	seen := make(map[string][]string)
	mistral := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-External-Organization-Id") != cfg.OrganizationID ||
			r.Header.Get("X-External-Workspace-Id") != cfg.WorkspaceID {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		pod := r.Header.Get("X-Test-Pod")
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))))
		mu.Lock()
		seen[pod] = append(seen[pod], digest)
		reject := pod == "pod-a" && !rejectedPodA
		if reject {
			rejectedPodA = true
		}
		mu.Unlock()
		if reject {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{}})
	}))
	defer mistral.Close()

	root := t.TempDir()
	fakeVibe := filepath.Join(root, "vibe")
	script := `#!/bin/sh
exec "$VIBE_E2E_TEST_BINARY" -test.run='^TestVibeE2EHelperProcess$' -- "$@"
`
	if err := os.WriteFile(fakeVibe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	credentialA, err := credentials.Issue("project-a", "agents", "pod-a", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	credentialB, err := credentials.Issue("project-a", "agents", "pod-b", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	runPod := func(pod, credential, home string) error {
		env := []string{
			"PATH=/usr/bin:/bin",
			"VIBE_E2E_HELPER=1",
			"VIBE_E2E_TEST_BINARY=" + os.Args[0],
			"FAKE_MISTRAL_URL=" + mistral.URL,
			"FAKE_POD_ID=" + pod,
			"AI_OIDC_BROKER_URL=" + brokerHTTP.URL,
			"AI_OIDC_PROJECT=project-a",
			"AI_OIDC_POD_CREDENTIAL=" + credential,
			"AI_OIDC_ORGANIZATION_ID=" + cfg.OrganizationID,
			"AI_OIDC_WORKSPACE_ID=" + cfg.WorkspaceID,
			"AI_OIDC_HELPER_STATE=" + filepath.Join(home, ".ai-operator", "oidc-token.sha256"),
		}
		cli := &runner.VibeCLI{Binary: fakeVibe, Env: env, HomeDir: home, PromptDir: filepath.Join(root, pod, "prompts")}
		_, err := cli.Run(context.Background(), runner.Invocation{Dir: filepath.Join(root, pod, "work"), Prompt: "test the Vibe broker journey"})
		return err
	}
	for _, pod := range []string{"pod-a", "pod-b"} {
		if err := os.MkdirAll(filepath.Join(root, pod, "work"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	errs := make(chan error, 2)
	go func() { errs <- runPod("pod-a", credentialA.Token, filepath.Join(root, "pod-a", "home")) }()
	go func() { errs <- runPod("pod-b", credentialB.Token, filepath.Join(root, "pod-b", "home")) }()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	podATokens := append([]string(nil), seen["pod-a"]...)
	mu.Unlock()
	if len(podATokens) != 2 || podATokens[0] == podATokens[1] {
		t.Fatalf("forced 401 did not produce a fresh token: %d requests", len(podATokens))
	}

	// Rotate once more, restart the broker with a new verifier, and verify
	// that the persisted rotated refresh token is used without another
	// provider exchange. A new home and credential model an agent pod restart.
	current, err := broker.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := broker.RejectToken(context.Background(), current.Token)
	if err != nil {
		t.Fatal(err)
	}
	providerCalls := provider.callCount()
	brokerHTTP.Close()
	credentials, err = NewCredentials(cfg.CredentialKey)
	if err != nil {
		t.Fatal(err)
	}
	broker, brokerHTTP = startBroker()
	afterRestart, err := broker.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if afterRestart.Token != rotated.Token || provider.callCount() != providerCalls {
		t.Fatal("broker restart did not preserve the rotated session")
	}
	credentialARestart, err := credentials.Issue("project-a", "agents", "pod-a-restarted", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "pod-a-restarted", "work"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := runPod("pod-a-restarted", credentialARestart.Token, filepath.Join(root, "pod-a-restarted", "home")); err != nil {
		t.Fatal(err)
	}
}

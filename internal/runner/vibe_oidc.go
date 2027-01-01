package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// VibeOIDCToken implements the credential_command helper for Vibe. It writes
// only the current ID token to stdout. The state file contains only the SHA-256
// digest of the last token returned, never the token itself.
func VibeOIDCToken(ctx context.Context, stdout io.Writer) error {
	brokerURL, project, credential, err := vibeOIDCConfig()
	if err != nil {
		return err
	}
	statePath := vibeOIDCStatePath()
	lock, err := lockVibeOIDCState(statePath)
	if err != nil {
		return err
	}
	defer lock.close()
	client := &http.Client{Timeout: 30 * time.Second}
	current, err := requestVibeOIDCToken(ctx, client, http.MethodGet, brokerURL, project, credential, nil)
	if err != nil {
		return err
	}
	currentHash := vibeOIDCHash(current.Token)
	storedHash, err := readVibeOIDCHash(statePath)
	if err != nil {
		return err
	}
	if storedHash == currentHash {
		// Vibe does not pass the refused token to credential_command. A
		// repeated invocation with the same cached token is therefore treated
		// as a refusal. The broker compares the digest without receiving the
		// raw token and returns a replacement.
		replacement, err := requestVibeOIDCToken(ctx, client, http.MethodPost, brokerURL, project, credential, map[string]string{
			"project":     project,
			"tokenSha256": storedHash,
		})
		if err != nil {
			return err
		}
		if replacement.Token == current.Token {
			return errors.New("oidc broker returned the rejected token again")
		}
		current = replacement
		currentHash = vibeOIDCHash(current.Token)
	}
	if err := writeVibeOIDCHash(statePath, currentHash); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, current.Token)
	return err
}

func vibeOIDCStatePath() string {
	base := os.Getenv("AI_OIDC_HELPER_STATE")
	if base == "" {
		if home := os.Getenv("VIBE_HOME"); home != "" {
			base = filepath.Join(home, ".ai-operator", "oidc-token.sha256")
		} else {
			base = filepath.Join(os.TempDir(), "ai-operator-vibe-oidc-token.sha256")
		}
	}
	runID := os.Getenv("AI_VIBE_RUN_ID")
	if runID == "" {
		runID = "default"
	}
	sum := sha256.Sum256([]byte(runID))
	return filepath.Join(filepath.Dir(base), "runs", hex.EncodeToString(sum[:])+".sha256")
}

type vibeOIDCLock struct {
	file *os.File
}

func lockVibeOIDCState(statePath string) (*vibeOIDCLock, error) {
	dir := filepath.Dir(statePath)
	if err := os.MkdirAll(dir, 0o700); err != nil { // #nosec G301 G703 -- per-pod helper state directory
		return nil, fmt.Errorf("create OIDC helper state directory: %w", err)
	}
	file, err := os.OpenFile(statePath+".lock", os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- per-pod lock path
	if err != nil {
		return nil, fmt.Errorf("open OIDC helper lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		file.Close()
		return nil, fmt.Errorf("lock OIDC helper state: %w", err)
	}
	return &vibeOIDCLock{file: file}, nil
}

func (l *vibeOIDCLock) close() {
	if l == nil || l.file == nil {
		return
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	_ = l.file.Close()
}

func vibeOIDCConfig() (brokerURL, project, credential string, err error) {
	brokerURL = strings.TrimRight(os.Getenv("AI_OIDC_BROKER_URL"), "/")
	project = os.Getenv("AI_OIDC_PROJECT")
	credential = os.Getenv("AI_OIDC_POD_CREDENTIAL")
	if brokerURL == "" || project == "" || credential == "" {
		return "", "", "", errors.New("AI_OIDC_BROKER_URL, AI_OIDC_PROJECT and AI_OIDC_POD_CREDENTIAL are required")
	}
	if _, err := url.ParseRequestURI(brokerURL); err != nil {
		return "", "", "", errors.New("AI_OIDC_BROKER_URL is invalid")
	}
	return brokerURL, project, credential, nil
}

func vibeOIDCHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func readVibeOIDCHash(path string) (string, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the path is operator-controlled per-pod state
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read OIDC helper state: %w", err)
	}
	value := strings.TrimSpace(string(data))
	if len(value) != sha256.Size*2 {
		return "", fmt.Errorf("oidc helper state is invalid")
	}
	if _, err := hex.DecodeString(value); err != nil {
		return "", fmt.Errorf("oidc helper state is invalid")
	}
	return strings.ToLower(value), nil
}

func writeVibeOIDCHash(path, hash string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil { // #nosec G301 G703 -- per-pod helper state directory
		return fmt.Errorf("create OIDC helper state directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".oidc-token-*") // #nosec G304 -- the directory is per-pod helper state
	if err != nil {
		return fmt.Errorf("create OIDC helper state: %w", err)
	}
	name := file.Name()
	defer os.Remove(name)
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return fmt.Errorf("secure OIDC helper state: %w", err)
	}
	if _, err := io.WriteString(file, hash+"\n"); err != nil {
		file.Close()
		return fmt.Errorf("write OIDC helper state: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close OIDC helper state: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("replace OIDC helper state: %w", err)
	}
	return nil
}

type vibeOIDCResponse struct {
	Token string `json:"token"`
}

// requestVibeOIDCToken performs one broker request, retrying a rate-limited
// request after Retry-After. Error messages deliberately exclude response
// bodies because a broker or proxy could include credential material there.
func requestVibeOIDCToken(ctx context.Context, client *http.Client, method, brokerURL, project, credential string, body any) (vibeOIDCResponse, error) {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return vibeOIDCResponse{}, err
		}
	}
	for attempt := 0; attempt < 3; attempt++ {
		var reader io.Reader
		if payload != nil {
			reader = strings.NewReader(string(payload))
		}
		req, err := http.NewRequestWithContext(ctx, method, brokerURL+requestVibeOIDCPath(method, project), reader)
		if err != nil {
			return vibeOIDCResponse{}, err
		}
		req.Header.Set("Authorization", "Bearer "+credential)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			return vibeOIDCResponse{}, fmt.Errorf("oidc broker request failed: %w", err)
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 2 {
			delay := vibeOIDCRetryAfter(resp.Header.Get("Retry-After"))
			resp.Body.Close()
			if err := vibeOIDCSleep(ctx, delay); err != nil {
				return vibeOIDCResponse{}, err
			}
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return vibeOIDCResponse{}, fmt.Errorf("oidc broker returned %s", resp.Status)
		}
		var result vibeOIDCResponse
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			return vibeOIDCResponse{}, fmt.Errorf("decode oidc broker response: %w", err)
		}
		if result.Token == "" {
			return vibeOIDCResponse{}, errors.New("oidc broker returned an empty token")
		}
		return result, nil
	}
	return vibeOIDCResponse{}, errors.New("oidc broker rate limit did not clear")
}

func requestVibeOIDCPath(method, project string) string {
	if method == http.MethodGet {
		return "/token?project=" + url.QueryEscape(project)
	}
	return "/token/reject"
}

var vibeOIDCSleep = func(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func vibeOIDCRetryAfter(value string) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		if delay := time.Until(at); delay > 0 {
			return delay
		}
	}
	return time.Second
}

// Package oidcbroker owns a Mistral OIDC session and issues short-lived
// bearer tokens to authenticated agent pods. The refresh token never leaves
// this package's encrypted state or the broker process.
package oidcbroker

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"golang.org/x/sync/singleflight"
)

const (
	refreshSkew            = 2 * time.Minute
	refreshTimeout         = 10 * time.Second
	refreshFailureCooldown = time.Second
)

var (
	// ErrRefreshRejected means the provider refused the refresh or returned
	// credentials that could not be validated. It is safe to show to a caller.
	ErrRefreshRejected = errors.New("oidc refresh rejected")
	// ErrProviderUnavailable means discovery or the token endpoint could not
	// be reached. A later request may succeed.
	ErrProviderUnavailable = errors.New("oidc provider unavailable")
	// ErrState means the encrypted state cannot be read or written safely.
	ErrState = errors.New("oidc state error")
)

// Config is the installation-level OIDC configuration. RefreshToken is a
// bootstrap value used only when no state exists; EncryptionKey protects the
// state across broker restarts. CredentialKey is shared with the trusted
// operator for signing pod credentials.
type Config struct {
	Issuer   string
	ClientID string
	// ClientSecret is optional for public clients such as Mistral's CLI.
	ClientSecret   string
	OrganizationID string
	WorkspaceID    string
	RefreshToken   string
	EncryptionKey  []byte
	CredentialKey  []byte
	// MetricsToken is a dedicated bearer token for scrapers. It is separate
	// from the pod signing key and is never given to agent pods.
	MetricsToken string
	StatePath    string
	// BillingBaseURL is the Mistral platform API base, including /v1. Empty
	// uses Mistral's public Billing API. It is test configuration, not a
	// credential or a tenant-selected endpoint.
	BillingBaseURL string
	HTTPClient     *http.Client
	Now            func() time.Time
}

// State is the encrypted broker state. IDToken is the credential Vibe's CLI
// platform gateway expects; Expiry is that ID token's expiry. Subject prevents
// an account switch during refresh; OrganizationID and WorkspaceID are sent to
// Vibe as tenant headers.
type State struct {
	RefreshToken   string    `json:"refreshToken"`
	IDToken        string    `json:"idToken"`
	Expiry         time.Time `json:"expiry"`
	OrganizationID string    `json:"organizationId"`
	WorkspaceID    string    `json:"workspaceId"`
	Subject        string    `json:"subject"`
}

// Token is a short-lived credential returned to an agent pod.
type Token struct {
	Token          string    `json:"token"`
	ExpiresAt      time.Time `json:"expiresAt"`
	OrganizationID string    `json:"organizationId"`
	WorkspaceID    string    `json:"workspaceId"`
	Project        string    `json:"project,omitempty"`
}

// Health describes broker refresh health without token material or raw
// provider errors.
type Health struct {
	Status             string    `json:"status"`
	LastRefreshError   string    `json:"lastRefreshError,omitempty"`
	LastRefreshSuccess time.Time `json:"lastRefreshSuccess,omitempty"`
	LastRefreshFailure time.Time `json:"lastRefreshFailure,omitempty"`
}

// Metrics is a token-free snapshot for the broker's text metrics endpoint.
type Metrics struct {
	RefreshAttempts    uint64
	RefreshSuccesses   uint64
	RefreshFailures    uint64
	TokenRequests      uint64
	UsageAttempts      uint64
	UsageSuccesses     uint64
	UsageFailures      uint64
	LastRefreshSuccess time.Time
	LastRefreshFailure time.Time
}

// Broker owns one OIDC session. refreshGroup serializes refreshes and shares
// both successful results and failures with callers that arrived together.
// mu protects the state and the persisted flag.
type Broker struct {
	cfg       Config
	http      *http.Client
	now       func() time.Time
	statePath string

	mu           sync.Mutex
	state        State
	persisted    bool
	refreshGroup singleflight.Group

	statsMu            sync.RWMutex
	refreshAttempts    uint64
	refreshSuccesses   uint64
	refreshFailures    uint64
	tokenRequests      uint64
	usageAttempts      uint64
	usageSuccesses     uint64
	usageFailures      uint64
	lastRefreshSuccess time.Time
	lastRefreshFailure time.Time
	lastRefreshError   string
	lastRefreshErr     error

	usageMu         sync.Mutex
	usageGroup      singleflight.Group
	usageCache      *usageCacheEntry
	usageFreshUntil time.Time
	usageRetryAfter time.Time
}

type stateEnvelope struct {
	Version    int    `json:"version"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// New loads the encrypted state or initializes it from the bootstrap config.
// It does not contact the OIDC provider.
func New(cfg Config) (*Broker, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: refreshTimeout}
	}
	if cfg.BillingBaseURL == "" {
		cfg.BillingBaseURL = defaultBillingBaseURL
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	b := &Broker{cfg: cfg, http: cfg.HTTPClient, now: cfg.Now, statePath: cfg.StatePath}
	state, err := b.load()
	if err != nil {
		return nil, err
	}
	if state == nil {
		if cfg.RefreshToken == "" {
			return nil, fmt.Errorf("oidc bootstrap refresh token is required when no state exists")
		}
		state = &State{
			RefreshToken:   cfg.RefreshToken,
			OrganizationID: cfg.OrganizationID,
			WorkspaceID:    cfg.WorkspaceID,
		}
		if err := b.save(*state); err != nil {
			return nil, err
		}
	}
	b.persisted = true
	b.state = *state
	return b, nil
}

func validateConfig(cfg Config) error {
	if cfg.Issuer == "" || cfg.ClientID == "" {
		return fmt.Errorf("oidc issuer and client ID are required")
	}
	if len(cfg.EncryptionKey) != 32 {
		return fmt.Errorf("oidc encryption key must be 32 bytes")
	}
	if len(cfg.CredentialKey) != 32 {
		return fmt.Errorf("oidc credential signing key must be 32 bytes")
	}
	if cfg.MetricsToken == "" {
		return fmt.Errorf("oidc metrics token is required")
	}
	if cfg.StatePath == "" {
		return fmt.Errorf("oidc state path is required")
	}
	if cfg.OrganizationID == "" || cfg.WorkspaceID == "" {
		return fmt.Errorf("oidc organization and workspace IDs are required")
	}
	return nil
}

// Token returns a fresh ID token, refreshing and persisting rotated state when
// needed. Concurrent callers share one refresh and one result.
func (b *Broker) Token(ctx context.Context) (Token, error) {
	return b.token(ctx, "")
}

// RejectToken invalidates a cached ID token that Mistral rejected and returns
// a replacement. The rejected token is never returned again by this broker.
func (b *Broker) RejectToken(ctx context.Context, rejected string) (Token, error) {
	if rejected == "" {
		return Token{}, fmt.Errorf("oidc broker: rejected token is required")
	}
	return b.token(ctx, rejected)
}

// RejectTokenHash rejects the current ID token when its SHA-256 digest matches
// the supplied hexadecimal digest. A mismatch returns the current token without
// contacting the provider, which lets a helper avoid storing or sending the raw
// token merely to discover whether it was already replaced.
func (b *Broker) RejectTokenHash(ctx context.Context, digest string) (Token, error) {
	decoded, err := hex.DecodeString(digest)
	if err != nil || len(decoded) != sha256.Size {
		return Token{}, fmt.Errorf("oidc broker: tokenSha256 must be a 64-character hexadecimal SHA-256 digest")
	}
	b.mu.Lock()
	tok, ok, err := b.currentLocked()
	b.mu.Unlock()
	if err != nil {
		return Token{}, err
	}
	if !ok {
		return b.Token(ctx)
	}
	current := sha256.Sum256([]byte(tok.Token))
	if subtle.ConstantTimeCompare(current[:], decoded) != 1 {
		return tok, nil
	}
	return b.RejectToken(ctx, tok.Token)
}

func (b *Broker) token(ctx context.Context, rejected string) (Token, error) {
	// A provider can theoretically return the rejected ID token again. Retry
	// once after a joined refresh, then fail instead of looping forever.
	for attempt := 0; attempt < 2; attempt++ {
		b.mu.Lock()
		tok, ok, err := b.currentLocked()
		b.mu.Unlock()
		if err != nil {
			return Token{}, err
		}
		if ok && (rejected == "" || !sameToken(tok.Token, rejected)) {
			return tok, nil
		}
		if err := b.recentRefreshFailure(); err != nil {
			return Token{}, err
		}

		value, err, _ := b.refreshGroup.Do("refresh", func() (any, error) {
			return b.refreshAndStore(ctx, rejected)
		})
		if err != nil {
			// Do not retry here: every caller that joined this flight receives
			// the same failure instead of queuing another provider request.
			return Token{}, err
		}
		tok, ok = value.(Token)
		if !ok {
			return Token{}, fmt.Errorf("oidc broker: invalid refresh result")
		}
		if rejected != "" && sameToken(tok.Token, rejected) && attempt == 0 {
			continue
		}
		if rejected != "" && sameToken(tok.Token, rejected) {
			return Token{}, ErrRefreshRejected
		}
		return tok, nil
	}
	return Token{}, ErrRefreshRejected
}

func (b *Broker) currentLocked() (Token, bool, error) {
	// A previous attempt may have rotated the refresh token but failed to
	// persist it. Retry that write before starting another exchange.
	if !b.persisted {
		if err := b.saveLocked(b.state); err != nil {
			return Token{}, false, err
		}
		b.persisted = true
		b.clearStateError()
	}
	if b.state.IDToken == "" || b.state.Expiry.IsZero() || !b.now().Before(b.state.Expiry.Add(-refreshSkew)) {
		return Token{}, false, nil
	}
	return tokenFromState(b.state), true, nil
}

func tokenFromState(s State) Token {
	return Token{
		Token:          s.IDToken,
		ExpiresAt:      s.Expiry,
		OrganizationID: s.OrganizationID,
		WorkspaceID:    s.WorkspaceID,
	}
}

func (b *Broker) refreshAndStore(ctx context.Context, rejected string) (Token, error) {
	tok, err := b.refreshAndStoreInner(ctx, rejected)
	b.recordRefresh(err)
	return tok, err
}

func (b *Broker) refreshAndStoreInner(ctx context.Context, rejected string) (Token, error) {
	b.mu.Lock()
	previous := b.state
	if rejected != "" && previous.IDToken != "" && sameToken(previous.IDToken, rejected) {
		// Persist rejection before contacting the provider. If the exchange
		// fails, the old rejected token must not become eligible again.
		previous.IDToken = ""
		previous.Expiry = time.Time{}
		b.state = previous
		b.persisted = false
		if err := b.saveLocked(previous); err != nil {
			b.mu.Unlock()
			return Token{}, err
		}
		b.persisted = true
	}
	b.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
	defer cancel()
	// Use the configured client for discovery, token exchange, and JWKS.
	ctx = oidc.ClientContext(ctx, b.http)
	provider, err := oidc.NewProvider(ctx, b.cfg.Issuer)
	if err != nil {
		return Token{}, ErrProviderUnavailable
	}
	endpoint := provider.Endpoint()
	// ClientSecret remains optional for public clients. Vibe's CLI sends
	// client_id in the token request form. Pin that style so
	// a transient failure cannot trigger OAuth2 auth-style auto-detection and
	// a second token request.
	endpoint.AuthStyle = oauth2.AuthStyleInParams
	oauthConfig := oauth2.Config{
		ClientID:     b.cfg.ClientID,
		ClientSecret: b.cfg.ClientSecret,
		Endpoint:     endpoint,
	}
	oauthToken, err := oauthConfig.TokenSource(ctx, &oauth2.Token{
		RefreshToken: previous.RefreshToken,
		Expiry:       time.Unix(1, 0),
	}).Token()
	if err != nil {
		if retrieve := (*oauth2.RetrieveError)(nil); errors.As(err, &retrieve) &&
			(retrieve.ErrorCode == "invalid_grant" || retrieve.ErrorCode == "unauthorized_client") {
			return Token{}, ErrRefreshRejected
		}
		return Token{}, ErrProviderUnavailable
	}
	rawID, _ := oauthToken.Extra("id_token").(string)

	// The exchange may have rotated the refresh token. Persist that rotation
	// before verifying the ID token or doing any other fallible work. Clear the
	// old ID token unless this is a non-forced refresh and the provider omitted
	// a replacement while the previous ID token is still usable.
	rotated := previous
	if oauthToken.RefreshToken != "" {
		rotated.RefreshToken = oauthToken.RefreshToken
	}
	if rawID != "" || rejected != "" || !usableState(previous, b.now) {
		rotated.IDToken = ""
		rotated.Expiry = time.Time{}
	}
	if err := b.storeState(rotated); err != nil {
		return Token{}, err
	}
	if rawID == "" {
		if rotated.IDToken != "" {
			return tokenFromState(rotated), nil
		}
		// The rotated refresh token is already safe on disk. A later call can
		// retry without resurrecting the old, invalidated token.
		return Token{}, ErrRefreshRejected
	}

	verified, err := provider.Verifier(&oidc.Config{ClientID: b.cfg.ClientID}).Verify(ctx, rawID)
	if err != nil {
		return Token{}, ErrRefreshRejected
	}
	if previous.Subject != "" && verified.Subject != previous.Subject {
		return Token{}, ErrRefreshRejected
	}
	if verified.Expiry.IsZero() {
		return Token{}, ErrRefreshRejected
	}
	rotated.IDToken = rawID
	rotated.Expiry = verified.Expiry
	rotated.Subject = verified.Subject
	if err := b.storeState(rotated); err != nil {
		return Token{}, err
	}
	return tokenFromState(rotated), nil
}

func usableState(state State, now func() time.Time) bool {
	return state.IDToken != "" && !state.Expiry.IsZero() && now().Before(state.Expiry.Add(-refreshSkew))
}

func (b *Broker) storeState(state State) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	// Keep the new state in memory even when the write fails. A later call can
	// retry the write and, importantly, use the rotated refresh token.
	b.state = state
	b.persisted = false
	if err := b.saveLocked(state); err != nil {
		return err
	}
	b.persisted = true
	return nil
}

func (b *Broker) load() (*State, error) {
	data, err := os.ReadFile(b.statePath) // #nosec G304 -- the path is broker configuration
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: read: %v", ErrState, err)
	}
	var envelope stateEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil || envelope.Version != 1 {
		return nil, fmt.Errorf("%w: invalid envelope", ErrState)
	}
	nonce, err := base64.StdEncoding.DecodeString(envelope.Nonce)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid nonce", ErrState)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(envelope.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid ciphertext", ErrState)
	}
	plaintext, err := b.open(nonce, ciphertext)
	if err != nil {
		return nil, err
	}
	var state State
	if err := json.Unmarshal(plaintext, &state); err != nil || state.RefreshToken == "" {
		return nil, fmt.Errorf("%w: invalid state", ErrState)
	}
	if state.OrganizationID != b.cfg.OrganizationID || state.WorkspaceID != b.cfg.WorkspaceID {
		return nil, fmt.Errorf("%w: tenant changed", ErrState)
	}
	return &state, nil
}

func (b *Broker) save(state State) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.saveLocked(state)
}

func (b *Broker) saveLocked(state State) error {
	plaintext, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("%w: encode: %v", ErrState, err)
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return fmt.Errorf("%w: nonce: %v", ErrState, err)
	}
	ciphertext, err := b.seal(nonce, plaintext)
	if err != nil {
		return err
	}
	envelope := stateEnvelope{
		Version:    1,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("%w: encode envelope: %v", ErrState, err)
	}
	dir := filepath.Dir(b.statePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%w: mkdir: %v", ErrState, err)
	}
	file, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return fmt.Errorf("%w: create: %v", ErrState, err)
	}
	name := file.Name()
	defer os.Remove(name)
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return fmt.Errorf("%w: chmod: %v", ErrState, err)
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("%w: write: %v", ErrState, err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("%w: sync: %v", ErrState, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("%w: close: %v", ErrState, err)
	}
	if err := os.Rename(name, b.statePath); err != nil {
		return fmt.Errorf("%w: rename: %v", ErrState, err)
	}
	return nil
}

func (b *Broker) seal(nonce, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(b.cfg.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("%w: cipher: %v", ErrState, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("%w: gcm: %v", ErrState, err)
	}
	return gcm.Seal(nil, nonce, plaintext, nil), nil
}

func (b *Broker) open(nonce, ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(b.cfg.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("%w: cipher: %v", ErrState, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("%w: gcm: %v", ErrState, err)
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: decrypt", ErrState)
	}
	return plaintext, nil
}

func sameToken(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (b *Broker) recordRefresh(err error) {
	b.statsMu.Lock()
	defer b.statsMu.Unlock()
	b.refreshAttempts++
	if err == nil {
		b.refreshSuccesses++
		b.lastRefreshSuccess = b.now()
		b.lastRefreshError = ""
		b.lastRefreshErr = nil
		return
	}
	b.refreshFailures++
	b.lastRefreshFailure = b.now()
	b.lastRefreshError = refreshErrorCategory(err)
	b.lastRefreshErr = err
	// Log only the stable category, never provider response bodies, tokens,
	// claims, paths, or authorization headers.
	log.Printf("oidc broker refresh failed: %s", b.lastRefreshError)
}

func refreshErrorCategory(err error) string {
	switch {
	case errors.Is(err, ErrRefreshRejected):
		return "refresh_rejected"
	case errors.Is(err, ErrProviderUnavailable):
		return "provider_unavailable"
	case errors.Is(err, ErrState):
		return "state_error"
	default:
		return "refresh_failed"
	}
}

func (b *Broker) clearStateError() {
	b.statsMu.Lock()
	defer b.statsMu.Unlock()
	if errors.Is(b.lastRefreshErr, ErrState) {
		b.lastRefreshError = ""
		b.lastRefreshErr = nil
	}
}

func (b *Broker) recentRefreshFailure() error {
	b.statsMu.RLock()
	defer b.statsMu.RUnlock()
	if b.lastRefreshErr == nil || b.lastRefreshFailure.IsZero() ||
		!b.now().Before(b.lastRefreshFailure.Add(refreshFailureCooldown)) ||
		errors.Is(b.lastRefreshErr, ErrState) {
		return nil
	}
	return b.lastRefreshErr
}

func (b *Broker) recordTokenRequest() {
	b.statsMu.Lock()
	b.tokenRequests++
	b.statsMu.Unlock()
}

// Ready reports whether the broker can currently serve a token. A valid,
// persisted cached token remains ready during a provider outage; a pending
// state write is retried here so readiness can recover without waiting for a
// token request.
func (b *Broker) Ready() bool {
	b.mu.Lock()
	_, _, err := b.currentLocked()
	usable := usableState(b.state, b.now)
	persisted := b.persisted
	b.mu.Unlock()
	if err != nil || !persisted {
		return false
	}
	if usable {
		return true
	}
	return b.Health().Status == "ok"
}

// Health returns the current refresh health. A failed refresh makes the
// status degraded until a later refresh succeeds.
func (b *Broker) Health() Health {
	b.statsMu.RLock()
	defer b.statsMu.RUnlock()
	status := "ok"
	if b.lastRefreshError != "" {
		status = "degraded"
	}
	return Health{
		Status:             status,
		LastRefreshError:   b.lastRefreshError,
		LastRefreshSuccess: b.lastRefreshSuccess,
		LastRefreshFailure: b.lastRefreshFailure,
	}
}

// Metrics returns a token-free snapshot for /metrics.
func (b *Broker) Metrics() Metrics {
	b.statsMu.RLock()
	defer b.statsMu.RUnlock()
	return Metrics{
		RefreshAttempts:    b.refreshAttempts,
		RefreshSuccesses:   b.refreshSuccesses,
		RefreshFailures:    b.refreshFailures,
		TokenRequests:      b.tokenRequests,
		UsageAttempts:      b.usageAttempts,
		UsageSuccesses:     b.usageSuccesses,
		UsageFailures:      b.usageFailures,
		LastRefreshSuccess: b.lastRefreshSuccess,
		LastRefreshFailure: b.lastRefreshFailure,
	}
}

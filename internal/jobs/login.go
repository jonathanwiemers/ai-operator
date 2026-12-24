package jobs

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The two ways a login fails. Neither says why: the reason is in the log.
var (
	// ErrUnauthorized is a token that belongs to no client (401).
	ErrUnauthorized = errors.New("jobs: not authorised")
	// ErrProviderUnavailable is an OIDC provider that cannot be asked right
	// now (503): the same token may work later.
	ErrProviderUnavailable = errors.New("jobs: provider unavailable")
)

const (
	// minTokenLength is the shortest fixed token that is accepted.
	minTokenLength = 32
	// providerTimeout limits each request to a provider.
	providerTimeout = 5 * time.Second
	// discoveryPause is how long a provider is left alone after a failed
	// discovery.
	discoveryPause = 10 * time.Second
)

// The reasons a login is refused, as logged. go-oidc's own errors quote the
// token's claims and are never logged or returned.
const (
	reasonExpired     = "expired"
	reasonAudience    = "wrong audience"
	reasonSignature   = "invalid signature"
	reasonInvalid     = "invalid token"
	reasonUnavailable = "provider unavailable"
)

// Login finds the client a bearer token belongs to.
type Login struct {
	clients []Client
	secrets client.Reader
	log     logr.Logger
	now     func() time.Time
	// issuers has an entry for every issuer of the registry and never
	// changes, so it needs no lock.
	issuers map[string]*issuer
}

// issuer is an OIDC provider, discovered on first use. Each has its own lock:
// a slow provider holds up only its own clients.
type issuer struct {
	url  string
	http *http.Client

	mu       sync.Mutex
	provider *oidc.Provider
	// failed is when the last discovery failed.
	failed time.Time
}

// NewLogin returns the login of the registry's clients. It contacts no
// provider. secrets reads the Secrets of the fixed tokens; requests to
// providers go through a copy of hc with a timeout.
func NewLogin(registry *Config, secrets client.Reader, hc *http.Client, log logr.Logger) *Login {
	limited := *hc
	limited.Timeout = providerTimeout
	l := &Login{clients: registry.Clients, secrets: secrets, log: log, now: time.Now, issuers: map[string]*issuer{}}
	for _, c := range l.clients {
		if c.OIDC != nil && l.issuers[c.OIDC.Issuer] == nil {
			l.issuers[c.OIDC.Issuer] = &issuer{url: c.OIDC.Issuer, http: &limited}
		}
	}
	return l
}

// Client returns the registered client the bearer token belongs to, or
// ErrUnauthorized or ErrProviderUnavailable.
//
// The token ends here. An access token changes while a job lives on, so
// nothing about a job may depend on it: the result is the client as
// registered and nothing of the token, not the token itself, no claim, no
// expiry and no hash of it.
func (l *Login) Client(ctx context.Context, token string) (Client, error) {
	if c, found, err := l.byFixedToken(ctx, token); found || err != nil {
		return c, err
	}
	iss, sub := unverifiedAccount(token)
	for _, c := range l.clients {
		if c.OIDC != nil && c.OIDC.Issuer == iss && c.OIDC.Subject == sub {
			if err := l.verify(ctx, c, token); err != nil {
				return Client{}, err
			}
			return c, nil
		}
	}
	l.log.Info("Job client login refused", "reason", "no client has this login")
	return Client{}, ErrUnauthorized
}

// byFixedToken compares the token with the Secrets of all clients that have
// one. They are read every time, so a rotated Secret works at once. A client
// whose Secret is unusable is locked out alone.
func (l *Login) byFixedToken(ctx context.Context, token string) (Client, bool, error) {
	got := sha256.Sum256([]byte(token))
	var matches []Client
	for _, c := range l.clients {
		if c.TokenSecret == nil {
			continue
		}
		var secret corev1.Secret
		if err := l.secrets.Get(ctx, types.NamespacedName{Namespace: c.TokenSecret.Namespace, Name: c.TokenSecret.Name}, &secret); err != nil {
			l.log.Error(err, "Job client is locked out: cannot read its tokenSecret", "client", c.Name)
			continue
		}
		want := strings.TrimSpace(string(secret.Data[c.TokenSecret.Key]))
		if len(want) < minTokenLength {
			l.log.Info("Job client is locked out: the token in its tokenSecret is missing or too short", "client", c.Name, "minLength", minTokenLength)
			continue
		}
		// Digests have the same length, which ConstantTimeCompare needs. All
		// clients are compared: the time does not tell which one matched.
		sum := sha256.Sum256([]byte(want))
		if subtle.ConstantTimeCompare(got[:], sum[:]) == 1 {
			matches = append(matches, c)
		}
	}
	switch len(matches) {
	case 0:
		return Client{}, false, nil
	case 1:
		return matches[0], true, nil
	}
	// Different Secrets with the same value: nobody can tell who is asking.
	l.log.Info("Job client login refused: two clients have the same fixed token", "client", matches[0].Name, "other", matches[1].Name)
	return Client{}, false, ErrUnauthorized
}

// unverifiedAccount reads iss and sub from a JWT without checking anything.
// They only choose the client whose provider then verifies the token, so that
// the token of a stranger causes no request to a provider.
func unverifiedAccount(token string) (iss, sub string) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ""
	}
	var claims struct {
		Issuer  string `json:"iss"`
		Subject string `json:"sub"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return "", ""
	}
	return claims.Issuer, claims.Subject
}

// verify checks the token with the client's provider: signature, issuer,
// audience, expiry and, on the verified token, the account again.
func (l *Login) verify(ctx context.Context, c Client, token string) error {
	refuse := func(reason string) error {
		l.log.Info("Job client login refused", "client", c.Name, "issuer", c.OIDC.Issuer, "reason", reason)
		if reason == reasonUnavailable {
			return ErrProviderUnavailable
		}
		return ErrUnauthorized
	}
	p := l.issuers[c.OIDC.Issuer].discover(ctx, l.now)
	if p == nil {
		return refuse(reasonUnavailable)
	}
	// The signing algorithms come from the discovery document.
	verified, err := p.Verifier(&oidc.Config{ClientID: c.OIDC.Audience, Now: l.now}).Verify(ctx, token)
	if err != nil {
		return refuse(refusalReason(err))
	}
	if verified.Issuer != c.OIDC.Issuer || verified.Subject != c.OIDC.Subject {
		return refuse(reasonInvalid)
	}
	return nil
}

// discover returns the provider, or nil while it is unavailable. After a
// failure it is not asked again for discoveryPause.
func (i *issuer) discover(ctx context.Context, now func() time.Time) *oidc.Provider {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.provider != nil {
		return i.provider
	}
	if !i.failed.IsZero() && now().Sub(i.failed) < discoveryPause {
		return nil
	}
	// The result is for all callers: one that hangs up must not start the
	// pause for the others. The client's timeout ends the request.
	p, err := oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), i.http), i.url)
	if err != nil {
		i.failed = now()
		return nil
	}
	i.provider = p
	return p
}

// refusalReason names the reason of an error of go-oidc's Verify. Only expiry
// has a type there, the others are told apart by the start of their text,
// which the tests pin: a token cannot change it, its claims come later.
func refusalReason(err error) string {
	var expired *oidc.TokenExpiredError
	text := err.Error()
	switch {
	case errors.As(err, &expired):
		return reasonExpired
	case strings.HasPrefix(text, "failed to verify signature: fetching keys "):
		return reasonUnavailable
	case strings.HasPrefix(text, "failed to verify signature: "):
		return reasonSignature
	case strings.HasPrefix(text, "oidc: expected audience "):
		return reasonAudience
	}
	return reasonInvalid
}

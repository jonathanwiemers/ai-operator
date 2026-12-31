package oidcbroker

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrUnauthorized means a pod credential is malformed, incorrectly
	// signed, or expired.
	ErrUnauthorized = errors.New("oidc broker: unauthorized")
	// ErrForbidden means the requested project is outside the credential's
	// scope.
	ErrForbidden = errors.New("oidc broker: forbidden")
)

const (
	credentialVersion       = 1
	podCredentialScope      = "pod"
	operatorCredentialScope = "operator"
	// OperatorProject is reserved for operator-scoped credentials such as the
	// metrics reader. It is never a valid agent project credential.
	OperatorProject = "operator"
)

// Grant is the project scope assigned to one pod credential.
type Grant struct {
	Project   string    `json:"project"`
	Namespace string    `json:"namespace,omitempty"`
	Name      string    `json:"name,omitempty"`
	ExpiresAt time.Time `json:"expiresAt"`
	Operator  bool      `json:"operator,omitempty"`
}

// Credential is returned to the trusted operator. The broker only needs to
// verify its signature; it does not need to retain the raw credential.
type Credential struct {
	Token string `json:"token"`
	Grant Grant  `json:"grant"`
}

type credentialClaims struct {
	Version   int       `json:"version"`
	Project   string    `json:"project"`
	Namespace string    `json:"namespace,omitempty"`
	Name      string    `json:"name,omitempty"`
	ExpiresAt time.Time `json:"expiresAt"`
	Nonce     string    `json:"nonce"`
	Scope     string    `json:"scope,omitempty"`
}

// Credentials issues and verifies stateless, HMAC-signed pod credentials.
// The trusted operator and the broker share the signing key through their
// respective Secrets. Agent pods receive only the signed credential, never
// the key. Since there is no registry, broker restarts do not invalidate
// running pods and expired credentials need no cleanup.
type Credentials struct {
	key []byte
	now func() time.Time
}

// NewCredentials creates a credential issuer/verifier with a 32-byte key.
func NewCredentials(key []byte) (*Credentials, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("oidc broker: credential signing key must be 32 bytes")
	}
	return &Credentials{key: append([]byte(nil), key...), now: time.Now}, nil
}

// Issue creates a signed pod credential valid for ttl. The raw credential is
// returned to the caller; the broker verifies it without storing it.
func (c *Credentials) Issue(project, namespace, name string, ttl time.Duration) (Credential, error) {
	return c.issue(project, namespace, name, ttl, podCredentialScope)
}

// IssueOperator creates an operator-scoped credential for privileged broker
// endpoints such as metrics. It must never be injected into an agent pod.
func (c *Credentials) IssueOperator(ttl time.Duration) (Credential, error) {
	return c.issue(OperatorProject, "", "", ttl, operatorCredentialScope)
}

func (c *Credentials) issue(project, namespace, name string, ttl time.Duration, scope string) (Credential, error) {
	if project == "" {
		return Credential{}, fmt.Errorf("oidc broker: project is required")
	}
	if ttl <= 0 {
		ttl = time.Hour
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return Credential{}, fmt.Errorf("oidc broker: random credential nonce: %w", err)
	}
	claims := credentialClaims{
		Version:   credentialVersion,
		Project:   project,
		Namespace: namespace,
		Name:      name,
		ExpiresAt: c.now().Add(ttl),
		Nonce:     base64.RawURLEncoding.EncodeToString(nonce),
		Scope:     scope,
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return Credential{}, fmt.Errorf("oidc broker: encode credential: %w", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	signature := c.sign(encoded)
	return Credential{
		Token: encoded + "." + base64.RawURLEncoding.EncodeToString(signature),
		Grant: Grant{
			Project:   claims.Project,
			Namespace: claims.Namespace,
			Name:      claims.Name,
			ExpiresAt: claims.ExpiresAt,
			Operator:  scope == operatorCredentialScope,
		},
	}, nil
}

// Authenticate verifies a credential's signature, scope, and expiry. It is
// stateless, so a new Credentials instance with the same key accepts the same
// unexpired credentials after a broker restart.
func (c *Credentials) Authenticate(token string) (Grant, error) {
	if len(token) == 0 || len(token) > 8192 {
		return Grant{}, ErrUnauthorized
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return Grant{}, ErrUnauthorized
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || subtle.ConstantTimeCompare(signature, c.sign(parts[0])) != 1 {
		return Grant{}, ErrUnauthorized
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Grant{}, ErrUnauthorized
	}
	var claims credentialClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Grant{}, ErrUnauthorized
	}
	// Credentials issued before scopes were introduced are pod credentials.
	if claims.Scope == "" {
		claims.Scope = podCredentialScope
	}
	if claims.Version != credentialVersion || claims.Project == "" ||
		claims.Nonce == "" || claims.ExpiresAt.IsZero() ||
		!c.now().Before(claims.ExpiresAt) ||
		(claims.Scope != podCredentialScope && claims.Scope != operatorCredentialScope) ||
		(claims.Scope == operatorCredentialScope && claims.Project != OperatorProject) ||
		(claims.Scope == podCredentialScope && claims.Project == OperatorProject) {
		return Grant{}, ErrUnauthorized
	}
	return Grant{
		Project:   claims.Project,
		Namespace: claims.Namespace,
		Name:      claims.Name,
		ExpiresAt: claims.ExpiresAt,
		Operator:  claims.Scope == operatorCredentialScope,
	}, nil
}

func (c *Credentials) sign(payload string) []byte {
	mac := hmac.New(sha256.New, c.key)
	_, _ = mac.Write([]byte(payload))
	return mac.Sum(nil)
}

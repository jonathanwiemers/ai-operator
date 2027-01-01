package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/oidcbroker"
)

const (
	// AnnotationOIDCBroker is a hash of non-secret broker connection and
	// tenant settings. It never contains the random pod credential.
	AnnotationOIDCBroker = "ai.wiemers.me/oidc-broker"
	// AnnotationOIDCBrokerError marks a pod whose credential could not be
	// issued. It is always outdated so the next reconcile replaces it.
	AnnotationOIDCBrokerError = "ai.wiemers.me/oidc-broker-error"
	defaultPodCredentialTTL   = 24 * time.Hour
)

// PodBroker is the trusted operator's credential issuer and the non-secret
// broker settings handed to agent containers. A zero value disables all
// injection and leaves existing pod layouts unchanged.
type PodBroker struct {
	Credentials    *oidcbroker.Credentials
	URL            string
	OrganizationID string
	WorkspaceID    string
	// KeyHash is a SHA-256 fingerprint of the signing key, never the key.
	// Changing it marks existing task pods for replacement after rotation.
	KeyHash string
	TTL     time.Duration
	// HTTPClient is used only by the trusted operator for the broker's
	// operator-scoped usage endpoint. Agent pod construction ignores it.
	HTTPClient *http.Client
}

func (b PodBroker) enabled() bool {
	return b.Credentials != nil && b.URL != "" && b.OrganizationID != "" && b.WorkspaceID != ""
}

const (
	vibeUsageTimeout       = 5 * time.Second
	vibeUsageCredentialTTL = 5 * time.Minute
	maxVibeUsageResponse   = 1 << 20
)

// readVibePlanUsage reads the broker's sanitized, operator-only Billing
// endpoint. A nil reading with a nil error means that the plan has no Vibe
// allowance. Errors contain no provider body or credential material.
func (b PodBroker) readVibePlanUsage(ctx context.Context) (*aiv1.EngineUsage, error) {
	if !b.enabled() {
		return nil, nil
	}
	credential, err := b.Credentials.IssueOperator(vibeUsageCredentialTTL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, vibeUsageTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(b.URL, "/")+"/usage", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+credential.Token)
	client := &http.Client{}
	if b.HTTPClient != nil {
		clone := *b.HTTPClient
		client = &clone
	}
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("vibe plan usage broker request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxVibeUsageResponse))
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxVibeUsageResponse))
		return nil, fmt.Errorf("vibe plan usage broker returned %s", resp.Status)
	}
	var remote oidcbroker.Usage
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxVibeUsageResponse)).Decode(&remote); err != nil {
		return nil, fmt.Errorf("vibe plan usage broker returned invalid JSON")
	}
	if remote.ObservedAt.IsZero() {
		return nil, fmt.Errorf("vibe plan usage broker returned no observation time")
	}
	reading := &aiv1.EngineUsage{
		Engine:     aiv1.EngineVibe,
		Status:     remote.Status,
		ObservedAt: metav1.NewTime(remote.ObservedAt),
	}
	for _, window := range remote.Windows {
		if window.Name != "month" && window.Name != "week" {
			continue
		}
		converted := aiv1.UsageWindow{Name: window.Name, Percent: window.Percent}
		if window.ResetsAt != nil {
			reset := metav1.NewTime(*window.ResetsAt)
			converted.ResetsAt = &reset
		}
		reading.Windows = append(reading.Windows, converted)
	}
	if len(reading.Windows) == 0 {
		return nil, fmt.Errorf("vibe plan usage broker returned no usable windows")
	}
	return reading, nil
}

// forAgents preserves the project opt-in boundary: enabling the installation-
// level broker must not change pods for projects that omitted agents.vibe.
func (b PodBroker) forAgents(agents aiv1.AgentsSpec) PodBroker {
	if agents.Vibe == nil {
		return PodBroker{}
	}
	return b
}

// annotation identifies the broker configuration without revealing the
// signed credential or raw key material.
func (b PodBroker) annotation(project string) string {
	if !b.enabled() {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{b.URL, project, b.OrganizationID, b.WorkspaceID, b.KeyHash}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// agentEnv returns the agent-only OIDC helper environment and a pod-private
// VIBE_HOME. It overrides agents.env without leaving duplicate names so a
// project cannot replace the operator-issued credential.
func (b PodBroker) agentEnv(project, namespace, name string) []corev1.EnvVar {
	if !b.enabled() {
		return nil
	}
	ttl := b.TTL
	if ttl <= 0 {
		ttl = defaultPodCredentialTTL
	}
	credential, err := b.Credentials.Issue(project, namespace, name, ttl)
	if err != nil {
		// Issue fails only for an invalid project or the system random source.
		// Returning no credential makes the helper fail visibly rather than
		// silently falling back to interactive Vibe authentication.
		return nil
	}
	return []corev1.EnvVar{
		{Name: "AI_OIDC_BROKER_URL", Value: b.URL},
		{Name: "AI_OIDC_PROJECT", Value: project},
		{Name: "AI_OIDC_POD_CREDENTIAL", Value: credential.Token},
		{Name: "AI_OIDC_ORGANIZATION_ID", Value: b.OrganizationID},
		{Name: "AI_OIDC_WORKSPACE_ID", Value: b.WorkspaceID},
		{Name: "AI_OIDC_HELPER_STATE", Value: WorkspaceMountPath + "/home/.vibe/.ai-operator/oidc-token.sha256"},
		{Name: "VIBE_HOME", Value: WorkspaceMountPath + "/home/.vibe"},
	}
}

// overrideEnv applies overrides without leaving duplicate environment names.
func overrideEnv(base, overrides []corev1.EnvVar) []corev1.EnvVar {
	if len(overrides) == 0 {
		return base
	}
	names := make(map[string]bool, len(overrides))
	for _, env := range overrides {
		names[env.Name] = true
	}
	out := make([]corev1.EnvVar, 0, len(base)+len(overrides))
	for _, env := range base {
		if !names[env.Name] {
			out = append(out, env)
		}
	}
	return append(out, overrides...)
}

func brokerPodOutdated(pod *corev1.Pod, broker PodBroker, project string) bool {
	if pod.Annotations[AnnotationOIDCBrokerError] != "" {
		return true
	}
	annotation := pod.Annotations[AnnotationOIDCBroker]
	if broker.enabled() {
		return annotation != broker.annotation(project)
	}
	return annotation != ""
}

func brokerPodError(pod *corev1.Pod) error {
	if pod.Annotations[AnnotationOIDCBrokerError] != "" {
		return errors.New("OIDC pod credential could not be issued")
	}
	return nil
}

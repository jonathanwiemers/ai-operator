package jobs

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

const (
	callbackTimeout = 10 * time.Second
	// minCallbackKeyLength is the shortest key that signs callbacks.
	minCallbackKeyLength = 32
	// maxCallbackAnswer is how much of an app's answer is read, and thrown
	// away.
	maxCallbackAnswer = 4 << 10
)

// Callbacks tells apps that their jobs ended. Its errors are short and hold
// no answer of the app, no secret and no URL: they go into the job's status.
type Callbacks struct {
	registry Config
	secrets  client.Reader
	http     *http.Client
}

// NewCallbacks returns the sender for the registry's clients. secrets reads
// their callbackSecrets; requests go through a copy of hc with a timeout that
// follows no redirect.
func NewCallbacks(registry Config, secrets client.Reader, hc *http.Client) *Callbacks {
	limited := *hc
	limited.Timeout = callbackTimeout
	// A redirect could lead past the client's callbackHosts: a 3xx is the
	// answer, and it counts as a failure.
	limited.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Callbacks{registry: registry, secrets: secrets, http: &limited}
}

// SignCallback returns the X-Job-Signature of a callback: "sha256=" and the
// HMAC-SHA256 in hex over the X-Job-Timestamp, a dot and the exact body, with
// the client's callback key.
func SignCallback(key []byte, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Check returns the job's client, or why no callback may be sent for the job
// at all. The registry may have changed since the job started, and the job
// may have been made with kubectl.
func (s *Callbacks) Check(job *aiv1.AgentJob) (Client, error) {
	c, ok := s.registry.Client(job.Spec.Client)
	host := urlHost(string(job.Spec.CallbackURL))
	switch {
	case !ok:
		return c, errors.New("the client is not registered")
	case !c.owns(job):
		return c, errors.New("the job is not in the namespace of the client's project")
	case host == "":
		return c, errors.New("callbackURL is not an https URL without user info or fragment")
	case !hostAllowed(c.CallbackHosts, host):
		return c, errors.New("the host of callbackURL is not in the client's callbackHosts")
	}
	return c, nil
}

// Send makes one attempt to deliver the job as GET shows it, signed at now.
// Any 2xx is delivered.
func (s *Callbacks) Send(ctx context.Context, job *aiv1.AgentJob, now time.Time) error {
	c, err := s.Check(job)
	if err != nil {
		return err
	}
	key, err := s.key(ctx, c)
	if err != nil {
		return err
	}
	body, err := json.Marshal(viewOf(job))
	if err != nil {
		return errors.New("the job could not be encoded")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, string(job.Spec.CallbackURL), bytes.NewReader(body))
	if err != nil {
		return errors.New("callbackURL is not valid")
	}
	timestamp := strconv.FormatInt(now.Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Job-Timestamp", timestamp)
	req.Header.Set("X-Job-Signature", SignCallback(key, timestamp, body))
	resp, err := s.http.Do(req)
	if err != nil {
		return errors.New(sendProblem(err))
	}
	defer func() { _ = resp.Body.Close() }()
	// Reading a short answer to its end lets the connection be used again.
	_, _ = io.CopyN(io.Discard, resp.Body, maxCallbackAnswer)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("the app answered with status %d", resp.StatusCode)
	}
	return nil
}

// key reads the key that signs the client's callbacks. It is read for every
// attempt, so a rotated one works at once, and never replaced by the
// client's login.
func (s *Callbacks) key(ctx context.Context, c Client) ([]byte, error) {
	ref := c.CallbackSecret
	if ref == nil {
		return nil, errors.New("the client has no callbackSecret")
	}
	var secret corev1.Secret
	err := s.secrets.Get(ctx, types.NamespacedName{Namespace: ref.Namespace, Name: ref.Name}, &secret)
	if apierrors.IsNotFound(err) {
		return nil, errors.New("the client's callbackSecret does not exist")
	} else if err != nil {
		return nil, errors.New("the client's callbackSecret could not be read")
	}
	key := strings.TrimSpace(string(secret.Data[ref.Key]))
	if len(key) < minCallbackKeyLength {
		return nil, fmt.Errorf("the key in the client's callbackSecret is missing or shorter than %d characters", minCallbackKeyLength)
	}
	return []byte(key), nil
}

// sendProblem names the reason of an error of http.Client. Its own text has
// the URL and may quote what the other side sent.
func sendProblem(err error) string {
	var timeout net.Error
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	switch {
	case errors.As(err, &timeout) && timeout.Timeout():
		return "the app did not answer in time"
	case errors.As(err, &dns):
		return "the host of callbackURL was not found"
	case errors.As(err, &cert):
		return "the certificate of the app is not valid"
	}
	return "the connection to the app failed"
}

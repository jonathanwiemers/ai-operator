package oidcbroker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeBilling struct {
	mu sync.Mutex

	server            *httptest.Server
	status            int
	body              string
	calls             int
	unauthorizedFirst bool

	authorization string
	organization  string
	workspace     string
}

func newFakeBilling(t *testing.T) *fakeBilling {
	t.Helper()
	f := &fakeBilling{status: http.StatusOK}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls++
		f.authorization = r.Header.Get("Authorization")
		f.organization = r.Header.Get("x-external-organization-id")
		f.workspace = r.Header.Get("x-external-workspace-id")
		status, body := f.status, f.body
		if f.calls == 1 && f.unauthorizedFirst {
			status = http.StatusUnauthorized
		}
		f.mu.Unlock()
		if r.URL.Path != "/v1/billing/budget" {
			http.NotFound(w, r)
			return
		}
		if status != http.StatusOK {
			http.Error(w, "billing unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeBilling) set(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.body = status, body
}

func (f *fakeBilling) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func newUsageTestBroker(t *testing.T) (*Broker, *fakeProvider, *fakeBilling, *Credentials) {
	t.Helper()
	provider := newFakeProvider(t)
	billing := newFakeBilling(t)
	billing.set(http.StatusOK, `{
		"vibe_budget": {
			"included": true,
			"usage_percentage": 42.9,
			"reset_at": "2027-02-01T00:00:00Z",
			"windows": [
				{"name":"week","usage_percentage":17.8,"resets_at":"2027-01-04T09:00:00Z"},
				{"name":"other","usage_percentage":99},
				{"name":"week","usage_percentage":"bad"}
			]
		}
	}`)
	cfg := testConfig(provider, t.TempDir())
	cfg.BillingBaseURL = billing.server.URL + "/v1"
	broker, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := NewCredentials(cfg.CredentialKey)
	if err != nil {
		t.Fatal(err)
	}
	return broker, provider, billing, credentials
}

func TestUsageReadsSanitizedMonthAndWeekAndCaches(t *testing.T) {
	broker, provider, billing, _ := newUsageTestBroker(t)
	first, available, err := broker.Usage(context.Background())
	if err != nil || !available {
		t.Fatalf("Usage() = %+v, %v, %v", first, available, err)
	}
	if len(first.Windows) != 2 || first.Windows[0].Name != "month" || first.Windows[0].Percent != 42 ||
		first.Windows[1].Name != "week" || first.Windows[1].Percent != 17 {
		t.Fatalf("windows = %+v", first.Windows)
	}
	if first.Windows[0].ResetsAt == nil || first.Windows[1].ResetsAt == nil || first.ObservedAt.IsZero() {
		t.Fatalf("missing timestamps: %+v", first)
	}
	if billing.authorization != "Bearer "+provider.idToken() || billing.organization != "org-1" || billing.workspace != "workspace-1" {
		t.Fatalf("Billing headers = %q, %q, %q", billing.authorization, billing.organization, billing.workspace)
	}
	second, available, err := broker.Usage(context.Background())
	if err != nil || !available || billing.callCount() != 1 {
		t.Fatalf("cached Usage() = %+v, %v, %v; Billing calls = %d", second, available, err, billing.callCount())
	}
}

func TestUsageHandlerRequiresOperatorCredential(t *testing.T) {
	broker, _, _, credentials := newUsageTestBroker(t)
	handler := NewHandler(broker, credentials)
	pod, err := credentials.Issue("project-a", "agents", "pod-a", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	operator, err := credentials.IssueOperator(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if response := requestWithToken(handler, "/usage", pod.Token); response.Code != http.StatusForbidden {
		t.Fatalf("pod usage status = %d, want 403", response.Code)
	}
	if response := requestWithToken(handler, "/usage", "test-metrics-token"); response.Code != http.StatusUnauthorized {
		t.Fatalf("metrics-token usage status = %d, want 401", response.Code)
	}
	response := requestWithToken(handler, "/usage", operator.Token)
	if response.Code != http.StatusOK {
		t.Fatalf("operator usage status = %d, body = %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if strings.Contains(body, "token") || strings.Contains(body, "refresh") || strings.Contains(body, "authorization") {
		t.Fatalf("usage response contains credential material: %s", body)
	}
	var got Usage
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil || len(got.Windows) != 2 {
		t.Fatalf("usage response = %+v, %v", got, err)
	}
}

func TestUsageReturnsStaleReadingAfterBillingFailure(t *testing.T) {
	broker, provider, billing, _ := newUsageTestBroker(t)
	fresh, _, err := broker.Usage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	provider.clock.Advance(usageCacheDuration + time.Minute)
	billing.set(http.StatusServiceUnavailable, "")
	stale, available, err := broker.Usage(context.Background())
	if err != nil || !available || stale.Status != "stale" || !stale.ObservedAt.Equal(fresh.ObservedAt) {
		t.Fatalf("stale Usage() = %+v, %v, %v", stale, available, err)
	}
	if billing.callCount() != 2 {
		t.Fatalf("Billing calls = %d, want 2", billing.callCount())
	}
	// The failure cooldown serves the same stale reading without another
	// upstream request from the next project poll.
	again, available, err := broker.Usage(context.Background())
	if err != nil || !available || again.Status != "stale" || billing.callCount() != 2 {
		t.Fatalf("cooldown Usage() = %+v, %v, %v; calls = %d", again, available, err, billing.callCount())
	}
	metrics := broker.Metrics()
	if metrics.UsageAttempts != 2 || metrics.UsageSuccesses != 1 || metrics.UsageFailures != 1 {
		t.Fatalf("usage metrics = %+v", metrics)
	}
}

func TestUsageRetriesRejectedIDTokenOnce(t *testing.T) {
	broker, provider, billing, _ := newUsageTestBroker(t)
	billing.mu.Lock()
	billing.unauthorizedFirst = true
	billing.mu.Unlock()
	usage, available, err := broker.Usage(context.Background())
	if err != nil || !available || len(usage.Windows) != 2 || usage.Windows[0].Percent != 42 {
		t.Fatalf("Usage() after rejection = %+v, %v, %v", usage, available, err)
	}
	if provider.callCount() != 2 || billing.callCount() != 2 {
		t.Fatalf("provider/Billing calls = %d/%d, want 2/2", provider.callCount(), billing.callCount())
	}
}

func TestUsageNoAllowance(t *testing.T) {
	broker, _, billing, credentials := newUsageTestBroker(t)
	billing.set(http.StatusOK, `{"vibe_budget":{"included":false,"usage_percentage":0}}`)
	_, available, err := broker.Usage(context.Background())
	if err != nil || available {
		t.Fatalf("Usage() no allowance = available %v, err %v", available, err)
	}
	operator, err := credentials.IssueOperator(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if response := requestWithToken(NewHandler(broker, credentials), "/usage", operator.Token); response.Code != http.StatusNoContent {
		t.Fatalf("no-allowance handler status = %d, want 204", response.Code)
	}
}

func TestBillingTimeAcceptsBillingISOForms(t *testing.T) {
	for _, value := range []string{
		"2027-02-01",
		"2027-01-04T09:00:00",
		"2027-01-04 09:00:00",
		"2027-01-04T09:00:00Z",
	} {
		if billingTime(&value) == nil {
			t.Errorf("billingTime(%q) = nil", value)
		}
	}
	invalid := "not-a-time"
	if billingTime(&invalid) != nil {
		t.Fatal("invalid timestamp was accepted")
	}
}

func TestUsageFailureLogDoesNotContainProviderDetails(t *testing.T) {
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)
	broker := &Broker{}
	broker.recordUsage(fmt.Errorf("provider body contains secret-token"))
	if strings.Contains(output.String(), "secret-token") || !strings.Contains(output.String(), "usage_failed") {
		t.Fatalf("usage log = %q", output.String())
	}
}

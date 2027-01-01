package oidcbroker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strings"
	"time"
)

const (
	defaultBillingBaseURL = "https://api.mistral.ai/v1"
	usageCacheDuration    = 5 * time.Minute
	usageFailureCooldown  = 30 * time.Second
	usageTimeout          = 3 * time.Second
	maxBillingResponse    = 1 << 20
)

var (
	// ErrUsageUnavailable means that no fresh or cached Billing reading is
	// available. It deliberately does not include provider response details.
	ErrUsageUnavailable = errors.New("oidc broker usage unavailable")
	errUsageRejected    = errors.New("oidc broker usage token rejected")
)

// UsageWindow is one sanitized Mistral Billing usage window.
type UsageWindow struct {
	Name     string     `json:"name"`
	Percent  int32      `json:"percent"`
	ResetsAt *time.Time `json:"resetsAt,omitempty"`
}

// Usage is the token-free Billing reading returned to the trusted operator.
// Status is empty for a fresh reading and "stale" when an older reading is
// being served after a failed refresh.
type Usage struct {
	ObservedAt time.Time     `json:"observedAt"`
	Status     string        `json:"status,omitempty"`
	Windows    []UsageWindow `json:"windows"`
}

type usageResult struct {
	usage     Usage
	available bool
}

type usageCacheEntry struct {
	result usageResult
}

type billingResponse struct {
	VibeBudget *billingBudget `json:"vibe_budget"`
}

type billingBudget struct {
	UsagePercentage *float64        `json:"usage_percentage"`
	Included        *bool           `json:"included"`
	InitialBudget   *float64        `json:"initial_budget"`
	ResetAt         *string         `json:"reset_at"`
	Windows         json.RawMessage `json:"windows"`
}

type billingWindow struct {
	Name            string   `json:"name"`
	UsagePercentage *float64 `json:"usage_percentage"`
	ResetsAt        *string  `json:"resets_at"`
}

// Usage returns the current sanitized Mistral Billing reading. The boolean is
// false when the plan has no Vibe allowance. A failed refresh can return the
// last successful reading with Status set to "stale"; if there is no such
// reading, it returns ErrUsageUnavailable.
func (b *Broker) Usage(ctx context.Context) (Usage, bool, error) {
	if result, ok := b.cachedUsage(); ok {
		return cloneUsage(result.usage), result.available, nil
	}
	if b.usageCoolingDown() {
		return Usage{}, false, ErrUsageUnavailable
	}
	value, err, _ := b.usageGroup.Do("billing", func() (any, error) {
		return b.loadUsage(ctx)
	})
	if err != nil {
		return Usage{}, false, ErrUsageUnavailable
	}
	result, ok := value.(usageResult)
	if !ok {
		return Usage{}, false, ErrUsageUnavailable
	}
	return cloneUsage(result.usage), result.available, nil
}

func (b *Broker) cachedUsage() (usageResult, bool) {
	b.usageMu.Lock()
	defer b.usageMu.Unlock()
	if b.usageCache == nil {
		return usageResult{}, false
	}
	now := b.now()
	if now.Before(b.usageFreshUntil) {
		return b.usageCache.result, true
	}
	if now.Before(b.usageRetryAfter) {
		result := b.usageCache.result
		if result.available {
			result.usage.Status = "stale"
		}
		return result, true
	}
	return usageResult{}, false
}

func (b *Broker) usageCoolingDown() bool {
	b.usageMu.Lock()
	defer b.usageMu.Unlock()
	return b.usageCache == nil && b.now().Before(b.usageRetryAfter)
}

func (b *Broker) loadUsage(ctx context.Context) (usageResult, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), usageTimeout)
	defer cancel()
	result, err := b.readUsage(ctx)
	if err == nil {
		b.usageMu.Lock()
		b.usageCache = &usageCacheEntry{result: result}
		b.usageFreshUntil = b.now().Add(usageCacheDuration)
		b.usageRetryAfter = time.Time{}
		b.usageMu.Unlock()
		b.recordUsage(nil)
		return result, nil
	}
	b.recordUsage(err)
	b.usageMu.Lock()
	b.usageRetryAfter = b.now().Add(usageFailureCooldown)
	cached := b.usageCache
	b.usageMu.Unlock()
	if cached != nil {
		stale := cached.result
		if stale.available {
			stale.usage.Status = "stale"
		}
		return stale, nil
	}
	return usageResult{}, err
}

func (b *Broker) readUsage(ctx context.Context) (usageResult, error) {
	tok, err := b.Token(ctx)
	if err != nil {
		return usageResult{}, err
	}
	result, status, err := b.readBilling(ctx, tok)
	if err == nil && status == http.StatusUnauthorized {
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(tok.Token)))
		replacement, rejectErr := b.RejectTokenHash(ctx, digest)
		if rejectErr != nil {
			return usageResult{}, rejectErr
		}
		result, status, err = b.readBilling(ctx, replacement)
	}
	if err != nil {
		return usageResult{}, err
	}
	if status == http.StatusUnauthorized {
		return usageResult{}, errUsageRejected
	}
	if status != http.StatusOK {
		return usageResult{}, ErrUsageUnavailable
	}
	return result, nil
}

// readBilling performs one Billing request. HTTP statuses are returned
// separately so a 401 can use the broker's normal token-rejection path.
func (b *Broker) readBilling(ctx context.Context, tok Token) (usageResult, int, error) {
	if tok.Token == "" || tok.OrganizationID == "" || tok.WorkspaceID == "" || b.http == nil {
		return usageResult{}, 0, ErrUsageUnavailable
	}
	endpoint := strings.TrimRight(b.cfg.BillingBaseURL, "/") + "/billing/budget"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return usageResult{}, 0, ErrUsageUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+tok.Token)
	req.Header.Set("x-external-organization-id", tok.OrganizationID)
	req.Header.Set("x-external-workspace-id", tok.WorkspaceID)
	// Billing credentials must never be forwarded to a redirect target.
	client := *b.http
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(req)
	if err != nil {
		return usageResult{}, 0, ErrUsageUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBillingResponse))
		return usageResult{}, resp.StatusCode, nil
	}
	var payload billingResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBillingResponse)).Decode(&payload); err != nil {
		return usageResult{}, resp.StatusCode, ErrUsageUnavailable
	}
	result, err := b.usageFromBilling(payload)
	return result, resp.StatusCode, err
}

func (b *Broker) usageFromBilling(payload billingResponse) (usageResult, error) {
	budget := payload.VibeBudget
	if budget == nil || !billingHasAllowance(budget) {
		return usageResult{available: false}, nil
	}
	if budget.UsagePercentage == nil {
		return usageResult{}, ErrUsageUnavailable
	}
	windows := []UsageWindow{{
		Name:     "month",
		Percent:  billingPercent(*budget.UsagePercentage),
		ResetsAt: billingTime(budget.ResetAt),
	}}
	// Vibe skips a malformed individual window and keeps the monthly value.
	// Do the same for the optional weekly window.
	var rawWindows []json.RawMessage
	if len(budget.Windows) > 0 && string(budget.Windows) != "null" {
		if err := json.Unmarshal(budget.Windows, &rawWindows); err != nil {
			rawWindows = nil
		}
	}
	for _, raw := range rawWindows {
		var window billingWindow
		if json.Unmarshal(raw, &window) != nil || window.Name != "week" || window.UsagePercentage == nil {
			continue
		}
		windows = append(windows, UsageWindow{
			Name:     "week",
			Percent:  billingPercent(*window.UsagePercentage),
			ResetsAt: billingTime(window.ResetsAt),
		})
	}
	return usageResult{
		usage: Usage{
			ObservedAt: b.now().UTC(),
			Windows:    windows,
		},
		available: true,
	}, nil
}

func billingHasAllowance(budget *billingBudget) bool {
	if budget.Included != nil {
		return *budget.Included
	}
	return budget.InitialBudget != nil && *budget.InitialBudget > 0
}

func billingPercent(value float64) int32 {
	if math.IsNaN(value) || value <= 0 {
		return 0
	}
	if value >= math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(math.Floor(value))
}

func billingTime(value *string) *time.Time {
	if value == nil || *value == "" {
		return nil
	}
	// Billing has used RFC3339 and ISO dates/naive timestamps. Vibe treats a
	// naive weekly timestamp as UTC; time.Parse does the same for these
	// layouts, while invalid values remain absent just as in Vibe's UI.
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05Z07:00",
	} {
		if parsed, err := time.Parse(layout, *value); err == nil {
			return &parsed
		}
	}
	return nil
}

func cloneUsage(usage Usage) Usage {
	usage.Windows = append([]UsageWindow(nil), usage.Windows...)
	for i := range usage.Windows {
		if usage.Windows[i].ResetsAt != nil {
			at := *usage.Windows[i].ResetsAt
			usage.Windows[i].ResetsAt = &at
		}
	}
	return usage
}

func (b *Broker) recordUsage(err error) {
	b.statsMu.Lock()
	b.usageAttempts++
	if err == nil {
		b.usageSuccesses++
		b.statsMu.Unlock()
		return
	}
	b.usageFailures++
	b.statsMu.Unlock()
	category := "usage_failed"
	if errors.Is(err, errUsageRejected) {
		category = "usage_rejected"
	}
	// Only a stable category is logged; provider bodies and credentials are
	// deliberately excluded.
	log.Printf("oidc broker usage failed: %s", category)
}

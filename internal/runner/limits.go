package runner

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// UsageLimitError means an engine refused work because of a usage or rate
// limit (subscription window, API rate limit, overload). The run is deferred
// instead of failed.
type UsageLimitError struct {
	Engine aiv1.Engine
	// ResetAt is when the engine said the limit resets; zero if unknown.
	ResetAt time.Time
	Message string
	// Soft marks a usage window over agents.fallbackAtPercent: it only
	// routes to a fallback, it is never recorded or deferred.
	Soft bool
	// Credit marks an empty API credit ("credit balance is too low").
	Credit bool
	// Model is the limited role's model. FallbackEngine and FallbackModel
	// name its fallback when that is limited as well, until FallbackUntil:
	// then no agent of the role has usage left.
	Model          string
	FallbackEngine aiv1.Engine
	FallbackModel  string
	FallbackUntil  time.Time
}

func (e *UsageLimitError) Error() string {
	if e.ResetAt.IsZero() {
		return fmt.Sprintf("%s usage limit: %s", e.Engine, e.Message)
	}
	return fmt.Sprintf("%s usage limit until %s: %s", e.Engine, e.ResetAt.UTC().Format(time.RFC3339), e.Message)
}

// AsUsageLimit unwraps a UsageLimitError.
func AsUsageLimit(err error) (*UsageLimitError, bool) {
	var lim *UsageLimitError
	ok := errors.As(err, &lim)
	return lim, ok
}

// limitPatterns match the messages agent CLIs print when a usage or rate
// limit is hit, e.g. "Claude AI usage limit reached|1760000000",
// "5-hour limit reached", "rate_limit_error", "429 Too Many Requests",
// "overloaded_error", "You've hit your usage limit", "You've hit your
// session limit · resets 3pm", "You've hit your 5-hour limit · resets 4pm".
// "Your credit balance is too low to access the Anthropic API. Please go to
// Plans & Billing to upgrade or purchase credits." and Claude Code's "Credit
// balance too low · Add funds: https://console.anthropic.com/settings/billing".
// Bare status codes are deliberately not matched: API limit errors carry
// rate_limit_error / overloaded_error anyway, and a stray "429" elsewhere
// must not turn a real failure into an endless deferral.
var limitPatterns = regexp.MustCompile(`(?i)(usage limit|limit reached|hit your (?:[\w-]+ )?limit|rate[ _-]?limit|too many requests|overloaded|quota exceeded|exceeded your .*quota|credit balance (?:is )?too low)`)

// creditPattern marks a limit that is an empty API credit.
var creditPattern = regexp.MustCompile(`(?i)credit balance (?:is )?too low`)

// MaxDeferrals bounds how often one run request is deferred before it is
// reported as failed, in case an error is mistaken for a usage limit.
const MaxDeferrals = 20

// ownReset matches the reset of a UsageLimitError's own message, which
// crosses the agent server as text: "<engine> usage limit until <RFC3339>:".
var ownReset = regexp.MustCompile(`usage limit until (\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ):`)

// resetEpoch matches the reset time Claude Code appends as "|<unix seconds>".
var resetEpoch = regexp.MustCompile(`\|(\d{10})\b`)

// resetDate matches the reset date cursor-agent names in its US format,
// e.g. "Your usage limits will reset when your monthly cycle ends on
// 10/13/2026".
var resetDate = regexp.MustCompile(`(?i)reset[^\n]{0,80}?\b(\d{1,2})/(\d{1,2})/(\d{4})\b`)

// classifyLimit turns an engine error into a UsageLimitError if its message
// looks like a usage or rate limit. Only failed invocations are classified,
// so a model that merely talks about rate limits in a successful answer is
// not mistaken for one.
func classifyLimit(engine aiv1.Engine, err error, res *Result) error {
	if err == nil {
		return nil
	}
	if _, ok := AsUsageLimit(err); ok {
		return err
	}
	text := err.Error()
	if res != nil && res.Text != "" {
		text += "\n" + res.Text
	}
	match := limitPatterns.FindString(text)
	if match == "" {
		return err
	}
	lim := &UsageLimitError{Engine: engine, Message: strings.TrimSpace(tail(text, 300)), Credit: creditPattern.MatchString(text)}
	if m := ownReset.FindStringSubmatch(text); m != nil {
		lim.ResetAt, _ = time.Parse(time.RFC3339, m[1])
	} else if m := resetEpoch.FindStringSubmatch(text); m != nil {
		if sec, perr := strconv.ParseInt(m[1], 10, 64); perr == nil {
			lim.ResetAt = time.Unix(sec, 0)
		}
	} else if m := resetDate.FindStringSubmatch(text); m != nil {
		// No time of day: the start of that day (UTC). A date that is not
		// ahead backs off as without one (deferRun).
		month, _ := strconv.Atoi(m[1])
		day, _ := strconv.Atoi(m[2])
		year, _ := strconv.Atoi(m[3])
		lim.ResetAt = time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	} else if res != nil && res.Usage != nil {
		// Newer Claude Code messages carry no reset time ("5-hour limit
		// reached ∙ resets 3pm"); the call's usage reading does.
		lim.ResetAt = usageReset(res.Usage)
	}
	return lim
}

// usageReset is when a limited engine is free again by its usage reading:
// the latest reset of its full windows, else the fullest window's.
func usageReset(u *aiv1.EngineUsage) time.Time {
	var full, fullest time.Time
	top := int32(-1)
	for _, w := range u.Windows {
		if w.ResetsAt == nil {
			continue
		}
		if w.Percent >= 100 && w.ResetsAt.After(full) {
			full = w.ResetsAt.Time
		}
		if w.Percent > top {
			top, fullest = w.Percent, w.ResetsAt.Time
		}
	}
	if !full.IsZero() {
		return full
	}
	return fullest
}

// transientPatterns match failures of an engine's service that may be gone
// a minute later, e.g. cursor-agent's "RetriableError: [unavailable] Error",
// a reset connection or a gateway error. Like limitPatterns, no bare status
// codes.
var transientPatterns = regexp.MustCompile(`(?i)(RetriableError|\[unavailable\]|ECONNRESET|connection reset|502 Bad Gateway|503 Service Unavailable|504 Gateway)`)

// reviewRetryBackoff is the pause before each retry of a reviewer that
// failed transiently; the last one repeats.
var reviewRetryBackoff = []time.Duration{30 * time.Second, 2 * time.Minute}

// isTransient reports whether a failed call is worth trying again soon.
// Usage limits are not: they are deferred until they reset.
func isTransient(err error) bool {
	if err == nil {
		return false
	}
	if _, ok := AsUsageLimit(err); ok {
		return false
	}
	return transientPatterns.MatchString(err.Error())
}

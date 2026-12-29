package v1alpha1

import (
	"fmt"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// InTool reports whether a tool call runs.
func (a *RunActivity) InTool() bool { return a != nil && a.Since != nil }

// SameCall reports whether a and b show the same running tool call.
func (a *RunActivity) SameCall(b *RunActivity) bool {
	return a.InTool() && b.InTool() && a.Since.Equal(b.Since) && a.Tool == b.Tool && a.Input == b.Input
}

// OverdueAt is when the running tool call becomes overdue: OverdueGrace after
// its own limit, but never before it ran for OverdueAfter. ok is false
// without a running tool call.
func (a *RunActivity) OverdueAt() (at time.Time, ok bool) {
	if !a.InTool() {
		return time.Time{}, false
	}
	after := OverdueAfter
	if a.TimeoutSeconds > 0 {
		// Capped: the number is the agent's and must not overflow.
		after = max(after, time.Duration(min(a.TimeoutSeconds, int64(maxToolTimeout/time.Second)))*time.Second+OverdueGrace)
	}
	return a.Since.Add(after), true
}

// Text says how long the running tool call takes at now, without naming the
// command: "one command for 16m (limit 10m)". This is what may go to GitLab
// and into the texts of pauses, holds and problems: a command is agent text
// that can hold a mention or a quick action, and not everyone may see it.
func (a *RunActivity) Text(now time.Time) string {
	if !a.InTool() {
		return ""
	}
	s := "one command for " + strings.TrimSuffix(now.Sub(a.Since.Time).Round(time.Minute).String(), "0s")
	if a.TimeoutSeconds > 0 {
		limit := (time.Duration(min(a.TimeoutSeconds, int64(maxToolTimeout/time.Second))) * time.Second).String()
		if a.TimeoutSeconds%60 == 0 {
			limit = strings.TrimSuffix(limit, "0s")
		}
		s += fmt.Sprintf(" (limit %s)", limit)
	}
	return s
}

// overdueSep ends Text in the message of an Overdue condition.
const overdueSep = ": "

// OverdueMessage is the message of condition Stalled for an overdue tool call:
// Text, then the command.
func (a *RunActivity) OverdueMessage(now time.Time) string {
	return a.Text(now) + overdueSep + strings.TrimSpace(a.Tool+" "+a.Input)
}

// StallText is the message of condition Stalled without the command an
// Overdue one names. Everything outside the cluster uses it.
func StallText(c metav1.Condition) string {
	if c.Reason != StallReasonOverdue {
		return c.Message
	}
	text, _, _ := strings.Cut(c.Message, overdueSep)
	return text
}

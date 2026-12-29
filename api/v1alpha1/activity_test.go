package v1alpha1

import (
	"math"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestOverdueAt(t *testing.T) {
	since := metav1.NewTime(time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC))
	for name, tc := range map[string]struct {
		a    *RunActivity
		want time.Duration // 0: never
	}{
		"not known":           {nil, 0},
		"the model thinks":    {&RunActivity{SampledAt: &since, ProgressAt: &since}, 0},
		"no limit":            {&RunActivity{Tool: "Bash", Since: &since}, 15 * time.Minute},
		"limit of 2 minutes":  {&RunActivity{Tool: "Bash", Since: &since, TimeoutSeconds: 120}, 15 * time.Minute},
		"limit of 10 minutes": {&RunActivity{Tool: "Bash", Since: &since, TimeoutSeconds: 600}, 15 * time.Minute},
		"limit of 20 minutes": {&RunActivity{Tool: "Bash", Since: &since, TimeoutSeconds: 1200}, 25 * time.Minute},
		"absurd limit":        {&RunActivity{Tool: "Bash", Since: &since, TimeoutSeconds: math.MaxInt64}, 24*time.Hour + 5*time.Minute},
	} {
		at, ok := tc.a.OverdueAt()
		if ok != (tc.want > 0) || ok && at.Sub(since.Time) != tc.want {
			t.Errorf("%s: overdue at %v (%v), want %v after the start", name, at, ok, tc.want)
		}
	}
}

func TestStallTextLeavesOutTheCommand(t *testing.T) {
	since := metav1.NewTime(time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC))
	for _, tc := range []struct {
		age, limit int64
		want       string
	}{
		{16 * 60, 600, "one command for 16m (limit 10m)"},
		{65*60 + 10, 0, "one command for 1h5m"},
		{20 * 60, 90, "one command for 20m (limit 1m30s)"},
		{90 * 60, 3600, "one command for 1h30m (limit 1h0m)"},
	} {
		a := &RunActivity{Tool: "Bash", Input: "echo a: b @all", Since: &since, TimeoutSeconds: tc.limit}
		msg := a.OverdueMessage(since.Add(time.Duration(tc.age) * time.Second))
		if msg != tc.want+": Bash echo a: b @all" {
			t.Errorf("message %q", msg)
		}
		if got := StallText(metav1.Condition{Reason: StallReasonOverdue, Message: msg}); got != tc.want {
			t.Errorf("without the command: %q, want %q", got, tc.want)
		}
	}
	if got := StallText(metav1.Condition{Reason: StallReasonPodPending, Message: "a: b"}); got != "a: b" {
		t.Errorf("other reasons stay: %q", got)
	}
}

func TestSameCall(t *testing.T) {
	since, later := metav1.NewTime(time.Unix(100, 0)), metav1.NewTime(time.Unix(200, 0))
	a := &RunActivity{Tool: "Bash", Input: "make", Since: &since}
	if !a.SameCall(&RunActivity{Tool: "Bash", Input: "make", Since: &since, SampledAt: &later}) {
		t.Error("a later sample of the call is the same call")
	}
	for name, b := range map[string]*RunActivity{
		"not known": nil, "thinking": {SampledAt: &since},
		"later start":     {Tool: "Bash", Input: "make", Since: &later},
		"another command": {Tool: "Bash", Input: "ls", Since: &since},
	} {
		if a.SameCall(b) || b.SameCall(a) {
			t.Errorf("%s: must be another call", name)
		}
	}
	if think := (&RunActivity{SampledAt: &since}); think.SameCall(think) {
		t.Error("thinking is no tool call")
	}
}

// Only the operator's own start of the text says that an event is about an
// overdue command.
func TestOverdueEvent(t *testing.T) {
	text := StalledRunText(7, StallReasonOverdue) + "one command for 16m"
	if text != "#7's run is stalled (Overdue): one command for 16m" {
		t.Fatalf("text %q", text)
	}
	for _, tc := range []struct {
		e    PilotEvent
		want bool
	}{
		{PilotEvent{Key: "run-stalled/7/100", IssueIID: 7, Text: text}, true},
		{PilotEvent{Key: "run-stalled/7/100/2~1", IssueIID: 7, Text: text}, true},
		{PilotEvent{Key: "run-stalled/7/100", IssueIID: 7, Text: StalledRunText(7, StallReasonSilent) + text}, false},
		{PilotEvent{Key: "stuck/7/sha", IssueIID: 7, Text: text}, false},
	} {
		if got := OverdueEvent(tc.e); got != tc.want {
			t.Errorf("%s %q: %v", tc.e.Key, tc.e.Text, got)
		}
	}
}

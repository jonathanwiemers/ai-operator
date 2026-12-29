package jobs

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

func recordedJob() *aiv1.AgentJob {
	at := metav1.NewTime(time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC))
	end := metav1.NewTime(at.Add(time.Minute))
	return &aiv1.AgentJob{
		ObjectMeta: metav1.ObjectMeta{Name: "art-1", Namespace: "agents", UID: "u1", CreationTimestamp: at},
		Spec: aiv1.AgentJobSpec{ProjectRef: "art", Client: "art", Prompt: "SECRET PROMPT", Model: "sonnet", TimeoutSeconds: 600,
			MaxCostUSD: "0.75", Title: "Postcard", Link: "https://art.example.com/7", WebSearch: true,
			CallbackURL: "https://art.example.com/SECRET-callback",
			MCP: aiv1.JobMCPServer{Name: "art", URL: "https://Art.example.com:8443/SECRET-mcp", TokenSecretRef: corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "SECRET-ref"}, Key: "token"}}},
		Status: aiv1.AgentJobStatus{Phase: aiv1.JobPhaseSucceeded, Message: "done", Engine: aiv1.EngineClaude, StartedAt: &at, FinishedAt: &end, CostUSD: "0.0883"},
	}
}

func TestRecordOf(t *testing.T) {
	job := recordedJob()
	got := RecordOf(job)
	cost, start := 0.0883, job.Status.StartedAt.Time
	want := store.Job{UID: "u1", Namespace: "agents", Project: "art", Client: "art", Name: "art-1", Title: "Postcard", Link: "https://art.example.com/7",
		Phase: "Succeeded", Message: "done", Engine: "claude", Model: "sonnet", WebSearch: true, MCPHost: "art.example.com:8443",
		CostUSD: &cost, MaxCostUSD: 0.75, TimeoutSeconds: 600, CreatedAt: start, StartedAt: &start, FinishedAt: start.Add(time.Minute),
		Callback: store.JobCallbackPending}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), "SECRET") {
		t.Errorf("the record has the prompt, a full URL or the Secret: %s", b)
	}

	// Neither an unknown cost nor a missing start is a zero.
	job.Status = aiv1.AgentJobStatus{}
	if got := RecordOf(job); got.Phase != "Pending" || got.CostUSD != nil || got.StartedAt != nil || !got.FinishedAt.IsZero() || got.Callback != "" {
		t.Errorf("a new job: %+v", got)
	}
}

func TestRecordCallback(t *testing.T) {
	at := metav1.Now()
	for name, tc := range map[string]struct {
		cb    *aiv1.JobCallbackStatus
		state store.JobCallback
		msg   string
	}{
		"not tried":  {nil, store.JobCallbackPending, ""},
		"retrying":   {&aiv1.JobCallbackStatus{Attempts: 4, Error: "503"}, store.JobCallbackPending, "503"},
		"given up":   {&aiv1.JobCallbackStatus{Attempts: 5, Error: "503"}, store.JobCallbackFailed, "503"},
		"not sent":   {&aiv1.JobCallbackStatus{Error: CallbackNotSent + "no key"}, store.JobCallbackFailed, CallbackNotSent + "no key"},
		"last tried": {&aiv1.JobCallbackStatus{Attempts: 5, DeliveredAt: &at}, store.JobCallbackDelivered, ""},
	} {
		job := recordedJob()
		job.Status.Callback = tc.cb
		if got := RecordOf(job); got.Callback != tc.state || got.CallbackError != tc.msg {
			t.Errorf("%s: %q %q, want %q %q", name, got.Callback, got.CallbackError, tc.state, tc.msg)
		}
	}
	job := recordedJob()
	job.Spec.CallbackURL = ""
	if got := RecordOf(job); got.Callback != "" {
		t.Errorf("without a callback URL: %q", got.Callback)
	}
}

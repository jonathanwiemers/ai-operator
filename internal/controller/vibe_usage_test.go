package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestReadVibePlanUsageUsesOperatorCredentialAndSanitizesWindows(t *testing.T) {
	broker, credentials := testPodBroker(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/usage" {
			http.NotFound(w, r)
			return
		}
		grant, err := credentials.Authenticate(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil || !grant.Operator {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"observedAt":"2027-01-01T12:00:00Z",
			"windows":[
				{"name":"month","percent":42,"resetsAt":"2027-02-01T00:00:00Z"},
				{"name":"week","percent":17,"resetsAt":"2027-01-04T09:00:00Z"},
				{"name":"ignored","percent":99}
			]
		}`))
	}))
	defer server.Close()
	broker.URL = server.URL
	broker.HTTPClient = server.Client()
	reading, err := broker.readVibePlanUsage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if reading == nil || reading.Engine != aiv1.EngineVibe || len(reading.Windows) != 2 ||
		reading.Windows[0].Name != "month" || reading.Windows[1].Name != "week" {
		t.Fatalf("reading = %+v", reading)
	}
}

func TestReadVibePlanUsageNoAllowanceAndFailure(t *testing.T) {
	broker, _ := testPodBroker(t)
	var status atomic.Int32
	status.Store(http.StatusNoContent)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch status.Load() {
		case http.StatusNoContent:
			w.WriteHeader(http.StatusNoContent)
		case http.StatusBadGateway:
			http.Error(w, "secret provider body", http.StatusBadGateway)
		default:
			http.Error(w, "unexpected", http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	broker.URL = server.URL
	broker.HTTPClient = server.Client()
	reading, err := broker.readVibePlanUsage(context.Background())
	if err != nil || reading != nil {
		t.Fatalf("204 reading = %+v, %v", reading, err)
	}

	status.Store(http.StatusBadGateway)
	_, err = broker.readVibePlanUsage(context.Background())
	if err == nil || strings.Contains(err.Error(), "secret provider body") {
		t.Fatalf("failure error = %v", err)
	}
}

func TestReportVibePlanUsageIsDisplayOnlyAndMarksStale(t *testing.T) {
	broker, _ := testPodBroker(t)
	var status atomic.Int32
	status.Store(http.StatusServiceUnavailable)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status.Load() != http.StatusOK {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"observedAt":"2027-01-01T12:00:00Z","windows":[{"name":"month","percent":43},{"name":"week","percent":18}]}`))
	}))
	defer server.Close()
	broker.URL = server.URL
	broker.HTTPClient = server.Client()
	project := testProject()
	project.Spec.Agents.Vibe = &aiv1.VibeSpec{}
	project.Status.EngineUsage = []aiv1.EngineUsage{{
		Engine: aiv1.EngineClaude, ObservedAt: metav1.NewTime(time.Now()),
		Windows: []aiv1.UsageWindow{{Name: "five_hour", Percent: 12}},
	}}
	project.Status.VibePlanUsage = &aiv1.EngineUsage{
		Engine: aiv1.EngineVibe, ObservedAt: metav1.NewTime(time.Now().Add(-time.Hour)),
		Windows: []aiv1.UsageWindow{{Name: "month", Percent: 42}},
	}
	beforeEngineUsage := project.Status.EngineUsage
	reconciler := &AgentProjectReconciler{Broker: broker}
	reconciler.reportVibePlanUsage(context.Background(), project, project.Spec)
	if project.Status.VibePlanUsage == nil || project.Status.VibePlanUsage.Status != "stale" {
		t.Fatalf("stale reading = %+v", project.Status.VibePlanUsage)
	}
	if len(project.Status.EngineUsage) != 1 || project.Status.EngineUsage[0].Engine != beforeEngineUsage[0].Engine ||
		project.Status.EngineUsage[0].Windows[0].Percent != 12 {
		t.Fatalf("engine usage changed: %+v", project.Status.EngineUsage)
	}
	if _, ok := project.Status.FullestWindow(aiv1.EngineVibe, time.Now()); ok {
		t.Fatal("display-only Vibe plan usage became a runner usage window")
	}

	status.Store(http.StatusOK)
	reconciler.reportVibePlanUsage(context.Background(), project, project.Spec)
	if project.Status.VibePlanUsage == nil || project.Status.VibePlanUsage.Status != "" || project.Status.VibePlanUsage.Windows[0].Percent != 43 {
		t.Fatalf("fresh reading = %+v", project.Status.VibePlanUsage)
	}
	project.Spec.Agents.Vibe = nil
	reconciler.reportVibePlanUsage(context.Background(), project, project.Spec)
	if project.Status.VibePlanUsage != nil {
		t.Fatalf("opt-out retained reading: %+v", project.Status.VibePlanUsage)
	}
}

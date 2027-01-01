package ui

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestDisplayEngineUsageAddsVibePlanOnlyForOptedInProjects(t *testing.T) {
	now := metav1.NewTime(time.Now())
	project := &aiv1.AgentProject{}
	project.Status.EngineUsage = []aiv1.EngineUsage{{
		Engine: aiv1.EngineClaude, ObservedAt: now,
		Windows: []aiv1.UsageWindow{{Name: "five_hour", Percent: 12}},
	}}
	project.Status.VibePlanUsage = &aiv1.EngineUsage{
		Engine: aiv1.EngineVibe, ObservedAt: now,
		Windows: []aiv1.UsageWindow{{Name: "month", Percent: 42}, {Name: "week", Percent: 17}},
	}
	if got := displayEngineUsage(project); len(got) != 1 {
		t.Fatalf("non-Vibe project usage = %+v, want only the existing reading", got)
	}
	project.Spec.Agents.Vibe = &aiv1.VibeSpec{}
	got := displayEngineUsage(project)
	if len(got) != 2 {
		t.Fatalf("Vibe project usage = %+v, want Claude and Vibe readings", got)
	}
	if len(project.Status.EngineUsage) != 1 || project.Status.EngineUsage[0].Engine != aiv1.EngineClaude {
		t.Fatalf("display merge changed status.engineUsage: %+v", project.Status.EngineUsage)
	}
}

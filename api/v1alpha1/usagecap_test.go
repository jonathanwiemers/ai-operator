package v1alpha1

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

func TestEffectiveMaxUsagePercent(t *testing.T) {
	if got := (AgentsSpec{MaxUsagePercent: ptr.To[int32](90)}).EffectiveMaxUsagePercent(70); got != 90 {
		t.Errorf("override = %d, want 90", got)
	}
	if got := (AgentsSpec{}).EffectiveMaxUsagePercent(70); got != 70 {
		t.Errorf("install = %d, want 70", got)
	}
	if got := (AgentsSpec{}).EffectiveMaxUsagePercent(0); got != DefaultMaxUsagePercent {
		t.Errorf("default = %d, want %d", got, DefaultMaxUsagePercent)
	}
}

func TestComputeUsageCap(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	at := func(h int) *metav1.Time { return new(metav1.NewTime(now.Add(time.Duration(h) * time.Hour))) }
	win := func(name string, pct int32, resets *metav1.Time) UsageWindow {
		return UsageWindow{Name: name, Percent: pct, ResetsAt: resets}
	}
	usage := func(e Engine, w ...UsageWindow) []EngineUsage { return []EngineUsage{{Engine: e, Windows: w}} }
	for _, tc := range []struct {
		name       string
		usage      []EngineUsage
		cap        int32
		wantWindow string
		wantUntil  *metav1.Time
	}{
		{"five_hour over", usage(EngineClaude, win("five_hour", 83, at(2))), 80, "five_hour", at(2)},
		{"latest reset wins", usage(EngineClaude, win("five_hour", 85, at(2)), win("seven_day", 81, at(48))), 80, "seven_day", at(48)},
		{"below cap ignored", usage(EngineClaude, win("five_hour", 85, at(2)), win("seven_day", 50, at(48))), 80, "five_hour", at(2)},
		{"reset passed", usage(EngineClaude, win("five_hour", 95, at(-1))), 80, "", nil},
		{"no reset", usage(EngineClaude, win("five_hour", 95, nil)), 80, "", nil},
		{"cap 90 at 85", usage(EngineClaude, win("five_hour", 85, at(2))), 90, "", nil},
		{"cap 100 at 100", usage(EngineClaude, win("five_hour", 100, at(2))), 100, "", nil},
		{"cursor", usage(EngineCursor, win("five_hour", 99, at(2))), 80, "", nil},
		{"claude-api", usage(EngineClaudeAPI, win("five_hour", 99, at(2))), 80, "", nil},
		{"per-model weekly", usage(EngineClaude, win("five_hour", 10, at(2)), win("seven_day_opus", 90, at(30))), 80, "seven_day_opus", at(30)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputeUsageCap(tc.usage, tc.cap, now)
			if tc.wantUntil == nil {
				if got != nil {
					t.Fatalf("got %+v, want nil", got)
				}
				return
			}
			if got == nil || got.Window != tc.wantWindow || !got.Until.Equal(tc.wantUntil) ||
				got.CapPercent != tc.cap || got.Engine != EngineClaude {
				t.Fatalf("got %+v, want window %s until %v cap %d", got, tc.wantWindow, tc.wantUntil, tc.cap)
			}
		})
	}
}

func TestUsageCapHold(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	st := AgentProjectStatus{UsageCap: &UsageCap{Window: "five_hour", Until: metav1.NewTime(now.Add(time.Hour))}}
	if c, ok := st.UsageCapHold(now); !ok || c.Window != "five_hour" {
		t.Errorf("before until = %+v, %v, want a hold", c, ok)
	}
	if _, ok := st.UsageCapHold(now.Add(time.Hour)); ok {
		t.Error("at until holds, want no hold")
	}
	if _, ok := (AgentProjectStatus{}).UsageCapHold(now); ok {
		t.Error("no usageCap holds")
	}
}

func TestUsageCapHolds(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	held := AgentProjectStatus{UsageCap: &UsageCap{Window: "five_hour", Until: metav1.NewTime(now.Add(time.Hour))}}
	task := func(typ TaskType, mut func(*AgentTask)) *AgentTask {
		t := &AgentTask{Spec: AgentTaskSpec{Type: typ, RunRequest: 3}}
		t.Status.Run.ObservedRunRequest = 2
		t.Status.Run.ActiveRunRequest = 2
		if mut != nil {
			mut(t)
		}
		return t
	}
	for _, tc := range []struct {
		name   string
		task   *AgentTask
		status AgentProjectStatus
		want   bool
	}{
		{"spec", task(TaskTypeSpec, nil), held, true},
		{"implement", task(TaskTypeImplement, nil), held, true},
		{"dependencies", task(TaskTypeDependencies, nil), held, true},
		{"lessons", task(TaskTypeLessons, nil), held, true},
		{"queue", task(TaskTypeQueue, nil), held, false},
		{"no cap", task(TaskTypeImplement, nil), AgentProjectStatus{}, false},
		{"no pending run", task(TaskTypeImplement, func(t *AgentTask) { t.Spec.RunRequest = 2 }), held, false},
		{"interrupted", task(TaskTypeImplement, func(t *AgentTask) { t.Status.Run.ActiveRunRequest = 3 }), held, false},
		{"pilot message", task(TaskTypeCoordinate, func(t *AgentTask) {
			t.Spec.Source.PilotMessages = []PilotMessage{{Request: 3}}
		}), held, false},
		{"prompt refine", task(TaskTypeCoordinate, func(t *AgentTask) {
			t.Spec.Source.PromptRefines = []PromptRefine{{Request: 3}}
		}), held, false},
		{"follow-up draft", task(TaskTypeCoordinate, func(t *AgentTask) {
			t.Spec.Source.FollowUpDraft = &FollowUpDraftRequest{Request: 3}
		}), held, false},
		{"answered pilot message", task(TaskTypeCoordinate, func(t *AgentTask) {
			t.Spec.Source.PilotMessages = []PilotMessage{{Request: 2}}
		}), held, true},
		{"pilot events only", task(TaskTypeCoordinate, func(t *AgentTask) {
			t.Spec.Source.PilotEvents = []PilotEvent{{Request: 3}}
		}), held, true},
		{"retrospective", task(TaskTypeCoordinate, func(t *AgentTask) { t.Spec.Source.Retrospective = 3 }), held, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, got := UsageCapHolds(tc.task, tc.status, now); got != tc.want {
				t.Errorf("UsageCapHolds = %v, want %v", got, tc.want)
			}
		})
	}
}

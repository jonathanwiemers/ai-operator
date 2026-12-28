package problem

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestDue(t *testing.T) {
	at := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	own := &aiv1.ProblemSummary{What: "Red.", By: aiv1.SummaryByOperator}
	for name, tc := range map[string]struct {
		change func(*aiv1.ProblemStatus)
		after  time.Duration
		want   bool
	}{
		"minute 14, no summary":        {func(e *aiv1.ProblemStatus) { e.Summary = nil }, 14 * time.Minute, false},
		"minute 14, the operator's":    {nil, 15*time.Minute - time.Second, false},
		"minute 15":                    {nil, 15 * time.Minute, true},
		"the pilot's, at once":         {func(e *aiv1.ProblemStatus) { e.Summary = &aiv1.ProblemSummary{By: aiv1.SummaryByPilot} }, 0, true},
		"not handed over":              {func(e *aiv1.ProblemStatus) { e.HandedOverAt = nil }, time.Hour, false},
		"left by an owner":             {func(e *aiv1.ProblemStatus) { e.LeftByOwner = true }, time.Hour, false},
		"no pilot":                     {func(e *aiv1.ProblemStatus) { e.HandedOverFor = aiv1.HandOverPilotUnavailable }, 0, true},
		"the budget":                   {func(e *aiv1.ProblemStatus) { e.Kind = string(aiv1.PauseBudget) }, 0, true},
		"a missing companion":          {func(e *aiv1.ProblemStatus) { e.Kind = string(aiv1.PauseCompanionMissing) }, 0, true},
		"an empty plan":                {func(e *aiv1.ProblemStatus) { e.Kind = string(aiv1.PauseEmptyPlan) }, 0, true},
		"the pilot could not look":     {func(e *aiv1.ProblemStatus) { e.Summary = &aiv1.ProblemSummary{By: own.By, Limits: "It failed."} }, 0, true},
		"told, then the text went":     {func(e *aiv1.ProblemStatus) { e.NoteURL = "https://gitlab.example/note" }, time.Minute, true},
		"an owner's choice of another": {func(e *aiv1.ProblemStatus) { e.HandedOverFor = aiv1.HandOverOwnersChoice }, time.Minute, false},
	} {
		e := aiv1.ProblemStatus{IssueIID: 1, Kind: string(aiv1.PauseCIRed), HandedOverAt: &metav1.Time{Time: at}, HandedOverFor: aiv1.HandOverNoProgress, Summary: own}
		if tc.change != nil {
			tc.change(&e)
		}
		if got := Due(e, at.Add(tc.after)); got != tc.want {
			t.Errorf("%s: due %v, want %v", name, got, tc.want)
		}
	}
}

package problem

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestAboutAndActsOn(t *testing.T) {
	prompt := func(kind aiv1.PromptKind, iid int64, key string) aiv1.Prompt {
		return aiv1.Prompt{Source: aiv1.PromptSource{Kind: kind, IssueIID: iid, Key: key}}
	}
	for name, tc := range map[string]struct {
		iid         int64
		kind        aiv1.PauseKind
		q           aiv1.Prompt
		about, acts bool
	}{
		"assessment":             {7, aiv1.PauseCIRed, prompt(aiv1.PromptAssessment, 7, ""), true, true},
		"assessment, other":      {7, aiv1.PauseCIRed, prompt(aiv1.PromptAssessment, 8, ""), false, false},
		"main red pause":         {0, aiv1.PauseMainRed, prompt(aiv1.PromptMainHealth, 9, "event/main-red/9"), true, true},
		"flaky job of the issue": {7, aiv1.PauseCIRed, prompt(aiv1.PromptMainHealth, 7, "event/flaky/7"), false, true},
		"proposal":               {7, aiv1.PauseCIRed, prompt(aiv1.PromptProposal, 7, "event/x"), true, true},
		"proposal from a chat":   {7, aiv1.PauseCIRed, prompt(aiv1.PromptProposal, 7, "chat/1"), false, true},
		"budget pause":           {0, aiv1.PauseBudget, prompt(aiv1.PromptBudget, 0, ""), false, true},
		"budget, another pause":  {0, aiv1.PauseCycle, prompt(aiv1.PromptBudget, 0, ""), false, false},
		"companion pause":        {0, aiv1.PauseCompanionMissing, prompt(aiv1.PromptCompanionMissing, 0, ""), false, true},
	} {
		e := aiv1.ProblemStatus{IssueIID: tc.iid, Kind: string(tc.kind)}
		if about, acts := About(e, tc.q), ActsOn(e, tc.q); about != tc.about || acts != tc.acts {
			t.Errorf("%s: about %v, acts on it %v, want %v and %v", name, about, acts, tc.about, tc.acts)
		}
	}
}

func TestQuestion(t *testing.T) {
	now := time.Now()
	q := func(id string, kind aiv1.PromptKind, ago time.Duration, change ...func(*aiv1.Prompt)) aiv1.Prompt {
		p := aiv1.Prompt{ID: id, State: aiv1.PromptOpen, PostedAt: &metav1.Time{Time: now.Add(-ago)}, Source: aiv1.PromptSource{Kind: kind, IssueIID: 7}}
		for _, f := range change {
			f(&p)
		}
		return p
	}
	closed := func(p *aiv1.Prompt) { p.State = aiv1.PromptAnswered }
	timed := func(p *aiv1.Prompt) { p.AnswerAt = &metav1.Time{Time: now} }
	other := func(p *aiv1.Prompt) { p.Source.IssueIID = 8 }
	unposted := func(p *aiv1.Prompt) { p.PostedAt = nil }
	const ask, agent = aiv1.PromptAssessment, aiv1.PromptNeedsInput
	for name, tc := range map[string]struct {
		prompts, agents []aiv1.Prompt
		want            string
	}{
		"none":                        {},
		"the newest":                  {prompts: []aiv1.Prompt{q("Q1", ask, 2*time.Hour), q("Q3", ask, time.Hour), q("Q2", ask, 3*time.Hour)}, want: "Q3"},
		"asked at once, the last":     {prompts: []aiv1.Prompt{q("Q1", ask, time.Hour), q("Q2", ask, time.Hour)}, want: "Q2"},
		"not in GitLab yet":           {prompts: []aiv1.Prompt{q("Q1", ask, 0, unposted), q("Q2", ask, 0)}, want: "Q1"},
		"closed, timed, not about it": {prompts: []aiv1.Prompt{q("Q1", ask, 9*time.Hour), q("Q2", ask, 0, closed), q("Q3", ask, 0, timed), q("Q4", ask, 0, other), q("Q5", aiv1.PromptRevisit, 0)}, want: "Q1"},
		"the agent's":                 {prompts: []aiv1.Prompt{q("Q1", ask, time.Hour)}, agents: []aiv1.Prompt{q("A1", agent, time.Minute)}, want: "A1"},
		"older than the pilot's":      {prompts: []aiv1.Prompt{q("Q1", ask, time.Minute)}, agents: []aiv1.Prompt{q("A1", agent, time.Hour)}, want: "Q1"},
		"its budget":                  {prompts: []aiv1.Prompt{q("Q1", aiv1.PromptBudget, 0)}, want: "Q1"},
	} {
		got := ""
		if p := Question(aiv1.ProblemStatus{IssueIID: 7, Kind: string(aiv1.PauseFindings)}, tc.prompts, tc.agents); p != nil {
			got = p.ID
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestAnswerAhead(t *testing.T) {
	at := metav1.Now()
	if AnswerAhead(aiv1.Prompt{}) || !AnswerAhead(aiv1.Prompt{AnswerAt: &at}) || AnswerAhead(aiv1.Prompt{AnswerAt: &at, AnswerLapsed: true}) {
		t.Error("only an announced answer that did not lapse is ahead")
	}
}

func TestNoneOfItsOwn(t *testing.T) {
	held := aiv1.AutopilotItem{IID: 1, State: aiv1.AutopilotItemActive, Hold: &aiv1.ItemHold{Kind: aiv1.PauseCIRed}}
	paused := func(kind aiv1.PauseKind, items ...aiv1.AutopilotItem) *aiv1.AutopilotStatus {
		return &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: kind, Items: items}
	}
	for name, tc := range map[string]struct {
		ap   *aiv1.AutopilotStatus
		want bool
	}{
		"no autopilot":        {nil, false},
		"running":             {&aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, PauseKind: aiv1.PauseOwner}, false},
		"an owner's pause":    {paused(aiv1.PauseOwner), true},
		"a budget pause":      {paused(aiv1.PauseBudget), false},
		"stuck, all held":     {paused(aiv1.PauseStuck, held), true},
		"stuck, none running": {paused(aiv1.PauseStuck, aiv1.AutopilotItem{IID: 2, State: aiv1.AutopilotItemPending}), false},
		"stuck, one not held": {paused(aiv1.PauseStuck, held, aiv1.AutopilotItem{IID: 2, State: aiv1.AutopilotItemActive}), false},
	} {
		if got := NoneOfItsOwn(tc.ap); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

package ui

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// TestInboxOfAFinishedUpdate shows one Inbox item per kind while the update
// !45 with its queue issue #421 is open, and none in the states the operator
// leaves once it is finished.
func TestInboxOfAFinishedUpdate(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	at := metav1.NewTime(now.Add(-time.Hour))
	projects := map[string]*aiv1.AgentProject{"agents/shop": {Namespace: "agents", Name: "shop"}}
	prompt := func(kind aiv1.PromptKind) aiv1.Prompt {
		return aiv1.Prompt{ID: "Q1", State: aiv1.PromptOpen, Question: "What now?", PostedAt: &at, Source: aiv1.PromptSource{Kind: kind, IssueIID: 421}}
	}
	done := func(p aiv1.Prompt) aiv1.Prompt {
		p.State, p.ClosedReason, p.ClosedBy, p.ClosedAt = aiv1.PromptSuperseded, aiv1.ClosedIssueDone, aiv1.ResolvedByOperator, &at
		return p
	}
	impl := func(p aiv1.Prompt) aiv1.AgentTask {
		return aiv1.AgentTask{Namespace: "agents", Name: "shop-421",
			Spec:   aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeImplement, Issue: &aiv1.IssueRef{IID: 421}},
			Status: aiv1.AgentTaskStatus{Prompts: []aiv1.Prompt{p}}}
	}
	queue := func(it aiv1.AutopilotItem, prompts ...aiv1.Prompt) aiv1.AgentTask {
		it.IID = 421
		return aiv1.AgentTask{Namespace: "agents", Name: "shop-loose-issues", Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeQueue},
			Status: aiv1.AgentTaskStatus{Prompts: prompts, Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{it}}}}
	}
	// The operator handed the problem of #421 over.
	over := func(t aiv1.AgentTask) aiv1.AgentTask {
		t.Status.Problems = []aiv1.ProblemStatus{{IssueIID: 421, Kind: string(aiv1.PauseNotReviewed), OpenedAt: at, HandedOverAt: &at, HandedOverFor: aiv1.HandOverPilotUnavailable}}
		return t
	}
	pilot := func(old ...aiv1.PilotProposal) aiv1.AgentTask {
		return aiv1.AgentTask{Namespace: "agents", Name: "shop-loose-issues-pilot",
			Spec:   aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeCoordinate, QueueTask: "shop-loose-issues"},
			Status: aiv1.AgentTaskStatus{Pilot: &aiv1.PilotStatus{Proposals: old}}}
	}
	active, through := aiv1.AutopilotItem{State: aiv1.AutopilotItemActive}, aiv1.AutopilotItem{State: aiv1.AutopilotItemMerged, MergedAt: &at}
	held := aiv1.AutopilotItem{State: aiv1.AutopilotItemActive, Hold: &aiv1.ItemHold{Kind: aiv1.PauseNotReviewed, Reason: "not reviewed", Since: at}}
	left := aiv1.AutopilotItem{State: aiv1.AutopilotItemLeft, LeftReason: "Renovate !45 was closed", LeftAt: &at}
	waiting := aiv1.DependencyEntry{MR: 45, Issue: 421, State: aiv1.DependencyAssessed, Handover: aiv1.HandoverWaiting, WaitingReason: "CI is red", WaitingSince: &at}
	ended := aiv1.DependencyEntry{MR: 45, Issue: 421, State: aiv1.DependencyLeft, LeftAt: &at, Handover: aiv1.HandoverMerged, LandedMR: 45}

	question, assessment, proposal := prompt(aiv1.PromptNeedsInput), prompt(aiv1.PromptAssessment), prompt(aiv1.PromptProposal)
	for _, tc := range []struct {
		name, kind    string
		before, after aiv1.AgentTask
	}{
		{"question", "prompt", impl(question), impl(done(question))},
		{"held item, merged", "problem", over(queue(held)), queue(through)},
		{"held item, closed", "problem", over(queue(held)), queue(left)},
		{"assessment", "problem", over(queue(active, assessment)), queue(through, done(assessment))},
		{"proposal", "prompt", queue(active, proposal), queue(left, done(proposal))},
		{"old proposal", "proposal", pilot(aiv1.PilotProposal{ID: 3, Summary: "retry #421", PostedAt: &at}), pilot()},
		{"dependency entry", "dependency", *depsTask("agents", "shop", nil, waiting), *depsTask("agents", "shop", nil, ended)},
	} {
		if got := inboxOf(projects, []aiv1.AgentTask{tc.before}, now); len(got) != 1 || got[0].Kind != tc.kind {
			t.Errorf("%s before: %+v", tc.name, got)
		}
		if got := inboxOf(projects, []aiv1.AgentTask{tc.after}, now); len(got) != 0 {
			t.Errorf("%s after: %+v", tc.name, got)
		}
	}

	got := handledOf(projects, []aiv1.AgentTask{impl(done(question))}, now)
	if len(got) != 1 || got[0].PromptID != "Q1" || got[0].IssueIID != 421 || got[0].ClosedReason != aiv1.ClosedIssueDone || got[0].ClosedBy != aiv1.ResolvedByOperator {
		t.Errorf("handled: %+v", got)
	}
}

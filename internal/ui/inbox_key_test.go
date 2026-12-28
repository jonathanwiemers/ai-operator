package ui

import (
	"slices"
	"strconv"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestInboxKeyAndCategory(t *testing.T) {
	base := InboxItem{Namespace: "team", Project: "shop", Task: "shop-impl-12", MilestoneIID: 3, IssueIID: 12}
	with := func(f func(*InboxItem)) InboxItem {
		it := base
		f(&it)
		return it
	}
	cases := []struct {
		name     string
		item     InboxItem
		key      string
		category string
	}{
		{"task needs input", with(func(it *InboxItem) { it.Kind, it.Reason = "task", "needs-input" }), "team/shop/task/shop-impl-12", "question"},
		{"task failed", with(func(it *InboxItem) { it.Kind, it.Reason = "task", "failed" }), "team/shop/task/shop-impl-12", "failed"},
		{"task blocked", with(func(it *InboxItem) { it.Kind, it.Reason = "task", "blocked" }), "team/shop/task/shop-impl-12", "failed"},
		{"proposal", with(func(it *InboxItem) { it.Kind, it.ProposalID = "proposal", 4 }), "team/shop/proposal/3/4", "proposal"},
		{"prompt", with(func(it *InboxItem) { it.Kind, it.PromptID = "prompt", "Q1" }), "team/shop/prompt/shop-impl-12/Q1", "question"},
		{"milestone pause", with(func(it *InboxItem) { it.Kind, it.IssueIID, it.PauseKind = "pause", 0, aiv1.PauseKind("budget") }), "team/shop/pause/3//budget", "problem"},
		{"hold", with(func(it *InboxItem) { it.Kind, it.PauseKind, it.Hold = "pause", aiv1.PauseKind("budget"), true }), "team/shop/pause/3/12/budget/hold", "problem"},
		{"pilotError", with(func(it *InboxItem) { it.Kind, it.Title, it.Reason = "pilotError", "pilot", "denied" }), "team/shop/pilotError/shop-impl-12/pilot/denied", ""},
		{"companionReady", with(func(it *InboxItem) { it.Kind, it.Title, it.Reason = "companionReady", "group/infra!7", "approved" }),
			"team/shop/companionReady/12/group/infra!7", "companion"},
		{"budgetWarning", with(func(it *InboxItem) {
			it.Kind, it.Title, it.Reason = "budgetWarning", "Checkout", "80 % of the issue's budget of $20.00 spent"
		}), "team/shop/budgetWarning/3/12/80 % of the issue's budget of $20.00 spent", "budget"},
		{"lesson", with(func(it *InboxItem) { it.Kind, it.LessonID = "lesson", 7 }), "team/shop/lesson/7", ""},
		{"open problem", with(func(it *InboxItem) { it.Kind, it.Reason = "problem", "question: Split #12?" }), "team/shop/problem/3/12/open", "problem"},
		{"paused problem", with(func(it *InboxItem) { it.Kind, it.IssueIID, it.PauseKind = "problem", 0, aiv1.PauseKind("budget") }), "team/shop/problem/3//budget", "problem"},
	}
	for _, c := range cases {
		if got := inboxKey(c.item); got != c.key {
			t.Errorf("%s: key %q, want %q", c.name, got, c.key)
		}
		if got := notifyCategory(c.item); got != c.category {
			t.Errorf("%s: category %q, want %q", c.name, got, c.category)
		}
	}
	pause := with(func(it *InboxItem) { it.Kind, it.PauseKind = "pause", aiv1.PauseKind("budget") })
	hold := pause
	hold.Hold = true
	if inboxKey(pause) == inboxKey(hold) {
		t.Errorf("a hold and the milestone's pause over the issue share the key %q", inboxKey(hold))
	}
	handed := func(at int64, kind aiv1.PauseKind, reason string) string {
		over := time.Unix(at, 0)
		return inboxKey(with(func(it *InboxItem) {
			it.Kind, it.HandedOverAt, it.PauseKind, it.Reason = "problem", &over, kind, reason
		}))
	}
	if got := handed(1000, aiv1.PauseCIRed, "CI is red"); got != "team/shop/problem/3/12/1000" || got != handed(1000, aiv1.PauseFindings, "The clock is not pinned") {
		t.Errorf("a hand-over's key %q changes with its text or kind", got)
	}
	if handed(1000, aiv1.PauseCIRed, "") == handed(2000, aiv1.PauseCIRed, "") {
		t.Error("a second hand-over keeps the key")
	}
	reworded := cases[11].item
	reworded.Reason = "stuck: CI failed 3 times"
	if inboxKey(reworded) != cases[11].key {
		t.Errorf("a problem's key changed with its reason: %q", inboxKey(reworded))
	}
}

func TestInboxOfSetsKeys(t *testing.T) {
	posted := metav1.NewTime(time.Now().Add(-time.Minute).Truncate(time.Second))
	ap := &aiv1.AgentProject{Namespace: "agents", Name: "orbit"}
	assess := func(id string, iid int64) aiv1.Prompt {
		return aiv1.Prompt{ID: id, State: aiv1.PromptOpen, Question: "Split?", PostedAt: &posted,
			Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: iid}}
	}
	tasks := []aiv1.AgentTask{{Namespace: "agents", Name: "spec",
		Spec: aiv1.AgentTaskSpec{ProjectRef: "orbit", Type: aiv1.TaskTypeSpec, Milestone: &aiv1.MilestoneRef{IID: 5, Title: "Poker"}},
		Status: aiv1.AgentTaskStatus{
			Plan:    []aiv1.PlannedIssue{{IID: 7, Title: "Blinds"}, {IID: 8, Title: "Chips"}},
			Prompts: []aiv1.Prompt{assess("Q1", 7), assess("Q2", 8)},
		}}}
	items := inboxOf(map[string]*aiv1.AgentProject{"agents/orbit": ap}, tasks, time.Now())
	if len(items) != 2 {
		t.Fatalf("want two problems: %+v", items)
	}
	keys := []string{items[0].Key, items[1].Key}
	slices.Sort(keys)
	if want := []string{"agents/orbit/problem/5/7/open", "agents/orbit/problem/5/8/open"}; !slices.Equal(keys, want) {
		t.Errorf("keys %q, want %q", keys, want)
	}
	for _, it := range items {
		if it.Notify != "problem" {
			t.Errorf("category of %+v", it)
		}
	}
}

// TestInboxOfQueueProblem checks a handed-over queue issue: one problem item with
// the queue flag and an empty milestone part in its key, its assessment
// prompt folded in; the queue pilot's proposal carries the flag too, a
// milestone's problem does not.
func TestInboxOfQueueProblem(t *testing.T) {
	since := metav1.NewTime(time.Now().Add(-time.Hour).Truncate(time.Second))
	ap := &aiv1.AgentProject{Namespace: "agents", Name: "orbit"}
	over := metav1.NewTime(since.Add(30 * time.Minute))
	assess := aiv1.Prompt{ID: "Q1", State: aiv1.PromptOpen, Question: "Retry #421?", PostedAt: &since,
		Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 421}}
	tasks := []aiv1.AgentTask{
		{Namespace: "agents", Name: "orbit-queue",
			Spec: aiv1.AgentTaskSpec{ProjectRef: "orbit", Type: aiv1.TaskTypeQueue},
			Status: aiv1.AgentTaskStatus{Prompts: []aiv1.Prompt{assess}, Problems: []aiv1.ProblemStatus{{IssueIID: 421, Kind: "stuck", OpenedAt: since, HandedOverAt: &over,
				HandedOverFor: aiv1.HandOverPilotUnavailable, Summary: &aiv1.ProblemSummary{What: "CI of #421 stays red."}}}, Autopilot: &aiv1.AutopilotStatus{Items: []aiv1.AutopilotItem{
				{IID: 421, State: aiv1.AutopilotItemActive, Hold: &aiv1.ItemHold{Kind: aiv1.PauseStuck, Reason: "CI stays red", Since: since}},
				{IID: 422, State: aiv1.AutopilotItemPending},
			}}}},
		{Namespace: "agents", Name: "orbit-421-flaky",
			Spec: aiv1.AgentTaskSpec{ProjectRef: "orbit", Type: aiv1.TaskTypeImplement, Issue: &aiv1.IssueRef{IID: 421, Title: "Flaky helm-lint"}}},
		{Namespace: "agents", Name: "orbit-pilot-queue",
			Spec:   aiv1.AgentTaskSpec{ProjectRef: "orbit", Type: aiv1.TaskTypeCoordinate, QueueTask: "orbit-queue"},
			Status: aiv1.AgentTaskStatus{Pilot: &aiv1.PilotStatus{Proposals: []aiv1.PilotProposal{{ID: 3, Summary: "retry #421", PostedAt: &since}}}}},
		{Namespace: "agents", Name: "spec",
			Spec:   aiv1.AgentTaskSpec{ProjectRef: "orbit", Type: aiv1.TaskTypeSpec, Milestone: &aiv1.MilestoneRef{IID: 5, Title: "Poker"}},
			Status: aiv1.AgentTaskStatus{Prompts: []aiv1.Prompt{{ID: "Q2", State: aiv1.PromptOpen, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 7}}}}},
	}
	byKey := map[string]InboxItem{}
	for _, it := range inboxOf(map[string]*aiv1.AgentProject{"agents/orbit": ap}, tasks, time.Now()) {
		if _, dup := byKey[it.Key]; dup {
			t.Errorf("duplicate key %q", it.Key)
		}
		byKey[it.Key] = it
	}
	if len(byKey) != 3 {
		t.Fatalf("want the queue problem, the proposal and the milestone problem: %+v", byKey)
	}
	p, ok := byKey["agents/orbit/problem//421/"+strconv.FormatInt(over.Unix(), 10)]
	if !ok || !p.Queue || p.Notify != "problem" || p.Title != "Flaky helm-lint" || !p.Hold || p.MilestoneIID != 0 ||
		p.Reason != "CI of #421 stays red." || p.At == nil || !p.At.Equal(over.Time) || !p.PausedSince.Equal(since.Time) {
		t.Errorf("queue problem %+v", p)
	}
	if pr, ok := byKey["agents/orbit/proposal//3"]; !ok || !pr.Queue || pr.Notify != "proposal" {
		t.Errorf("queue pilot's proposal %+v", pr)
	}
	if m, ok := byKey["agents/orbit/problem/5/7/open"]; !ok || m.Queue {
		t.Errorf("milestone problem %+v", m)
	}
}

// A queue that is off or paused by an owner has no problem; one that is paused
// for another reason is handled until the operator hands it over.
func TestInboxOfQueuePause(t *testing.T) {
	projects := map[string]*aiv1.AgentProject{"agents/orbit": {Namespace: "agents", Name: "orbit"}}
	for name, tc := range map[string]struct {
		ap       *aiv1.AutopilotStatus
		handling int
	}{
		"no status":       {nil, 0},
		"off":             {&aiv1.AutopilotStatus{Phase: aiv1.AutopilotOff}, 0},
		"paused by owner": {&aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseOwner}, 0},
		"main is red":     {&aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PauseKind: aiv1.PauseMainRed, PausedReason: "main is red"}, 1},
	} {
		tasks := []aiv1.AgentTask{{Namespace: "agents", Name: "orbit-queue", Spec: aiv1.AgentTaskSpec{ProjectRef: "orbit", Type: aiv1.TaskTypeQueue},
			Status: aiv1.AgentTaskStatus{Autopilot: tc.ap}}}
		got := handlingOf(projects, tasks, time.Now())
		if items := inboxOf(projects, tasks, time.Now()); len(items) != 0 || len(got) != tc.handling {
			t.Errorf("%s: items %+v, handling %+v", name, items, got)
		}
		if len(got) == 1 && (got[0].Title != "Loose issues" || !got[0].Queue || got[0].What != "paused (mainRed): main is red") {
			t.Errorf("%s: %+v", name, got[0])
		}
	}
}

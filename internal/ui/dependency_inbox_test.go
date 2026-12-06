package ui

import (
	"strconv"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

func TestInboxDependency(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	since := metav1.NewTime(now.Add(-time.Hour))
	before, after := metav1.NewTime(since.Add(-time.Minute)), metav1.NewTime(since.Add(time.Minute))
	ap := &aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "shop"}}
	projects := map[string]*aiv1.AgentProject{"agents/shop": ap}
	items := func(e aiv1.DependencyEntry) []InboxItem {
		tasks := []aiv1.AgentTask{*depsTask("agents", "shop", nil, e)}
		var out []InboxItem
		for _, it := range inboxOf(projects, tasks, now) {
			if it.Kind == "dependency" {
				out = append(out, it)
			}
		}
		return out
	}
	waiting := aiv1.DependencyEntry{MR: 45, Title: "Update zod to v4", WebURL: "https://gitlab.example/acme/shop/-/merge_requests/45",
		State: aiv1.DependencyAssessed, Verdict: aiv1.VerdictRisky, Handover: aiv1.HandoverWaiting,
		WaitingReason: "Risky: zod 4 changes parse errors", WaitingSince: &since}

	got := items(waiting)
	if len(got) != 1 {
		t.Fatalf("want one dependency item: %+v", got)
	}
	it := got[0]
	if it.MR != 45 || it.Title != waiting.Title || it.Reason != waiting.WaitingReason || it.URL != waiting.WebURL ||
		it.At == nil || !it.At.Equal(since.Time) || it.Notify != "problem" || it.Task != naming.DependenciesTask("shop") ||
		it.Key != "agents/shop/dependency/45/"+strconv.FormatInt(since.Unix(), 10) {
		t.Errorf("item %+v", it)
	}

	// Gone once handed over, closed, merged, superseded or left.
	for _, h := range []aiv1.DependencyHandover{"", aiv1.HandoverQueued, aiv1.HandoverMerged, aiv1.HandoverClosed, aiv1.HandoverSuperseded} {
		e := waiting
		e.Handover = h
		if got := items(e); len(got) != 0 {
			t.Errorf("handover %q: %+v", h, got)
		}
	}
	left := waiting
	left.State = aiv1.DependencyLeft
	if got := items(left); len(got) != 0 {
		t.Errorf("left: %+v", got)
	}

	// Dismissed after it turned waiting: gone; waiting again later: back,
	// under a new key.
	d := waiting
	d.DismissedAt = &after
	if got := items(d); len(got) != 0 {
		t.Errorf("dismissed: %+v", got)
	}
	d.DismissedAt = &before
	if got := items(d); len(got) != 1 || got[0].Key == "" {
		t.Errorf("dismissed before it turned waiting again: %+v", got)
	} else if again := got[0].Key; again != it.Key {
		t.Errorf("same waitingSince, key %q, want %q", again, it.Key)
	}
	later := metav1.NewTime(after.Add(time.Minute))
	d.WaitingSince = &later
	if got := items(d); len(got) != 1 || got[0].Key == it.Key {
		t.Errorf("newer waitingSince must be a new item: %+v", got)
	}
	noSince := waiting
	noSince.WaitingSince, noSince.DismissedAt = nil, &before
	if got := items(noSince); len(got) != 0 {
		t.Errorf("dismissed without waitingSince: %+v", got)
	}
}

// TestInboxDependencyPlanned: a merge request a plan links waits for no owner,
// even with a waiting reason and time left from before.
func TestInboxDependencyPlanned(t *testing.T) {
	since := metav1.NewTime(time.Now().Add(-time.Hour))
	projects := map[string]*aiv1.AgentProject{"agents/shop": {ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "shop"}}}
	e := aiv1.DependencyEntry{MR: 750, Title: "Update typescript to v7", State: aiv1.DependencyAssessed, Verdict: aiv1.VerdictRisky,
		Handover: aiv1.HandoverPlanned, Plan: "plan-20261206-abcdef", WaitingReason: "Risky: new compiler", WaitingSince: &since}
	for _, it := range inboxOf(projects, []aiv1.AgentTask{*depsTask("agents", "shop", nil, e)}, time.Now()) {
		if it.Kind == "dependency" {
			t.Errorf("planned entry has an Inbox item: %+v", it)
		}
	}
}

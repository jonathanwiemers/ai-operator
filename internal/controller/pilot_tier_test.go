package controller

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

var tierLabelsBefore = []string{"agent-profile::strong", "agent-effort::medium", "agent-model::claude/claude-sonnet-5-5", "bug"}

// withTierLabels adds tierLabelsBefore to #1 and returns its labels.
func withTierLabels(e *projectEnv) []string {
	e.gl.Issues[1].Labels = append(e.gl.Issues[1].Labels, tierLabelsBefore...)
	return slices.Clone(e.gl.Issues[1].Labels)
}

// tierLabels are the labels of #1 that withTierLabels is about, sorted:
// its profile, model and effort labels and "bug".
func tierLabels(e *projectEnv) []string {
	var out []string
	for _, l := range e.gl.Issues[1].Labels {
		if l == "bug" || strings.HasPrefix(l, "agent-profile::") || strings.HasPrefix(l, "agent-model::") || strings.HasPrefix(l, "agent-effort::") {
			out = append(out, l)
		}
	}
	slices.Sort(out)
	return out
}

func TestPilotSetTierOnAnOwnersAccept(t *testing.T) {
	e := newManagedEnv(t)
	labels := withTierLabels(e)
	before := e.toolEffect()
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{Accepted: []aiv1.PilotProposal{{ID: 4, Summary: "#1 to deep", AcceptedBy: "alice",
			Actions: []aiv1.PilotAction{{Tool: "setTier", IssueIID: 1, Profile: "deep"}}}}}
	})
	e.reconcile()
	if got := tierLabels(e); !slices.Equal(got, []string{"agent-profile::deep", "bug"}) {
		t.Fatalf("the profile label is swapped, the model and effort labels are dropped: %v", got)
	}
	for _, l := range labels[:len(labels)-len(tierLabelsBefore)] {
		if !slices.Contains(e.gl.Issues[1].Labels, l) {
			t.Fatalf("the other labels stay: %q is gone from %v", l, e.gl.Issues[1].Labels)
		}
	}
	if after := e.toolEffect(); after.runs != before.runs {
		t.Fatalf("a tier change requests no run: %d → %d", before.runs, after.runs)
	}
	acted := e.pilot().Status.Pilot.Acted
	want := "#1 now runs on tier deep (opus, effort high); removed agent-profile::strong, agent-effort::medium, agent-model::claude/claude-sonnet-5-5"
	if len(acted) != 1 || !acted[0].Ran || len(acted[0].Lines) != 1 || !strings.Contains(acted[0].Lines[0], "**setTier** #1 to tier deep") ||
		!strings.HasSuffix(acted[0].Lines[0], "; "+want) {
		t.Fatalf("the acted entry names the tier and the removed labels: %+v", acted)
	}
	if role, profile, _ := e.project().Spec.WithDefaults().IssueRole(e.gl.Issues[1].Labels); profile != "deep" || role.Model != "opus" || role.Effort != "high" {
		t.Fatalf("the next run resolves the deep tier: %s %s·%s", profile, role.Model, role.Effort)
	}
}

// After a try that did not help, a managing pilot moves the issue one step up
// and runs it again, once per issue.
func TestPilotRaisesTheTierOnceAfterAFailedTry(t *testing.T) {
	e := newManagedEnv(t)
	e.gl.Issues[1].Labels = append(e.gl.Issues[1].Labels, "agent-profile::fast", "bug")
	up := func(tier string) []aiv1.PilotAction {
		return []aiv1.PilotAction{{Tool: "retry", IssueIID: 1}, {Tool: "setTier", IssueIID: 1, Profile: tier}}
	}
	before := e.toolEffect()

	// Nothing was tried yet: the retry runs, the tier is the owners'.
	e.proposeFor(1, "event/a", up("strong")...)
	e.reconcile()
	if got := tierLabels(e); !slices.Equal(got, []string{"agent-profile::fast", "bug"}) || e.toolEffect().runs != before.runs+1 {
		t.Fatalf("first the issue's own tier: %v, %+v", got, e.toolEffect())
	}
	if q := e.prompt(specTaskName, "Q1"); !strings.Contains(q.Context, "nothing was tried on its own tier yet") {
		t.Fatalf("the prompt says why: %+v", q)
	}

	// The tier changes before the run is asked for, and costs no try.
	e.proposeFor(1, "event/b", up("strong")...)
	e.reconcile()
	tries := e.pilot().Status.Pilot.Tries["1/stuck"]
	if got := tierLabels(e); !slices.Equal(got, []string{"agent-profile::strong", "bug"}) || e.toolEffect().runs != before.runs+2 {
		t.Fatalf("the run on the stronger tier: %v, %+v", got, e.toolEffect())
	}
	if n := len(tries.Actions); tries.Count != 2 || !tries.TierRaised || n != 3 || tries.Actions[1].Tool != "setTier" || tries.Actions[2].Tool != "retry" {
		t.Fatalf("two retries are two tries, the tier first: %+v", tries)
	}

	e.proposeFor(1, "event/c", up("deep")...)
	e.reconcile()
	if got := tierLabels(e); !slices.Equal(got, []string{"agent-profile::strong", "bug"}) {
		t.Fatalf("once per issue: %v", got)
	}
}

// A tier somebody else changed since is left alone.
func TestPilotSetTierChecksTheLabelsAgain(t *testing.T) {
	e := newManagedEnv(t)
	labels := withTierLabels(e)
	key := "1/stuck"
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{Tries: map[string]aiv1.PilotTries{key: {Seq: 1, TierRaised: true, Actions: []aiv1.PilotTriedAction{{Tool: "setTier", Target: "deep"}}}},
			Accepted: []aiv1.PilotProposal{{Summary: "#1 to deep", Trigger: 1, Problems: []string{key},
				Actions: []aiv1.PilotAction{{Tool: "setTier", IssueIID: 1, Profile: "deep"}}}}}
	})
	e.reconcile()
	ps := e.pilot().Status.Pilot
	if got := e.gl.Issues[1].Labels; !slices.Equal(got, labels) || len(ps.Acted) != 1 || ps.Acted[0].Ran ||
		!strings.Contains(ps.Acted[0].Lines[0], "not run: the tier of #1 changed, or its model was chosen by hand") {
		t.Fatalf("a model chosen by hand stays: %v %+v", got, ps.Acted)
	}
	if ps.Tries[key].TierRaised {
		t.Fatalf("a tier that was not raised can be later: %+v", ps.Tries[key])
	}
}

// The tier could not change after the last try: the run proposed with it does
// not start either, and the tries are what they were.
func TestPilotRunsNothingOnTheOldTier(t *testing.T) {
	e := newManagedEnv(t)
	withTierLabels(e) // a model chosen by hand since
	key := "1/stuck"
	retry, tier := aiv1.PilotAction{Tool: "retry", IssueIID: 1}, aiv1.PilotAction{Tool: "setTier", IssueIID: 1, Profile: "deep"}
	used := aiv1.PilotTries{}
	for range 3 {
		used = addTry(used, retry, time.Unix(100, 0))
	}
	tries := addTry(tryLeft(addTry(used, tier, time.Unix(200, 0)), 3), retry, time.Unix(200, 0))
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{Tries: map[string]aiv1.PilotTries{key: tries},
			Accepted: []aiv1.PilotProposal{{Summary: "#1 to deep", Trigger: 1, Problems: []string{key, key}, Actions: []aiv1.PilotAction{tier, retry}}}}
	})
	before := e.toolEffect()
	e.reconcile()
	ps := e.pilot().Status.Pilot
	if e.toolEffect().runs != before.runs || len(ps.Acted) != 1 || !strings.Contains(ps.Acted[0].Lines[1], "not run: the issue did not get the stronger tier") {
		t.Fatalf("no run on the old tier: %+v", ps.Acted)
	}
	if got := ps.Tries[key]; got.Count != used.Count || got.Seq != used.Seq || got.TierRaised || len(got.Actions) != 3 {
		t.Fatalf("the tries are given back, and none more: %+v, want %+v", got, used)
	}
}

func TestTierSteps(t *testing.T) {
	spec := aiv1.AgentProjectSpec{}.WithDefaults() // fast and balanced on one model, strong and deep on another
	for name, tc := range map[string]struct {
		labels []string
		want   []string
	}{
		"up to the next model":     {[]string{"agent-profile::fast"}, []string{"balanced", "strong"}},
		"the next model is next":   {[]string{"agent-profile::balanced"}, []string{"strong"}},
		"no other model above":     {[]string{"agent-profile::strong"}, []string{"deep"}},
		"the highest":              {[]string{"agent-profile::deep"}, nil},
		"a model chosen by hand":   {[]string{"agent-profile::fast", "agent-model::claude/claude-sonnet-5-5"}, nil},
		"an effort chosen by hand": {[]string{"agent-profile::fast", "agent-effort::low"}, nil},
	} {
		if got := tierSteps(spec, tc.labels); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	spec.Agents.Implement.RoleSpec = aiv1.RoleSpec{Engine: aiv1.EngineClaude, Model: "haiku"}
	if got := tierSteps(spec, nil); got != nil {
		t.Errorf("an issue on no known tier: %v", got)
	}
}

// A stronger tier gets a try of its own, also when none was left, and a hint
// that did not help before counts as new on it.
func TestAStrongerTierGetsATry(t *testing.T) {
	hint := aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "rerun", Note: "Use v2"}
	tries := aiv1.PilotTries{}
	for range 3 {
		tries = addTry(tries, hint, time.Unix(100, 0))
	}
	if refuseTry(tries, hint, 3) == "" {
		t.Fatal("no try is left")
	}
	tries = tryLeft(addTry(tries, aiv1.PilotAction{Tool: "setTier", IssueIID: 1, Profile: "deep"}, time.Unix(200, 0)), 3)
	if why := refuseTry(tries, hint, 3); tries.Count != 2 || why != "" {
		t.Fatalf("one try on the new tier: %+v, %q", tries, why)
	}
	if tries = addTry(tries, hint, time.Unix(300, 0)); refuseTry(tries, aiv1.PilotAction{Tool: "retry", IssueIID: 1}, 3) != "no tries left" {
		t.Fatalf("and only one: %+v", tries)
	}
}

func TestSetTierIsNoChatTool(t *testing.T) {
	if !slices.Contains(pilotTools, "setTier") || slices.Contains(chatTools, "setTier") {
		t.Fatal("a Desk chat changes no tier without an owner's yes")
	}
}

func TestCheckActionRejectsABadSetTier(t *testing.T) {
	spec := aiv1.AgentProjectSpec{}.WithDefaults()
	st := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeSpec, Milestone: &aiv1.MilestoneRef{IID: 3}}}
	st.Status.Plan = []aiv1.PlannedIssue{{Key: "a", IID: 1}, {Key: "b", IID: 2}}
	st.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{
		{IID: 1, State: aiv1.AutopilotItemActive}, {IID: 2, State: aiv1.AutopilotItemMerged},
	}}
	tasks := map[int64]*aiv1.AgentTask{5: {}}
	for _, tc := range []struct {
		action aiv1.PilotAction
		want   string
	}{
		{aiv1.PilotAction{Tool: "setTier", IssueIID: 1, Profile: "huge"}, "`huge` is no profile of this project (fast, balanced, strong, deep)"},
		{aiv1.PilotAction{Tool: "setTier", IssueIID: 1}, "`` is no profile of this project"},
		{aiv1.PilotAction{Tool: "setTier", IssueIID: 9, Profile: "deep"}, "#9 is not an issue of this milestone"},
		{aiv1.PilotAction{Tool: "setTier", IssueIID: 2, Profile: "deep"}, "#2 is merged already"},
		{aiv1.PilotAction{Tool: "setTier", Profile: "deep"}, "setTier needs the issue"},
		{aiv1.PilotAction{Tool: "setTier", IssueIID: 1, Profile: "deep"}, ""},
		{aiv1.PilotAction{Tool: "setTier", IssueIID: 5, Profile: "fast"}, ""}, // a task, not planned
	} {
		a := tc.action
		_, _, err := (&AgentProjectReconciler{}).checkAction(context.Background(), nil, &aiv1.AgentProject{}, spec, st, tasks, nil, &a, true, false)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%+v: %v", tc.action, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%+v: got %v, want %q", tc.action, err, tc.want)
		}
	}
}

func TestSetTierOnTheQueueStaysInItsScope(t *testing.T) {
	qt := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeQueue}}
	qt.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{
		{IID: 7, State: aiv1.AutopilotItemPending}, {IID: 8, State: aiv1.AutopilotItemMerged},
	}}
	if err := validAction(aiv1.PilotAction{Tool: "setTier", IssueIID: 7, Profile: "deep"}, qt, nil, nil); err != nil {
		t.Fatalf("a pending queue item: %v", err)
	}
	for _, iid := range []int64{8, 9} {
		if err := validAction(aiv1.PilotAction{Tool: "setTier", IssueIID: iid, Profile: "deep"}, qt, nil, nil); err == nil || !strings.Contains(err.Error(), "not in the loose issues queue") {
			t.Errorf("#%d: %v", iid, err)
		}
	}
}

func TestSetTierRefusesAClosedIssue(t *testing.T) {
	gl := gitlabfake.New()
	gl.Issues[4] = &gitlab.Issue{IID: 4, State: "closed", Labels: []string{"agent-profile::fast"}}
	spec := aiv1.AgentProjectSpec{}.WithDefaults()
	if _, err := setTier(context.Background(), gl, spec, aiv1.PilotAction{Tool: "setTier", IssueIID: 4, Profile: "balanced"}); err == nil || err.Error() != "#4 is closed" {
		t.Fatalf("got %v", err)
	}
	if _, err := setTier(context.Background(), gl, spec, aiv1.PilotAction{Tool: "setTier", IssueIID: 4, Profile: "gone"}); err == nil || !strings.Contains(err.Error(), "no profile") {
		t.Fatalf("a profile removed since the proposal: %v", err)
	}
	if got := gl.Issues[4].Labels; !slices.Equal(got, []string{"agent-profile::fast"}) {
		t.Fatalf("labels unchanged: %v", got)
	}
}

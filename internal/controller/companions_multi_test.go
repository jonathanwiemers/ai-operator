package controller

import (
	"context"
	"slices"
	"testing"

	"github.com/go-logr/logr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// A home merge with companions on group/infra and group/ops records one
// entry each, with its own autoMerge; each lands on its own, and autopilot
// merges both.
func TestSyncCompanionsSeveral(t *testing.T) {
	l := newLandingEnv(t)
	l.milestone(landingMilestone + "\n/agent repo group/ops merge")
	l.r.CrossRepoAllowed = []string{"group/infra", "group/ops"}
	ops := l.gl.Add("group/ops")
	omr, err := ops.CreateMergeRequest(l.ctx, "group/ops", gitlab.CreateMergeRequestOptions{
		SourceBranch: "agent/app-1-api", TargetBranch: "main", Title: "Draft: API (companion of group/app#1)"})
	if err != nil {
		t.Fatal(err)
	}
	ops.MRs[omr.IID].SHA = "o1"
	home, err := l.home.CreateMergeRequest(l.ctx, "group/app", gitlab.CreateMergeRequestOptions{SourceBranch: "agent/1-api", Title: "API"})
	if err != nil {
		t.Fatal(err)
	}

	task := companionTask(true)
	task.Spec.Companion, task.Status.Run.Companion = nil, nil
	task.Spec.Companions = []aiv1.CompanionSpec{
		{Project: "group/infra", Branch: "agent/app-1-api", AutoMerge: true},
		{Project: "group/ops", Branch: "agent/app-1-api", AutoMerge: true},
	}
	task.Status.Run.Companions = []aiv1.CompanionRun{
		{Project: "group/infra", MRIID: 1, PushedSHA: "c1", ReviewedSHA: "c1"},
		{Project: "group/ops", MRIID: omr.IID, PushedSHA: "o1", ReviewedSHA: "o1"},
	}
	project := testProject()
	sync := func() {
		t.Helper()
		if err := l.r.syncCompanions(l.ctx, l.api(), project, l.spec, []aiv1.AgentTask{task}, nil, nil, nil, map[string]bool{}); err != nil {
			t.Fatal(err)
		}
	}
	states := func() []aiv1.LandingState {
		var out []aiv1.LandingState
		for _, e := range project.Status.Companions {
			out = append(out, e.State)
		}
		return out
	}

	sync()
	if len(project.Status.Companions) != 0 {
		t.Fatalf("no entry before the home merge: %+v", project.Status.Companions)
	}
	l.home.MRs[home.IID].State, l.home.MRs[home.IID].MergeCommitSHA = "merged", "m1"
	sync()
	cs := project.Status.Companions
	if len(cs) != 2 || cs[0].Project != "group/infra" || cs[1].Project != "group/ops" || cs[1].MRIID != omr.IID || cs[1].HeadSHA != "o1" ||
		cs[1].Diff == "" || !cs[0].AutoMerge || !cs[1].AutoMerge || cs[1].HomeIssueIID != 1 || cs[1].MilestoneIID != 3 {
		t.Fatalf("one entry per companion after the home merge: %+v", cs)
	}
	sync()
	if len(project.Status.Companions) != 2 {
		t.Fatalf("idempotent per companion merge request: %+v", project.Status.Companions)
	}

	// Only group/ops is green: it lands, group/infra waits for its CI.
	ops.AddPipeline("o1", "agent/app-1-api", "success")
	sync()
	sync()
	if got := states(); got[0] != aiv1.LandingWaitingCI || got[1] != aiv1.LandingMerging {
		t.Fatalf("each companion lands on its own: %v", got)
	}
	ops.AddPipeline("merge-o1", "main", "success")
	l.green("c1")
	for range 3 {
		sync()
	}
	l.infra.AddPipeline("merge-c1", "main", "success")
	sync()
	if got := states(); !slices.Equal(got, []aiv1.LandingState{aiv1.LandingMerged, aiv1.LandingMerged}) {
		t.Fatalf("autopilot merges both: %v %+v", got, project.Status.Companions)
	}
	if !slices.Equal(l.infra.Merged, []int64{1}) || !slices.Equal(ops.Merged, []int64{omr.IID}) || l.refusals != 0 {
		t.Fatalf("each companion merged once: infra %v, ops %v, refusals %d", l.infra.Merged, ops.Merged, l.refusals)
	}
}

// queueWith is an autopilot of milestone 3 with repo lines for group/p and
// group/q and the landing entries entries; #2 is pending.
func queueWith(entries ...aiv1.CompanionStatus) *autopilot {
	st := &aiv1.AgentTask{}
	st.Spec.Milestone = &aiv1.MilestoneRef{IID: 3}
	st.Spec.Repos = []aiv1.MilestoneRepo{{Project: "group/p"}, {Project: "group/q"}}
	project := &aiv1.AgentProject{}
	project.Status.Companions = entries
	return &autopilot{st: st, project: project, ap: &aiv1.AutopilotStatus{}, tasks: map[int64]*aiv1.AgentTask{},
		issues: map[int64]gitlab.Issue{}, log: logr.Discard()}
}

func openEntry(home int64, project string, mr int64) aiv1.CompanionStatus {
	return aiv1.CompanionStatus{HomeIssueIID: home, MilestoneIID: 3, Project: project, MRIID: mr, State: aiv1.LandingWaitingRelease}
}

// An issue with companions on group/p and group/q waits for an open
// companion of another issue on either, the first one in its own order.
func TestCompanionHoldOnAnyProject(t *testing.T) {
	ctx := context.Background()
	it := &aiv1.AutopilotItem{IID: 2, State: aiv1.AutopilotItemPending}
	hold := func(a *autopilot) string {
		t.Helper()
		c, err := a.companionHold(ctx, it)
		if err != nil {
			t.Fatal(err)
		}
		if c == nil {
			return ""
		}
		return c.ref
	}
	labelled := func(a *autopilot, labels ...string) *autopilot {
		a.issues[2] = gitlab.Issue{IID: 2, Labels: labels}
		return a
	}
	both := []string{"agent-repo:group/p", "agent-repo::group/q"}

	if got := hold(labelled(queueWith(openEntry(1, "group/q", 7)), both...)); got != "group/q!7" {
		t.Fatalf("labels P and Q wait for Q's open companion, got %q", got)
	}
	if got := hold(labelled(queueWith(openEntry(1, "group/q", 7), openEntry(1, "group/p", 4)), both...)); got != "group/p!4" {
		t.Fatalf("the hold names the first in the issue's order, got %q", got)
	}
	if got := hold(labelled(queueWith(openEntry(1, "group/q", 7)), "agent-repo:group/p")); got != "" {
		t.Fatalf("a companion on P only does not wait for Q, got %q", got)
	}
	landed := openEntry(1, "group/q", 7)
	landed.State = aiv1.LandingMerged
	if got := hold(labelled(queueWith(landed, openEntry(2, "group/p", 4)), both...)); got != "" {
		t.Fatalf("a landed companion, or the issue's own, holds nothing, got %q", got)
	}

	// The task's spec.companions win over the labels.
	a := labelled(queueWith(openEntry(1, "group/q", 7)), "agent-repo:group/p")
	task := &aiv1.AgentTask{}
	task.Spec.Companions = []aiv1.CompanionSpec{{Project: "group/p"}, {Project: "Group/Q"}}
	a.tasks[2] = task
	if got := hold(a); got != "group/q!7" {
		t.Fatalf("spec.companions P and Q wait for Q, got %q", got)
	}
}

// The milestone is done only once every companion entry has landed.
func TestLandingCompanionsCountsEveryEntry(t *testing.T) {
	ctx := context.Background()
	a := queueWith(openEntry(1, "group/p", 4), openEntry(1, "group/q", 7))
	refs := func() []string {
		t.Helper()
		got, err := a.landingCompanions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := refs(); !slices.Equal(got, []string{"group/p!4", "group/q!7"}) {
		t.Fatalf("both entries keep the milestone open: %v", got)
	}
	a.project.Status.Companions[0].State = aiv1.LandingMerged
	if got := refs(); !slices.Equal(got, []string{"group/q!7"}) {
		t.Fatalf("one still open keeps it open: %v", got)
	}
	a.project.Status.Companions[1].State = aiv1.LandingClosed
	if got := refs(); len(got) != 0 {
		t.Fatalf("done once both have landed: %v", got)
	}
}

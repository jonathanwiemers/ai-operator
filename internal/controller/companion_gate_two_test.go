package controller

import (
	"slices"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

// twoCompanionGate is an autopilot env whose issue #1 has two companions,
// group/infra (A) and group/other (B), in that label order.
type twoCompanionGate struct {
	*projectEnv
	infra, other *gitlabfake.Fake
	name         string
	a, b         *gitlab.MergeRequest
}

// newTwoCompanionGate finishes #1's run with both companions pushed,
// reviewed, green and draft; mutate changes the run status before it is
// written.
func newTwoCompanionGate(t *testing.T, mutate func(*aiv1.RunStatus)) *twoCompanionGate {
	t.Helper()
	e := newAutopilotEnv(t)
	g := &twoCompanionGate{projectEnv: e}
	g.infra, g.other = withTwoCompanions(e)
	e.reconcile()
	e.reconcile()
	open := func(f *gitlabfake.Fake, project, sha string) *gitlab.MergeRequest {
		mr, err := f.CreateMergeRequest(e.ctx, project, gitlab.CreateMergeRequestOptions{
			SourceBranch: "agent/app-1-api", TargetBranch: "main", Title: "Draft: API (companion of group/app#1)"})
		if err != nil {
			t.Fatal(err)
		}
		f.MRs[mr.IID].SHA = sha
		return f.MRs[mr.IID]
	}
	g.a, g.b = open(g.infra, "group/infra", "sha-a"), open(g.other, "group/other", "sha-b")
	g.name = e.finishRun(1, "sha-api", func(r *aiv1.RunStatus) {
		r.Companions = []aiv1.CompanionRun{
			{Project: "group/infra", MRIID: g.a.IID, Branch: "agent/app-1-api", PushedSHA: "sha-a", ReviewedSHA: "sha-a"},
			{Project: "group/other", MRIID: g.b.IID, Branch: "agent/app-1-api", PushedSHA: "sha-b", ReviewedSHA: "sha-b"},
		}
		if mutate != nil {
			mutate(r)
		}
	})
	g.setCI(aiv1.CIStateSuccess, aiv1.CIStateSuccess)
	return g
}

// setCI records the companions' pipelines at their pushed heads.
func (g *twoCompanionGate) setCI(a, b aiv1.CIState) {
	g.t.Helper()
	g.patchStatus(g.name, func(s *aiv1.AgentTaskStatus) {
		s.CI.Companions = []aiv1.CompanionCI{{Project: "group/infra", SHA: "sha-a", State: a}, {Project: "group/other", SHA: "sha-b", State: b}}
	})
}

// Home and A green and reviewed, B red: no merge, a ciRed pause naming B.
func TestCompanionGateTwoSecondRed(t *testing.T) {
	g := newTwoCompanionGate(t, nil)
	g.setCI(aiv1.CIStateSuccess, aiv1.CIStateFailed)
	g.reconcile()
	g.reconcile()
	expectPause(t, g.projectEnv, aiv1.PauseCIRed, "CI of the companion group/other!1 is red")
}

// Both green, B's head not reviewed: a notReviewed pause naming B.
func TestCompanionGateTwoSecondUnreviewed(t *testing.T) {
	g := newTwoCompanionGate(t, func(r *aiv1.RunStatus) { r.Companions[1].ReviewedSHA = "sha-b-0" })
	g.reconcile()
	g.reconcile()
	expectPause(t, g.projectEnv, aiv1.PauseNotReviewed, "the companion head of #1 (group/other, sha-b) was not reviewed")
}

// B closed: a companion pause naming B; A is fine.
func TestCompanionGateTwoSecondClosed(t *testing.T) {
	g := newTwoCompanionGate(t, nil)
	g.b.State = "closed"
	g.reconcile()
	g.reconcile()
	expectPause(t, g.projectEnv, aiv1.PauseCompanion, "the companion merge request group/other!1 of #1 was closed without a merge")
}

// Both green, reviewed, open and mergeable: the home MR merges, neither
// companion does.
func TestCompanionGateTwoAllGreenMerges(t *testing.T) {
	g := newTwoCompanionGate(t, nil)
	g.reconcile()
	g.reconcile()
	if ap := g.autopilot(); !slices.Equal(g.gl.Merged, []int64{1}) || ap.Phase == aiv1.AutopilotPaused {
		t.Fatalf("the home MR merges: merged %v, %+v", g.gl.Merged, ap)
	}
	if len(g.infra.Merged)+len(g.other.Merged) != 0 {
		t.Fatalf("no companion merges with the home: %v %v", g.infra.Merged, g.other.Merged)
	}
}

// B needs a rebase: only B is rebased, and the record names B. While it is
// in flight, A's need for a rebase waits; once B's new head is taken over,
// A is rebased.
func TestCompanionGateTwoRebasesOnlyTheBlockingOne(t *testing.T) {
	g := newTwoCompanionGate(t, nil)
	g.b.DetailedMergeStatus = "need_rebase"
	g.reconcile()
	if len(g.infra.Rebased) != 0 || !slices.Equal(g.other.Rebased, []int64{g.b.IID}) {
		t.Fatalf("only B is rebased: infra %v, other %v", g.infra.Rebased, g.other.Rebased)
	}
	rb := g.tasks()[g.name].Spec.Source.CompanionRebase
	if rb == nil || rb.Project != "group/other" || rb.From != "sha-b" {
		t.Fatalf("the rebase record names B: %+v", rb)
	}

	g.b.RebaseInProgress = true
	g.a.DetailedMergeStatus = "need_rebase"
	g.reconcile()
	if len(g.infra.Rebased) != 0 {
		t.Fatalf("A waits for B's rebase in flight: %v", g.infra.Rebased)
	}

	g.b.RebaseInProgress, g.b.DetailedMergeStatus = false, "draft_status"
	g.reconcile() // B's rebased head is taken over
	b := g.tasks()[g.name].Status.Run.CompanionRun("group/other")
	if b == nil || b.PushedSHA != g.b.SHA || b.PushedSHA == "sha-b" || b.ReviewedSHA != b.PushedSHA {
		t.Fatalf("B's rebased head is taken over with its review: %+v", b)
	}
	if a := g.tasks()[g.name].Status.Run.CompanionRun("group/infra"); a.PushedSHA != "sha-a" {
		t.Fatalf("A is untouched: %+v", a)
	}
	g.reconcile() // back to working: the CI loop follows B's new head
	g.other.AddPipeline(b.PushedSHA, "agent/app-1-api", "success")
	for range 2 {
		g.reconcile()
	}
	if !slices.Equal(g.infra.Rebased, []int64{g.a.IID}) || len(g.gl.Merged) != 0 {
		t.Fatalf("A is rebased once B's rebase is done: %v", g.infra.Rebased)
	}
	if rb := g.tasks()[g.name].Spec.Source.CompanionRebase; rb.Project != "group/infra" || rb.From != "sha-a" {
		t.Fatalf("the rebase record names A now: %+v", rb)
	}
}

// An old rebase record without a project is the first companion's.
func TestCompanionRebaseOfEmptyProjectIsTheFirst(t *testing.T) {
	task := &aiv1.AgentTask{}
	task.Spec.Source.CompanionRebase = &aiv1.CompanionRebase{From: "sha-a"}
	task.Status.Run.Companions = []aiv1.CompanionRun{{Project: "group/infra", PushedSHA: "sha-a"}, {Project: "group/other", PushedSHA: "sha-b"}}
	if companionRebaseOf(task, "group/infra") == nil || companionRebaseOf(task, "group/other") != nil {
		t.Fatal("an empty record project means the first companion")
	}
	if !rebasing(task, task.Status.Run.Companions[0]) || rebasing(task, task.Status.Run.Companions[1]) {
		t.Fatal("only the first companion is rebasing")
	}
}

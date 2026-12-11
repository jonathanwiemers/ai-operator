package controller

import (
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

// withTwoCompanions routes the env's GitLab by project like withCompanion,
// with two companion projects: group/infra and group/other.
func withTwoCompanions(e *projectEnv) (infra, other *gitlabfake.Fake) {
	e.t.Helper()
	withInfraTarget(e)
	projects := gitlabfake.NewProjects(e.gl)
	infra, other = projects.Add("group/infra"), projects.Add("group/other")
	e.r.NewGitLab = func(string, string) gitlab.API { return projects }
	return infra, other
}

// pushedTo records a push of the companion head sha in project.
func (e *projectEnv) pushedTo(project, sha string) {
	e.t.Helper()
	e.patchStatus(ciTask, func(s *aiv1.AgentTaskStatus) {
		s.Run.SetCompanionRun(project, &aiv1.CompanionRun{Project: project, Branch: "agent/app-42-add-paypal-button", PushedSHA: sha, ReviewedSHA: sha})
	})
}

// compCI is the recorded CI entry of the companion in project.
func (e *projectEnv) compCI(project string) aiv1.CompanionCI {
	e.t.Helper()
	cc := e.ciTask().Status.CI.CompanionCI(project)
	if cc == nil {
		e.t.Fatalf("no CI entry for %s: %+v", project, e.ciTask().Status.CI)
	}
	return *cc
}

// Both companion pipelines are followed, each in its own entry; the loop
// waits while either is pending.
func TestCITwoCompanionsAreFollowed(t *testing.T) {
	e := newCIEnv(t, "sha1")
	infra, other := withTwoCompanions(e)
	e.pushedTo("group/infra", "isha1")
	e.pushedTo("group/other", "osha1")
	e.gl.AddPipeline("sha1", "agent/42", "success")
	ipid := infra.AddPipeline("isha1", "agent/app-42-add-paypal-button", "running")
	other.AddPipeline("osha1", "agent/app-42-add-paypal-button", "success")
	e.reconcile()
	ci := e.ciTask().Status.CI
	if len(ci.Companions) != 2 || ci.Companion != nil || ci.Done() {
		t.Fatalf("two entries, only the list, not done: %+v", ci)
	}
	if e.compCI("group/infra").State != aiv1.CIStateRunning || e.compCI("group/other").State != aiv1.CIStateSuccess {
		t.Fatalf("infra running, other green: %+v", ci.Companions)
	}
	if labels := e.gl.Labels(42); !slices.Equal(labels, []string{"agent::working"}) {
		t.Fatalf("waits in working, has %v", labels)
	}
	infra.SetPipelineStatus(ipid, "success")
	e.reconcile()
	if labels := e.gl.Labels(42); !slices.Equal(labels, []string{"agent::review"}) || e.compCI("group/infra").State != aiv1.CIStateSuccess {
		t.Fatalf("all green: review, has %v %+v", labels, e.ciTask().Status.CI)
	}
}

// A red tree is fixed in order: home first, then the companions in label
// order; the note on a red companion names it.
func TestCITwoCompanionsFixOrder(t *testing.T) {
	e := newCIEnv(t, "sha1")
	infra, other := withTwoCompanions(e)
	e.pushedTo("group/infra", "isha1")
	e.pushedTo("group/other", "osha1")
	e.gl.AddPipeline("sha1", "agent/42", "success")
	infra.AddPipeline("isha1", "agent/app-42-add-paypal-button", "success")
	opid := other.AddPipeline("osha1", "agent/app-42-add-paypal-button", "failed", failedTest())
	e.reconcile() // retried once
	other.SetPipelineStatus(opid, "failed")
	e.reconcile()
	task := e.ciTask()
	if src := task.Spec.Source; task.Spec.RunRequest != 1 || src.CIFixProject != "group/other" || src.CIFixPipelineID != opid {
		t.Fatalf("home and infra green, other red: other is fixed: %+v", src)
	}
	if e.compCI("group/other").State != aiv1.CIStateFixing || e.compCI("group/infra").State != aiv1.CIStateSuccess {
		t.Fatalf("other fixing: %+v", task.Status.CI)
	}

	// The fix round pushed home and other, both red: home first.
	e.agentPushed("sha2", 1, opid)
	e.pushedTo("group/other", "osha2")
	hpid := e.gl.AddPipeline("sha2", "agent/42", "failed", failedTest())
	opid2 := other.AddPipeline("osha2", "agent/app-42-add-paypal-button", "failed", failedTest())
	e.reconcile() // both retried
	e.gl.SetPipelineStatus(hpid, "failed")
	other.SetPipelineStatus(opid2, "failed")
	e.reconcile()
	task = e.ciTask()
	if src := task.Spec.Source; task.Spec.RunRequest != 2 || src.CIFixProject != "" || src.CIFixPipelineID != hpid {
		t.Fatalf("home is fixed before other: %+v", src)
	}

	// Home fixed; other still red and the rounds are used up.
	e.agentPushed("sha3", 2, hpid)
	e.gl.AddPipeline("sha3", "agent/42", "success")
	e.reconcile()
	if task := e.ciTask(); task.Spec.RunRequest != 2 || e.compCI("group/other").State != aiv1.CIStateFailed {
		t.Fatalf("other ends failed without a third round: %+v", task.Status.CI)
	}
	if n := e.notes(); !strings.Contains(n, "CI of the companion repository group/other is still red after 2 fix attempts") {
		t.Fatalf("the note names the red companion:\n%s", n)
	}
	if labels := e.gl.Labels(42); !slices.Equal(labels, []string{"agent::needs-input"}) {
		t.Fatalf("expected needs-input, has %v", labels)
	}
}

// A new head of one companion resets only its own entry.
func TestCINewCompanionHeadResetsOnlyItsEntry(t *testing.T) {
	e := newCIEnv(t, "sha1")
	infra, other := withTwoCompanions(e)
	e.pushedTo("group/infra", "isha1")
	e.pushedTo("group/other", "osha1")
	e.gl.AddPipeline("sha1", "agent/42", "success")
	infra.AddPipeline("isha1", "agent/app-42-add-paypal-button", "running")
	opid := other.AddPipeline("osha1", "agent/app-42-add-paypal-button", "success")
	e.reconcile()
	before := e.compCI("group/other")

	e.pushedTo("group/infra", "isha2")
	e.reconcile()
	if cc := e.compCI("group/infra"); cc.SHA != "isha2" || cc.State != aiv1.CIStatePending || cc.PipelineID != 0 {
		t.Fatalf("infra's entry starts again at its new head: %+v", cc)
	}
	if after := e.compCI("group/other"); after.SHA != "osha1" || after.State != aiv1.CIStateSuccess || after.PipelineID != opid || !after.Since.Equal(before.Since) {
		t.Fatalf("other's entry stays: %+v", after)
	}
}

// A task written before the list carries the single companion CI field: it
// is read as the one companion's entry and written back as the list.
func TestCIDeprecatedCompanionFieldMovesToTheList(t *testing.T) {
	e := newCIEnv(t, "sha1")
	infra := withCompanion(e)
	e.companionPushed(ciTask, "isha1", 0, true)
	e.gl.AddPipeline("sha1", "agent/42", "running")
	ipid := infra.AddPipeline("isha1", "agent/app-42-add-paypal-button", "success")
	e.patchStatus(ciTask, func(s *aiv1.AgentTaskStatus) {
		s.CI = &aiv1.CIStatus{SHA: "sha1", State: aiv1.CIStateRunning,
			Companion: &aiv1.CompanionCI{SHA: "isha1", State: aiv1.CIStateSuccess, PipelineID: ipid}}
	})
	e.reconcile()
	ci := e.ciTask().Status.CI
	if ci.Companion != nil || len(ci.Companions) != 1 || ci.Companions[0].Project != "group/infra" || ci.Companions[0].PipelineID != ipid {
		t.Fatalf("the single field moves to the list: %+v", ci)
	}
}

// pushedCompanions orders by spec.companions (label order), whatever order
// the run recorded them in; one without a push is left out.
func TestPushedCompanionsInLabelOrder(t *testing.T) {
	task := &aiv1.AgentTask{}
	task.Spec.Companions = []aiv1.CompanionSpec{{Project: "group/b"}, {Project: "group/a"}, {Project: "group/c"}}
	task.Status.Run.Companions = []aiv1.CompanionRun{
		{Project: "group/gone", PushedSHA: "g"}, {Project: "group/a", PushedSHA: "a"},
		{Project: "group/c"}, {Project: "Group/B", PushedSHA: "b"},
	}
	var got []string
	for _, c := range pushedCompanions(task) {
		got = append(got, c.Project)
	}
	if want := []string{"Group/B", "group/a", "group/gone"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

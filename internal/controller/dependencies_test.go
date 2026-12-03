package controller

import (
	"context"
	"fmt"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"
	clocktesting "k8s.io/utils/clock/testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/webhook"
)

const depsTaskName = "shop-dependencies"

// newDepsEnv is a project with dependencyUpdates on (mutated by mutate),
// before its first poll.
func newDepsEnv(t *testing.T, mutate func(*aiv1.DependencyUpdatesSpec)) *projectEnv {
	t.Helper()
	e := newProjectEnv(t)
	e.r.Now = func() time.Time { return e.gl.Clock }
	e.patchProject(func(p *aiv1.AgentProject) {
		p.Spec.Notify.Users = []string{"bob"}
		p.Spec.DependencyUpdates = aiv1.DependencyUpdatesSpec{Enabled: true}
		if mutate != nil {
			mutate(&p.Spec.DependencyUpdates)
		}
	})
	return e
}

// addMR adds an open MR iid on branch by author, from the project itself
// unless fork.
func (e *projectEnv) addMR(iid int64, branch, author, sha string, fork bool) *gitlab.MergeRequest {
	mr := &gitlab.MergeRequest{IID: iid, Title: fmt.Sprintf("Update %d", iid), State: "opened", SourceBranch: branch, SHA: sha,
		ProjectID: 1, SourceProjectID: 1, Author: gitlab.User{Username: author}, WebURL: fmt.Sprintf("https://gitlab.example/mr/%d", iid)}
	if fork {
		mr.SourceProjectID = 2
	}
	e.gl.MRs[iid] = mr
	return mr
}

func (e *projectEnv) deps() *aiv1.DependenciesStatus {
	e.t.Helper()
	task, ok := e.tasks()[depsTaskName]
	if !ok {
		e.t.Fatal("no Dependencies task")
	}
	if task.Status.Dependencies == nil {
		e.t.Fatal("no dependencies status")
	}
	return task.Status.Dependencies
}

func entryMRs(st *aiv1.DependenciesStatus) []int64 {
	var out []int64
	for _, e := range st.Entries {
		out = append(out, e.MR)
	}
	return out
}

func TestDependenciesTaskListsMatchingMRs(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.addMR(1, "renovate/zod-4.x", "renovate-bot", "a1", false)
	e.addMR(2, "renovate/x", "mallory", "b1", true)
	e.addMR(3, "feature/x", "alice", "c1", false)
	e.reconcile()

	task := e.tasks()[depsTaskName]
	if task.Spec.Type != aiv1.TaskTypeDependencies || task.Spec.RunRequest != 1 || len(task.Spec.Owners) != 1 || task.Spec.Owners[0] != "bob" {
		t.Fatalf("Dependencies task: %+v", task.Spec)
	}
	st := e.deps()
	if len(st.Entries) != 1 || st.LastCheck == nil {
		t.Fatalf("one entry and a last check, got %+v", st)
	}
	got := st.Entries[0]
	// Without a pipeline it is assessed at once.
	if got.MR != 1 || got.State != aiv1.DependencyAssessing || got.HeadSHA != "a1" || got.HeadSeenAt == nil || got.Author != "renovate-bot" ||
		got.Title != "Update 1" || got.SourceBranch != "renovate/zod-4.x" || got.WebURL == "" {
		t.Fatalf("entry: %+v", got)
	}
}

func TestDependenciesAuthorsFilterIgnoresCase(t *testing.T) {
	e := newDepsEnv(t, func(d *aiv1.DependencyUpdatesSpec) { d.Authors = []string{"renovate-bot"} })
	e.addMR(1, "renovate/x", "alice", "a1", false)
	e.addMR(2, "renovate/y", "Renovate-Bot", "b1", false)
	e.reconcile()
	if got := entryMRs(e.deps()); len(got) != 1 || got[0] != 2 {
		t.Fatalf("entries = %v, want only !2", got)
	}
}

func TestDependenciesNewHeadAndLeft(t *testing.T) {
	e := newDepsEnv(t, nil)
	mr := e.addMR(1, "renovate/x", "renovate-bot", "a1", false)
	e.addMR(2, "renovate/y", "renovate-bot", "b1", false)
	e.reconcile()
	// An assessed entry and a pipeline for the head.
	e.patchStatus(depsTaskName, func(s *aiv1.AgentTaskStatus) {
		for i := range s.Dependencies.Entries {
			if en := &s.Dependencies.Entries[i]; en.MR == 1 {
				en.State, en.AssessedSHA, en.Verdict, en.NoteID, en.CostUSD = aiv1.DependencyAssessed, "a1", aiv1.VerdictHarmless, 99, "0.10"
			}
		}
	})
	mr.SHA = "a2"
	mr.HeadPipeline = &gitlab.Pipeline{ID: 5, SHA: "a2", Status: "success"}
	e.gl.MRs[2].State = "merged"
	e.gl.Clock = e.gl.Clock.Add(time.Hour)

	p := e.depsPoll()
	res, err := p.checkDependencies(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res != (dependencyCheck{Open: 1, NewHead: 1}) {
		t.Fatalf("check = %+v", res)
	}
	st := e.deps()
	if len(st.Entries) != 2 {
		t.Fatalf("entries: %+v", st.Entries)
	}
	head, left := st.Entries[0], st.Entries[1]
	if head.MR != 1 || head.State != aiv1.DependencyPending || head.HeadSHA != "a2" || head.Verdict != "" || head.NoteID != 0 ||
		head.CostUSD != "" || head.AssessedSHA != "" || head.PipelineStatus != "success" || !head.HeadSeenAt.Time.Equal(e.gl.Clock) {
		t.Fatalf("new head: %+v", head)
	}
	if left.MR != 2 || left.State != aiv1.DependencyLeft || left.LeftAt == nil {
		t.Fatalf("merged MR: %+v", left)
	}

	// A pipeline of another SHA (merged results) is not the head's.
	mr.HeadPipeline = &gitlab.Pipeline{ID: 6, SHA: "merge", Status: "failed"}
	if _, err := e.depsPoll().checkDependencies(e.ctx); err != nil {
		t.Fatal(err)
	}
	if st := e.deps(); st.Entries[0].PipelineStatus != "" || st.Entries[0].State != aiv1.DependencyPending {
		t.Fatalf("pipeline of another SHA: %+v", st.Entries[0])
	}
}

func TestDependenciesKeepTheNewest20Left(t *testing.T) {
	e := newDepsEnv(t, nil)
	for i := int64(1); i <= 25; i++ {
		e.addMR(i, fmt.Sprintf("renovate/p%d", i), "renovate-bot", "s", false)
	}
	e.reconcile()
	// They leave one by one, the lowest IIDs first.
	for i := int64(1); i <= 25; i++ {
		e.gl.MRs[i].State = "closed"
		e.gl.Clock = e.gl.Clock.Add(time.Minute)
		if _, err := e.depsPoll().checkDependencies(e.ctx); err != nil {
			t.Fatal(err)
		}
	}
	st := e.deps()
	if len(st.Entries) != maxDependencyLeft || st.Entries[0].MR != 25 || st.Entries[maxDependencyLeft-1].MR != 6 {
		t.Fatalf("the newest 20 left are kept: %v", entryMRs(st))
	}
}

func TestDependenciesCheckTriggers(t *testing.T) {
	e := newDepsEnv(t, nil)
	clk := clocktesting.NewFakeClock(e.gl.Clock)
	e.r.Deliveries = webhook.NewDeliveries(clk)
	e.reconcile()
	first := e.deps().LastCheck

	// Within the fallback interval, no delivery: no new listing.
	e.addMR(1, "renovate/x", "renovate-bot", "a1", false)
	e.gl.Clock = e.gl.Clock.Add(time.Minute)
	e.reconcile()
	if st := e.deps(); len(st.Entries) != 0 || !st.LastCheck.Equal(first) {
		t.Fatalf("no check within the fallback interval: %+v", st)
	}

	// A delivery on a matching branch asks for one.
	e.r.Deliveries.RecordDependencies(types.NamespacedName{Namespace: ns, Name: "shop"})
	e.reconcile()
	if st := e.deps(); len(st.Entries) != 1 {
		t.Fatalf("a delivery triggers a check: %+v", st)
	}

	// The fallback interval triggers one too.
	e.gl.MRs[1].State = "merged"
	e.gl.Clock = e.gl.Clock.Add(aiv1.DefaultWebhookFallback)
	e.reconcile()
	if st := e.deps(); st.Entries[0].State != aiv1.DependencyLeft {
		t.Fatalf("the fallback interval triggers a check: %+v", st)
	}
}

// noListing fails a test that lists merge requests.
type noListing struct {
	gitlab.API
	t *testing.T
}

func (n noListing) ListOpenMergeRequests(context.Context, string) ([]gitlab.MergeRequest, error) {
	n.t.Error("merge requests listed while dependencyUpdates is off")
	return nil, nil
}

func TestDependenciesTaskFollowsEnabled(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.reconcile()
	if _, ok := e.tasks()[depsTaskName]; !ok {
		t.Fatal("no Dependencies task while enabled")
	}
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.DependencyUpdates.Enabled = false })
	gl := e.gl
	e.r.NewGitLab = func(string, string) gitlab.API { return noListing{API: gl, t: t} }
	e.reconcile()
	if _, ok := e.tasks()[depsTaskName]; ok {
		t.Fatal("switched off, the Dependencies task is deleted")
	}
	e.reconcile()
	if _, ok := e.tasks()[depsTaskName]; ok {
		t.Fatal("no Dependencies task while off")
	}
}

func TestDependenciesOwnersFollowTheQueue(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.reconcile()
	// The queue stays off; its owners still count.
	e.patchProject(func(p *aiv1.AgentProject) {
		p.Spec.LooseIssues.Owners, p.Spec.LooseIssues.OwnerSubjects = []string{"carol"}, []string{"carol@example.com"}
	})
	e.reconcile()
	task := e.tasks()[depsTaskName]
	if len(task.Spec.Owners) != 1 || task.Spec.Owners[0] != "carol" || len(task.Spec.OwnerSubjects) != 1 || task.Spec.OwnerSubjects[0] != "carol@example.com" {
		t.Fatalf("owners follow looseIssues: %+v", task.Spec)
	}
}

// depsPoll is a poll with its Dependencies task synced, ready to check.
func (e *projectEnv) depsPoll() *projectPoll {
	e.t.Helper()
	p := e.projectPoll()
	if err := p.syncDependenciesTask(e.ctx); err != nil || p.depsTask == nil {
		e.t.Fatalf("syncing the Dependencies task: %v", err)
	}
	return p
}

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// mrReads records the merge requests read one by one and fails those in fail.
type mrReads struct {
	gitlab.API
	fail map[int64]error
	read []int64
}

func (m *mrReads) GetMergeRequest(ctx context.Context, project string, iid int64) (*gitlab.MergeRequest, error) {
	m.read = append(m.read, iid)
	if err := m.fail[iid]; err != nil {
		return nil, err
	}
	return m.API.GetMergeRequest(ctx, project, iid)
}

func (e *projectEnv) recordReads() *mrReads {
	m := &mrReads{API: e.gl, fail: map[int64]error{}}
	e.r.NewGitLab = func(string, string) gitlab.API { return m }
	return m
}

// pending45 hands !45 over, so its issue is pending and due to start on the
// next poll, before the #350 a comment takes there.
func pending45(t *testing.T) (*projectEnv, *gitlab.MergeRequest, int64) {
	t.Helper()
	e, mr := newHandoverEnv(t, false)
	e.gl.Users = []gitlab.User{alice, bob}
	e.assess45(aiv1.VerdictHarmless, "")
	e.reconcile()
	iid := e.entry45().Issue
	if it := e.looseItem(iid); it.State != aiv1.AutopilotItemPending {
		t.Fatalf("setup: %+v", it)
	}
	e.gl.AddIssue(350, "Other")
	e.gl.AddNote(e.queue().Status.Autopilot.TrackingIssueIID, bob, "/agent take #350")
	return e, mr, iid
}

// hasRun reports whether iid was handed to the agent.
func (e *projectEnv) hasRun(iid int64) bool {
	for _, task := range e.tasks() {
		if task.Spec.Issue != nil && task.Spec.Issue.IID == iid {
			return true
		}
	}
	return e.gl.Issues[iid].HasLabel("agent::ready")
}

// dropEntries forgets every Dependencies entry.
func (e *projectEnv) dropEntries() {
	e.patchStatus(depsTaskName, func(s *aiv1.AgentTaskStatus) { s.Dependencies.Entries = nil })
}

func TestLooseStartFinishesAnUpdateThatEnded(t *testing.T) {
	for _, state := range []string{"merged", "closed", "gone"} {
		t.Run(state, func(t *testing.T) {
			e, mr, iid := pending45(t)
			mr.State = state
			if state == "gone" {
				delete(e.gl.MRs, 45)
			}
			listed := e.deps().LastCheck
			e.reconcile()
			if !e.deps().LastCheck.Equal(listed) {
				t.Fatal("no listing in between")
			}
			e.wantFinished(iid, state == "merged") // with the entry, in the same poll
			if e.entry45().State != aiv1.DependencyLeft {
				t.Fatalf("entry: %+v", e.entry45())
			}
			if it := e.looseItem(350); it.State != aiv1.AutopilotItemActive {
				t.Fatalf("the next one starts in the same poll: %+v", it)
			}
			e.reconcile()
			if e.hasRun(iid) {
				t.Fatal("no run for a finished update")
			}
			e.wantFinished(iid, state == "merged") // once
		})
	}
}

func TestLooseStartOfAnOpenUpdate(t *testing.T) {
	e, _, iid := pending45(t)
	m := e.recordReads()
	e.reconcile()
	if it := e.looseItem(iid); it.State != aiv1.AutopilotItemActive || !e.hasRun(iid) {
		t.Fatalf("starts as before: %+v", it)
	}
	if !slices.Equal(m.read, []int64{45}) {
		t.Fatalf("one read per start: %v", m.read)
	}
}

func TestLooseStartHoldsBackOnlyTheUnclearUpdate(t *testing.T) {
	for name, block := range map[string]func(*projectEnv, *gitlab.MergeRequest, *mrReads, int64) (undo func()){
		"locked": func(_ *projectEnv, mr *gitlab.MergeRequest, _ *mrReads, _ int64) func() {
			mr.State = "locked"
			return func() { mr.State = "merged" }
		},
		"failed read": func(_ *projectEnv, mr *gitlab.MergeRequest, m *mrReads, _ int64) func() {
			mr.State, m.fail[45] = "merged", errors.New("boom")
			return func() { delete(m.fail, 45) }
		},
		"failed finish": func(e *projectEnv, mr *gitlab.MergeRequest, _ *mrReads, iid int64) func() {
			mr.State, e.gl.UpdateErrors = "merged", map[int64]error{iid: errors.New("boom")}
			return func() { e.gl.UpdateErrors = nil }
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, mr, iid := pending45(t)
			e.patchProject(func(p *aiv1.AgentProject) { p.Spec.LooseIssues.MaxParallel = 2 })
			undo := block(e, mr, e.recordReads(), iid)
			e.reconcile()
			if it := e.looseItem(iid); it.State != aiv1.AutopilotItemPending || e.hasRun(iid) || e.gl.Issues[iid].State != "opened" {
				t.Fatalf("not started: %+v", it)
			}
			if it := e.looseItem(350); it.State != aiv1.AutopilotItemActive {
				t.Fatalf("the other one starts: %+v", it)
			}
			undo()
			e.reconcile()
			e.wantFinished(iid, true)
		})
	}
}

func TestLooseStartReadsNoMergeRequestWithoutNeed(t *testing.T) {
	t.Run("not an update", func(t *testing.T) {
		e, tracking := newLooseCommandEnv(t)
		e.gl.AddIssue(350, "Update zod (Renovate !45)")
		m := e.recordReads()
		e.sayLoose(tracking, bob, "/agent take #350")
		if it := e.looseItem(350); it.State != aiv1.AutopilotItemActive || len(m.read) != 0 {
			t.Fatalf("%+v, read %v", it, m.read)
		}
	})
	t.Run("no free slot", func(t *testing.T) {
		e, _, iid := pending45(t)
		e.patchStatus(queueTaskName, func(s *aiv1.AgentTaskStatus) {
			s.Autopilot.Items = append([]aiv1.AutopilotItem{{IID: 350, State: aiv1.AutopilotItemActive, TakenBy: "@bob"}}, s.Autopilot.Items...)
		})
		m := e.recordReads()
		e.reconcile()
		if it := e.looseItem(iid); it.State != aiv1.AutopilotItemPending || slices.Contains(m.read, 45) {
			t.Fatalf("%+v, read %v", it, m.read)
		}
	})
}

// A person's issue that copies the marker is an ordinary issue.
func TestLooseStartOfAPersonsIssueWithTheMarker(t *testing.T) {
	e, mr, iid := pending45(t)
	e.gl.Issues[iid].Author = gitlab.User{ID: 5, Username: "alice"}
	e.dropEntries()
	e.end45(mr, "merged") // the poll lists too
	m := e.recordReads()
	e.reconcile()
	if it := e.looseItem(iid); it.State != aiv1.AutopilotItemActive || e.gl.Issues[iid].State != "opened" || slices.Contains(m.read, 45) {
		t.Fatalf("starts and stays open: %+v %s, read %v", it, e.gl.Issues[iid].State, m.read)
	}
}

func TestFinishQueuedIssueWithoutAnEntry(t *testing.T) {
	for _, item := range []string{"pending", "held"} {
		for _, state := range []string{"merged", "closed", "opened", "failed read"} {
			t.Run(item+" "+state, func(t *testing.T) {
				e, mr := newHandoverEnv(t, false)
				var iid int64
				var agent *gitlab.MergeRequest
				if item == "held" {
					iid = e.queue45()
					agent = e.agentMR45(iid, false)
					e.hold45(iid)
				} else { // #350 has the only slot
					e.gl.Users = []gitlab.User{alice, bob}
					e.gl.AddIssue(350, "Other")
					e.sayLoose(e.queue().Status.Autopilot.TrackingIssueIID, bob, "/agent take #350")
					e.assess45(aiv1.VerdictHarmless, "")
					e.reconcile()
					iid = e.entry45().Issue
				}
				e.dropEntries()
				m := e.recordReads()
				before := e.looseItem(iid)
				if state == "failed read" {
					m.fail[45] = errors.New("boom")
					e.end45(mr, "merged")
					e.reconcileFailing()
				} else {
					mr.State = state
					e.reconcile()
					if got := e.looseItem(iid); got.State != before.State || slices.Contains(m.read, 45) {
						t.Fatalf("only on a poll that lists: %+v, read %v", got, m.read)
					}
					e.end45(mr, state)
					e.reconcile()
				}
				is, it := e.gl.Issues[iid], e.looseItem(iid)
				if state == "opened" || state == "failed read" {
					if is.State != "opened" || it.State != before.State || (it.Hold == nil) != (before.Hold == nil) || marked(botComments(e, iid)) != 0 {
						t.Fatalf("untouched: %s %+v", is.State, it)
					}
					return
				}
				want := aiv1.AutopilotItemLeft
				if state == "merged" {
					want = merged
				}
				if is.State != "closed" || is.HasLabel("agent::done") != (state == "merged") || it.State != want || it.Hold != nil || marked(botComments(e, iid)) != 1 || len(e.left45(iid)) != 1 {
					t.Fatalf("finished: %s %v %+v %q", is.State, is.Labels, it, e.left45(iid))
				}
				if agent != nil && agent.State != "closed" {
					t.Fatalf("agent's MR: %s", agent.State)
				}
			})
		}
	}
}

// An entry says queued although its item is through or gone.
func TestLandedCorrectsAQueuedEntry(t *testing.T) {
	for _, item := range []string{"merged", "gone"} {
		for _, state := range []string{"opened", "merged", "closed"} {
			t.Run(fmt.Sprintf("item %s, renovate %s", item, state), func(t *testing.T) {
				e, mr := newHandoverEnv(t, false)
				iid := e.queue45()
				e.endRun45(iid, 0)
				e.patchStatus(queueTaskName, func(s *aiv1.AgentTaskStatus) {
					i := slices.IndexFunc(s.Autopilot.Items, func(it aiv1.AutopilotItem) bool { return it.IID == iid })
					if item == "gone" {
						s.Autopilot.Items = slices.Delete(s.Autopilot.Items, i, i+1)
						return
					}
					s.Autopilot.Items[i].State, s.Autopilot.Items[i].MergeRequestIID = merged, 0
				})
				if item == "gone" { // while the issue is open, nothing says it is through
					e.end45(mr, "opened")
					e.reconcile()
					if en := e.entry45(); en.Handover != aiv1.HandoverQueued {
						t.Fatalf("open issue: %+v", en)
					}
				}
				e.gl.Issues[iid].State = "closed"
				e.end45(mr, state)
				e.reconcile()
				en := e.entry45()
				want := map[string]aiv1.DependencyHandover{"opened": aiv1.HandoverWaiting, "merged": aiv1.HandoverMerged, "closed": aiv1.HandoverClosed}[state]
				reason := ""
				if state == "opened" {
					reason = fmt.Sprintf("#%d was closed, but !45 is still open", iid)
				}
				if en.Handover != want || en.WaitingReason != reason || (en.LandedMR == 45) != (state == "merged") {
					t.Fatalf("entry: %+v", en)
				}
			})
		}
	}
}

func TestFinishThenReopenStartsOver(t *testing.T) {
	for _, listed := range []bool{true, false} {
		t.Run(fmt.Sprintf("listed while closed %v", listed), func(t *testing.T) {
			e, mr, old := pending45(t)
			if listed {
				e.end45(mr, "closed")
			} else {
				mr.State = "closed"
			}
			e.reconcile()
			e.wantFinished(old, false)

			e.end45(mr, "opened")
			e.reconcile()
			if en := e.entry45(); en.State == aiv1.DependencyLeft || en.Issue != 0 || en.Handover != "" {
				t.Fatalf("a new entry: %+v", en)
			}
			e.assess45(aiv1.VerdictHarmless, "")
			e.reconcile()
			en := e.entry45()
			if en.Issue == 0 || en.Issue == old || en.Handover != aiv1.HandoverQueued || e.gl.Issues[en.Issue].State != "opened" {
				t.Fatalf("a new issue: %+v", en)
			}
			if e.gl.Issues[old].State != "closed" {
				t.Fatal("the finished issue stays closed")
			}
		})
	}
}

// leftEntry is an entry of !mr that left at min minutes, queued with an
// issue if unfinished.
func leftEntry(e *projectEnv, mr, minute int64, unfinished bool) aiv1.DependencyEntry {
	at := metav1.NewTime(e.gl.Clock.Add(time.Duration(minute) * time.Minute))
	en := aiv1.DependencyEntry{MR: mr, State: aiv1.DependencyLeft, LeftAt: &at}
	if unfinished {
		en.Issue, en.Handover = 1000+mr, aiv1.HandoverQueued
	}
	return en
}

func (e *projectEnv) checkWith(entries []aiv1.DependencyEntry) []aiv1.DependencyEntry {
	e.t.Helper()
	e.patchStatus(depsTaskName, func(s *aiv1.AgentTaskStatus) { s.Dependencies.Entries = entries })
	if _, err := e.depsPoll().checkDependencies(e.ctx); err != nil {
		e.t.Fatal(err)
	}
	return e.deps().Entries
}

func TestDependenciesKeepUnfinishedLeft(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.reconcile()
	var entries []aiv1.DependencyEntry
	for i := int64(1); i <= 25; i++ {
		entries = append(entries, leftEntry(e, i, i, i == 1))
	}
	got := e.checkWith(entries)
	if len(got) != maxDependencyLeft || got[0].MR != 25 || got[18].MR != 7 || got[19].MR != 1 {
		t.Fatalf("the old unfinished one and the newest 19: %v", entryMRs(e.deps()))
	}
	entries[0].Handover = aiv1.HandoverMerged // finished
	if got := e.checkWith(entries); len(got) != maxDependencyLeft || got[19].MR != 6 {
		t.Fatalf("finished, it goes: %v", entryMRs(e.deps()))
	}
}

func TestDependenciesNeverExceedTheStatusLimit(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.reconcile()
	for i := int64(1); i <= 180; i++ {
		e.addMR(i, fmt.Sprintf("renovate/p%d", i), "renovate-bot", "s", false)
	}
	var entries []aiv1.DependencyEntry
	for i := int64(201); i <= 230; i++ { // 25 unfinished, the newest 5 finished
		entries = append(entries, leftEntry(e, i, i, i <= 225))
	}
	got := e.checkWith(entries)
	left := 0
	for _, en := range got {
		if en.State == aiv1.DependencyLeft {
			left++
			if !unfinishedUpdate(en) {
				t.Fatalf("a finished one gives way first: %+v", en)
			}
		}
	}
	if len(got) != maxDependencyEntries || left != 25 || got[0].MR != 180 {
		t.Fatalf("%d entries, %d left, first !%d", len(got), left, got[0].MR)
	}
}

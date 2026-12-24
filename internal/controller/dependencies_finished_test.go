package controller

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

// agentMR45 is the agent's open draft !50 for !45 and its queue issue iid. The
// issue's run is over and named it, unless busy: it runs and named none.
func (e *projectEnv) agentMR45(iid int64, busy bool) *gitlab.MergeRequest {
	e.t.Helper()
	mr := e.addMR(50, naming.DependencyBranch(45), e.gl.Bot.Username, headA, false)
	mr.Author, mr.Draft, mr.DetailedMergeStatus = e.gl.Bot, true, "draft_status"
	if !busy {
		e.endRun45(iid, 50)
	}
	return mr
}

// endRun45 ends the run of iid, which named the merge request mr (0: none).
func (e *projectEnv) endRun45(iid, mr int64) {
	e.t.Helper()
	name := e.taskOf(iid)
	req := e.task(name).Spec.RunRequest
	e.patchStatus(name, func(s *aiv1.AgentTaskStatus) {
		s.Run.ObservedRunRequest, s.Run.ActiveRunRequest, s.Run.MergeRequestIID = req, 0, mr
	})
}

// hold45 holds iid's queue item.
func (e *projectEnv) hold45(iid int64) {
	e.t.Helper()
	e.patchStatus(queueTaskName, func(s *aiv1.AgentTaskStatus) {
		for i := range s.Autopilot.Items {
			if it := &s.Autopilot.Items[i]; it.IID == iid {
				it.Hold = &aiv1.ItemHold{Kind: aiv1.PauseNotReviewed, Reason: "the head was not reviewed"}
			}
		}
	})
	e.gl.SetLabels(iid, "ai-generated", "agent::needs-input", "agent-blocked::other")
}

// end45 ends Renovate's !45 with state and makes the next poll list it.
func (e *projectEnv) end45(mr *gitlab.MergeRequest, state string) {
	mr.State = state
	e.gl.Clock = e.gl.Clock.Add(aiv1.DefaultWebhookFallback)
}

// marked counts the notes with the finished marker of !45.
func marked(bodies []string) int {
	n := 0
	for _, b := range bodies {
		if strings.Contains(b, marker.DependencyFinished(45)) {
			n++
		}
	}
	return n
}

// left45 are the tracking issue's lines about iid leaving the queue.
func (e *projectEnv) left45(iid int64) []string {
	var out []string
	for _, b := range botComments(e, e.queue().Status.Autopilot.TrackingIssueIID) {
		if strings.Contains(b, fmt.Sprintf("↩️ #%d left the queue", iid)) {
			out = append(out, b)
		}
	}
	return out
}

// wantFinished checks the issue, its notes, the queue item and the entry of
// !45 once it was merged or else closed.
func (e *projectEnv) wantFinished(iid int64, wasMerged bool) {
	e.t.Helper()
	is, it, en := e.gl.Issues[iid], e.looseItem(iid), e.entry45()
	if is.State != "closed" || is.HasLabel("agent::done") != wasMerged || marked(botComments(e, iid)) != 1 {
		e.t.Fatalf("issue: %s %v %q", is.State, is.Labels, botComments(e, iid))
	}
	for _, l := range is.Labels {
		if l != "ai-generated" && l != "agent::done" {
			e.t.Fatalf("label %s left: %v", l, is.Labels)
		}
	}
	ended := "Renovate !45 was closed"
	if wasMerged {
		ended = "Renovate !45 was merged"
		if it.State != merged || it.MergeRequestIID != 45 || en.Handover != aiv1.HandoverMerged || en.LandedMR != 45 {
			e.t.Fatalf("merged: item %+v entry %+v", it, en)
		}
	} else if it.State != aiv1.AutopilotItemLeft || it.LeftReason != ended || en.Handover != aiv1.HandoverClosed || en.LandedMR != 0 || en.ClosedBy != "" {
		e.t.Fatalf("closed: item %+v entry %+v", it, en)
	}
	if it.Hold != nil || it.ReadyAt != nil || en.WaitingReason != "" || en.WaitingSince != nil {
		e.t.Fatalf("nothing waits: item %+v entry %+v", it, en)
	}
	if got := e.left45(iid); len(got) != 1 || !strings.HasSuffix(got[0], "left the queue: "+ended+".") {
		e.t.Fatalf("tracking: %q", got)
	}
}

func TestFinishEndsTheIssueInEveryState(t *testing.T) {
	for _, state := range []string{"merged", "closed"} {
		for _, item := range []string{"pending", "active", "held"} {
			t.Run(state+" "+item, func(t *testing.T) {
				e, mr := newHandoverEnv(t, false)
				tracking := e.queue().Status.Autopilot.TrackingIssueIID
				e.gl.Users = []gitlab.User{alice, bob}
				e.gl.AddIssue(350, "Other")
				var iid int64
				var agent *gitlab.MergeRequest
				if item == "pending" { // #350 has the only slot
					e.sayLoose(tracking, bob, "/agent take #350")
					e.assess45(aiv1.VerdictHarmless, "")
					e.reconcile()
					e.reconcile()
					iid = e.entry45().Issue
				} else {
					iid = e.queue45()
					agent = e.agentMR45(iid, false)
					e.sayLoose(tracking, bob, "/agent take #350")
				}
				if item == "held" {
					e.hold45(iid)
					e.reconcile()
				}
				before := e.looseItem(iid)
				if want := item == "pending"; (before.State == aiv1.AutopilotItemPending) != want || (before.Hold != nil) != (item == "held") {
					t.Fatalf("setup: %+v", before)
				}
				e.end45(mr, state)
				e.reconcile()
				e.wantFinished(iid, state == "merged")
				if agent != nil {
					if got := e.mrNotes(50); agent.State != "closed" || len(got) != 1 || marked(got) != 1 || !strings.Contains(got[0], "Renovate !45 was "+state) {
						t.Fatalf("agent's MR: %s %q", agent.State, got)
					}
				}
				e.reconcile()
				if it := e.looseItem(350); it.State != aiv1.AutopilotItemActive {
					t.Fatalf("the slot is free: %+v", it)
				}
				e.wantFinished(iid, state == "merged") // once
			})
		}
	}
}

func TestFinishGoneMergeRequestCountsAsClosed(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	iid := e.queue45()
	e.endRun45(iid, 0)
	e.end45(mr, "closed")
	delete(e.gl.MRs, 45)
	e.reconcile()
	e.wantFinished(iid, false)
}

// The agent's own commits do not keep the issue, and the dependencies the
// fix bumped keep their merge requests: the fix did not land.
func TestFinishLeavesTheBumpedDependencies(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	other := e.addMR(46, "renovate/types-node-22.x", "renovate-bot", headA, false)
	other.Title = "Update dependency @types/node to v22"
	if _, err := e.depsPoll().checkDependencies(e.ctx); err != nil {
		t.Fatal(err)
	}
	iid := e.queue45()
	agent := e.agentMR45(iid, false)
	e.patchStatus(e.taskOf(iid), func(s *aiv1.AgentTaskStatus) {
		s.Run.Dependency = &aiv1.DependencyRunReport{OwnLines: 20, Bumped: []string{"@types/node"}}
	})
	e.end45(mr, "merged")
	e.reconcile()
	e.wantFinished(iid, true)
	if agent.State != "closed" || other.State != "opened" || len(e.gl.MRNotes[46]) != 0 || e.entryOf(46).Handover == aiv1.HandoverSuperseded {
		t.Fatalf("agent %s, !46 %s %q %+v", agent.State, other.State, e.mrNotes(46), e.entryOf(46))
	}
}

func TestFinishClosesADraftThatShowsUpLate(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	iid := e.queue45()
	if task := e.task(e.taskOf(iid)); !runBusy(task) {
		t.Fatalf("the run is busy: %+v", task.Status.Run)
	}
	e.end45(mr, "merged")
	e.reconcile()
	if en := e.entry45(); e.gl.Issues[iid].State != "closed" || e.looseItem(iid).State != merged || !unfinishedUpdate(en) {
		t.Fatalf("issue and item end, the entry waits: %+v", en)
	}
	agent := e.agentMR45(iid, true)
	e.reconcile()
	if agent.State != "closed" || marked(e.mrNotes(50)) != 1 {
		t.Fatalf("late draft: %s %q", agent.State, e.mrNotes(50))
	}
	e.wantFinished(iid, true)
}

func TestFinishLandsAMergedFix(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	iid := e.queue45()
	e.hold45(iid) // the queue does not see the merge itself
	agent := e.agentMR45(iid, false)
	agent.State = "merged"
	e.end45(mr, "merged")
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverMerged || en.LandedMR != 50 {
		t.Fatalf("entry: %+v", en)
	}
	if it := e.looseItem(iid); it.State != merged || it.MergeRequestIID != 50 || marked(botComments(e, iid)) != 0 || e.gl.Issues[iid].State != "closed" {
		t.Fatalf("normal landing: %+v %q", it, botComments(e, iid))
	}
}

func TestFinishWaitsWhileTheFixIsMerged(t *testing.T) {
	for _, lane := range []bool{true, false} {
		t.Run(fmt.Sprintf("lane %v", lane), func(t *testing.T) {
			e, mr := newHandoverEnv(t, false)
			iid := e.queue45()
			agent := e.agentMR45(iid, false)
			mr.State = "merged"
			p := e.depsPoll()
			for i := range p.depsTask.Status.Dependencies.Entries {
				p.depsTask.Status.Dependencies.Entries[i].State = aiv1.DependencyLeft
			}
			p.queueTask = p.findQueueTask()
			if lane {
				p.queueTask.Status.Autopilot.Landing = iid
			} else {
				agent.State = "locked"
			}
			if err := p.finishDependencies(e.ctx); err != nil {
				t.Fatal(err)
			}
			if en := p.depsTask.Status.Dependencies.Entries[0]; !unfinishedUpdate(en) || e.gl.Issues[iid].State != "opened" || agent.State == "closed" || len(e.gl.MRNotes[50]) != 0 {
				t.Fatalf("changed: %+v %s", en, agent.State)
			}
		})
	}
}

func TestFinishRetriesWithoutASecondNote(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	iid := e.queue45()
	agent := e.agentMR45(iid, false)
	e.end45(mr, "merged")
	boom := errors.New("boom")
	check := func(what string) {
		t.Helper()
		if en := e.entry45(); !unfinishedUpdate(en) || e.gl.Issues[iid].State != "opened" || finished(e.looseItem(iid)) {
			t.Fatalf("%s: %+v", what, en)
		}
		task := e.tasks()[depsTaskName]
		if !dependenciesWork(&task, e.gl.Clock) {
			t.Fatalf("%s: a full sync is due", what)
		}
	}
	e.gl.MRUpdateErrors = map[int64]error{50: boom}
	e.reconcileFailing()
	check("the agent's MR does not close")
	e.gl.MRUpdateErrors, e.gl.UpdateErrors = nil, map[int64]error{iid: boom}
	e.reconcileFailing()
	check("the issue does not close")
	if agent.State != "closed" {
		t.Fatal("the agent's MR closes first")
	}
	e.gl.UpdateErrors = nil
	e.reconcile() // no new listing is due
	e.wantFinished(iid, true)
	if got := e.mrNotes(50); marked(got) != 1 {
		t.Fatalf("one note: %q", got)
	}
	task := e.tasks()[depsTaskName]
	for _, en := range task.Status.Dependencies.Entries {
		if unfinishedUpdate(en) {
			t.Fatalf("read again: %+v", en)
		}
	}
}

func TestFinishLeavesOtherIssuesAlone(t *testing.T) {
	for name, change := range map[string]func(*gitlab.Issue){
		"by a person":    func(is *gitlab.Issue) { is.Author = gitlab.User{ID: 5, Username: "alice"} },
		"without marker": func(is *gitlab.Issue) { is.Description = "mentions !45" },
		"in a milestone": func(is *gitlab.Issue) { is.Milestone = &gitlab.Milestone{ID: 9, IID: 9, Title: "Next"} },
	} {
		t.Run(name, func(t *testing.T) {
			e, mr := newHandoverEnv(t, false)
			iid := e.queue45()
			agent := e.agentMR45(iid, false)
			change(e.gl.Issues[iid])
			e.end45(mr, "merged")
			e.reconcile()
			if is := e.gl.Issues[iid]; is.State != "opened" || marked(botComments(e, iid)) != 0 || agent.State != "opened" || len(e.gl.MRNotes[50]) != 0 {
				t.Fatalf("touched: %s %q, !50 %s", is.State, botComments(e, iid), agent.State)
			}
			if en := e.entry45(); en.Handover != aiv1.HandoverMerged || en.LandedMR != 45 {
				t.Fatalf("the entry still ends: %+v", en)
			}
		})
	}
}

// Only the bot's merge request from the agent's branch in the project itself
// is closed.
func TestFinishLeavesOtherMergeRequestsAlone(t *testing.T) {
	for name, change := range map[string]func(*gitlab.MergeRequest){
		"by a person":    func(mr *gitlab.MergeRequest) { mr.Author = gitlab.User{ID: 5, Username: "alice"} },
		"other branch":   func(mr *gitlab.MergeRequest) { mr.SourceBranch = "agent/other" },
		"from a fork":    func(mr *gitlab.MergeRequest) { mr.SourceProjectID = 2 },
		"another update": func(mr *gitlab.MergeRequest) { mr.SourceBranch = naming.DependencyBranch(4) },
	} {
		t.Run(name, func(t *testing.T) {
			e, mr := newHandoverEnv(t, false)
			iid := e.queue45()
			agent := e.agentMR45(iid, false)
			change(agent)
			e.end45(mr, "closed")
			e.reconcile()
			e.wantFinished(iid, false)
			if agent.State != "opened" || len(e.gl.MRNotes[50]) != 0 {
				t.Fatalf("!50: %s %q", agent.State, e.mrNotes(50))
			}
		})
	}
}

func TestFinishWithTheQueueOff(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	iid := e.queue45()
	agent := e.agentMR45(iid, false)
	e.setLoose(false)
	e.reconcile()
	reason := e.looseItem(iid).LeftReason
	e.end45(mr, "merged")
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverMerged || en.LandedMR != 45 || e.gl.Issues[iid].State != "closed" || agent.State != "closed" {
		t.Fatalf("entry %+v, issue %s, !50 %s", en, e.gl.Issues[iid].State, agent.State)
	}
	if it := e.looseItem(iid); it.State != aiv1.AutopilotItemLeft || it.LeftReason != reason || len(e.left45(iid)) != 0 {
		t.Fatalf("the queue is not written: %+v", it)
	}
}

// R3: an issue closed as done by hand landed only in a merged merge request.
func TestLandedIssueClosedByHand(t *testing.T) {
	for _, agentState := range []string{"none", "opened", "closed", "merged"} {
		for _, state := range []string{"opened", "merged"} {
			t.Run(fmt.Sprintf("agent %s, renovate %s", agentState, state), func(t *testing.T) {
				e, mr := newHandoverEnv(t, false)
				iid := e.queue45()
				if agentState == "none" {
					e.endRun45(iid, 0)
				} else {
					agent := e.agentMR45(iid, false)
					e.reconcile() // the item records it
					agent.State = agentState
				}
				notes := len(e.gl.MRNotes[45])
				is := e.gl.Issues[iid]
				is.State, is.Labels = "closed", []string{"ai-generated", "agent::done"}
				mr.State = state // not listed yet
				e.reconcile()
				en := e.entry45()
				switch {
				case agentState == "merged":
					if en.Handover != aiv1.HandoverMerged || en.LandedMR != 50 {
						t.Fatalf("landed: %+v", en)
					}
					return
				case state == "merged":
					if en.Handover != aiv1.HandoverMerged || en.LandedMR != 45 {
						t.Fatalf("merged by itself: %+v", en)
					}
				default:
					want := fmt.Sprintf("#%d was closed, but !45 is still open", iid)
					if en.Handover != aiv1.HandoverWaiting || en.WaitingReason != want || en.WaitingSince == nil {
						t.Fatalf("waits: %+v", en)
					}
					e.reconcile()
					if got := e.entry45(); mr.State != "opened" || !got.WaitingSince.Equal(en.WaitingSince) {
						t.Fatalf("stays: %s %+v", mr.State, got)
					}
					// It ends later: the entry too.
					e.end45(mr, "closed")
					e.reconcile()
					if en := e.entry45(); en.Handover != aiv1.HandoverClosed || en.LandedMR != 0 || en.WaitingReason != "" {
						t.Fatalf("closed later: %+v", en)
					}
				}
				if len(e.gl.MRNotes[45]) != notes || slices.ContainsFunc(e.mrNotes(45), func(b string) bool { return strings.Contains(b, "Landed in") }) {
					t.Fatalf("notes on !45: %q", e.mrNotes(45))
				}
			})
		}
	}
}

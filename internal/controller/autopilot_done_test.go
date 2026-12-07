package controller

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

// syncGitLab records, in order, the GitLab calls of the autopilot sync
// (syncAutopilot) that list the milestone's issues, close milestones or
// post the closing comment. The project's other syncs are not recorded.
type syncGitLab struct {
	*gitlabfake.Fake
	calls []string
}

func (g *syncGitLab) record(call string) {
	pc := make([]uintptr, 32)
	frames := runtime.CallersFrames(pc[:runtime.Callers(3, pc)])
	for f, more := frames.Next(); ; f, more = frames.Next() {
		if strings.HasSuffix(f.Function, ".(*AgentProjectReconciler).syncAutopilot") {
			g.calls = append(g.calls, call)
			return
		}
		if !more {
			return
		}
	}
}

func (g *syncGitLab) ListIssues(ctx context.Context, project string, opts gitlab.ListIssuesOptions) ([]gitlab.Issue, error) {
	g.record("ListIssues")
	return g.Fake.ListIssues(ctx, project, opts)
}

func (g *syncGitLab) CloseMilestone(ctx context.Context, project string, id int64) error {
	g.record(fmt.Sprintf("CloseMilestone %d", id))
	return g.Fake.CloseMilestone(ctx, project, id)
}

func (g *syncGitLab) CreateIssueNote(ctx context.Context, project string, iid int64, body string) (*gitlab.Note, error) {
	if strings.Contains(body, "🏁") {
		g.record(fmt.Sprintf("🏁 #%d", iid))
	}
	return g.Fake.CreateIssueNote(ctx, project, iid, body)
}

func (g *syncGitLab) count(call string) int {
	n := 0
	for _, c := range g.calls {
		if c == call {
			n++
		}
	}
	return n
}

// newDoneFollowUpsEnv is a done autopilot milestone with its issues closed
// whose retrospective has two open follow-ups, pinned to alice, and an hour
// of its window gone. The GitLab calls are recorded from here on.
func newDoneFollowUpsEnv(t *testing.T) (*projectEnv, *syncGitLab, gitlab.Note) {
	t.Helper()
	e := newPilotEnv(t)
	doneAndClosed(e)
	posted := metav1.NewTime(e.gl.Clock)
	note := e.gl.AddNote(e.autopilot().TrackingIssueIID, e.gl.Bot, "🧭 **Retrospective**\n\n1. Docs\n2. Flaky test\n"+marker.Retrospective)
	retroDone(e, aiv1.PilotRetrospective{NoteID: note.ID, PostedAt: &posted, OwnerIDs: []int64{alice.ID},
		FollowUps: []aiv1.PilotFollowUp{{Title: "Docs", Body: "Write them."}, {Title: "Flaky test"}}})
	e.gl.Clock = e.gl.Clock.Add(time.Hour)
	gl := &syncGitLab{Fake: e.gl}
	e.r.NewGitLab = func(string, string) gitlab.API { return gl }
	return e, gl, note
}

func TestDoneMilestoneWithOpenFollowUpsTakesTheFullSync(t *testing.T) {
	e, gl, _ := newDoneFollowUpsEnv(t)
	for range 2 {
		gl.calls = nil
		e.gl.Clock = e.gl.Clock.Add(2 * time.Minute)
		e.reconcile()
		if gl.count("ListIssues") != 1 || e.gl.Milestones[0].State == "closed" {
			t.Fatalf("every poll lists the issues; the follow-up window holds the milestone: %s %q", e.gl.Milestones[0].State, gl.calls)
		}
	}
	if st := e.project().Status; st.ActiveMilestones != 1 || st.SettlingMilestones != 0 {
		t.Fatalf("a done milestone counts as active: %d active, %d settling", st.ActiveMilestones, st.SettlingMilestones)
	}
	if ap := e.autopilot(); ap.SettleSyncedAt != nil {
		t.Fatalf("nothing stamps settleSyncedAt: %v", ap.SettleSyncedAt)
	}
	// closeMilestone runs on each sync: the first poll after the window closes.
	e.gl.Clock = e.task(specTaskName).Status.Pilot.Retrospective.PostedAt.Add(aiv1.FollowUpWindow)
	e.reconcile()
	if e.gl.Milestones[0].State != "closed" || gl.count("CloseMilestone 11") != 1 {
		t.Fatalf("the first poll after the window closes the milestone: %s %q", e.gl.Milestones[0].State, gl.calls)
	}
}

func TestDoneMilestoneOpensAFollowUp(t *testing.T) {
	e, _, retro := newDoneFollowUpsEnv(t)
	e.gl.AddReply(e.autopilot().TrackingIssueIID, retro.ID, alice, "create 1")
	e.reconcile()
	docs := followUpIssues(e)["Docs"]
	if docs == nil || e.task(specTaskName).Status.Pilot.Retrospective.Created["1"] != docs.IID {
		t.Fatalf("create 1 opens the follow-up: %v", followUpIssues(e))
	}
	if e.gl.Milestones[0].State == "closed" {
		t.Fatal("follow-up 2 is still open: the milestone stays open")
	}
}

func TestDoneMilestoneClosesInThePollOfCreateNone(t *testing.T) {
	e, _, retro := newDoneFollowUpsEnv(t)
	e.gl.AddReply(e.autopilot().TrackingIssueIID, retro.ID, alice, "create none")
	e.reconcile()
	if st := e.task(specTaskName); st != nil && st.Status.Pilot.Retrospective.DismissedAt == nil {
		t.Fatalf("create none dismisses the follow-ups: %+v", st.Status.Pilot.Retrospective)
	}
	if e.gl.Milestones[0].State != "closed" {
		t.Fatal("the same full sync closes the milestone")
	}
}

func TestDoneMilestoneAppliesCommands(t *testing.T) {
	for _, c := range []struct {
		name    string
		command func(e *projectEnv)
		applied func(ap *aiv1.AutopilotStatus, st *aiv1.AgentTask) bool
	}{
		{"tracking issue", func(e *projectEnv) {
			e.gl.AddNote(e.autopilot().TrackingIssueIID, alice, "/agent skip #1")
		}, func(ap *aiv1.AutopilotStatus, _ *aiv1.AgentTask) bool { return ap.LastCommandNoteID > 0 }},
		{"pilot", func(e *projectEnv) {
			e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
				s.Pilot.Commands = append(s.Pilot.Commands, aiv1.PilotCommand{Seq: s.Autopilot.LastPilotCommand + 1,
					Action: aiv1.PilotAction{Tool: "skip", IssueIID: 1}, Owner: alice.Username})
			})
		}, func(ap *aiv1.AutopilotStatus, st *aiv1.AgentTask) bool {
			return ap.LastPilotCommand == st.Status.Pilot.Commands[len(st.Status.Pilot.Commands)-1].Seq
		}},
		{"Desk", func(e *projectEnv) {
			st := e.task(specTaskName)
			st.Spec.Source.ChatMessages = append(st.Spec.Source.ChatMessages,
				aiv1.ChatMessage{ID: st.Spec.Source.LastChatCommandID + 1, Kind: "command", Text: `{"cmd":"pause"}`, Author: "ada@x"})
			if err := e.c.Update(e.ctx, st); err != nil {
				e.t.Fatal(err)
			}
		}, func(_ *aiv1.AutopilotStatus, st *aiv1.AgentTask) bool {
			return st.Spec.Source.LastChatCommandID == st.Spec.Source.ChatMessages[len(st.Spec.Source.ChatMessages)-1].ID
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, gl, _ := newDoneFollowUpsEnv(t)
			lastNote := e.autopilot().LastCommandNoteID
			c.command(e)
			e.reconcile()
			st := e.task(specTaskName)
			if gl.count("ListIssues") != 1 || !c.applied(st.Status.Autopilot, st) || c.name == "tracking issue" && st.Status.Autopilot.LastCommandNoteID == lastNote {
				t.Fatalf("the full sync applies the command: %+v %q", st.Status.Autopilot, gl.calls)
			}
		})
	}
}

// addDoneMilestones adds autopilot milestones, without a pilot, that are
// done with their retrospective posted and no follow-ups: nothing holds
// them. Their milestone IDs are 10+iid. It returns their tracking issues.
func addDoneMilestones(e *projectEnv, iids ...int64) map[int64]int64 {
	e.t.Helper()
	for _, iid := range iids {
		title := fmt.Sprintf("Done %d", iid)
		e.gl.Milestones = append(e.gl.Milestones, gitlab.Milestone{ID: 10 + iid, IID: iid, Title: title, State: "active", Description: "/agent autopilot\nDone."})
		issue := e.gl.AddIssue(200+iid, "X")
		m := e.gl.Milestones[len(e.gl.Milestones)-1]
		issue.Milestone, issue.State = &m, "closed"
	}
	e.reconcile()
	tracking := map[int64]int64{}
	for _, iid := range iids {
		var name string
		for n, st := range e.tasks() {
			if st.Spec.Type == aiv1.TaskTypeSpec && st.Spec.Milestone != nil && st.Spec.Milestone.IID == iid {
				name = n
			}
		}
		if name == "" {
			e.t.Fatalf("no spec task for milestone %d: %v", iid, keys(e.tasks()))
		}
		runs := e.tasks()[name].Spec.RunRequest
		posted := metav1.NewTime(e.gl.Clock)
		tracking[iid] = e.tasks()[name].Status.Autopilot.TrackingIssueIID
		note := e.gl.AddNote(tracking[iid], e.gl.Bot, "🧭 **Retrospective**\n\nNo follow-ups.\n"+marker.Retrospective)
		e.patchStatus(name, func(s *aiv1.AgentTaskStatus) {
			s.Run.ObservedRunRequest = runs
			s.Plan = []aiv1.PlannedIssue{{Key: "x", IID: 200 + iid, Title: "X"}}
			s.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotDone, TrackingIssueIID: tracking[iid],
				Items: []aiv1.AutopilotItem{{IID: 200 + iid, State: aiv1.AutopilotItemSkipped}}}
			s.Pilot = &aiv1.PilotStatus{Retrospective: &aiv1.PilotRetrospective{NoteID: note.ID, PostedAt: &posted}}
		})
	}
	return tracking
}

func TestDoneMilestonesCloseOldestFirst(t *testing.T) {
	e := newAutopilotEnv(t)
	// Listed out of order: the poll sorts by IID, not by GitLab's order.
	tracking := addDoneMilestones(e, 7, 4, 5)
	gl := &syncGitLab{Fake: e.gl}
	e.r.NewGitLab = func(string, string) gitlab.API { return gl }
	e.reconcile()
	var closes, want []string
	for _, c := range gl.calls {
		if strings.HasPrefix(c, "CloseMilestone ") || strings.HasPrefix(c, "🏁 ") {
			closes = append(closes, c)
		}
	}
	for _, iid := range []int64{4, 5, 7} {
		want = append(want, fmt.Sprintf("CloseMilestone %d", 10+iid), fmt.Sprintf("🏁 #%d", tracking[iid]))
	}
	if !slices.Equal(closes, want) {
		t.Fatalf("the done milestones close in one poll, oldest first:\n got %q\nwant %q", closes, want)
	}
	for _, m := range e.gl.Milestones {
		if closed := m.State == "closed"; closed != (m.IID != 3) {
			t.Fatalf("milestone %d: %s; only the running one stays open", m.IID, m.State)
		}
	}
}

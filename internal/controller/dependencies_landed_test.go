package controller

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

// queue45 hands the Same behaviour !45 to the queue and starts its run; it
// returns the queue issue.
func (e *projectEnv) queue45() int64 {
	e.t.Helper()
	e.assess45(aiv1.VerdictSameBehaviour, "")
	e.reconcile()
	iid := e.entry45().Issue
	if iid == 0 {
		e.t.Fatalf("not handed over: %+v", e.entry45())
	}
	e.gl.SetLabels(iid, "agent::ready")
	e.reconcile()
	e.reconcile()
	return iid
}

// landFix finishes iid's run green with the bumps and polls until the queue
// merged it and the operator saw the merge, polling with poll; it returns
// the agent's MR.
func (e *projectEnv) landFix(iid int64, poll func(), bumped ...string) int64 {
	e.t.Helper()
	e.finishRun(iid, fmt.Sprintf("sha-%d", iid), func(r *aiv1.RunStatus) {
		r.Dependency = &aiv1.DependencyRunReport{OwnLines: 20, Bumped: bumped}
	})
	for range 4 {
		if e.looseItem(iid).State == merged {
			break
		}
		poll()
	}
	poll()
	n := e.looseItem(iid).MergeRequestIID
	if e.looseItem(iid).State != merged || n == 0 {
		e.t.Fatalf("#%d not merged: %v", iid, e.looseItems())
	}
	return n
}

// mrNotes are the bodies of the notes on !iid.
func (e *projectEnv) mrNotes(iid int64) []string {
	var out []string
	for _, n := range e.gl.MRNotes[iid] {
		out = append(out, n.Body)
	}
	return out
}

func (e *projectEnv) entryOf(mr int64) aiv1.DependencyEntry {
	e.t.Helper()
	for _, en := range e.deps().Entries {
		if en.MR == mr {
			return en
		}
	}
	e.t.Fatalf("no entry for !%d", mr)
	return aiv1.DependencyEntry{}
}

func TestLandedMarkedMergedByGitLab(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	iid := e.queue45()
	notes := len(e.gl.MRNotes[45])
	mr.State = "merged" // the agent's MR carried Renovate's head
	n := e.landFix(iid, e.reconcile)
	if en := e.entry45(); en.Handover != aiv1.HandoverMerged || en.LandedMR != n || en.WaitingReason != "" {
		t.Fatalf("entry: %+v", en)
	}
	if mr.State != "merged" || len(e.gl.MRNotes[45]) != notes {
		t.Fatalf("no note and no close: %s %q", mr.State, e.mrNotes(45))
	}
}

func TestLandedClosesRenovatesOpenMR(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	iid := e.queue45()
	n := e.landFix(iid, e.reconcile)
	want := fmt.Sprintf("Landed in !%d.\n\n%s", n, marker.DependencyLanded(n))
	got := e.mrNotes(45)
	if mr.State != "closed" || len(got) == 0 || got[len(got)-1] != want {
		t.Fatalf("closed with the note: %s %q", mr.State, got)
	}
	if en := e.entry45(); en.Handover != aiv1.HandoverMerged || en.LandedMR != n {
		t.Fatalf("entry: %+v", en)
	}
	e.reconcile()
	if got2 := e.mrNotes(45); len(got2) != len(got) {
		t.Fatalf("noted once: %q", got2)
	}
}

func TestLandedRetriesAFailedCloseWithoutASecondNote(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	iid := e.queue45()
	e.gl.MRUpdateErrors = map[int64]error{45: errors.New("boom")}
	n := e.landFix(iid, e.reconcileFailing)
	if en := e.entry45(); en.Handover != aiv1.HandoverQueued || mr.State != "opened" {
		t.Fatalf("failed close: %s %+v", mr.State, en)
	}
	e.gl.MRUpdateErrors = nil
	e.reconcile()
	landed := 0
	for _, b := range e.mrNotes(45) {
		if strings.Contains(b, marker.DependencyLanded(n)) {
			landed++
		}
	}
	if landed != 1 || mr.State != "closed" || e.entry45().Handover != aiv1.HandoverMerged {
		t.Fatalf("retry: %d notes, %s, %+v", landed, mr.State, e.entry45())
	}
}

func TestLandedClosesSupersededRenovateMRsOnly(t *testing.T) {
	e, _ := newHandoverEnv(t, false)
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.DependencyUpdates.Authors = []string{"renovate-bot"} })
	sup := e.addMR(46, "renovate/types-node-22.x", "renovate-bot", headA, false)
	sup.Title = "Update dependency @types/node to v22"
	other := e.addMR(47, "renovate/node-fetch-3.x", "renovate-bot", headA, false)
	other.Title = "Update dependency @types/node-fetch to v3"
	outsider := e.addMR(48, "renovate/types-node-23.x", "renovate-bot", headA, false)
	outsider.Title = "Update dependency @types/node to v23"
	person := e.addMR(49, "alice/node", "alice", headA, false)
	person.Title = "Update @types/node"
	if _, err := e.depsPoll().checkDependencies(e.ctx); err != nil {
		t.Fatal(err)
	}
	iid := e.queue45()
	// !48 turns out to be by a user outside authors when read again.
	outsider.Author.Username = "mallory"
	n := e.landFix(iid, e.reconcile, "@types/node")

	want := fmt.Sprintf("Superseded by !%d.\n\n%s", n, marker.DependencyLanded(n))
	if got := e.mrNotes(46); sup.State != "closed" || len(got) != 1 || got[0] != want {
		t.Fatalf("!46 superseded: %s %q", sup.State, got)
	}
	if en := e.entryOf(46); en.Handover != aiv1.HandoverSuperseded || en.LandedMR != n {
		t.Fatalf("!46 entry: %+v", en)
	}
	if en := e.entryOf(48); en.State == aiv1.DependencyLeft {
		t.Fatalf("!48 reaches the re-check: %+v", en)
	}
	for _, mr := range []int64{47, 48, 49} {
		if st := e.gl.MRs[mr].State; st != "opened" || len(e.gl.MRNotes[mr]) != 0 {
			t.Fatalf("!%d left alone: %s %q", mr, st, e.mrNotes(mr))
		}
	}
	if en := e.entry45(); en.Handover != aiv1.HandoverMerged || en.LandedMR != n {
		t.Fatalf("!45 entry: %+v", en)
	}
}

func TestLandedQueueItemLeftWaits(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	iid := e.queue45()
	e.patchStatus(e.queue().Name, func(s *aiv1.AgentTaskStatus) {
		for i := range s.Autopilot.Items {
			if it := &s.Autopilot.Items[i]; it.IID == iid {
				leave(it, "dropped by @bob", it.TakenAt)
			}
		}
	})
	e.reconcile()
	want := inertLine(fmt.Sprintf("#%d left the queue: dropped by @bob", iid), 299)
	en := e.entry45()
	if en.Handover != aiv1.HandoverWaiting || en.WaitingReason != want || en.WaitingSince == nil || en.Issue != iid {
		t.Fatalf("entry: %+v", en)
	}
	e.reconcile()
	if got := e.entry45(); got.Handover != aiv1.HandoverWaiting || !got.WaitingSince.Equal(en.WaitingSince) {
		t.Fatalf("stays waiting: %+v", got)
	}
	if mr.State != "opened" {
		t.Fatalf("!45 not closed: %s", mr.State)
	}
}

func TestTitleNames(t *testing.T) {
	for title, want := range map[string]bool{
		"Update dependency @types/node to v22":      true,
		"chore(deps): update `@types/node` to v22":  true,
		"Update dependency @types/node-fetch to v3": false,
		"Update node to v22":                        false,
	} {
		if got := titleNames(title, "@types/node"); got != want {
			t.Errorf("%q: %v", title, got)
		}
	}
}

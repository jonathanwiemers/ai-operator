package controller

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

const riskyReason = "Assessed Risky: the API changed"

// newPlannedEnv is newHandoverEnv with !45 assessed Risky and waiting.
func newPlannedEnv(t *testing.T) (*projectEnv, *gitlab.MergeRequest) {
	t.Helper()
	e, mr := newHandoverEnv(t, false)
	e.assess45(aiv1.VerdictRisky, "the API changed")
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverWaiting || en.WaitingReason != riskyReason {
		t.Fatalf("not waiting: %+v", en)
	}
	return e, mr
}

// addPlan creates the plan name of project shop with !mr as its source,
// created at age before now.
func (e *projectEnv) addPlan(name string, mr int64, age time.Duration) {
	e.t.Helper()
	pl := &aiv1.AgentPlan{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, CreationTimestamp: metav1.NewTime(time.Now().Add(-age))},
		Spec: aiv1.AgentPlanSpec{ProjectRef: "shop", Source: &aiv1.PlanSource{DependencyUpdate: &aiv1.PlanDependencyUpdate{
			MR: mr, SourceBranch: "renovate/zod-4.x", AssessedSHA: headA}}},
		Status: aiv1.AgentPlanStatus{Phase: aiv1.AgentPlanIdle},
	}
	if err := e.c.Create(e.ctx, pl); err != nil {
		e.t.Fatal(err)
	}
}

// patchPlan changes the plan name's status.
func (e *projectEnv) patchPlan(name string, mutate func(*aiv1.AgentPlanStatus)) {
	e.t.Helper()
	var pl aiv1.AgentPlan
	if err := e.c.Get(e.ctx, types.NamespacedName{Namespace: ns, Name: name}, &pl); err != nil {
		e.t.Fatal(err)
	}
	mutate(&pl.Status)
	if err := e.c.Update(e.ctx, &pl); err != nil {
		e.t.Fatal(err)
	}
}

func (e *projectEnv) deletePlan(name string) {
	e.t.Helper()
	if err := e.c.Delete(e.ctx, &aiv1.AgentPlan{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}}); err != nil {
		e.t.Fatal(err)
	}
}

// createMilestone gives plan name a draft with the active milestone %iid.
func (e *projectEnv) createMilestone(name string, iid int64) {
	e.t.Helper()
	e.gl.Milestones = append(e.gl.Milestones, gitlab.Milestone{ID: 900 + iid, IID: iid, Title: fmt.Sprintf("Zod 4 (%d)", iid), State: "active"})
	e.patchPlan(name, func(s *aiv1.AgentPlanStatus) {
		s.Phase = aiv1.AgentPlanCreated
		s.Drafts = []aiv1.PlanDraft{{Key: 1, Title: "Prep"}, {Key: 2, Title: "Zod 4", CreatedMilestoneIID: iid}}
	})
}

func (e *projectEnv) closeMilestone(iid int64) {
	for i := range e.gl.Milestones {
		if e.gl.Milestones[i].IID == iid {
			e.gl.Milestones[i].State = "closed"
		}
	}
}

// milestoneReads counts GetMilestoneByIID calls.
type milestoneReads struct {
	gitlab.API
	n *int
}

func (m milestoneReads) GetMilestoneByIID(ctx context.Context, project string, iid int64) (*gitlab.Milestone, error) {
	*m.n++
	return m.API.GetMilestoneByIID(ctx, project, iid)
}

func (e *projectEnv) countMilestoneReads() *int {
	n := new(int)
	e.r.NewGitLab = func(string, string) gitlab.API { return milestoneReads{API: e.gl, n: n} }
	return n
}

func (e *projectEnv) landedNotes(iid int64) int {
	n := 0
	for _, b := range e.mrNotes(45) {
		if strings.Contains(b, marker.DependencyLandedMilestone(iid)) {
			n++
		}
	}
	return n
}

func TestPlannedLinksAWaitingEntry(t *testing.T) {
	e, _ := newPlannedEnv(t)
	e.addPlan("zod", 45, time.Minute)
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverPlanned || en.Plan != "zod" || en.Milestone != 0 || en.WaitingReason != "" || en.WaitingSince != nil {
		t.Fatalf("entry: %+v", en)
	}
}

func TestPlannedLinksAnEmptyHandoverToTheOldestPlan(t *testing.T) {
	e, _ := newHandoverEnv(t, false)
	e.addPlan("newer", 45, time.Minute)
	e.addPlan("older", 45, time.Hour)
	e.addPlan("other", 46, 2*time.Hour)
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverPlanned || en.Plan != "older" {
		t.Fatalf("entry: %+v", en)
	}
}

func TestPlannedNoLinkForAQueuedEntry(t *testing.T) {
	e, _ := newHandoverEnv(t, false)
	e.queue45()
	e.addPlan("zod", 45, time.Minute)
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverQueued || en.Plan != "" {
		t.Fatalf("entry: %+v", en)
	}
}

func TestPlannedNoLinkWithHandedOver(t *testing.T) {
	e, _ := newPlannedEnv(t)
	e.patchStatus(depsTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Dependencies.Entries[0].HandedOver = &aiv1.DependencyUpdateRef{BaseSHA: headA}
	})
	e.addPlan("zod", 45, time.Minute)
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverWaiting || en.Plan != "" {
		t.Fatalf("entry: %+v", en)
	}
}

func TestPlannedMilestoneFromTheFirstCreatedDraft(t *testing.T) {
	e, _ := newPlannedEnv(t)
	e.addPlan("zod", 45, time.Minute)
	e.reconcile()
	e.createMilestone("zod", 7)
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverPlanned || en.Plan != "zod" || en.Milestone != 7 {
		t.Fatalf("entry: %+v", en)
	}
}

func TestPlannedNewHarmlessHeadStaysPlanned(t *testing.T) {
	e, mr := newPlannedEnv(t)
	e.addPlan("zod", 45, time.Minute)
	e.reconcile()
	mr.SHA = headB
	if _, err := e.depsPoll().checkDependencies(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.assess45(aiv1.VerdictHarmless, "")
	e.reconcile()
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverPlanned || en.Plan != "zod" || en.HeadSHA != headB || en.Issue != 0 || en.WaitingReason != "" {
		t.Fatalf("entry: %+v", en)
	}
	if n := len(e.handoverIssues()); n != 0 {
		t.Fatalf("no queue issue while planned, got %d", n)
	}
}

func TestPlannedUnlinksWhenThePlanIsDeleted(t *testing.T) {
	e, _ := newPlannedEnv(t)
	e.addPlan("zod", 45, time.Minute)
	e.reconcile()
	e.deletePlan("zod")
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverWaiting || en.Plan != "" || en.WaitingReason != riskyReason || en.WaitingSince == nil {
		t.Fatalf("entry: %+v", en)
	}
}

func TestPlannedUnlinksWhenThePlanFailsWithoutAMilestone(t *testing.T) {
	e, _ := newPlannedEnv(t)
	e.addPlan("zod", 45, time.Minute)
	e.reconcile()
	e.patchPlan("zod", func(s *aiv1.AgentPlanStatus) { s.Phase = aiv1.AgentPlanFailed })
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverWaiting || en.Plan != "" || en.WaitingReason != riskyReason {
		t.Fatalf("entry: %+v", en)
	}
	// A failed plan does not link again.
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverWaiting {
		t.Fatalf("relinked: %+v", en)
	}
}

func TestPlannedKeepsTheLinkOnceItHasAMilestone(t *testing.T) {
	e, _ := newPlannedEnv(t)
	e.addPlan("zod", 45, time.Minute)
	e.reconcile()
	e.createMilestone("zod", 7)
	e.reconcile()
	e.patchPlan("zod", func(s *aiv1.AgentPlanStatus) { s.Phase = aiv1.AgentPlanFailed; s.Drafts = nil })
	e.reconcile()
	e.deletePlan("zod")
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverPlanned || en.Plan != "zod" || en.Milestone != 7 {
		t.Fatalf("entry: %+v", en)
	}
}

// plannedWithMilestone links !45 to plan zod with the active milestone %7
// and counts the milestone reads from then on.
func plannedWithMilestone(t *testing.T) (*projectEnv, *gitlab.MergeRequest, *int) {
	t.Helper()
	e, mr := newPlannedEnv(t)
	e.addPlan("zod", 45, time.Minute)
	e.reconcile()
	e.createMilestone("zod", 7)
	reads := e.countMilestoneReads()
	e.reconcile()
	if en := e.entry45(); en.Milestone != 7 {
		t.Fatalf("entry: %+v", en)
	}
	return e, mr, reads
}

func TestPlannedOpenMilestoneIsNotRead(t *testing.T) {
	e, mr, reads := plannedWithMilestone(t)
	e.reconcile()
	if *reads != 0 || mr.State != "opened" || e.entry45().Handover != aiv1.HandoverPlanned {
		t.Fatalf("%d reads, %s, %+v", *reads, mr.State, e.entry45())
	}
}

func TestPlannedLandsWhenTheMilestoneCloses(t *testing.T) {
	e, mr, reads := plannedWithMilestone(t)
	e.closeMilestone(7)
	e.reconcile()
	want := "Landed in %7.\n\n" + marker.DependencyLandedMilestone(7)
	got := e.mrNotes(45)
	if mr.State != "closed" || len(got) == 0 || got[len(got)-1] != want || e.landedNotes(7) != 1 {
		t.Fatalf("closed with the note: %s %q", mr.State, got)
	}
	if en := e.entry45(); en.Handover != aiv1.HandoverMerged || en.Milestone != 7 || en.LandedMR != 0 || en.Plan != "zod" {
		t.Fatalf("entry: %+v", en)
	}
	e.reconcile()
	if *reads != 1 || e.landedNotes(7) != 1 {
		t.Fatalf("read once, noted once: %d reads, %q", *reads, e.mrNotes(45))
	}
}

func TestPlannedLandingAdoptsTheNoteACrashLeft(t *testing.T) {
	e, mr, _ := plannedWithMilestone(t)
	e.closeMilestone(7)
	e.gl.MRUpdateErrors = map[int64]error{45: errors.New("boom")}
	e.reconcileFailing()
	if en := e.entry45(); en.Handover != aiv1.HandoverPlanned || mr.State != "opened" || e.landedNotes(7) != 1 {
		t.Fatalf("failed close: %s %+v", mr.State, en)
	}
	e.gl.MRUpdateErrors = nil
	e.reconcile()
	if e.landedNotes(7) != 1 || mr.State != "closed" || e.entry45().Handover != aiv1.HandoverMerged {
		t.Fatalf("retry: %q, %s, %+v", e.mrNotes(45), mr.State, e.entry45())
	}
}

func TestPlannedLandingLeavesAClosedMRAlone(t *testing.T) {
	e, mr, _ := plannedWithMilestone(t)
	mr.State = "closed"
	notes := len(e.gl.MRNotes[45])
	e.closeMilestone(7)
	e.reconcile()
	if len(e.gl.MRNotes[45]) != notes {
		t.Fatalf("no note: %q", e.mrNotes(45))
	}
	if en := e.entry45(); en.Handover != aiv1.HandoverMerged || en.Milestone != 7 {
		t.Fatalf("entry: %+v", en)
	}
}

func TestPlannedDeletedMilestoneUnlinks(t *testing.T) {
	e, mr, _ := plannedWithMilestone(t)
	e.gl.Milestones = nil
	e.reconcile()
	if en := e.entry45(); en.Handover != "" || en.Plan != "" || en.Milestone != 0 {
		t.Fatalf("entry: %+v", en)
	}
	// The next poll gives it the handover it would get now, and the plan
	// of the deleted milestone does not link it again.
	e.reconcile()
	e.reconcile()
	if en := e.entry45(); en.Handover != aiv1.HandoverWaiting || en.WaitingReason != riskyReason || mr.State != "opened" {
		t.Fatalf("entry: %+v", en)
	}
}

package ui

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// mapShop is the map of team-a/shop and team-a/api at stateNow, with tasks of
// shop, for a user who may not see transcripts.
func mapShop(mutate func(*mapInput), tasks ...aiv1.AgentTask) MapSnapshot {
	project := func(name string) *aiv1.AgentProject {
		p := &aiv1.AgentProject{Namespace: "team-a", Name: name}
		p.Spec.GitLab.Project = "acme/" + name
		p.Status.LastSyncTime = minutesAgo(1)
		return p
	}
	in := mapInput{projects: map[string]*aiv1.AgentProject{"team-a/shop": project("shop"), "team-a/api": project("api")},
		tasks: tasks, transcript: func(string, string) bool { return false }}
	if mutate != nil {
		mutate(&in)
	}
	return buildMap(in, stateNow)
}

func cardOf(t *testing.T, m MapSnapshot, id string) MapCard {
	t.Helper()
	i := slices.IndexFunc(m.Cards, func(c MapCard) bool { return c.ID == id })
	if i < 0 {
		var ids []string
		for _, c := range m.Cards {
			ids = append(ids, c.ID)
		}
		t.Fatalf("no card %s in %v", id, ids)
	}
	return m.Cards[i]
}

func hasCard(m MapSnapshot, id string) bool {
	return slices.ContainsFunc(m.Cards, func(c MapCard) bool { return c.ID == id })
}

func hasLink(m MapSnapshot, from, to string, kind MapLinkKind) bool {
	return slices.Contains(m.Links, MapLink{From: from, To: to, Kind: kind})
}

const (
	shopM12 = "team-a/shop/m12"
	shopI7  = "team-a/shop/m12/i7"
)

func TestMapMilestoneWithItsWork(t *testing.T) {
	seven := item(7, aiv1.AutopilotItemActive)
	seven.MergeRequestIID, seven.MergeRequestURL = 70, "https://gitlab.com/acme/shop/-/merge_requests/70"
	six := item(6, aiv1.AutopilotItemMerged)
	six.MergeRequestIID = 60
	st := stateSpec(autopilotOf(aiv1.AutopilotRunning, six, seven, item(8, aiv1.AutopilotItemPending)))
	st.Status.Plan = []aiv1.PlannedIssue{{IID: 6, Title: "Six"}, {IID: 7, Title: "Seven", DependsOn: []int64{6}}, {IID: 8, Title: "Eight", DependsOn: []int64{7}}}
	st.Status.Autopilot.Releases = []aiv1.ReleaseRecord{{ID: 1, AfterIssue: 7, State: aiv1.ReleasePlanned}, {ID: 2, State: aiv1.ReleaseDropped}}
	m := mapShop(nil, st, stateRunning(7, 5, inCommand(2)))

	ms := cardOf(t, m, shopM12)
	if ms.Parent != "team-a/shop" || ms.State != MapStateRunning || ms.MilestoneInfo.Merged != 1 || ms.MilestoneInfo.Total != 3 {
		t.Errorf("milestone = %+v %+v", ms, ms.MilestoneInfo)
	}
	for id, want := range map[string]MapState{"team-a/shop/m12/i6": MapStateDone, shopI7: MapStateRunning, "team-a/shop/m12/i8": MapStateWaiting, "team-a/shop/m12/r1": MapStateWaiting} {
		if c := cardOf(t, m, id); c.State != want || c.Parent != shopM12 {
			t.Errorf("%s: state %s in %s, want %s in %s", id, c.State, c.Parent, want, shopM12)
		}
	}
	if w := cardOf(t, m, "team-a/shop/m12/i8").IssueInfo.WaitsFor; !slices.Equal(w, []int64{7}) {
		t.Errorf("#8 waits for %v, want 7", w)
	}
	if w := cardOf(t, m, shopI7).IssueInfo.WaitsFor; w != nil {
		t.Errorf("#7 waits for %v, but #6 is merged", w)
	}
	if hasCard(m, "team-a/shop/m12/i6/mr60") || hasCard(m, "team-a/shop/m12/r2") {
		t.Error("a merged issue's merge request or a dropped release has a card")
	}
	agent := cardOf(t, m, "team-a/shop/t/shop-7")
	if agent.Kind != MapKindAgent || agent.State != MapStateRunning || agent.Parent != shopM12 || agent.AgentInfo.Role != MapRoleImplement {
		t.Errorf("agent = %+v", agent)
	}
	for _, l := range []MapLink{
		{"team-a/shop", shopM12, MapLinkKindOwns}, {"team-a/shop/t/shop-7", shopI7, MapLinkKindOn}, {shopI7 + "/mr70", shopI7, MapLinkKindBelongs},
		{"team-a/shop/m12/i8", shopI7, MapLinkKindWaitsFor}, {"team-a/shop/m12/r1", shopI7, MapLinkKindWaitsFor},
	} {
		if !slices.Contains(m.Links, l) {
			t.Errorf("no line %+v in %+v", l, m.Links)
		}
	}
}

func TestMapCommandNeedsTranscript(t *testing.T) {
	spec, run := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive))), stateRunning(7, 5, inCommand(2))
	hidden := mapShop(nil, spec, run)
	if b, _ := json.Marshal(hidden); strings.Contains(string(b), "secret-build") {
		t.Error("the command is in the map of a user without the transcript grant")
	}
	shown := mapShop(func(in *mapInput) { in.transcript = func(string, string) bool { return true } }, spec, run)
	if a := cardOf(t, shown, "team-a/shop/t/shop-7").AgentInfo.Activity; a == nil || a.Command != "make secret-build" {
		t.Errorf("activity = %+v, want the command", a)
	}
}

func TestMapTranscriptNeedsGrant(t *testing.T) {
	granted := func(in *mapInput) { in.transcript = func(string, string) bool { return true } }
	pod := func(t *aiv1.AgentTask) { t.Status.PodName = t.Name }
	spec := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive)))
	queue := aiv1.AgentTask{Namespace: "team-a", Name: "shop-queue", Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeQueue},
		Status: aiv1.AgentTaskStatus{Autopilot: autopilotOf(aiv1.AutopilotRunning, item(3, aiv1.AutopilotItemActive))}}
	loose := stateRunning(3, 1, both(pod, func(t *aiv1.AgentTask) { t.Spec.Milestone = nil }))
	plan := aiv1.AgentPlan{Namespace: "team-a", Name: "p1", Spec: aiv1.AgentPlanSpec{ProjectRef: "shop"}, Status: aiv1.AgentPlanStatus{Phase: aiv1.AgentPlanWorking}}
	mapFor := func(grant func(*mapInput)) MapSnapshot {
		return mapShop(func(in *mapInput) {
			in.plans = []aiv1.AgentPlan{plan}
			if grant != nil {
				grant(in)
			}
		}, spec, stateRunning(7, 5, pod), queue, loose)
	}
	if b, _ := json.Marshal(mapFor(nil)); strings.Contains(strings.ToLower(string(b)), "transcript") {
		t.Errorf("the map of a user without the grant hints at a transcript: %s", b)
	}
	m := mapFor(granted)
	for id, want := range map[string]MapTranscript{shopI7: {Task: "shop-7", Pod: "shop-7", Run: "shop-7#1"}, "team-a/shop/queue/i3": {Task: "shop-3", Pod: "shop-3", Run: "shop-3#1"}} {
		if got := cardOf(t, m, id).IssueInfo.Transcript; got == nil || *got != want {
			t.Errorf("%s: transcript = %+v, want %+v", id, got, want)
		}
	}
	if !cardOf(t, m, "team-a/shop/plan/p1/agent").AgentInfo.NoTranscript || cardOf(t, m, "team-a/shop/t/shop-7").AgentInfo.NoTranscript {
		t.Error("the planner, and no other agent, has no transcript")
	}

	for name, c := range map[string]struct {
		task   aiv1.AgentTask
		noLogs bool
		run    string
	}{
		"no run in progress": {task: stateTask(7, aiv1.TaskPhaseIdle, pod)},
		"no pod":             {task: stateRunning(7, 5, nil)},
		"no log reader":      {task: stateRunning(7, 5, pod), noLogs: true},
		// The endpoint streams the requested run, though the active one is the last that finished.
		"deferred run": {run: "shop-7#2", task: stateRunning(7, 5, func(t *aiv1.AgentTask) {
			t.Spec.RunRequest, t.Status.Run.ObservedRunRequest, t.Status.PodName = 2, 1, t.Name
		})},
	} {
		m := mapShop(func(in *mapInput) { granted(in); in.noLogs = c.noLogs }, spec, c.task)
		got := cardOf(t, m, shopI7).IssueInfo.Transcript
		if (got == nil) != (c.run == "") || (got != nil && (got.Run != c.run || got.Run != transcriptRun(&c.task))) {
			t.Errorf("%s: transcript = %+v, want run %q", name, got, c.run)
		}
	}
}

// The command of an agent does not need the log reader, a transcript does.
func TestMapTranscriptNeedsLogReader(t *testing.T) {
	env := newTestEnv(t, oidcConfig(Rule{Roles: []string{"*"}, Transcript: true}))
	st := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive)))
	task := stateTask(7, aiv1.TaskPhaseRunning, func(t *aiv1.AgentTask) {
		t.Status.PodName, t.Status.Run.ActiveRunRequest = t.Name, 1
		t.Status.Run.Activity = &aiv1.RunActivity{Tool: "Bash", Input: "make build", Since: minutesAgo(1)}
	})
	for _, o := range []*aiv1.AgentTask{&st, &task} {
		if err := env.reader.Create(t.Context(), o); err != nil {
			t.Fatal(err)
		}
	}
	for _, logs := range []bool{false, true} {
		if logs {
			env.server.SetLogSource(fakeLogs{})
		}
		m, err := env.server.mapOf(t.Context(), Principal{Username: "ada@example.com"}, mapStored{done: doneMilestones{}})
		if err != nil {
			t.Fatal(err)
		}
		if got := cardOf(t, m, shopI7).IssueInfo.Transcript != nil; got != logs {
			t.Errorf("log reader %v: transcript %v", logs, got)
		}
		if a := cardOf(t, m, "team-a/shop/t/shop-7").AgentInfo.Activity; a == nil || a.Command != "make build" {
			t.Errorf("log reader %v: activity = %+v, want the command", logs, a)
		}
	}
}

func TestMapPipelines(t *testing.T) {
	tests := map[string]struct {
		ci     aiv1.CIState
		state  MapState
		circle bool
	}{
		"running":      {aiv1.CIStateRunning, MapStateRunning, true},
		"green":        {aiv1.CIStateSuccess, MapStateDone, false},
		"red":          {aiv1.CIStateFailed, MapStateFailed, false},
		"no pipeline":  {aiv1.CIStateNone, MapStateWaiting, false},
		"red on main":  {aiv1.CIStateBaseFailing, MapStateFailed, false},
		"agent on fix": {aiv1.CIStateFixing, MapStateRunning, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			seven := item(7, aiv1.AutopilotItemActive)
			seven.MergeRequestIID = 70
			m := mapShop(nil, stateSpec(autopilotOf(aiv1.AutopilotRunning, seven)), stateTask(7, aiv1.TaskPhaseIdle, func(t *aiv1.AgentTask) {
				t.Status.Run.PushedSHA = "abc"
				t.Status.CI = &aiv1.CIStatus{SHA: "abc", State: tt.ci, PipelineID: 9}
			}))
			mr := shopI7 + "/mr70"
			if c := cardOf(t, m, mr); c.State != tt.state {
				t.Errorf("merge request is %s, want %s", c.State, tt.state)
			}
			if got := hasLink(m, mr+"/p9", mr, MapLinkKindOn); got != tt.circle {
				t.Errorf("pipeline on the map: %v, want %v", got, tt.circle)
			}
		})
	}
}

// Without autopilot no item names the merge request, only the task does.
func TestMapMergeRequestWithoutAutopilot(t *testing.T) {
	st := stateSpec(nil)
	st.Status.Plan = []aiv1.PlannedIssue{{IID: 7, Title: "Seven"}}
	m := mapShop(nil, st, stateTask(7, aiv1.TaskPhaseIdle, func(t *aiv1.AgentTask) {
		t.Status.Run.PushedSHA, t.Status.Run.MergeRequestIID, t.Status.Run.MergeRequestURL = "abc", 70, "https://gitlab.com/acme/shop/-/merge_requests/70"
		t.Status.CI = &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateFailed}
	}))
	if c := cardOf(t, m, shopI7+"/mr70"); c.State != MapStateFailed || c.URL != "https://gitlab.com/acme/shop/-/merge_requests/70" {
		t.Errorf("merge request = %+v", c)
	}
}

// A failing database is an error, so the stream keeps the lessons it had.
func TestMapLessonsReportAFailingDatabase(t *testing.T) {
	fake := &fakeLessons{rows: []store.Lesson{shopLesson(7, store.LessonOpen)}}
	env := lessonsEnv(t, fake)
	p := Principal{Username: "ada@example.com", Roles: []string{"devs"}}
	if got, err := env.server.mapLessons(t.Context(), p); err != nil || len(got) != 1 {
		t.Fatalf("lessons = %+v, %v", got, err)
	}
	fake.err = errors.New("down")
	if _, err := env.server.mapLessons(t.Context(), p); err == nil {
		t.Error("no error from a failing database")
	}
}

// The pipeline of an older head says nothing about the merge request.
func TestMapIgnoresPipelineOfOlderHead(t *testing.T) {
	seven := item(7, aiv1.AutopilotItemActive)
	seven.MergeRequestIID = 70
	m := mapShop(nil, stateSpec(autopilotOf(aiv1.AutopilotRunning, seven)), stateTask(7, aiv1.TaskPhaseIdle, func(t *aiv1.AgentTask) {
		t.Status.Run.PushedSHA = "new"
		t.Status.CI = &aiv1.CIStatus{SHA: "old", State: aiv1.CIStateRunning, PipelineID: 9}
	}))
	if c := cardOf(t, m, shopI7+"/mr70"); c.State != MapStateWaiting || hasCard(m, c.ID+"/p9") {
		t.Errorf("merge request = %+v", c)
	}
}

func TestMapCompanion(t *testing.T) {
	task := stateTask(7, aiv1.TaskPhaseIdle, func(t *aiv1.AgentTask) {
		t.Status.Run.PushedSHA = "abc"
		t.Status.Run.Companions = []aiv1.CompanionRun{{Project: "acme/api", MRIID: 5}, {Project: "acme/hidden", MRIID: 6}}
		t.Status.CI = &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateSuccess, Companions: []aiv1.CompanionCI{{Project: "acme/api", State: aiv1.CIStateRunning, PipelineID: 11}}}
	})
	m := mapShop(nil, stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive))), task)
	id := shopI7 + "/c/acme/api!5"
	if !hasLink(m, id, "team-a/api", MapLinkKindCompanion) || !hasLink(m, id, shopI7, MapLinkKindBelongs) || !hasLink(m, id+"/p11", id, MapLinkKindOn) {
		t.Errorf("links = %+v", m.Links)
	}
	for _, l := range m.Links {
		if l.Kind == MapLinkKindCompanion && l.From != id {
			t.Errorf("a line to a project the user may not see: %+v", l)
		}
	}
}

func TestMapMilestonesInQueueOrder(t *testing.T) {
	first := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive)))
	next := stateSpec(autopilotOf(aiv1.AutopilotRunning))
	next.Name, next.Spec.Milestone, next.Spec.RunRequest, next.Spec.QueuedBehind = "shop-m13", &aiv1.MilestoneRef{IID: 13, Title: "Next"}, 0, []int64{12}
	done := stateSpec(autopilotOf(aiv1.AutopilotDone))
	done.Name, done.Spec.Milestone = "shop-m11", &aiv1.MilestoneRef{IID: 11}
	m := mapShop(nil, first, next, done)
	if c := cardOf(t, m, "team-a/shop/m13"); c.State != MapStateWaiting || c.MilestoneInfo.Position != 2 {
		t.Errorf("next = %+v %+v", c, c.MilestoneInfo)
	}
	if !hasLink(m, "team-a/shop/m13", shopM12, MapLinkKindNext) {
		t.Errorf("links = %+v", m.Links)
	}
	if hasCard(m, "team-a/shop/m11") {
		t.Error("a done milestone is on the map")
	}
}

// TestMapIssuesInPlanOrder: an issue says its place in the milestone, which is
// the plan's order and not that of the numbers.
func TestMapIssuesInPlanOrder(t *testing.T) {
	st := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(9, aiv1.AutopilotItemActive), item(7, aiv1.AutopilotItemPending), item(8, aiv1.AutopilotItemPending), item(5, aiv1.AutopilotItemPending)))
	st.Status.Plan = []aiv1.PlannedIssue{{IID: 9, Title: "Nine"}, {IID: 7, Title: "Seven"}, {IID: 8, Title: "Eight"}}
	m := mapShop(nil, st)
	for iid, want := range map[int64]int{9: 1, 7: 2, 8: 3, 5: 4} {
		if got := cardOf(t, m, issueCardID(shopM12, iid)).IssueInfo.Position; got != want {
			t.Errorf("#%d is at %d, want %d", iid, got, want)
		}
	}
}

func TestMapQueue(t *testing.T) {
	queue := func(items ...aiv1.AutopilotItem) aiv1.AgentTask {
		return aiv1.AgentTask{Namespace: "team-a", Name: "shop-queue", Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeQueue},
			Status: aiv1.AgentTaskStatus{Autopilot: autopilotOf(aiv1.AutopilotRunning, items...)}}
	}
	if m := mapShop(nil, queue(item(3, aiv1.AutopilotItemMerged))); hasCard(m, "team-a/shop/queue") {
		t.Error("a queue without open issues is on the map")
	}
	three := item(3, aiv1.AutopilotItemActive)
	three.Title = "Loose three"
	run := stateRunning(3, 1, func(t *aiv1.AgentTask) { t.Spec.Milestone = nil })
	m := mapShop(nil, queue(three), run)
	if c := cardOf(t, m, "team-a/shop/queue/i3"); c.Title != "Loose three" || c.State != MapStateRunning {
		t.Errorf("issue = %+v", c)
	}
	if !hasLink(m, "team-a/shop/t/shop-3", "team-a/shop/queue/i3", MapLinkKindOn) || !hasLink(m, "team-a/shop", "team-a/shop/queue", MapLinkKindOwns) {
		t.Errorf("links = %+v", m.Links)
	}
}

func TestMapPlans(t *testing.T) {
	plan := func(phase aiv1.AgentPlanPhase, drafts ...aiv1.PlanDraft) MapSnapshot {
		return mapShop(func(in *mapInput) {
			pl := aiv1.AgentPlan{Namespace: "team-a", Name: "p1", Spec: aiv1.AgentPlanSpec{ProjectRef: "shop"}, Status: aiv1.AgentPlanStatus{Phase: phase, Drafts: drafts,
				Decisions: []aiv1.PlanDecision{{State: aiv1.PlanDecisionOpen}, {State: aiv1.PlanDecisionLocked}}}}
			hidden := pl
			hidden.Name, hidden.Spec.ProjectRef = "p2", "secret"
			in.plans = []aiv1.AgentPlan{pl, hidden}
		})
	}
	const id = "team-a/shop/plan/p1"
	m := plan(aiv1.AgentPlanWorking)
	if c := cardOf(t, m, id); c.Title != "Untitled plan" || c.PlanInfo.OpenDecisions != 1 {
		t.Errorf("new plan = %+v %+v", c, c.PlanInfo)
	}
	if !hasLink(m, id+"/agent", id, MapLinkKindOn) {
		t.Error("no planner on a plan it works on")
	}
	m = plan(aiv1.AgentPlanIdle, aiv1.PlanDraft{Key: 1, Title: "One", CreatedMilestoneIID: 12}, aiv1.PlanDraft{Key: 2, Title: "Two"})
	if c := cardOf(t, m, id); !slices.Equal(c.PlanInfo.Drafts, []string{"Two"}) || hasCard(m, id+"/agent") || hasCard(m, id+"/d1") || !hasCard(m, id+"/d2") {
		t.Errorf("half created plan = %+v", c.PlanInfo)
	}
	if hasCard(plan(aiv1.AgentPlanCreated), id) || hasCard(plan(aiv1.AgentPlanIdle, aiv1.PlanDraft{Key: 1, CreatedMilestoneIID: 12}), id) {
		t.Error("a plan whose drafts are all milestones is on the map")
	}
	for _, c := range m.Cards {
		if c.Project == "secret" {
			t.Errorf("card of a hidden project: %+v", c)
		}
	}
}

// planDraftsMap is the map of shop with the plan p1 of drafts.
func planDraftsMap(phase aiv1.AgentPlanPhase, drafts []aiv1.PlanDraft, tasks ...aiv1.AgentTask) MapSnapshot {
	return mapShop(func(in *mapInput) {
		in.plans = []aiv1.AgentPlan{{Namespace: "team-a", Name: "p1", Spec: aiv1.AgentPlanSpec{ProjectRef: "shop"}, Status: aiv1.AgentPlanStatus{Phase: phase, Drafts: drafts}}}
	}, tasks...)
}

func TestMapDrafts(t *testing.T) {
	long := "Intro words.\n\n"
	for i := range maxMapRequirements + 3 {
		long += fmt.Sprintf("- R%d Rule %d. Detail words.\n", i+1, i+1)
	}
	m := planDraftsMap(aiv1.AgentPlanReady, []aiv1.PlanDraft{
		{Key: 3, Title: "Payments", Revision: 2, Draft: "- R2 List. Body words.\n- R1 Page", Previous: &aiv1.PlanDraftVersion{Title: "Payments", Draft: "- R2 List. Older words.\n- R4 Export\n- R1 Page"}},
		{Key: 1, Draft: long, Revision: 1},
		{Key: 4, Title: "Plain", Draft: "Only words.", CreatedMilestoneIID: draftCreating},
	})
	const id = "team-a/shop/plan/p1"
	d := cardOf(t, m, id+"/d3")
	if d.Kind != MapKindDraft || d.Parent != id || d.Title != "Payments" || d.State != MapStateWaiting || d.Namespace != "team-a" {
		t.Errorf("draft = %+v", d)
	}
	want := MapDraftInfo{Plan: "p1", Key: 3, Position: 1, Revision: 2, Change: PlanChangeChanged, CanUndo: true, Requirements: 2, Removed: []PlanRequirement{{Number: "4", Title: "Export"}}}
	if !reflect.DeepEqual(*d.DraftInfo, want) {
		t.Errorf("draft info = %+v, want %+v", *d.DraftInfo, want)
	}
	for number, info := range map[string]MapRequirementInfo{"2": {"p1", 3, "2", 1, PlanChangeChanged}, "1": {"p1", 3, "1", 2, ""}} {
		if c := cardOf(t, m, id+"/d3/r"+number); c.Kind != MapKindRequirement || c.Parent != d.ID || *c.RequirementInfo != info {
			t.Errorf("R%s = %+v %+v", number, c, c.RequirementInfo)
		}
	}
	if i := cardOf(t, m, id+"/d1").DraftInfo; i.Position != 2 || i.Requirements != maxMapRequirements+3 || i.RequirementsLeftOut != 3 ||
		!hasCard(m, id+"/d1/r50") || hasCard(m, id+"/d1/r51") {
		t.Errorf("long draft = %+v", i)
	}
	if c := cardOf(t, m, id+"/d1"); c.Title != "Untitled draft" {
		t.Errorf("title %q", c.Title)
	}
	if i := cardOf(t, m, id+"/d4").DraftInfo; !i.Creating || i.CreatedMilestoneIID != 0 || i.Requirements != 0 {
		t.Errorf("draft being created = %+v", i)
	}
	if b := string(mapJSON(m)); strings.Contains(b, "words") {
		t.Errorf("the map has a draft's text: %s", b)
	}
}

// A created draft and its plan stay until the milestone has a Spec task, at
// most an hour, and never come back.
func TestMapCreatedDraftStays(t *testing.T) {
	const id = "team-a/shop/plan/p1"
	at := func(ago time.Duration) *metav1.Time { return &metav1.Time{Time: stateNow.Add(-ago)} }
	draft := func(at *metav1.Time) []aiv1.PlanDraft {
		return []aiv1.PlanDraft{{Key: 1, Title: "One", Draft: "- R1 Page", CreatedMilestoneIID: 12, CreatedMilestoneURL: "https://gl/m/12", CreatedMilestoneAt: at}}
	}
	spec, done := stateSpec(autopilotOf(aiv1.AutopilotRunning)), stateSpec(autopilotOf(aiv1.AutopilotDone))
	other := *spec.DeepCopy()
	other.Spec.Milestone.IID = 13
	for name, c := range map[string]struct {
		at    *metav1.Time
		tasks []aiv1.AgentTask
		want  bool
	}{
		"just created":           {at(time.Minute), nil, true},
		"another milestone's":    {at(time.Minute), []aiv1.AgentTask{other}, true},
		"the milestone is there": {at(time.Minute), []aiv1.AgentTask{spec}, false},
		"the milestone is done":  {at(time.Minute), []aiv1.AgentTask{done}, false},
		"after an hour":          {at(time.Hour), nil, false},
		"from before the update": {nil, nil, false},
	} {
		for _, phase := range []aiv1.AgentPlanPhase{aiv1.AgentPlanIdle, aiv1.AgentPlanCreated} {
			m := planDraftsMap(phase, draft(c.at), c.tasks...)
			if hasCard(m, id) != c.want || hasCard(m, id+"/d1") != c.want || hasCard(m, id+"/d1/r1") != c.want {
				t.Errorf("%s, %s: plan %v, draft %v", name, phase, hasCard(m, id), hasCard(m, id+"/d1"))
			}
		}
	}
	m := planDraftsMap(aiv1.AgentPlanCreated, draft(at(time.Minute)))
	if c := cardOf(t, m, id+"/d1"); c.State != MapStateDone || c.DraftInfo.CreatedMilestoneIID != 12 || c.URL != "https://gl/m/12" {
		t.Errorf("created draft = %+v %+v", c, c.DraftInfo)
	}
	if c := cardOf(t, m, id); c.State != MapStateDone || len(c.PlanInfo.Drafts) != 0 {
		t.Errorf("its plan = %+v %+v", c, c.PlanInfo)
	}
}

func TestMapNeedsMarkTheClosestCard(t *testing.T) {
	spec := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive)))
	extra := func(it InboxItem) func(*mapInput) {
		it.Namespace = "team-a"
		return func(in *mapInput) { in.inbox = []InboxItem{it} }
	}
	tests := map[string]struct {
		it   InboxItem
		want string
	}{
		"an issue":                   {InboxItem{Project: "shop", Kind: "prompt", MilestoneIID: 12, IssueIID: 7}, shopI7},
		"an issue not on the map":    {InboxItem{Project: "shop", Kind: "prompt", MilestoneIID: 12, IssueIID: 99}, shopM12},
		"a lesson":                   {InboxItem{Project: "shop", Kind: "lesson", LessonID: 1}, "team-a/shop"},
		"a milestone not on the map": {InboxItem{Project: "api", Kind: "pause", MilestoneIID: 4}, "team-a/api"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m := mapShop(extra(tt.it), spec)
			for _, c := range m.Cards {
				if want := c.ID == tt.want; want != (len(c.Needs) == 1) {
					t.Errorf("%s has %d items", c.ID, len(c.Needs))
				}
			}
		})
	}
}

func TestMapNeedsTheOldestFirst(t *testing.T) {
	lesson := func(key string, at *metav1.Time) InboxItem {
		it := InboxItem{Namespace: "team-a", Project: "shop", Kind: "lesson", Key: key}
		if at != nil {
			it.At = &at.Time
		}
		return it
	}
	m := mapShop(func(in *mapInput) {
		in.inbox = []InboxItem{lesson("none", nil), lesson("new", minutesAgo(1)), lesson("same-b", minutesAgo(5)), lesson("same-a", minutesAgo(5)), lesson("old", minutesAgo(60))}
	}, stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive))))
	for _, c := range m.Cards {
		if c.ID != "team-a/shop" {
			continue
		}
		var keys []string
		for _, n := range c.Needs {
			keys = append(keys, n.Key)
		}
		if want := []string{"old", "same-a", "same-b", "new", "none"}; !slices.Equal(keys, want) {
			t.Errorf("needs %v, want %v", keys, want)
		}
	}
}

func TestMapProblems(t *testing.T) {
	later := metav1.NewTime(stateNow.Add(time.Hour))
	tests := map[string]struct {
		change func(shop, api *aiv1.AgentProject)
		want   []MapProblemKind
	}{
		"healthy":             {func(_, _ *aiv1.AgentProject) {}, nil},
		"one project is late": {func(shop, _ *aiv1.AgentProject) { shop.Status.LastSyncTime = minutesAgo(60) }, nil},
		"every project is late": {func(shop, api *aiv1.AgentProject) {
			shop.Status.LastSyncTime, api.Status.LastSyncTime = minutesAgo(16), minutesAgo(20)
		}, []MapProblemKind{MapProblemKindOperatorSilent}},
		"a failed sync": {func(shop, _ *aiv1.AgentProject) {
			shop.Status.Conditions = []metav1.Condition{{Type: "Synced", Status: metav1.ConditionFalse, Reason: "SyncFailed"}}
		}, []MapProblemKind{MapProblemKindSyncFailed}},
		"a suspended project": {func(shop, _ *aiv1.AgentProject) {
			shop.Spec.Suspend = true
			shop.Status.Conditions = []metav1.Condition{{Type: "Synced", Status: metav1.ConditionFalse, Reason: "Suspended"}}
		}, nil},
		"limits, once each": {func(shop, api *aiv1.AgentProject) {
			shop.Status.UsageLimits = []aiv1.UsageLimit{{Engine: "claude", Until: later}}
			api.Status.UsageLimits = []aiv1.UsageLimit{{Engine: "claude", Until: later}, {Engine: "cursor", Until: *minutesAgo(1)}}
			api.Status.GitLab = &aiv1.GitLabProjectStatus{RateLimit: &aiv1.GitLabRateLimitStatus{LimitedUntil: &later}}
		}, []MapProblemKind{MapProblemKindGitLabLimit, MapProblemKindUsageLimit}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m := mapShop(func(in *mapInput) { tt.change(in.projects["team-a/shop"], in.projects["team-a/api"]) })
			var got []MapProblemKind
			for _, p := range m.Problems {
				got = append(got, p.Kind)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("problems = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMapDiff(t *testing.T) {
	a := mapShop(nil, stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive))), stateRunning(7, 5, nil))
	if c, changed := mapDiff(a, a); changed {
		t.Errorf("the same map differs: %+v", c)
	}
	b := mapShop(nil, stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemMerged))))
	c, changed := mapDiff(a, b)
	if !changed || !slices.Equal(c.Gone, []string{"team-a/shop/t/shop-7"}) || !slices.Contains(c.GoneLinks, MapLink{"team-a/shop/t/shop-7", shopI7, MapLinkKindOn}) {
		t.Errorf("change = %+v", c)
	}
	var ids []string
	for _, card := range c.Cards {
		ids = append(ids, card.ID)
	}
	if want := []string{"team-a/shop", shopM12, shopI7}; !slices.Equal(ids, want) || c.Problems != nil {
		t.Errorf("changed cards = %v, want %v; problems %v", ids, want, c.Problems)
	}
}

func TestMapEvents(t *testing.T) {
	env := newTestEnv(t, oidcConfig(Rule{Roles: []string{"*"}, Projects: []string{"team-a/*"}}))
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	past := &fakePast{rows: map[store.ProjectKey][]store.PastMilestone{shopProject: {{IID: 1}}}}
	env.server.pastReads = past
	env.login(t, "/")
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, env.srv.URL+"/api/v1/map/events", nil)
	resp, err := env.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewReader(resp.Body)
	next := func(event string, v any) {
		t.Helper()
		for name := ""; ; {
			l, err := lines.ReadString('\n')
			if err != nil {
				t.Fatalf("stream ended before %s: %v", event, err)
			}
			if n, ok := strings.CutPrefix(l, "event: "); ok {
				name = strings.TrimSpace(n)
			}
			if d, ok := strings.CutPrefix(l, "data: "); ok {
				if name != event {
					t.Fatalf("event %s, want %s", name, event)
				}
				if err := json.Unmarshal([]byte(d), v); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
	}
	var m MapSnapshot
	next("map", &m)
	if n := cardOf(t, m, "team-a/shop").ProjectInfo.Done; n != 1 {
		t.Errorf("%d done milestones, want 1", n)
	}
	if !hasCard(m, "team-a/shop") {
		t.Fatalf("cards = %+v", m.Cards)
	}
	for _, c := range m.Cards {
		if c.Namespace != "team-a" {
			t.Errorf("card of a project without a grant: %s", c.ID)
		}
	}
	ap := get[aiv1.AgentProject](t, env, "shop")
	if err := env.reader.Delete(t.Context(), ap); err != nil {
		t.Fatal(err)
	}
	env.hub.Publish(Event{Kind: "project", Namespace: "team-a", Name: "shop", Project: "shop"})
	var c MapChange
	next("change", &c)
	if !slices.Contains(c.Gone, "team-a/shop") {
		t.Errorf("change = %+v, want team-a/shop gone", c)
	}
	// A write of jobs, which the other streams do not get, brings it up to date too.
	if err := env.reader.Create(t.Context(), &aiv1.AgentProject{Namespace: "team-a", Name: "late"}); err != nil {
		t.Fatal(err)
	}
	env.hub.Publish(Event{Kind: EventCI, Namespace: "team-a", Name: "late-1", Project: "late"})
	c = MapChange{}
	next("change", &c)
	if !slices.ContainsFunc(c.Cards, func(card MapCard) bool { return card.ID == "team-a/late" }) {
		t.Errorf("change = %+v, want team-a/late", c)
	}
	// So does one from the task it changed.
	st := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive)))
	task := stateTask(7, aiv1.TaskPhaseIdle, func(t *aiv1.AgentTask) {
		t.Status.Run.PushedSHA = "abc"
		t.Status.CI = &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateRunning, PipelineID: 9, Jobs: jobsOf(9, "lint")}
	})
	st.Spec.ProjectRef, task.Spec.ProjectRef = "late", "late"
	for _, o := range []*aiv1.AgentTask{&st, &task} {
		if err := env.reader.Create(t.Context(), o); err != nil {
			t.Fatal(err)
		}
	}
	env.hub.Publish(Event{Kind: "task", Namespace: "team-a", Name: task.Name, Project: "late"})
	next("change", &c)
	old := task.DeepCopy()
	task.Status.CI.Jobs = jobsOf(9, "lint", "test")
	if err := env.reader.Update(t.Context(), &task); err != nil {
		t.Fatal(err)
	}
	env.hub.Publish(Event{Kind: quietKind(old, &task), Namespace: "team-a", Name: task.Name, Project: "late"})
	c = MapChange{}
	next("change", &c)
	if len(c.Cards) != 1 || c.Cards[0].ID != "team-a/late/m12/i7" || c.Cards[0].Pipelines[0].Jobs.Passed != 2 {
		t.Errorf("change = %+v, want only the issue, with 2 jobs", c.Cards)
	}
	if n := past.reads.Load(); n != 1 {
		t.Errorf("the done milestones were read %d times, want once when the stream opened", n)
	}
}

// TestMapIssueStates: an issue's card has the state of its work.
func TestMapIssueStates(t *testing.T) {
	failed := func(t *aiv1.AgentTask) {
		t.Status.Run = aiv1.RunStatus{ObservedRunRequest: 1, LastResult: aiv1.RunResultFailed, LastActivityTime: minutesAgo(3)}
	}
	inPipeline := func(t *aiv1.AgentTask) {
		t.Status.Run.PushedSHA = "abc"
		t.Status.CI = &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateRunning}
	}
	handed := func(a *aiv1.AgentTask) {
		a.Status.Problems = []aiv1.ProblemStatus{{IssueIID: 7, Kind: string(aiv1.PauseRunFailed), OpenedAt: *minutesAgo(30), HandedOverAt: minutesAgo(5), NoteURL: "https://gitlab.com/n"}}
	}
	for name, tt := range map[string]struct {
		item  aiv1.AutopilotItem
		task  aiv1.AgentTask
		spec  func(*aiv1.AgentTask)
		want  MapState
		shows MapState // the project
	}{
		"not started": {item(7, aiv1.AutopilotItemActive), stateTask(7, aiv1.TaskPhasePending, nil), nil, MapStateWaiting, MapStateWaiting},
		"working":     {item(7, aiv1.AutopilotItemActive), stateRunning(7, 5, inCommand(2)), nil, MapStateRunning, MapStateRunning},
		"slow":        {item(7, aiv1.AutopilotItemActive), stateRunning(7, 60, inCommand(12)), nil, MapStateSlow, MapStateSlow},
		"overdue":     {item(7, aiv1.AutopilotItemActive), stateRunning(7, 60, stalled("Silent", 5)), nil, MapStateOverdue, MapStateOverdue},
		"waiting":     {heldFor(7, aiv1.PauseMergeRequest), ended(7, aiv1.RunResultSucceeded, 3, nil), nil, MapStateWaiting, MapStateWaiting},
		"in CI":       {item(7, aiv1.AutopilotItemActive), ended(7, aiv1.RunResultSucceeded, 8, inPipeline), nil, MapStateRunning, MapStateRunning},
		"failed":      {heldFor(7, aiv1.PauseRunFailed), stateTask(7, aiv1.TaskPhaseIdle, failed), nil, MapStateFailed, MapStateWaiting},
		"needs you":   {heldFor(7, aiv1.PauseRunFailed), stateTask(7, aiv1.TaskPhaseIdle, failed), handed, MapStateNeedsYou, MapStateNeedsYou},
		"merged":      {item(7, aiv1.AutopilotItemMerged), ended(7, aiv1.RunResultSucceeded, 3, nil), nil, MapStateDone, MapStateIdle},
	} {
		t.Run(name, func(t *testing.T) {
			st := stateSpec(autopilotOf(aiv1.AutopilotRunning, tt.item, item(8, aiv1.AutopilotItemMerged)))
			if tt.spec != nil {
				tt.spec(&st)
			}
			m := mapShop(nil, st, tt.task)
			c := cardOf(t, m, shopI7)
			if c.State != tt.want || (tt.want == MapStateNeedsYou) != (len(c.Needs) > 0) {
				t.Errorf("issue is %s with %d items, want %s: %+v", c.State, len(c.Needs), tt.want, c.IssueInfo.Work)
			}
			if p := cardOf(t, m, "team-a/shop"); name != "merged" && p.State != tt.shows {
				t.Errorf("project is %s, want %s", p.State, tt.shows)
			}
		})
	}
}

// A change of one issue sends only its card, and time that passes sends nothing.
func TestMapSendsChangedCards(t *testing.T) {
	st := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive), item(8, aiv1.AutopilotItemActive)))
	build := func(eight aiv1.AgentTask, now time.Time) MapSnapshot {
		p := &aiv1.AgentProject{Namespace: "team-a", Name: "shop"}
		p.Status.LastSyncTime = minutesAgo(0)
		return buildMap(mapInput{projects: map[string]*aiv1.AgentProject{"team-a/shop": p}, tasks: []aiv1.AgentTask{st, stateRunning(7, 60, inCommand(2)), eight},
			transcript: func(string, string) bool { return false }}, now)
	}
	before := build(stateTask(8, aiv1.TaskPhaseQueued, nil), stateNow)
	if c, ok := mapDiff(before, build(stateTask(8, aiv1.TaskPhaseQueued, nil), stateNow.Add(time.Minute))); ok {
		t.Errorf("a minute later: %+v", c)
	}
	c, _ := mapDiff(before, build(ended(8, aiv1.RunResultSucceeded, 1, nil), stateNow))
	if len(c.Cards) != 1 || c.Cards[0].ID != shopM12+"/i8" {
		t.Errorf("changed cards = %+v, want only #8", c.Cards)
	}
}

// A skipped issue is done on the map, unless it still needs you or runs.
func TestMapIssueStateSkipped(t *testing.T) {
	for want, i := range map[MapState]*MapIssueInfo{
		MapStateDone:     {State: "skipped"},
		MapStateNeedsYou: {State: "skipped", Work: &WorkState{State: WorkNeedsYou}},
		MapStateRunning:  {State: "skipped", Work: &WorkState{State: WorkWorking}},
	} {
		if got := mapIssueState(i); got != want {
			t.Errorf("%+v: %s, want %s", i, got, want)
		}
	}
}

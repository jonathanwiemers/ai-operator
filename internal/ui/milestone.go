package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/command"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// MilestoneView is one planned milestone: its spec task, autopilot queue,
// tracking issue, pilot and implement tasks. Pause reasons and proposal
// summaries are raw agent and CI text: the app shows them as text. Stored:
// its tasks are gone and the view is the snapshot's (history database):
// spec is empty (no name), ID 0, and there is no autopilot, pilot, prompt or
// task.
type MilestoneView struct {
	ID     int64          `json:"id"`
	IID    int64          `json:"iid"`
	Title  string         `json:"title"`
	WebURL string         `json:"webURL"`
	State  MilestoneState `json:"state"`
	Stored bool           `json:"stored,omitempty"`
	// StartedAt and DoneAt are its start and end, by the rule of
	// milestoneTimes; DoneAt only once it is done.
	StartedAt *time.Time `json:"startedAt,omitempty"`
	DoneAt    *time.Time `json:"doneAt,omitempty"`
	Spec      Task       `json:"spec"`
	// Work is what goes on in the milestone; absent when nothing does.
	Work *WorkState `json:"work,omitempty"`
	// Issues are the milestone's issues in plan order, then the autopilot's
	// items the plan lacks, as the snapshot holds them.
	Issues []MilestoneIssueRow `json:"issues"`
	// Releases are the milestone's release decisions by ID: live from
	// status.autopilot.releases, else the snapshot's.
	Releases  []ReleaseView       `json:"releases"`
	Autopilot *MilestoneAutopilot `json:"autopilot,omitempty"`
	Tracking  *TrackingIssueRef   `json:"tracking,omitempty"`
	Pilot     *MilestonePilot     `json:"pilot,omitempty"`
	// Inbox are the milestone's Inbox items, newest first: what needs an owner
	// there. Empty for a stored milestone.
	Inbox []InboxItem `json:"inbox"`
	// Prompts are the milestone's questions to its owners, newest first:
	// the open ones and the newest closed ones. Answers go to the pilot.
	Prompts []PromptView `json:"prompts"`
	// Tasks are the implement tasks, by issue IID.
	Tasks []Task `json:"tasks"`
	// Problems are the facts of the issues with an open problem
	// (problem.IIDs), by IID; none for a stored milestone.
	Problems []problem.Facts `json:"problems"`
	// Companions are the companion merge requests of the milestone's
	// issues, by home issue: drafts before the home merge, then their
	// landing.
	Companions []CompanionView `json:"companions"`
	// Pauses is the autopilot's pause history within the history's
	// retention: the newest 20 pauses (maxPauseViews), newest first, and the
	// totals of all. Absent without the history database or when it cannot
	// be read.
	Pauses *store.PauseHistory `json:"pauses,omitempty"`
	// Retrospective is live from task status, else the snapshot's; absent
	// while there is none.
	Retrospective *RetrospectiveView `json:"retrospective,omitempty"`
	Cost          `tstype:",extends"`
	// ProjectState is the state of the milestone's project, not its own: the
	// same as in the project's answers.
	ProjectState ProjectState `json:"projectState"`
	// Working are the milestone's issues with a run in progress, as
	// ProjectDetail has them.
	Working []WorkingNow `json:"working"`
	// Permissions is what the app may offer; the endpoints check again.
	Permissions *MilestonePermissions `json:"permissions,omitempty"`
}

// MilestoneIssueRow is an issue of a milestone. State is the autopilot
// item's in lower case, planned before autopilot queued it, closed for an
// issue the backfill found closed without a merge on record. Task is its live
// implement task, if any. Figures are absent without the history database
// or while the snapshot lacks the issue. Titles are untrusted text.
type MilestoneIssueRow struct {
	IID             int64             `json:"iid"`
	Title           string            `json:"title"`
	State           string            `json:"state" tstype:"'planned' | 'pending' | 'active' | 'merged' | 'skipped' | 'closed'"`
	MergeRequestIID int64             `json:"mergeRequestIID,omitempty"`
	MergeRequestURL string            `json:"mergeRequestURL,omitempty"`
	Task            string            `json:"task,omitempty"`
	Figures         *IssueFiguresView `json:"figures,omitempty"`
	// Version is the one the issue shipped in: that of the first Released
	// or AlreadyReleased decision that contains it.
	Version string `json:"version,omitempty"`
	// Tier is the planner's tier of the issue; absent without one.
	Tier *TierView `json:"tier,omitempty"`
	// MergedAt is when the issue merged: the autopilot item's MergedAt for a
	// live milestone, the latest merged event for a stored one. Absent unless
	// State is merged and the time was recorded.
	MergedAt *time.Time `json:"mergedAt,omitempty"`
	// Work is what goes on in the issue; absent for a finished one, one that
	// has not started, and in a stored milestone.
	Work *WorkState `json:"work,omitempty"`
	// The task's deferral, while its run request is pending and deferred.
	Deferral `tstype:",extends"`
}

// mergedTimes are the merge times of the autopilot items of st by IID; items
// without one are left out.
func mergedTimes(st *aiv1.AgentTask) map[int64]*time.Time {
	out := map[int64]*time.Time{}
	if st.Status.Autopilot == nil {
		return out
	}
	for _, it := range st.Status.Autopilot.Items {
		if it.MergedAt != nil {
			t := it.MergedAt.Time
			out[it.IID] = &t
		}
	}
	return out
}

// Deferral is why a pending run waits (usage or GitLab limit) and until when.
type Deferral struct {
	BlockReason   aiv1.BlockReason `json:"blockReason,omitempty"`
	DeferredUntil *metav1.Time     `json:"deferredUntil,omitempty"`
	Deferrals     int32            `json:"deferrals,omitempty"`
}

// deferralOf is the deferral of t, empty unless its run request is pending
// and deferred.
func deferralOf(t *aiv1.AgentTask) Deferral {
	if t == nil || !t.RunPending() || t.Status.Run.DeferredUntil == nil {
		return Deferral{}
	}
	r := &t.Status.Run
	return Deferral{BlockReason: r.BlockReason, DeferredUntil: r.DeferredUntil, Deferrals: r.Deferrals}
}

// TierView is the planner's tier (profile) of an issue, with the engine,
// model and effort of the project's profile of that name. They are absent
// when the project no longer has the profile; effort is absent off claude.
// Why is the planner's reason, untrusted text.
type TierView struct {
	Profile string `json:"profile"`
	Engine  string `json:"engine,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Why     string `json:"why,omitempty"`
}

// tierView is the tier of the planned issue pi in the defaulted spec, nil
// when the planner picked none.
func tierView(spec *aiv1.AgentProjectSpec, pi *aiv1.PlannedIssue) *TierView {
	if pi.Profile == "" {
		return nil
	}
	t := &TierView{Profile: pi.Profile, Why: pi.ProfileWhy}
	if p, ok := spec.Profile(pi.Profile); ok {
		t.Engine, t.Model = string(p.Engine), p.Model
		if p.Engine.ClaudeCLI() {
			t.Effort = p.Effort
		}
	}
	return t
}

// IssueFiguresView is an issue's time and spend: wallSec from its first run
// to its merge (or now), 0 if it never ran; agentSec its calls' durations;
// pausedSec the milestone's pauses over it (open ones up to now). Its cost
// is unknown without calls, never $0. It stays a view because it hides the
// store's issue fields (the issue row has them) and sends the agent time in
// seconds and the spend as a cost chip.
type IssueFiguresView struct {
	store.IssueFigures `tstype:",extends"`
	AgentSec           int64 `json:"agentSec"`
	Cost               `tstype:",extends"`
}

func issueFiguresView(f store.IssueFigures) *IssueFiguresView {
	c := callsCost(f.Spend)
	// The row has no room for the breakdown; the issue's view will.
	c.Spend = nil
	return &IssueFiguresView{IssueFigures: f, AgentSec: f.AgentMS / 1000, Cost: c}
}

// milestoneDetailReader reads a milestone's snapshot and its issues' figures
// (the history store).
type milestoneDetailReader interface {
	Milestone(ctx context.Context, project store.ProjectKey, iid int64, now time.Time) (store.MilestoneDetail, error)
	IssueFigures(ctx context.Context, project store.ProjectKey, milestone, issue int64, now time.Time) (store.IssueFigures, error)
}

// milestoneDetailStore is the reader of milestone snapshots, nil without
// the history database.
func (s *Server) milestoneDetailStore() milestoneDetailReader {
	return storeOr(s.milestoneDetails, s.spendStore())
}

// issueRows are the issues of the snapshot of the spec task st, with their
// implement tasks from byIssue, their planned tiers from the profiles of
// the defaulted spec and the versions of its release decisions.
func issueRows(spec *aiv1.AgentProjectSpec, st *aiv1.AgentTask, byIssue map[int64]string, now time.Time) []MilestoneIssueRow {
	rows := []MilestoneIssueRow{}
	tiers := map[int64]*TierView{}
	for i := range st.Status.Plan {
		tiers[st.Status.Plan[i].IID] = tierView(spec, &st.Status.Plan[i])
	}
	snap, _ := history.Snapshot(st, "", now)
	merged := mergedTimes(st)
	for _, is := range snap.Issues {
		r := MilestoneIssueRow{IID: is.IID, Title: is.Title, State: is.State,
			MergeRequestIID: is.MergeRequestIID, MergeRequestURL: is.MergeRequestURL, Task: byIssue[is.IID], Tier: tiers[is.IID]}
		if is.State == "merged" {
			r.MergedAt = merged[is.IID]
		}
		rows = append(rows, r)
	}
	setIssueVersions(rows, liveReleases(st))
	return rows
}

// milestoneProblems are the facts of st's problems from its implement tasks
// and issue rows: no GitLab calls.
func milestoneProblems(web string, st *aiv1.AgentTask, tasks []aiv1.AgentTask, rows []MilestoneIssueRow) []problem.Facts {
	out, titles, open := []problem.Facts{}, map[int64]string{}, map[int64]bool{}
	for _, r := range rows {
		titles[r.IID], open[r.IID] = r.Title, r.State != "merged" && r.State != "skipped" && r.State != "closed"
	}
	for _, iid := range problem.IIDs(st) {
		is := problem.IssueFacts{IID: iid, Title: titles[iid], URL: fmt.Sprintf("%s/-/issues/%d", web, iid)}
		out = append(out, problem.Build(is, issueTask(tasks, iid), st.Status.Plan, open))
	}
	return out
}

// ReleaseView is one release decision of a milestone (aiv1.ReleaseRecord).
// Why and Reason are untrusted text: the app shows them as text. Unset
// times are absent.
type ReleaseView struct {
	ID            int64             `json:"id"`
	By            aiv1.ReleaseBy    `json:"by"`
	Actor         string            `json:"actor,omitempty"`
	Why           string            `json:"why,omitempty"`
	AfterIssue    int64             `json:"afterIssue,omitempty"`
	SHA           string            `json:"sha,omitempty"`
	ReleasedSHA   string            `json:"releasedSHA,omitempty"`
	State         aiv1.ReleaseState `json:"state"`
	Reason        string            `json:"reason,omitempty"`
	Issues        []int64           `json:"issues"`
	MergeRequests []int64           `json:"mergeRequests"`
	Version       string            `json:"version,omitempty"`
	PipelineURL   string            `json:"pipelineURL,omitempty"`
	ReleaseURL    string            `json:"releaseURL,omitempty"`
	DecidedAt     *time.Time        `json:"decidedAt,omitempty"`
	StartedAt     *time.Time        `json:"startedAt,omitempty"`
	EndedAt       *time.Time        `json:"endedAt,omitempty"`
}

// liveReleases are the views of the spec task st's release decisions
// (status.autopilot.releases), by ID; never nil.
func liveReleases(st *aiv1.AgentTask) []ReleaseView {
	out := []ReleaseView{}
	if st.Status.Autopilot == nil {
		return out
	}
	for _, r := range st.Status.Autopilot.Releases {
		v := ReleaseView{ID: r.ID, By: r.By, Actor: r.Actor, Why: r.Why, AfterIssue: r.AfterIssue, SHA: r.SHA,
			ReleasedSHA: r.ReleasedSHA, State: r.State, Reason: r.Reason, Issues: nonNilIDs(r.Issues),
			MergeRequests: nonNilIDs(r.MergeRequests), Version: r.Version, PipelineURL: r.PipelineURL,
			ReleaseURL: r.ReleaseURL, DecidedAt: optTime(r.DecidedAt.Time)}
		if r.StartedAt != nil {
			v.StartedAt = optTime(r.StartedAt.Time)
		}
		if r.EndedAt != nil {
			v.EndedAt = optTime(r.EndedAt.Time)
		}
		out = append(out, v)
	}
	return byReleaseID(out)
}

// storedReleases are the views of a snapshot's release decisions, by ID;
// never nil.
func storedReleases(recs []store.ReleaseSnapshot) []ReleaseView {
	out := []ReleaseView{}
	for _, r := range recs {
		out = append(out, ReleaseView{ID: r.ID, By: aiv1.ReleaseBy(r.By), Actor: r.Actor, Why: r.Why,
			AfterIssue: r.AfterIID, SHA: r.SHA, ReleasedSHA: r.ReleasedSHA, State: aiv1.ReleaseState(r.State),
			Reason: r.Reason, Issues: nonNilIDs(r.Issues), MergeRequests: nonNilIDs(r.MergeRequests),
			Version: r.Version, PipelineURL: r.PipelineURL, ReleaseURL: r.ReleaseURL, DecidedAt: optTime(r.DecidedAt),
			StartedAt: optTime(r.StartedAt), EndedAt: optTime(r.EndedAt)})
	}
	return byReleaseID(out)
}

func byReleaseID(rs []ReleaseView) []ReleaseView {
	slices.SortStableFunc(rs, func(a, b ReleaseView) int { return cmp.Compare(a.ID, b.ID) })
	return rs
}

// setIssueVersions gives each row the version of the first Released or
// AlreadyReleased decision of rs (by ID) that contains its issue.
func setIssueVersions(rows []MilestoneIssueRow, rs []ReleaseView) {
	for i := range rows {
		for _, r := range rs {
			if (r.State == aiv1.ReleaseReleased || r.State == aiv1.ReleaseAlreadyReleased) && slices.Contains(r.Issues, rows[i].IID) {
				rows[i].Version = r.Version
				break
			}
		}
	}
}

// nonNilIDs is s, or an empty slice for nil.
func nonNilIDs(s []int64) []int64 {
	if s == nil {
		return []int64{}
	}
	return s
}

// storedMilestoneView is the view of a milestone whose tasks are gone, from
// its snapshot d.
func storedMilestoneView(p *aiv1.AgentProject, d store.MilestoneDetail) MilestoneView {
	web := gitLabRef(p).WebURL
	v := MilestoneView{IID: d.IID, Title: d.Title, WebURL: cmp.Or(d.WebURL, fmt.Sprintf("%s/-/milestones/%d", web, d.IID)),
		State: storedMilestoneState(d.MilestoneRow), Stored: true, Issues: []MilestoneIssueRow{}, Problems: []problem.Facts{}, Prompts: []PromptView{},
		Tasks: []Task{}, Companions: []CompanionView{}, Inbox: []InboxItem{}, Cost: callsCost(d.Spend), Releases: storedReleases(d.Releases), StartedAt: optTime(d.StartedAt)}
	if v.State == MilestoneStateDone {
		v.DoneAt = optTime(d.DoneAt)
	}
	for _, f := range d.Issues {
		r := MilestoneIssueRow{IID: f.IID, Title: f.Title, State: f.State,
			MergeRequestIID: f.MRIID, MergeRequestURL: f.MRURL, Figures: issueFiguresView(f)}
		if f.State == "merged" {
			r.MergedAt = f.MergedAt
		}
		v.Issues = append(v.Issues, r)
	}
	setIssueVersions(v.Issues, v.Releases)
	if d.TrackingIID != 0 {
		v.Tracking = &TrackingIssueRef{IID: d.TrackingIID, WebURL: fmt.Sprintf("%s/-/issues/%d", web, d.TrackingIID)}
	}
	v.Retrospective = storedRetrospective(web, v.Tracking, d)
	return v
}

// MilestonePermissions: gitlab, the chat can be shown (after connecting);
// steer, the user may post to the pilot; chat, the user may ask the pilot
// on the Desk; transcript, the user may see its live transcript; merge, the
// user may send merge anyway: chat and one of the milestone's owner subjects
// (the operator checks again); draft, the user may ask the pilot for a draft
// of a follow-up milestone (the Coordinate task's "draft" command): as merge,
// while the pilot exists and a follow-up of the retrospective is open;
// followUp, the user may create a follow-up milestone from the Desk (POST
// …/followup): steer, one of the milestone's owner subjects, and a
// follow-up of the retrospective is open, also once its tasks are gone;
// dismiss, the user may dismiss the remaining follow-ups (POST
// …/followups/dismiss): steer, one of the owner subjects, on an open
// autopilot milestone whose posted retrospective has open follow-ups none
// dismissed yet.
type MilestonePermissions struct {
	GitLab     bool `json:"gitlab"`
	Steer      bool `json:"steer"`
	Chat       bool `json:"chat"`
	Transcript bool `json:"transcript"`
	Merge      bool `json:"merge"`
	Draft      bool `json:"draft"`
	FollowUp   bool `json:"followUp"`
	Dismiss    bool `json:"dismiss"`
	// Parallel: may set the milestone's parallel limit ("parallel N"), as
	// Merge.
	Parallel bool `json:"parallel"`
}

// MilestoneAutopilot is the autopilot of a milestone and its queue.
type MilestoneAutopilot struct {
	Phase        aiv1.AutopilotPhase `json:"phase"`
	PausedReason string              `json:"pausedReason,omitempty"`
	// ResumeRefused says why Resume of a needsInput pause over PausedFor is
	// refused (aiv1.AutopilotStatus ResumeRefused); empty when it lifts it.
	ResumeRefused string `json:"resumeRefused,omitempty"`
	WaitingFor    int64  `json:"waitingFor,omitempty"`
	// PauseKind and PausedFor say why and over which issue it paused;
	// Head is that issue's pushed head (what "merge anyway" names) and
	// ReviewErrors why its reviewers failed.
	PauseKind aiv1.PauseKind `json:"pauseKind,omitempty"`
	PausedFor int64          `json:"pausedFor,omitempty"`
	// PauseIssue is the issue whose problem the pause belongs to
	// (aiv1.ProblemIssue), 0 for a pause of the whole milestone.
	PauseIssue    int64               `json:"pauseIssue,omitempty"`
	Head          string              `json:"head,omitempty"`
	ReviewErrors  []aiv1.ReviewError  `json:"reviewErrors,omitempty"`
	MergeOverride *aiv1.MergeOverride `json:"mergeOverride,omitempty"`
	// Exits are the ways out of the pause (aiv1.PauseExits) with their
	// live state and the viewer's buttons, while paused (set by the handler,
	// which knows the viewer).
	Exits []ExitView `json:"exits,omitempty"`
	// Report explains the pause: the problem of PauseIssue, while paused.
	Report *ProblemReport `json:"report,omitempty"`
	// Holds are the Active items with a hold, in queue order, each with its
	// ways out (set by the handler, as Exits).
	Holds []HoldView  `json:"holds"`
	Items []QueueItem `json:"items"`
	// QueuedBehind are the older autopilot milestones it waits for, ascending,
	// while it waits for its turn to be planned (running, not paused: no
	// Inbox item).
	QueuedBehind []int64 `json:"queuedBehind,omitempty"`
	// Running counts the items in lane running, out of MaxParallel (the
	// effective limit); Landing is the item that lands.
	Running     int   `json:"running"`
	MaxParallel int32 `json:"maxParallel,omitempty"`
	Landing     int64 `json:"landing,omitempty"`
}

// HoldView is an issue the autopilot holds (aiv1.ItemHold): Head is its
// pushed head and ReviewErrors why its reviewers failed, as for the paused
// issue; Exits are the ways out of the hold.
type HoldView struct {
	IID          int64              `json:"iid"`
	Title        string             `json:"title"`
	Kind         aiv1.PauseKind     `json:"kind"`
	Reason       string             `json:"reason"`
	Since        metav1.Time        `json:"since"`
	Head         string             `json:"head,omitempty"`
	ReviewErrors []aiv1.ReviewError `json:"reviewErrors,omitempty"`
	Exits        []ExitView         `json:"exits,omitempty"`
	// ResumeRemedy is what Resume on this hold starts (aiv1.ItemHold
	// ResumeRemedy): "rebase", "retryJobs" or empty.
	ResumeRemedy string `json:"resumeRemedy,omitempty"`
	// ResumeRefused says why Resume on this hold is refused (aiv1.ItemHold
	// ResumeRefused); empty when Resume lifts it.
	ResumeRefused string `json:"resumeRefused,omitempty"`
	// Report explains the hold's problem.
	Report *ProblemReport `json:"report,omitempty"`
}

// QueueItem is an issue in the autopilot's queue, in queue order.
type QueueItem struct {
	IID             int64                   `json:"iid"`
	Title           string                  `json:"title"`
	State           aiv1.AutopilotItemState `json:"state"`
	MergeRequestIID int64                   `json:"mergeRequestIID,omitempty"`
	MergeRequestURL string                  `json:"mergeRequestURL,omitempty"`
	// Task is the issue's implement task, if there is one.
	Task string `json:"task,omitempty"`
	// Lane is where the item is (queueLane); Wave its layer in the plan
	// graph (planWaves), 0 outside the plan. WaitingFor are the unmerged
	// planned dependencies of a waiting item; empty, it waits for a free
	// slot or its turn.
	Lane       string         `json:"lane" tstype:"'running' | 'landing' | 'ready' | 'waiting' | 'held' | 'done'"`
	Wave       int            `json:"wave,omitempty"`
	WaitingFor []int64        `json:"waitingFor,omitempty"`
	Hold       *aiv1.ItemHold `json:"hold,omitempty"`
	ReadyAt    *metav1.Time   `json:"readyAt,omitempty"`
	// CIGreenSinceHold: the held issue's pipeline turned green since the
	// hold (ciGreenSinceHold).
	CIGreenSinceHold bool `json:"ciGreenSinceHold,omitempty"`
	// Work is what goes on in the issue, as in its MilestoneIssueRow.
	Work     *WorkState `json:"work,omitempty"`
	Deferral `tstype:",extends"`
}

// waitsForItem reports whether it waits for dep, a planned dependency of it.
// Met as in the controller's startable: merged, not in the queue (nil), or
// skipped for an item an owner let start anyway.
func waitsForItem(it, dep *aiv1.AutopilotItem) bool {
	return dep != nil && dep.State != aiv1.AutopilotItemMerged && (dep.State != aiv1.AutopilotItemSkipped || !it.StartAnyway)
}

// openWaits are the issues that the pending item it still waits for: those of
// its planned dependencies deps, then those an owner chose, which may be outside
// the queue. item is an item of the queue, nil for another issue.
func openWaits(it *aiv1.AutopilotItem, deps []int64, item func(iid int64) *aiv1.AutopilotItem) []int64 {
	var out []int64
	for _, d := range deps {
		if waitsForItem(it, item(d)) {
			out = append(out, d)
		}
	}
	for _, d := range it.WaitsFor {
		if dep := item(d); (dep == nil || dep.State != aiv1.AutopilotItemMerged) && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// queueLane is the lane of the item it of the autopilot ap.
func queueLane(ap *aiv1.AutopilotStatus, it *aiv1.AutopilotItem) string {
	switch {
	case it.State == aiv1.AutopilotItemMerged || it.State == aiv1.AutopilotItemSkipped:
		return "done"
	case it.State != aiv1.AutopilotItemActive:
		return "waiting"
	case it.Hold != nil:
		return "held"
	case it.IID == ap.Landing:
		return "landing"
	case it.ReadyAt != nil:
		return "ready"
	}
	return "running"
}

// planWaves is the layer of every planned issue in the plan graph: 1
// without planned dependencies, else 1 + the highest wave of its
// dependencies. A dependency that closes a cycle counts as 0.
func planWaves(plan []aiv1.PlannedIssue) map[int64]int {
	deps, waves := map[int64][]int64{}, map[int64]int{}
	for _, pi := range plan {
		deps[pi.IID] = pi.DependsOn
	}
	var wave func(iid int64) int
	wave = func(iid int64) int {
		if w, ok := waves[iid]; ok {
			return w
		}
		waves[iid] = 0 // in progress: a cycle back here counts 0
		w := 1
		for _, d := range deps[iid] {
			if _, planned := deps[d]; planned {
				w = max(w, wave(d)+1)
			}
		}
		waves[iid] = w
		return w
	}
	for _, pi := range plan {
		wave(pi.IID)
	}
	return waves
}

// TrackingIssueRef is the milestone's tracking issue, its chat.
type TrackingIssueRef struct {
	IID    int64  `json:"iid"`
	WebURL string `json:"webURL"`
}

// MilestonePilot is the milestone's pilot (its Coordinate task).
type MilestonePilot struct {
	Task     string             `json:"task"`
	Autonomy aiv1.PilotAutonomy `json:"autonomy"`
	// Proposals are the open ones, waiting for an owner's yes: those made
	// before proposals became prompts.
	Proposals []ProposalView `json:"proposals"`
	CostUSD   string         `json:"costUSD"`
	// Phase, Message and PodName say whether the pilot is up to answer.
	Phase   aiv1.TaskPhase `json:"phase,omitempty"`
	Message string         `json:"message,omitempty"`
	PodName string         `json:"podName,omitempty"`
	// Acted are the proposals the operator ran without a prompt (the
	// pilot's own actions and accepted proposals), newest first. Summary,
	// why and lines are untrusted.
	Acted []aiv1.PilotActed `json:"acted"`
	// Interventions are the pilot's own actions per problem, by issue IID
	// (0: the milestone) and kind.
	Interventions []InterventionView `json:"interventions"`
}

// InterventionView is how many of its own actions the pilot used on a
// problem, an issue (0 for the milestone) with a kind, of the project's
// pilot.maxTriesPerProblem.
type InterventionView struct {
	IssueIID int64  `json:"issueIID"`
	Kind     string `json:"kind"`
	Used     int32  `json:"used"`
	Max      int32  `json:"max"`
}

// interventionViews are the tries of the pilot status ps by issue IID and
// kind.
func interventionViews(p *aiv1.AgentProject, ps *aiv1.PilotStatus) []InterventionView {
	views := []InterventionView{}
	if ps == nil {
		return views
	}
	limit := p.Spec.Pilot.MaxTriesPerProblem
	if limit <= 0 {
		limit = aiv1.DefaultPilotTries
	}
	for key, t := range ps.Tries {
		issue, kind, _ := strings.Cut(key, "/")
		iid, err := strconv.ParseInt(issue, 10, 64)
		if err != nil {
			continue
		}
		views = append(views, InterventionView{IssueIID: iid, Kind: kind, Used: t.Count, Max: limit})
	}
	slices.SortFunc(views, func(a, b InterventionView) int {
		return cmp.Or(cmp.Compare(a.IssueIID, b.IssueIID), cmp.Compare(a.Kind, b.Kind))
	})
	return views
}

// ProposalView is an open proposal of the pilot.
type ProposalView struct {
	ID       int64        `json:"id"`
	Summary  string       `json:"summary"`
	PostedAt *metav1.Time `json:"postedAt,omitempty"`
}

// maxPauseViews bounds the pauses a milestone view carries; its totals
// cover all of them.
const maxPauseViews = 20

// pauseReader reads a milestone's pauses (the history store).
type pauseReader interface {
	Pauses(ctx context.Context, project store.ProjectKey, milestone int64, now time.Time) (store.PauseHistory, error)
}

// pauseStore is the reader of pauses, nil without the history database.
func (s *Server) pauseStore() pauseReader {
	return storeOr(s.pauses, s.spendStore())
}

// milestonePauses is the pause history of the milestone, nil without the
// history database or when it fails (logged).
func (s *Server) milestonePauses(ctx context.Context, ap *aiv1.AgentProject, iid int64, now time.Time) *store.PauseHistory {
	st := s.pauseStore()
	if st == nil {
		return nil
	}
	h, err := st.Pauses(ctx, store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name}, iid, now)
	if err != nil {
		s.log.Error(err, "cannot read the milestone's pauses", "namespace", ap.Namespace, "project", ap.Name, "milestone", iid)
		return nil
	}
	return newestPauses(h)
}

// newestPauses keeps the newest maxPauseViews pauses of h, newest first,
// and the totals of all.
func newestPauses(h store.PauseHistory) *store.PauseHistory {
	newest := make([]store.Pause, 0, min(len(h.Pauses), maxPauseViews))
	for i := len(h.Pauses) - 1; i >= 0 && len(newest) < maxPauseViews; i-- {
		newest = append(newest, h.Pauses[i])
	}
	return &store.PauseHistory{Pauses: newest, Totals: h.Totals}
}

// milestoneTasks returns the spec task and the Coordinate task of the
// milestone with the IID, nil where there is none.
func milestoneTasks(tasks []aiv1.AgentTask, iid int64) (st, coord *aiv1.AgentTask) {
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Milestone == nil || t.Spec.Milestone.IID != iid {
			continue
		}
		switch t.Spec.Type {
		case aiv1.TaskTypeSpec:
			st = t
		case aiv1.TaskTypeCoordinate:
			coord = t
		}
	}
	return st, coord
}

// trackingIssueIID is the milestone's tracking issue: the autopilot's, else
// the one "/pilot coordinate" opened, else that of an autopilot switched
// off. 0 without one.
func trackingIssueIID(st, coord *aiv1.AgentTask) int64 {
	ap := st.Status.Autopilot
	if ap != nil && ap.TrackingIssueIID != 0 && ap.Phase != aiv1.AutopilotOff {
		return ap.TrackingIssueIID
	}
	if coord != nil && coord.Spec.Issue != nil && coord.Spec.Issue.IID != 0 {
		return coord.Spec.Issue.IID
	}
	if ap != nil {
		return ap.TrackingIssueIID
	}
	return 0
}

// queuedBehind are the older autopilot milestones the spec task st waits
// for, ascending, while it waits for its turn to be planned; nil otherwise.
func queuedBehind(st *aiv1.AgentTask) []int64 {
	ap := st.Status.Autopilot
	if ap == nil || st.Spec.RunRequest != 0 || len(st.Status.Plan) != 0 || len(st.Spec.QueuedBehind) == 0 {
		return nil
	}
	return slices.Sorted(slices.Values(st.Spec.QueuedBehind))
}

// milestoneView builds the view of the milestone of st from the project's
// tasks.
func milestoneView(p *aiv1.AgentProject, tasks []aiv1.AgentTask, st, coord *aiv1.AgentTask, now time.Time) MilestoneView {
	ms, web := st.Spec.Milestone, gitLabRef(p).WebURL
	inbox := inboxOf(map[string]*aiv1.AgentProject{p.Namespace + "/" + p.Name: p}, tasks, now)
	works := newWorks(p, tasks, workNeedsOf(inbox), now)
	v := MilestoneView{ID: ms.ID, IID: ms.IID, Title: ms.Title, WebURL: fmt.Sprintf("%s/-/milestones/%d", web, ms.IID),
		State: liveMilestoneState(st), Spec: taskView(st, p, now), Tasks: []Task{},
		ProjectState: works.project(), Work: works.milestone(ms.IID), Working: runningIssues(p, tasks, WorkingNow{}, ms.IID, now)}
	works.setRunning(v.Working)
	v.Inbox = slices.DeleteFunc(inbox, func(it InboxItem) bool { return it.MilestoneIID != ms.IID })
	var cost float64
	byIssue := map[int64]string{}
	deferred := map[int64]Deferral{}
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Milestone == nil || t.Spec.Milestone.IID != ms.IID {
			continue
		}
		cost += aiv1.CostOf(t.Status.Run.CostUSD)
		if t.Spec.Type == aiv1.TaskTypeImplement {
			view := taskView(t, p, now)
			view.Work = works.task(t)
			v.Tasks = append(v.Tasks, view)
			if t.Spec.Issue != nil {
				byIssue[t.Spec.Issue.IID] = t.Name
				deferred[t.Spec.Issue.IID] = deferralOf(t)
			}
		}
	}
	sortTasks(v.Tasks)
	spec := p.Spec.WithDefaults()
	v.Issues, v.Releases = issueRows(&spec, st, byIssue, now), liveReleases(st)
	for i := range v.Issues {
		v.Issues[i].Deferral, v.Issues[i].Work = deferred[v.Issues[i].IID], works.issue(v.Issues[i].IID)
	}
	v.Problems = milestoneProblems(web, st, tasks, v.Issues)
	v.Companions = milestoneCompanions(p, tasks, ms.IID)
	v.Cost = tasksCost(cost)
	if ap := st.Status.Autopilot; ap != nil {
		titles, deps, items := map[int64]string{}, map[int64][]int64{}, map[int64]*aiv1.AutopilotItem{}
		for _, pi := range st.Status.Plan {
			titles[pi.IID], deps[pi.IID] = pi.Title, pi.DependsOn
		}
		for i := range ap.Items {
			items[ap.Items[i].IID] = &ap.Items[i]
		}
		waves, tries := planWaves(st.Status.Plan), problemTriesOf(p, st, coord, tasks)
		a := &MilestoneAutopilot{Phase: ap.Phase, PausedReason: ap.PausedReason, ResumeRefused: ap.ResumeRefused, WaitingFor: waitingFor(ap, tasks), PauseKind: ap.PauseKind,
			PausedFor: ap.PausedFor, PauseIssue: aiv1.ProblemIssue(ap), MergeOverride: ap.MergeOverride, Holds: []HoldView{}, Items: []QueueItem{}, MaxParallel: ap.MaxParallel, Landing: ap.Landing}
		for i := range tasks {
			if t := &tasks[i]; ap.Phase == aiv1.AutopilotPaused && ap.PausedFor != 0 && t.Spec.Issue != nil && t.Spec.Issue.IID == ap.PausedFor {
				a.Head, a.ReviewErrors = t.Status.Run.PushedSHA, t.Status.Run.ReviewErrorKinds
			}
		}
		if ap.Phase == aiv1.AutopilotPaused {
			a.Report = tries.report(a.PauseIssue)
		}
		a.QueuedBehind = queuedBehind(st)
		for i := range ap.Items {
			it := &ap.Items[i]
			q := QueueItem{IID: it.IID, Title: titles[it.IID], State: it.State, MergeRequestIID: it.MergeRequestIID, MergeRequestURL: it.MergeRequestURL, Task: byIssue[it.IID],
				Lane: queueLane(ap, it), Wave: waves[it.IID], Hold: it.Hold, ReadyAt: it.ReadyAt, Work: works.issue(it.IID), Deferral: deferred[it.IID]}
			q.CIGreenSinceHold = it.State == aiv1.AutopilotItemActive && ciGreenSinceHold(issueTask(tasks, it.IID), it.Hold)
			if q.Lane == "waiting" {
				q.WaitingFor = openWaits(it, deps[it.IID], func(d int64) *aiv1.AutopilotItem { return items[d] })
			}
			if q.Lane == "running" {
				a.Running++
			}
			if h := it.Hold; h != nil && it.State == aiv1.AutopilotItemActive {
				hv := HoldView{IID: it.IID, Title: titles[it.IID], Kind: h.Kind, Reason: h.Reason, Since: h.Since, ResumeRemedy: h.ResumeRemedy, ResumeRefused: h.ResumeRefused,
					Report: tries.report(it.IID)}
				if t := issueTask(tasks, it.IID); t != nil {
					hv.Head, hv.ReviewErrors = t.Status.Run.PushedSHA, t.Status.Run.ReviewErrorKinds
				}
				a.Holds = append(a.Holds, hv)
			}
			a.Items = append(a.Items, q)
		}
		v.Autopilot = a
	}
	if iid := trackingIssueIID(st, coord); iid != 0 {
		v.Tracking = &TrackingIssueRef{IID: iid, WebURL: fmt.Sprintf("%s/-/issues/%d", web, iid)}
	}
	if coord != nil {
		pv := &MilestonePilot{Task: coord.Name, Autonomy: p.Spec.Pilot.AutonomyOf(coord), Proposals: []ProposalView{},
			CostUSD: aiv1.ShowCost(aiv1.CostOf(coord.Status.Run.CostUSD)), Phase: coord.Status.Phase, Message: coord.Status.Message, PodName: coord.Status.PodName,
			Acted: []aiv1.PilotActed{}, Interventions: interventionViews(p, coord.Status.Pilot)}
		if ps := coord.Status.Pilot; ps != nil {
			for _, pr := range ps.Proposals {
				pv.Proposals = append(pv.Proposals, ProposalView{ID: pr.ID, Summary: pr.Summary, PostedAt: pr.PostedAt})
			}
			for _, a := range slices.Backward(ps.Acted) {
				pv.Acted = append(pv.Acted, a)
			}
		}
		v.Pilot = pv
	}
	if v.Retrospective = liveRetrospective(web, v.Tracking, st, coord); v.Retrospective != nil {
		v.Retrospective.Draft = followUpDraftView(coord)
	}
	return v
}

// loadMilestone reads the project and the spec and Coordinate tasks of the
// milestone of the request path. A milestone without a spec task is not
// found.
func (s *Server) loadMilestone(w http.ResponseWriter, r *http.Request) (*aiv1.AgentProject, []aiv1.AgentTask, *aiv1.AgentTask, *aiv1.AgentTask, bool) {
	ap, tasks, iid, ok := s.loadMilestoneIID(w, r)
	if !ok {
		return nil, nil, nil, nil, false
	}
	st, coord := milestoneTasks(tasks, iid)
	if st == nil {
		notFound(w)
		return nil, nil, nil, nil, false
	}
	return ap, tasks, st, coord, true
}

// loadMilestoneIID reads the project and its tasks and the milestone IID
// of the request path.
func (s *Server) loadMilestoneIID(w http.ResponseWriter, r *http.Request) (*aiv1.AgentProject, []aiv1.AgentTask, int64, bool) {
	ap, tasks, ok := s.loadProject(w, r)
	if !ok {
		return nil, nil, 0, false
	}
	iid, err := strconv.ParseInt(r.PathValue("iid"), 10, 64)
	if err != nil {
		notFound(w)
		return nil, nil, 0, false
	}
	return ap, tasks, iid, true
}

// milestone returns one milestone of a project: from its live tasks, else
// from the snapshot of the history database.
func (s *Server) milestone(w http.ResponseWriter, r *http.Request) {
	ap, tasks, iid, ok := s.loadMilestoneIID(w, r)
	if !ok {
		return
	}
	st, coord := milestoneTasks(tasks, iid)
	if st == nil {
		s.storedMilestone(w, r, ap, tasks, iid)
		return
	}
	now := time.Now()
	v := milestoneView(ap, tasks, st, coord, now)
	v.Cost = s.scopeCost(r.Context(), store.SpendScope{Namespace: ap.Namespace, Project: ap.Name, MilestoneIID: v.IID}, v.Cost)
	v.Pauses = s.milestonePauses(r.Context(), ap, v.IID, now)
	var snapshot store.MilestoneDetail
	if d := s.issueFigures(r.Context(), ap, &v, now); d != nil {
		if snapshot = *d; v.Retrospective == nil {
			v.Retrospective = storedRetrospective(gitLabRef(ap).WebURL, v.Tracking, *d)
		}
	}
	started, done := milestoneTimes(st, snapshot.StartedAt, snapshot.DoneAt)
	v.StartedAt, v.DoneAt = optTime(started), optTime(done)
	s.addCostDrivers(r.Context(), ap, v.IID, v.Retrospective)
	p := principalOf(r)
	perms := s.milestonePermissions(p, ap, true, st.Spec.OwnerSubjects)
	v.Permissions = &perms
	v.Permissions.Parallel = v.Permissions.Merge
	v.Permissions.Draft = v.Permissions.Merge && coord != nil && openFollowUps(v.Retrospective)
	v.Permissions.FollowUp = v.Permissions.Steer && slices.Contains(st.Spec.OwnerSubjects, p.Username) && openFollowUps(v.Retrospective)
	v.Permissions.Dismiss = v.Permissions.Steer && slices.Contains(st.Spec.OwnerSubjects, p.Username) && dismissable(st)
	if v.Autopilot != nil {
		v.Autopilot.Exits = exitViews(st.Status.Autopilot, tasks, ap, *v.Permissions)
		for i := range v.Autopilot.Holds {
			h := &v.Autopilot.Holds[i]
			h.Exits = pauseExitViews(h.Kind, h.IID, st.Status.Autopilot, tasks, ap, *v.Permissions)
		}
	}
	var target string
	if coord != nil {
		target = coord.Name
	}
	v.Prompts = promptViews(st, target, p.Username, v.Permissions.Chat)
	writeJSON(w, http.StatusOK, v)
}

// milestonePermissions returns what p may do on a milestone of ap: chat only
// when canChat, merge only as one of owners (its Plan task's owner subjects).
func (s *Server) milestonePermissions(p Principal, ap *aiv1.AgentProject, canChat bool, owners []string) MilestonePermissions {
	gl := s.gitlab != nil && s.gitlab.serves(ap)
	chat := s.projectChat(p, ap) && canChat
	return MilestonePermissions{GitLab: gl, Steer: gl && s.authz.CanSteer(p, ap.Namespace, ap.Name),
		Chat:       chat,
		Transcript: s.logs != nil && s.authz.CanSeeTranscript(p, ap.Namespace, ap.Name),
		Merge:      chat && slices.Contains(owners, p.Username)}
}

// issueFigures adds the snapshot's figures to the issues of the live view
// v, in one call, and returns the snapshot. Without the history database,
// without a snapshot or when it fails (logged), they stay absent and it
// returns nil.
func (s *Server) issueFigures(ctx context.Context, ap *aiv1.AgentProject, v *MilestoneView, now time.Time) *store.MilestoneDetail {
	st := s.milestoneDetailStore()
	if st == nil || len(v.Issues) == 0 && v.State != MilestoneStateDone {
		return nil
	}
	d, err := st.Milestone(ctx, store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name}, v.IID, now)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			s.log.Error(err, "cannot read the milestone's figures", "namespace", ap.Namespace, "project", ap.Name, "milestone", v.IID)
		}
		return nil
	}
	byIID := map[int64]store.IssueFigures{}
	for _, f := range d.Issues {
		byIID[f.IID] = f
	}
	for i := range v.Issues {
		if f, ok := byIID[v.Issues[i].IID]; ok {
			v.Issues[i].Figures = issueFiguresView(f)
		}
	}
	return &d
}

// storedMilestone answers with the snapshot of the project's milestone iid
// that has no live tasks: not found without the history database or the
// snapshot. GitLab, steer and followUp are as for a live milestone;
// without a pilot there is no chat, transcript, merge or draft.
func (s *Server) storedMilestone(w http.ResponseWriter, r *http.Request, ap *aiv1.AgentProject, tasks []aiv1.AgentTask, iid int64) {
	st := s.milestoneDetailStore()
	if st == nil {
		notFound(w)
		return
	}
	now := time.Now()
	d, err := st.Milestone(r.Context(), store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name}, iid, now)
	if errors.Is(err, store.ErrNotFound) {
		notFound(w)
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	v := storedMilestoneView(ap, d)
	v.ProjectState, v.Working = stateOf(ap, tasks, now), []WorkingNow{}
	v.Pauses = s.milestonePauses(r.Context(), ap, iid, now)
	s.addCostDrivers(r.Context(), ap, iid, v.Retrospective)
	gl := s.gitlab != nil && s.gitlab.serves(ap)
	p := principalOf(r)
	v.Permissions = &MilestonePermissions{GitLab: gl, Steer: gl && s.authz.CanSteer(p, ap.Namespace, ap.Name)}
	v.Permissions.FollowUp = v.Permissions.Steer && slices.Contains(d.OwnerSubjects, p.Username) && openFollowUps(v.Retrospective)
	writeJSON(w, http.StatusOK, v)
}

// milestoneThread returns the comments of the milestone's tracking issue,
// read with the user's own GitLab token, after confirming that the issue is
// the operator's tracking issue of this milestone (its number comes from
// task status, which the agent pods may write).
func (s *Server) milestoneThread(w http.ResponseWriter, r *http.Request) {
	ap, gl, tok, part, ok := s.trackingIssue(w, r)
	if !ok {
		return
	}
	iid := part.IID
	notes, err := gl.ListIssueNotes(r.Context(), ap.Spec.GitLab.Project, iid)
	if err != nil {
		if gitlab.StatusCode(err) == http.StatusUnauthorized {
			s.gitlabRejected(w, tok)
			return
		}
		s.log.V(1).Info("cannot read comments", "target", "tracking", "iid", iid, "error", err.Error())
		writeError(w, http.StatusBadGateway, "GitLab did not return the comments")
		return
	}
	part.Notes = make([]NoteView, 0, len(notes))
	for _, n := range notes {
		part.Notes = append(part.Notes, NoteView{ID: n.ID, Author: n.Author.Username, Body: n.Body, System: n.System, CreatedAt: n.CreatedAt})
	}
	writeJSON(w, http.StatusOK, ThreadResponse{Parts: []ThreadPart{*part}})
}

// trackingIssue loads the milestone of the request and the user's GitLab
// client and confirms the milestone's tracking issue as the operator's
// tracking issue of this milestone (its number comes from task status,
// which the agent pods may write). It answers the request itself when that
// is not possible.
func (s *Server) trackingIssue(w http.ResponseWriter, r *http.Request) (*aiv1.AgentProject, gitlab.API, *GitLabToken, *ThreadPart, bool) {
	ap, _, st, coord, ok := s.loadMilestone(w, r)
	if !ok {
		return nil, nil, nil, nil, false
	}
	iid := trackingIssueIID(st, coord)
	if iid == 0 {
		writeError(w, http.StatusNotFound, "the milestone has no tracking issue")
		return nil, nil, nil, nil, false
	}
	gl, tok, ok := s.userGitLab(w, r, ap)
	if !ok {
		return nil, nil, nil, nil, false
	}
	part := &ThreadPart{Target: "tracking", IID: iid, WebURL: fmt.Sprintf("%s/-/issues/%d", gitLabRef(ap).WebURL, iid)}
	if err := s.checkTarget(r.Context(), gl, ap, st, part); err != nil {
		s.log.Info("refusing a tracking issue", "user", principalOf(r).Username, "iid", iid, "reason", err.Error())
		s.targetRefused(w, tok, "the tracking issue could not be confirmed as this milestone's", err)
		return nil, nil, nil, nil, false
	}
	return ap, gl, tok, part, true
}

// postMilestoneNote writes a chat message to the milestone's pilot on its
// tracking issue, in the user's GitLab name, with the project's pilot
// prefix in front unless the message starts with it. Whether the pilot
// takes it as an owner's instruction is the operator's decision.
func (s *Server) postMilestoneNote(w http.ResponseWriter, r *http.Request) {
	if !s.granted(w, r, s.authz.CanSteer, "steering") {
		return
	}
	req, ok := readNote(w, r)
	if !ok {
		return
	}
	ap, gl, tok, part, ok := s.trackingIssue(w, r)
	if !ok {
		return
	}
	// trackingIssue has parsed the milestone's IID.
	iid, _ := strconv.ParseInt(r.PathValue("iid"), 10, 64)
	if s.routeNoteCommands(w, r, ap, tok, req.Body, milestoneNoteRoute(iid)) {
		return
	}
	s.createNote(w, r, ap, gl, tok, part, toPilot(req.Body, ap.Spec.Workflow.WithDefaults().PilotPrefix))
}

// toPilot addresses a trimmed chat message to the pilot: prefix and the
// message, unless the operator already reads it as one to the pilot.
func toPilot(body, prefix string) string {
	if _, ok := command.Pilot(body, prefix, ""); ok {
		return body
	}
	return prefix + " " + body
}

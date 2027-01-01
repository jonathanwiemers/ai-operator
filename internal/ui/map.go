package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// The live map (docs/specs/desk-live-map.spec.md): every card and line a user
// may see, built from the live objects alone.

// MapKind is what a card of the map stands for. Agents and pipelines are what
// runs right now: they go when it ends.
type MapKind string

const (
	MapKindProject      MapKind = "project"
	MapKindMilestone    MapKind = "milestone"
	MapKindIssue        MapKind = "issue"
	MapKindRelease      MapKind = "release"
	MapKindMergeRequest MapKind = "mergeRequest"
	MapKindAgent        MapKind = "agent"
	MapKindPipeline     MapKind = "pipeline"
	MapKindPlan         MapKind = "plan"
	// MapKindQueue is a project's loose issues queue.
	MapKindQueue MapKind = "queue"
	// MapKindDraft is a draft of a plan, a milestone to be; MapKindRequirement
	// one of its numbered requirements.
	MapKindDraft       MapKind = "draft"
	MapKindRequirement MapKind = "requirement"
)

// MapState is how a card stands, the same few states for every kind: the web
// colours a card by it. Issues and projects can be needsYou. The other kinds
// keep their own state then, since such a card can run on: its Needs say it.
type MapState string

const (
	MapStateRunning MapState = "running"
	// MapStateSlow and MapStateOverdue are runs, as in StateRun.
	MapStateSlow    MapState = "slow"
	MapStateOverdue MapState = "overdue"
	// MapStateWaiting: it waits for something else, or for its turn.
	MapStateWaiting MapState = "waiting"
	MapStatePaused  MapState = "paused"
	MapStateFailed  MapState = "failed"
	MapStateDone    MapState = "done"
	// MapStateIdle: nothing to do.
	MapStateIdle MapState = "idle"
	// MapStateNeedsYou: an issue or a project with something in the Inbox.
	MapStateNeedsYou MapState = "needsYou"
)

// MapCard is one card. ID is stable and starts with namespace/project; Parent
// is the card it is shown in or next to, empty for a project. Exactly the
// field of its kind is set. Titles are untrusted text.
type MapCard struct {
	ID           string   `json:"id"`
	Kind         MapKind  `json:"kind"`
	Parent       string   `json:"parent,omitempty"`
	Namespace    string   `json:"namespace"`
	Project      string   `json:"project"`
	MilestoneIID int64    `json:"milestoneIID,omitempty"`
	IID          int64    `json:"iid,omitempty"`
	Title        string   `json:"title"`
	State        MapState `json:"state"`
	// URL is its page on GitLab, empty without one.
	URL string `json:"url,omitempty"`
	// Needs are the Inbox items about this card, the oldest first.
	Needs []InboxItem `json:"needs,omitempty"`
	// Pipelines are those of an open issue or a release with stored jobs, that of
	// its own project first. Without job events there are none. The card of a
	// pipeline has none: its issue's card has them.
	Pipelines []MapPipelineJobs `json:"pipelines,omitempty"`

	ProjectInfo   *MapProjectInfo   `json:"projectInfo,omitempty"`
	MilestoneInfo *MapMilestoneInfo `json:"milestoneInfo,omitempty"`
	IssueInfo     *MapIssueInfo     `json:"issueInfo,omitempty"`
	ReleaseInfo   *MapReleaseInfo   `json:"releaseInfo,omitempty"`
	MergeInfo     *MapMergeInfo     `json:"mergeInfo,omitempty"`
	AgentInfo     *MapAgentInfo     `json:"agentInfo,omitempty"`
	PlanInfo      *MapPlanInfo      `json:"planInfo,omitempty"`

	DraftInfo       *MapDraftInfo       `json:"draftInfo,omitempty"`
	RequirementInfo *MapRequirementInfo `json:"requirementInfo,omitempty"`
}

// MapPipelineJobs are the jobs of one pipeline. Project is the GitLab path of a
// companion, empty for the card's own project; URL is the pipeline on GitLab,
// from its API. The names and stages of jobs are untrusted text.
type MapPipelineJobs struct {
	Project string      `json:"project,omitempty"`
	URL     string      `json:"url,omitempty"`
	Jobs    aiv1.CIJobs `json:"jobs" tstype:"aiv1.CIJobs"`
}

// pipelineJobs are the jobs of the pipeline id as a card has them: none while
// what is stored is of another pipeline, or has no job.
func pipelineJobs(project, url string, id int64, jobs *aiv1.CIJobs) []MapPipelineJobs {
	if jobs = jobs.Of(id); jobs.Total() == 0 {
		return nil
	}
	return []MapPipelineJobs{{Project: project, URL: url, Jobs: *jobs}}
}

// MapProjectInfo is a project: its GitLab path and its state, the same as in
// every other answer.
type MapProjectInfo struct {
	Path  string       `json:"path"`
	State ProjectState `json:"state"`
	// Done is the number of its done milestones, which have no card.
	Done int `json:"done,omitempty"`
}

// MapMilestoneInfo is a milestone, or the loose issues queue. State and
// Position are the milestone's (MilestoneRow).
type MapMilestoneInfo struct {
	State        MilestoneState `json:"state"`
	Merged       int            `json:"merged"`
	Total        int            `json:"total"`
	Position     int            `json:"position,omitempty"`
	PausedReason string         `json:"pausedReason,omitempty"`
	PausedSince  *time.Time     `json:"pausedSince,omitempty"`
	// Work is what goes on in it; absent when nothing does.
	Work *WorkState `json:"work,omitempty"`
}

// MapIssueInfo is an issue. Stage is its implement task's, empty without one;
// WaitsFor are the open issues that must be merged first. Position is its place
// in the order of the milestone or the queue, from 1.
type MapIssueInfo struct {
	State    string `json:"state" tstype:"MilestoneIssueRow['state']"`
	Position int    `json:"position,omitempty"`
	Stage    Stage  `json:"stage,omitempty"`
	Task     string `json:"task,omitempty"`
	// Hold is why it is held, unset once that is fixed and in CI: Work.Held has
	// it then. Untrusted.
	Hold     string  `json:"hold,omitempty"`
	WaitsFor []int64 `json:"waitsFor,omitempty"`
	// MergeRequestIID and MergedAt are those of a merged issue, which has no
	// merge request card.
	MergeRequestIID int64      `json:"mergeRequestIID,omitempty"`
	MergedAt        *time.Time `json:"mergedAt,omitempty"`
	// Work is what goes on in it; absent for a finished issue and one that has
	// not started.
	Work *WorkState `json:"work,omitempty"`
	// Facts are what its large card says; absent before it has begun.
	Facts *MapIssueFacts `json:"facts,omitempty"`
	// Transcript is that of its run in progress, only for a user who may see it.
	Transcript *MapTranscript `json:"transcript,omitempty"`
}

// MapTranscript names the run whose live transcript the task's endpoint streams.
type MapTranscript struct {
	Task string `json:"task"`
	Pod  string `json:"pod"`
	Run  string `json:"run"`
}

// MapIssueFacts is how far an issue that has begun is: a run, also a first one that
// is paused, a merge request or CI. What is not stored is left out. Its texts (Goal, Acceptance, Change and the
// release's Reason) are untrusted, cut to mapTextRunes each, and those of an open
// issue only.
type MapIssueFacts struct {
	Runs int32 `json:"runs,omitempty"`
	// Rounds is the number of review rounds of the last run with one, Review the
	// last of them.
	Rounds   int               `json:"rounds,omitempty"`
	Review   *aiv1.ReviewRound `json:"review,omitempty" tstype:"aiv1.ReviewRound"`
	Blocking int32             `json:"blocking,omitempty"`
	// MergeRequest is there outside autopilot too.
	MergeRequest *MapIssueMergeRequest `json:"mergeRequest,omitempty"`
	// CI is that of what was pushed last.
	CI aiv1.CIState `json:"ci,omitempty" tstype:"aiv1.CIState"`
	// Release is the one the issue goes out with, absent when none is planned.
	// Nobody knows that of a loose issue.
	Release *MapIssueRelease `json:"release,omitempty"`
	Goal    string           `json:"goal,omitempty"`
	// Acceptance are the first acceptance points, AcceptanceLeftOut how many more
	// there are.
	Acceptance        []string `json:"acceptance,omitempty"`
	AcceptanceLeftOut int      `json:"acceptanceLeftOut,omitempty"`
	// Change is what its merge request changes.
	Change string `json:"change,omitempty"`
}

// MapIssueMergeRequest is an issue's merge request.
type MapIssueMergeRequest struct {
	IID int64  `json:"iid"`
	URL string `json:"url,omitempty"`
}

// MapIssueRelease is the release of an issue.
type MapIssueRelease struct {
	ID         int64             `json:"id"`
	State      aiv1.ReleaseState `json:"state" tstype:"aiv1.ReleaseState"`
	Version    string            `json:"version,omitempty"`
	AfterIssue int64             `json:"afterIssue,omitempty"`
	Reason     string            `json:"reason,omitempty"`
}

// MapReleaseInfo is a release decision. Why and Reason are untrusted text.
type MapReleaseInfo struct {
	State      aiv1.ReleaseState `json:"state"`
	Version    string            `json:"version,omitempty"`
	AfterIssue int64             `json:"afterIssue,omitempty"`
	Why        string            `json:"why,omitempty"`
	Reason     string            `json:"reason,omitempty"`
}

// MapMergeInfo is an open merge request: the state of its pipeline and the
// jobs that failed. Companion is the GitLab path of a companion's project.
type MapMergeInfo struct {
	CI         aiv1.CIState  `json:"ci,omitempty" tstype:"aiv1.CIState"`
	FailedJobs []string      `json:"failedJobs,omitempty"`
	Companion  string        `json:"companion,omitempty"`
	Chip       CompanionChip `json:"chip,omitempty"`
}

// MapRole is what a running agent does.
type MapRole string

const (
	MapRoleImplement    MapRole = "implement"
	MapRolePlan         MapRole = "plan"
	MapRolePilot        MapRole = "pilot"
	MapRoleQueue        MapRole = "queue"
	MapRoleDependencies MapRole = "dependencies"
	MapRoleLessons      MapRole = "lessons"
	// MapRolePlanner answers in the chat of a plan.
	MapRolePlanner MapRole = "planner"
)

// MapAgentInfo is a run in progress. Activity has the command only for a user
// who may see the transcript.
type MapAgentInfo struct {
	Role     MapRole       `json:"role"`
	Task     string        `json:"task,omitempty"`
	Since    *time.Time    `json:"since,omitempty"`
	Step     string        `json:"step,omitempty"`
	Run      *StateRun     `json:"run,omitempty"`
	Restarts int32         `json:"restarts,omitempty"`
	Activity *TaskActivity `json:"activity,omitempty"`
	// NoTranscript: this agent works without a live transcript. Only a user who
	// may see transcripts is told.
	NoTranscript bool `json:"noTranscript,omitempty"`
}

// MapPlanInfo is a plan with a draft that is no milestone yet, or whose
// milestone has no card yet. Drafts are the titles of those without a milestone.
type MapPlanInfo struct {
	Name          string              `json:"name"`
	Phase         aiv1.AgentPlanPhase `json:"phase"`
	Drafts        []string            `json:"drafts"`
	OpenDecisions int                 `json:"openDecisions,omitempty"`
}

// MapDraftInfo is a draft of the plan Plan, without its text. Position is its
// place in the order the milestones are created, from 1. Change, Undone and
// CanUndo are as in the plan's answer.
type MapDraftInfo struct {
	Plan     string     `json:"plan"`
	Key      int64      `json:"key"`
	Position int        `json:"position"`
	Revision int64      `json:"revision"`
	Change   PlanChange `json:"change,omitempty"`
	CanUndo  bool       `json:"canUndo,omitempty"`
	Undone   bool       `json:"undone,omitempty"`
	// Requirements counts all of them: RequirementsLeftOut have no card. Removed
	// are those the last change took out, at most maxMapRequirements.
	Requirements        int               `json:"requirements"`
	RequirementsLeftOut int               `json:"requirementsLeftOut,omitempty"`
	Removed             []PlanRequirement `json:"removed,omitempty"`
	// Creating: its milestone is being created. CreatedMilestoneIID is that of a
	// created draft, which stays until the milestone has a card.
	Creating            bool  `json:"creating,omitempty"`
	CreatedMilestoneIID int64 `json:"createdMilestoneIID,omitempty"`
}

// MapRequirementInfo is a requirement of a draft. Position is its place in the
// draft's text, from 1.
type MapRequirementInfo struct {
	Plan     string     `json:"plan"`
	Draft    int64      `json:"draft"`
	Number   string     `json:"number"`
	Position int        `json:"position"`
	Change   PlanChange `json:"change,omitempty"`
}

// maxMapRequirements is the most requirements of a draft that get a card.
const maxMapRequirements = 50

// createdDraftStays is how long a created draft waits for its milestone's card.
// A milestone created without Spec never gets one.
const createdDraftStays = time.Hour

// MapLinkKind is how two cards belong together.
type MapLinkKind string

const (
	// MapLinkKindOwns: From is the project of the milestone, plan or queue To.
	MapLinkKindOwns MapLinkKind = "owns"
	// MapLinkKindOn: the agent or pipeline From works on or tests To.
	MapLinkKindOn MapLinkKind = "on"
	// MapLinkKindBelongs: the merge request From belongs to the issue To.
	MapLinkKindBelongs MapLinkKind = "belongs"
	// MapLinkKindWaitsFor: From starts after To is merged.
	MapLinkKindWaitsFor MapLinkKind = "waitsFor"
	// MapLinkKindNext: the milestone From runs after To.
	MapLinkKindNext MapLinkKind = "next"
	// MapLinkKindCompanion: the merge request From is in the project To.
	MapLinkKindCompanion MapLinkKind = "companion"
)

// MapLink is a line from one card to another, both on the map.
type MapLink struct {
	From string      `json:"from"`
	To   string      `json:"to"`
	Kind MapLinkKind `json:"kind"`
}

// MapProblemKind is something wrong with the operator as a whole.
type MapProblemKind string

const (
	// MapProblemKindOperatorSilent: the sync of every project is late (operatorSilentAfter).
	MapProblemKindOperatorSilent MapProblemKind = "operatorSilent"
	// MapProblemKindSyncFailed: the last sync of Project failed.
	MapProblemKindSyncFailed MapProblemKind = "syncFailed"
	// MapProblemKindGitLabLimit, MapProblemKindUsageLimit, MapProblemKindUsageCap: runs wait until Until.
	MapProblemKindGitLabLimit MapProblemKind = "gitlabLimit"
	MapProblemKindUsageLimit  MapProblemKind = "usageLimit"
	MapProblemKindUsageCap    MapProblemKind = "usageCap"
)

// MapProblem is one reason why the operator is not healthy, the worst first.
type MapProblem struct {
	Kind    MapProblemKind `json:"kind"`
	Project string         `json:"project,omitempty"`
	Engine  aiv1.Engine    `json:"engine,omitempty"`
	Since   *time.Time     `json:"since,omitempty"`
	Until   *time.Time     `json:"until,omitempty"`
}

// MapSnapshot is the event "map" of GET /api/v1/map/events: the whole map,
// cards by ID.
type MapSnapshot struct {
	Cards    []MapCard    `json:"cards"`
	Links    []MapLink    `json:"links"`
	Problems []MapProblem `json:"problems"`
}

// MapChange is the event "change": the cards and links that are new or
// different, whole, and those that are gone. Problems is null when they did
// not change.
type MapChange struct {
	Cards     []MapCard    `json:"cards,omitempty"`
	Gone      []string     `json:"gone,omitempty"`
	Links     []MapLink    `json:"links,omitempty"`
	GoneLinks []MapLink    `json:"goneLinks,omitempty"`
	Problems  []MapProblem `json:"problems" tstype:"MapProblem[] | null,required"`
}

// operatorSilentAfter is how late the full sync of every project may be before
// the operator counts as silent. A healthy one syncs each project at least
// every spec.webhook.fallbackInterval (10 minutes).
const operatorSilentAfter = 5 * time.Minute

// mapInput is what the map of one user is built from. inbox are the items
// that are not in the tasks (plans, lessons), done the projects' done
// milestones, live ones too (seeLive). transcript reports whether the user may
// see the commands and transcripts of a project's agents. noLogs: the server
// cannot read logs, so no transcript can be opened.
type mapInput struct {
	projects   map[string]*aiv1.AgentProject
	tasks      []aiv1.AgentTask
	plans      []aiv1.AgentPlan
	inbox      []InboxItem
	done       doneMilestones
	transcript func(namespace, name string) bool
	noLogs     bool
}

// mapBuilder collects the cards and links of a map.
type mapBuilder struct {
	in     mapInput
	now    time.Time
	cards  map[string]*MapCard
	links  []MapLink
	byPath map[string]string // project card by normalised GitLab path
	works  *works            // of the project at work
}

// buildMap is the map at now.
func buildMap(in mapInput, now time.Time) MapSnapshot {
	b := &mapBuilder{in: in, now: now, cards: map[string]*MapCard{}, byPath: map[string]string{}}
	items := inboxOf(in.projects, in.tasks, now)
	needs, byProject := workNeedsOf(items), tasksByProject(in.tasks)
	byKey := map[string]*works{}
	for k, ap := range in.projects {
		b.byPath[aiv1.NormalizeProject(ap.Spec.GitLab.Project)] = k
		of := byProject[client.ObjectKeyFromObject(ap)]
		groupTasks(of, milestoneOf) // in place, else newWorks copies them
		byKey[k] = newWorks(ap, of, needs, now)
		st := byKey[k].project()
		st.Wait = st.Wait.withoutJobs()
		b.add(MapCard{ID: k, Kind: MapKindProject, Title: ap.Name, State: mapProjectState(st), URL: gitLabRef(ap).WebURL,
			ProjectInfo: &MapProjectInfo{Path: ap.Spec.GitLab.Project, State: st, Done: len(in.done[k])}}, ap)
	}
	for k, ap := range in.projects {
		b.works = byKey[k]
		b.milestones(ap, b.works.tasks)
		b.queue(ap, b.works.tasks)
		b.work(ap, b.works.tasks)
	}
	b.addPlans()
	for _, it := range append(items, in.inbox...) {
		if c := b.needsCard(&it); c != nil {
			c.Needs = append(c.Needs, it)
		}
	}
	return b.snapshot()
}

func (b *mapBuilder) add(c MapCard, ap *aiv1.AgentProject) {
	c.Namespace, c.Project = ap.Namespace, ap.Name
	b.cards[c.ID] = &c
}

func (b *mapBuilder) link(from, to string, kind MapLinkKind) {
	b.links = append(b.links, MapLink{From: from, To: to, Kind: kind})
}

// snapshot is what was collected, in a fixed order, without the lines to a
// card that is not on the map.
func (b *mapBuilder) snapshot() MapSnapshot {
	out := MapSnapshot{Cards: make([]MapCard, 0, len(b.cards)), Links: []MapLink{}, Problems: mapProblems(b.in.projects, b.now)}
	for _, c := range b.cards {
		slices.SortFunc(c.Needs, oldestFirst)
		out.Cards = append(out.Cards, *c)
	}
	slices.SortFunc(out.Cards, func(a, b MapCard) int { return strings.Compare(a.ID, b.ID) })
	for _, l := range b.links {
		if b.cards[l.From] != nil && b.cards[l.To] != nil {
			out.Links = append(out.Links, l)
		}
	}
	slices.SortFunc(out.Links, func(a, b MapLink) int {
		return cmp.Or(strings.Compare(a.From, b.From), strings.Compare(a.To, b.To), strings.Compare(string(a.Kind), string(b.Kind)))
	})
	out.Links = slices.Compact(out.Links)
	return out
}

// oldestFirst is the order of what a card needs, the same on the card, in the
// list and in the panel. What has no time comes last.
func oldestFirst(a, b InboxItem) int {
	switch {
	case a.At != nil && b.At != nil:
		return cmp.Or(a.At.Compare(*b.At), strings.Compare(a.Key, b.Key))
	case a.At != nil:
		return -1
	case b.At != nil:
		return 1
	}
	return strings.Compare(a.Key, b.Key)
}

func milestoneCardID(project string, iid int64) string { return fmt.Sprintf("%s/m%d", project, iid) }
func queueCardID(project string) string                { return project + "/queue" }
func issueCardID(parent string, iid int64) string      { return fmt.Sprintf("%s/i%d", parent, iid) }

// milestones adds the project's milestones that are not done, in their queue
// order, with their issues and releases.
func (b *mapBuilder) milestones(ap *aiv1.AgentProject, tasks []aiv1.AgentTask) {
	key := ap.Namespace + "/" + ap.Name
	positions := queuePositions(ap.Status.MilestoneOrder, tasks)
	queued := map[int]string{}
	for i := range tasks {
		st := &tasks[i]
		if st.Spec.Type != aiv1.TaskTypeSpec || st.Spec.Milestone == nil || st.Spec.Milestone.IID == 0 {
			continue
		}
		state := liveMilestoneState(st)
		if state == MilestoneStateDone {
			continue
		}
		ms, progress := st.Spec.Milestone, liveProgress(st)
		id := milestoneCardID(key, ms.IID)
		info := &MapMilestoneInfo{State: state, Merged: progress.Merged, Total: progress.Total, Position: positions[ms.IID], Work: b.works.milestone(ms.IID).withoutJobs()}
		if a := st.Status.Autopilot; a != nil && a.Phase == aiv1.AutopilotPaused {
			info.PausedReason = a.PausedReason
			if a.PausedAt != nil {
				info.PausedSince = optTime(a.PausedAt.Time)
			}
		}
		b.add(MapCard{ID: id, Kind: MapKindMilestone, Parent: key, MilestoneIID: ms.IID, IID: ms.IID, Title: ms.Title,
			State: mapMilestoneState(state, info.Work), URL: fmt.Sprintf("%s/-/milestones/%d", gitLabRef(ap).WebURL, ms.IID), MilestoneInfo: info}, ap)
		b.link(key, id, MapLinkKindOwns)
		if p := info.Position; p > 0 {
			queued[p] = id
		}
		b.issues(ap, st, tasks, id)
		b.releases(ap, st, id)
	}
	for p, id := range queued {
		if before := queued[p-1]; before != "" {
			b.link(id, before, MapLinkKindNext)
		}
	}
}

// issues adds the issues of the milestone of st to its card id.
func (b *mapBuilder) issues(ap *aiv1.AgentProject, st *aiv1.AgentTask, tasks []aiv1.AgentTask, id string) {
	impl := map[int64]*aiv1.AgentTask{}
	names := map[int64]string{}
	for i := range tasks {
		if t := &tasks[i]; t.Spec.Type == aiv1.TaskTypeImplement && t.Spec.Issue != nil && t.Spec.Milestone != nil && t.Spec.Milestone.IID == st.Spec.Milestone.IID {
			impl[t.Spec.Issue.IID], names[t.Spec.Issue.IID] = t, t.Name
		}
	}
	holds := map[int64]string{}
	if a := st.Status.Autopilot; a != nil {
		for _, it := range a.Items {
			if it.Hold != nil && it.State == aiv1.AutopilotItemActive && onItsWay(st, it.IID) == nil {
				holds[it.IID] = it.Hold.Reason
			}
		}
	}
	spec := ap.Spec.WithDefaults()
	rows := issueRows(&spec, st, names, b.now)
	open := map[int64]bool{}
	for _, r := range rows {
		open[r.IID] = r.State != "merged" && r.State != "skipped" && r.State != "closed"
	}
	waits := map[int64][]int64{}
	for _, p := range st.Status.Plan {
		for _, dep := range p.DependsOn {
			b.link(issueCardID(id, p.IID), issueCardID(id, dep), MapLinkKindWaitsFor)
			if open[dep] {
				waits[p.IID] = append(waits[p.IID], dep)
			}
		}
	}
	if ap := st.Status.Autopilot; ap != nil {
		// What an owner made a pending issue wait for; one outside the
		// milestone has no card here to draw a line to.
		for _, it := range ap.Items {
			for _, on := range it.WaitsFor {
				o, known := open[on]
				if it.State != aiv1.AutopilotItemPending || known && !o || slices.Contains(waits[it.IID], on) {
					continue
				}
				if waits[it.IID] = append(waits[it.IID], on); known {
					b.link(issueCardID(id, it.IID), issueCardID(id, on), MapLinkKindWaitsFor)
				}
			}
		}
	}
	briefs := map[int64]*aiv1.IssueBrief{}
	for i := range st.Status.Plan {
		briefs[st.Status.Plan[i].IID] = st.Status.Plan[i].Brief
	}
	releases := liveReleases(st)
	for i, r := range rows {
		info := &MapIssueInfo{State: r.State, Position: i + 1, Task: r.Task, Hold: holds[r.IID], WaitsFor: waits[r.IID], MergedAt: r.MergedAt}
		if !open[r.IID] {
			info.MergeRequestIID = r.MergeRequestIID
		}
		info.Facts = b.facts(ap, impl[r.IID], open[r.IID], r.MergeRequestIID, r.MergeRequestURL, briefs[r.IID], releaseOf(r.IID, releases, rows))
		cid := issueCardID(id, r.IID)
		b.issue(ap, MapCard{ID: cid, Parent: id, MilestoneIID: st.Spec.Milestone.IID, IID: r.IID, Title: r.Title}, info, impl[r.IID])
		if open[r.IID] {
			b.mergeRequests(ap, impl[r.IID], cid, id, r.MergeRequestIID, r.MergeRequestURL)
		}
	}
}

// issue adds an issue's card c with info, whose implement task is t (nil
// without one).
func (b *mapBuilder) issue(ap *aiv1.AgentProject, c MapCard, info *MapIssueInfo, t *aiv1.AgentTask) {
	if t != nil {
		info.Stage = stageOf(t, ciWindow(ap), b.now)
		if t.Status.PodName != "" && !b.in.noLogs && runInProgress(ap, t, b.now) && b.in.transcript(ap.Namespace, ap.Name) {
			info.Transcript = &MapTranscript{Task: t.Name, Pod: t.Status.PodName, Run: transcriptRun(t)}
		}
	}
	info.Work = b.works.issue(c.IID).withoutJobs()
	c.Kind, c.State, c.IssueInfo = MapKindIssue, mapIssueState(info), info
	c.URL = fmt.Sprintf("%s/-/issues/%d", gitLabRef(ap).WebURL, c.IID)
	b.add(c, ap)
}

// releases adds the release decisions of st to the milestone's card id.
func (b *mapBuilder) releases(ap *aiv1.AgentProject, st *aiv1.AgentTask, id string) {
	// Its pipeline shows while it runs and when it failed.
	jobs := map[int64][]MapPipelineJobs{}
	if a := st.Status.Autopilot; a != nil {
		for _, r := range a.Releases {
			if r.State == aiv1.ReleaseRunning || r.State == aiv1.ReleaseFailed {
				jobs[r.ID] = pipelineJobs("", r.PipelineURL, r.PipelineID, r.Jobs)
			}
		}
	}
	for _, r := range liveReleases(st) {
		if r.State == aiv1.ReleaseDropped {
			continue
		}
		rid := fmt.Sprintf("%s/r%d", id, r.ID)
		b.add(MapCard{ID: rid, Kind: MapKindRelease, Parent: id, MilestoneIID: st.Spec.Milestone.IID, IID: r.ID,
			Title: cmp.Or(r.Version, fmt.Sprintf("Release %d", r.ID)), State: mapReleaseState(r.State), URL: cmp.Or(r.ReleaseURL, r.PipelineURL), Pipelines: jobs[r.ID],
			ReleaseInfo: &MapReleaseInfo{State: r.State, Version: r.Version, AfterIssue: r.AfterIssue, Why: r.Why, Reason: r.Reason}}, ap)
		if r.AfterIssue != 0 {
			b.link(rid, issueCardID(id, r.AfterIssue), MapLinkKindWaitsFor)
		}
	}
}

// queue adds the loose issues queue with its open issues, while it has any.
func (b *mapBuilder) queue(ap *aiv1.AgentProject, tasks []aiv1.AgentTask) {
	qt := queueTask(tasks)
	if qt == nil || qt.Status.Autopilot == nil {
		return
	}
	a, key := qt.Status.Autopilot, ap.Namespace+"/"+ap.Name
	id := queueCardID(key)
	open := 0
	for i, it := range a.Items {
		if it.State != aiv1.AutopilotItemPending && it.State != aiv1.AutopilotItemActive {
			continue
		}
		open++
		info := &MapIssueInfo{State: strings.ToLower(string(it.State)), Position: i + 1}
		if it.Hold != nil && it.State == aiv1.AutopilotItemActive && onItsWay(qt, it.IID) == nil {
			info.Hold = it.Hold.Reason
		}
		t := looseTask(tasks, it.IID)
		title := it.Title
		if t != nil {
			info.Task, title = t.Name, cmp.Or(title, t.Spec.Issue.Title)
		}
		info.Facts = b.facts(ap, t, true, it.MergeRequestIID, it.MergeRequestURL, nil, nil)
		cid := issueCardID(id, it.IID)
		b.issue(ap, MapCard{ID: cid, Parent: id, IID: it.IID, Title: title}, info, t)
		b.mergeRequests(ap, t, cid, id, it.MergeRequestIID, it.MergeRequestURL)
	}
	if open == 0 {
		return
	}
	state := MilestoneStateRunning
	info := &MapMilestoneInfo{Total: open}
	if a.Phase == aiv1.AutopilotPaused {
		state, info.PausedReason = MilestoneStatePaused, a.PausedReason
		if a.PausedAt != nil {
			info.PausedSince = optTime(a.PausedAt.Time)
		}
	}
	info.State, info.Work = state, b.works.queue().withoutJobs()
	b.add(MapCard{ID: id, Kind: MapKindQueue, Parent: key, Title: "Loose issues", State: mapMilestoneState(state, info.Work), MilestoneInfo: info}, ap)
	b.link(key, id, MapLinkKindOwns)
}

// looseTask is the implement task of the loose issue iid, nil without one.
func looseTask(tasks []aiv1.AgentTask, iid int64) *aiv1.AgentTask {
	for i := range tasks {
		if t := &tasks[i]; t.Spec.Type == aiv1.TaskTypeImplement && t.Spec.Milestone == nil && t.Spec.Issue != nil && t.Spec.Issue.IID == iid {
			return t
		}
	}
	return nil
}

// mergeRequests adds the open merge request iid of the issue card issue and
// its companions, next to parent, with the pipelines that run for them. t is
// the issue's implement task, nil without one.
func (b *mapBuilder) mergeRequests(ap *aiv1.AgentProject, t *aiv1.AgentTask, issue, parent string, iid int64, url string) {
	iid, url = mergeRequestOf(t, iid, url)
	ci := currentCI(t)
	if ci != nil {
		b.cards[issue].Pipelines = pipelineJobs("", ci.PipelineURL, ci.PipelineID, ci.Jobs)
	}
	target := issue
	if iid != 0 {
		target = fmt.Sprintf("%s/mr%d", issue, iid)
		info := &MapMergeInfo{}
		if ci != nil {
			info.CI, info.FailedJobs = ci.State, ci.FailedJobs
		}
		b.add(MapCard{ID: target, Kind: MapKindMergeRequest, Parent: parent, IID: iid, Title: b.cards[issue].Title, MilestoneIID: b.cards[issue].MilestoneIID,
			State: mapMergeState(info), URL: url, MergeInfo: info}, ap)
		b.link(target, issue, MapLinkKindBelongs)
	}
	if ci != nil {
		b.pipeline(ap, target, parent, ci.State, ci.PipelineID, ci.PipelineURL)
	}
	if t == nil {
		return
	}
	for _, c := range taskCompanions(t, ap) {
		if c.MRIID == 0 || c.State == aiv1.LandingMerged || c.State == aiv1.LandingClosed {
			continue
		}
		path := aiv1.NormalizeProject(c.Project)
		id := fmt.Sprintf("%s/c/%s!%d", issue, path, c.MRIID)
		info := &MapMergeInfo{Companion: c.Project, Chip: c.Chip}
		var cc *aiv1.CompanionCI
		if t.Status.CI != nil {
			if i := slices.IndexFunc(t.Status.CI.Companions, func(cc aiv1.CompanionCI) bool { return aiv1.NormalizeProject(cc.Project) == path }); i >= 0 {
				cc = &t.Status.CI.Companions[i]
				info.CI, info.FailedJobs = cc.State, cc.FailedJobs
				b.cards[issue].Pipelines = slices.Concat(b.cards[issue].Pipelines, pipelineJobs(cc.Project, cc.PipelineURL, cc.PipelineID, cc.Jobs))
			}
		}
		b.add(MapCard{ID: id, Kind: MapKindMergeRequest, Parent: parent, IID: c.MRIID, Title: b.cards[issue].Title, MilestoneIID: b.cards[issue].MilestoneIID,
			State: mapMergeState(info), URL: c.MRURL, MergeInfo: info}, ap)
		b.link(id, issue, MapLinkKindBelongs)
		if p := b.byPath[path]; p != "" {
			b.link(id, p, MapLinkKindCompanion)
		}
		if cc != nil {
			b.pipeline(ap, id, parent, cc.State, cc.PipelineID, cc.PipelineURL)
		}
	}
}

// pipeline adds the pipeline id that tests the card target, while it runs. Its
// jobs are on the issue's card alone, or 40 issues would not fit the stream.
func (b *mapBuilder) pipeline(ap *aiv1.AgentProject, target, parent string, state aiv1.CIState, id int64, url string) {
	if id == 0 || state != aiv1.CIStatePending && state != aiv1.CIStateRunning {
		return
	}
	cid := fmt.Sprintf("%s/p%d", target, id)
	b.add(MapCard{ID: cid, Kind: MapKindPipeline, Parent: parent, IID: id, Title: "Pipeline", State: MapStateRunning, URL: url,
		MilestoneIID: b.cards[target].MilestoneIID}, ap)
	b.link(cid, target, MapLinkKindOn)
}

// work adds an agent for every run in progress of the project.
func (b *mapBuilder) work(ap *aiv1.AgentProject, tasks []aiv1.AgentTask) {
	key := ap.Namespace + "/" + ap.Name
	for i := range tasks {
		t := &tasks[i]
		if !runInProgress(ap, t, b.now) {
			continue
		}
		target := b.cards[key]
		var milestone int64
		if t.Spec.Milestone != nil {
			milestone = t.Spec.Milestone.IID
			if c := b.cards[milestoneCardID(key, milestone)]; c != nil {
				target = c
			}
		} else if c := b.cards[queueCardID(key)]; c != nil && (onQueue(t) || t.Spec.Type == aiv1.TaskTypeImplement) {
			target = c
		}
		parent := target.ID
		if t.Spec.Issue != nil && t.Spec.Type == aiv1.TaskTypeImplement {
			if c := b.cards[issueCardID(target.ID, t.Spec.Issue.IID)]; c != nil {
				target = c
			}
		}
		run := stateRun(ap, tasks, t, b.now)
		id := key + "/t/" + t.Name
		info := &MapAgentInfo{Role: mapRole(t), Task: t.Name, Since: runSince(t), Step: t.Status.Run.CurrentStep, Run: &run,
			Restarts: t.Status.Run.Interruptions, Activity: activityView(t.Status.Run.Activity, b.in.transcript(ap.Namespace, ap.Name))}
		b.add(MapCard{ID: id, Kind: MapKindAgent, Parent: parent, MilestoneIID: milestone, IID: run.IssueIID, Title: target.Title,
			State: mapRunState(run.State), AgentInfo: info}, ap)
		b.link(id, target.ID, MapLinkKindOn)
	}
}

func mapRole(t *aiv1.AgentTask) MapRole {
	switch t.Spec.Type {
	case aiv1.TaskTypeSpec:
		return MapRolePlan
	case aiv1.TaskTypeCoordinate:
		return MapRolePilot
	case aiv1.TaskTypeQueue:
		return MapRoleQueue
	case aiv1.TaskTypeDependencies:
		return MapRoleDependencies
	case aiv1.TaskTypeLessons:
		return MapRoleLessons
	}
	return MapRoleImplement
}

// addPlans adds the plans with a draft that is no milestone yet, or whose
// milestone has no card yet, or without a draft so far; those drafts with their
// requirements; and the planner while it works.
func (b *mapBuilder) addPlans() {
	for i := range b.in.plans {
		pl := &b.in.plans[i]
		key := pl.Namespace + "/" + pl.Spec.ProjectRef
		ap := b.in.projects[key]
		if ap == nil {
			continue
		}
		info := &MapPlanInfo{Name: pl.Name, Phase: pl.Status.Phase, Drafts: []string{}}
		fresh := false // one of its created drafts stays
		for _, d := range pl.Status.Drafts {
			if d.CreatedMilestoneIID <= 0 {
				info.Drafts = append(info.Drafts, mapDraftTitle(d))
			} else {
				fresh = fresh || b.createdDraftStays(ap, d)
			}
		}
		if !fresh && (pl.Status.Phase == aiv1.AgentPlanCreated || len(info.Drafts) == 0 && len(pl.Status.Drafts) > 0) {
			continue
		}
		for _, d := range pl.Status.Decisions {
			if d.State == aiv1.PlanDecisionOpen {
				info.OpenDecisions++
			}
		}
		id := key + "/plan/" + pl.Name
		state := MapStateWaiting
		switch pl.Status.Phase {
		case aiv1.AgentPlanStarting, aiv1.AgentPlanWorking:
			state = MapStateRunning
		case aiv1.AgentPlanFailed:
			state = MapStateFailed
		case aiv1.AgentPlanCreated:
			state = MapStateDone
		}
		b.add(MapCard{ID: id, Kind: MapKindPlan, Parent: key, Title: cmp.Or(pl.Status.Title, pl.Spec.Title, "Untitled plan"), State: state, PlanInfo: info}, ap)
		b.link(key, id, MapLinkKindOwns)
		b.drafts(ap, pl, id)
		if state == MapStateRunning {
			b.add(MapCard{ID: id + "/agent", Kind: MapKindAgent, Parent: id, Title: b.cards[id].Title, State: MapStateRunning,
				AgentInfo: &MapAgentInfo{Role: MapRolePlanner, NoTranscript: b.in.transcript(ap.Namespace, ap.Name)}}, ap)
			b.link(id+"/agent", id, MapLinkKindOn)
		}
	}
}

func mapDraftTitle(d aiv1.PlanDraft) string { return cmp.Or(d.Title, "Untitled draft") }

// createdDraftStays reports whether the created draft d is still on the map:
// its milestone has no Spec task yet, and so no card. One from before
// createdMilestoneAt existed never is.
func (b *mapBuilder) createdDraftStays(ap *aiv1.AgentProject, d aiv1.PlanDraft) bool {
	return d.CreatedMilestoneAt != nil && b.now.Sub(d.CreatedMilestoneAt.Time) < createdDraftStays &&
		!slices.ContainsFunc(b.in.tasks, func(t aiv1.AgentTask) bool {
			return t.Namespace == ap.Namespace && t.Spec.ProjectRef == ap.Name && t.Spec.Type == aiv1.TaskTypeSpec &&
				t.Spec.Milestone != nil && t.Spec.Milestone.IID == d.CreatedMilestoneIID
		})
}

// drafts adds the drafts of pl that are on the map to its card id, each with
// its first requirements: numbers, titles and marks, never the texts.
func (b *mapBuilder) drafts(ap *aiv1.AgentProject, pl *aiv1.AgentPlan, id string) {
	for i, d := range pl.Status.Drafts {
		created := d.CreatedMilestoneIID > 0
		if created && !b.createdDraftStays(ap, d) {
			continue
		}
		ch, state := draftChanges(pl.Status.Drafts, i), MapStateWaiting
		if created {
			state = MapStateDone
		}
		shown := ch.Requirements[:min(len(ch.Requirements), maxMapRequirements)]
		draft := fmt.Sprintf("%s/d%d", id, d.Key)
		b.add(MapCard{ID: draft, Kind: MapKindDraft, Parent: id, Title: mapDraftTitle(d), State: state, URL: d.CreatedMilestoneURL,
			DraftInfo: &MapDraftInfo{Plan: pl.Name, Key: d.Key, Position: i + 1, Revision: d.Revision,
				Change: ch.Change, CanUndo: ch.CanUndo, Undone: ch.Undone,
				Requirements: len(ch.Requirements), RequirementsLeftOut: len(ch.Requirements) - len(shown),
				Removed:  ch.Removed[:min(len(ch.Removed), maxMapRequirements)],
				Creating: d.CreatedMilestoneIID < 0, CreatedMilestoneIID: max(d.CreatedMilestoneIID, 0)}}, ap)
		for n, r := range shown {
			b.add(MapCard{ID: draft + "/r" + r.Number, Kind: MapKindRequirement, Parent: draft, Title: cmp.Or(r.Title, "R"+r.Number), State: state,
				RequirementInfo: &MapRequirementInfo{Plan: pl.Name, Draft: d.Key, Number: r.Number, Position: n + 1, Change: r.Change}}, ap)
		}
	}
}

// needsCard is the card an Inbox item is about: the closest one on the map,
// at last its project's; nil for a project the user may not see.
func (b *mapBuilder) needsCard(it *InboxItem) *MapCard {
	key := it.Namespace + "/" + it.Project
	var ids []string
	if it.Plan != "" {
		ids = append(ids, key+"/plan/"+it.Plan)
	}
	home := ""
	if it.MilestoneIID != 0 {
		home = milestoneCardID(key, it.MilestoneIID)
	} else if it.Queue || it.IssueIID != 0 {
		home = queueCardID(key)
	}
	if home != "" {
		if it.IssueIID != 0 {
			ids = append(ids, issueCardID(home, it.IssueIID))
		}
		ids = append(ids, home)
	}
	for _, id := range append(ids, key) {
		if c := b.cards[id]; c != nil {
			return c
		}
	}
	return nil
}

func mapProjectState(s ProjectState) MapState {
	switch s.State {
	case ProjectWorking:
		return MapStateRunning
	case ProjectSlow:
		return MapStateSlow
	case ProjectOverdue:
		return MapStateOverdue
	case ProjectNeedsYou:
		return MapStateNeedsYou
	case ProjectWaiting:
		if inCI(s.Wait) {
			return MapStateRunning
		}
		return MapStateWaiting
	}
	return MapStateIdle
}

func mapRunState(s RunState) MapState {
	switch s {
	case RunSlow:
		return MapStateSlow
	case RunOverdue:
		return MapStateOverdue
	}
	return MapStateRunning
}

// mapMilestoneState is the state of the card of a milestone, or the queue, in
// state s. One that is paused runs while a fix of it is in CI, as work says.
func mapMilestoneState(s MilestoneState, work *WorkState) MapState {
	if s == MilestoneStatePaused && work != nil && inCI(work.Wait) {
		return MapStateRunning
	}
	switch s {
	case MilestoneStateRunning:
		return MapStateRunning
	case MilestoneStatePaused:
		return MapStatePaused
	case MilestoneStateDone:
		return MapStateDone
	}
	return MapStateWaiting
}

func mapIssueState(i *MapIssueInfo) MapState {
	switch {
	case i.State == "merged", i.State == "closed", i.State == "skipped" && i.Work == nil:
		return MapStateDone
	case i.Work == nil:
		return MapStateWaiting
	}
	switch i.Work.State {
	case WorkNeedsYou:
		return MapStateNeedsYou
	case WorkOverdue:
		return MapStateOverdue
	case WorkSlow:
		return MapStateSlow
	case WorkWorking:
		return MapStateRunning
	case WorkFailed:
		return MapStateFailed
	}
	if inCI(i.Work.Wait) {
		return MapStateRunning
	}
	return MapStateWaiting
}

// inCI: the pipeline of its last push is what it waits for, so it is at work.
func inCI(w *StateWait) bool { return w != nil && w.Kind == ProjectWaitCI }

func mapReleaseState(s aiv1.ReleaseState) MapState {
	switch s {
	case aiv1.ReleaseRunning:
		return MapStateRunning
	case aiv1.ReleaseReleased, aiv1.ReleaseAlreadyReleased, aiv1.ReleaseNotNeeded, aiv1.ReleaseNotApplicable:
		return MapStateDone
	case aiv1.ReleaseFailed:
		return MapStateFailed
	}
	return MapStateWaiting
}

// mapMergeState colours an open merge request by its pipeline. An agent fixes
// a red one that is Fixing.
func mapMergeState(m *MapMergeInfo) MapState {
	switch m.CI {
	case aiv1.CIStatePending, aiv1.CIStateRunning, aiv1.CIStateFixing:
		return MapStateRunning
	case aiv1.CIStateFailed, aiv1.CIStateBaseFailing:
		return MapStateFailed
	case aiv1.CIStateSuccess:
		return MapStateDone
	}
	return MapStateWaiting
}

// mapProblems is what is wrong with the operator as far as the projects say:
// the Desk may not read its pod.
func mapProblems(projects map[string]*aiv1.AgentProject, now time.Time) []MapProblem {
	out := []MapProblem{}
	var newest *time.Time
	limits := map[MapProblem]time.Time{}
	limit := func(kind MapProblemKind, engine aiv1.Engine, until metav1.Time) {
		k := MapProblem{Kind: kind, Engine: engine}
		if until.After(now) && until.After(limits[k]) {
			limits[k] = until.Time
		}
	}
	late := true
	for _, ap := range projects {
		if ap.Spec.Suspend {
			continue
		}
		if at := ap.Status.LastSyncTime; at != nil {
			late = late && now.Sub(at.Time) > ap.Spec.WithDefaults().Webhook.FallbackInterval.Duration+operatorSilentAfter
			if newest == nil || at.After(*newest) {
				newest = optTime(at.Time)
			}
		}
		if c := meta.FindStatusCondition(ap.Status.Conditions, "Synced"); c != nil && c.Status == metav1.ConditionFalse && c.Reason != "Suspended" {
			out = append(out, MapProblem{Kind: MapProblemKindSyncFailed, Project: ap.Name, Since: optTime(c.LastTransitionTime.Time)})
		}
		if g := ap.Status.GitLab; g != nil && g.RateLimit != nil && g.RateLimit.LimitedUntil != nil {
			limit(MapProblemKindGitLabLimit, "", *g.RateLimit.LimitedUntil)
		}
		for _, l := range ap.Status.UsageLimits {
			limit(MapProblemKindUsageLimit, l.Engine, l.Until)
		}
		if c, ok := ap.Status.UsageCapHold(now); ok {
			limit(MapProblemKindUsageCap, c.Engine, c.Until)
		}
	}
	if newest != nil && late {
		out = append(out, MapProblem{Kind: MapProblemKindOperatorSilent, Since: newest})
	}
	for p, until := range limits {
		p.Until = optTime(until)
		out = append(out, p)
	}
	rank := func(k MapProblemKind) int {
		return slices.Index([]MapProblemKind{MapProblemKindOperatorSilent, MapProblemKindSyncFailed, MapProblemKindGitLabLimit, MapProblemKindUsageLimit, MapProblemKindUsageCap}, k)
	}
	slices.SortFunc(out, func(a, b MapProblem) int {
		return cmp.Or(cmp.Compare(rank(a.Kind), rank(b.Kind)), strings.Compare(a.Project, b.Project), strings.Compare(string(a.Engine), string(b.Engine)))
	})
	return out
}

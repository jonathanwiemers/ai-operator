package ui

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/timefmt"
)

// The API returns these views instead of the raw resources: they leave out
// the operator's bookkeeping (spec.source, secret references) and add what
// the UI derives, so the API stays stable when the CRDs change.

// Stage is where a task stands, in the terms of the GitLab board.
type Stage string

const (
	// StagePending: nothing ran yet and no run is requested.
	StagePending Stage = "pending"
	// StageWorking: a run is requested or in progress.
	StageWorking Stage = "working"
	// StageWaiting: a run is requested but waits for capacity or for a
	// usage limit to reset.
	StageWaiting Stage = "waiting"
	// StageNeedsInput: the agent has questions, or CI is still red after the
	// fix rounds.
	StageNeedsInput Stage = "needs-input"
	// StageCI: the pipeline of the agent's push runs or is being fixed.
	StageCI Stage = "ci"
	// StageReview: the merge request waits for a human.
	StageReview Stage = "review"
	// StagePlanned: the spec agent planned the milestone.
	StagePlanned Stage = "planned"
	// StageFailed: the last run failed.
	StageFailed Stage = "failed"
	// StageBlocked: the task hit a safety limit.
	StageBlocked Stage = "blocked"
)

// stageOf derives a task's stage from its status at now. ciWindow is how
// long a push waits for its pipeline to be followed (see ciWindow), zero
// for projects without the CI loop.
func stageOf(t *aiv1.AgentTask, ciWindow time.Duration, now time.Time) Stage {
	if t.Status.Phase == aiv1.TaskPhaseBlocked {
		return StageBlocked
	}
	if t.RunPending() {
		switch {
		case t.Spec.Suspend, t.Status.Phase == aiv1.TaskPhaseQueued, t.Status.Phase == aiv1.TaskPhaseWaiting:
			return StageWaiting
		}
		return StageWorking
	}
	switch t.Status.Run.LastResult {
	case aiv1.RunResultNeedsInput:
		return StageNeedsInput
	case aiv1.RunResultFailed:
		return StageFailed
	case aiv1.RunResultDeferred:
		return StageWaiting
	case "":
		return StagePending
	}
	if t.Spec.Type == aiv1.TaskTypeSpec {
		return StagePlanned
	}
	// The operator writes the pipeline of a new push on its next poll;
	// until then the issue is still waiting for CI. A push that is still not
	// followed after the window never will be (the issue went to review
	// before the operator saw it); the CI status of an older commit then
	// says nothing about it.
	run := t.Status.Run
	if ciWindow > 0 && run.PushedSHA != "" && run.PushedAt != nil && (t.Status.CI == nil || t.Status.CI.SHA != run.PushedSHA) {
		if now.Sub(run.PushedAt.Time) < ciWindow {
			return StageCI
		}
		return StageReview
	}
	if ci := t.Status.CI; ci != nil {
		switch {
		case ci.State == aiv1.CIStateFailed:
			return StageNeedsInput
		case !ci.State.Final():
			return StageCI
		}
	}
	return StageReview
}

// GitLabRef points to the project in GitLab.
type GitLabRef struct {
	URL     string `json:"url"`
	Project string `json:"project"`
	WebURL  string `json:"webURL"`
}

// ProjectSummary is an AgentProject with counts over its tasks. It has no
// cost: the project list, which is loaded often, answers without the history
// database.
type ProjectSummary struct {
	Namespace         string       `json:"namespace"`
	Name              string       `json:"name"`
	GitLab            GitLabRef    `json:"gitlab"`
	Suspend           bool         `json:"suspend"`
	MaxConcurrentRuns int32        `json:"maxConcurrentRuns"`
	PollInterval      string       `json:"pollInterval"`
	LastSyncTime      *metav1.Time `json:"lastSyncTime,omitempty"`
	// LastActivityAt is the newest status.run.lastActivityTime of the project's tasks.
	LastActivityAt *metav1.Time `json:"lastActivityAt,omitempty"`
	// State is what is going on in the project, the same in every answer.
	State         ProjectState        `json:"state"`
	UsageLimits   []aiv1.UsageLimit   `json:"usageLimits,omitempty"`
	EngineUsage   []aiv1.EngineUsage  `json:"engineUsage,omitempty"`
	EngineCredits []aiv1.EngineCredit `json:"engineCredits,omitempty"`
	// UsageCapPercent is status.usageCapPercent, the project's effective usage cap (100: off).
	UsageCapPercent int32 `json:"usageCapPercent,omitempty"`
	// UsageCap is the project's usage-cap hold while it is ahead of now.
	UsageCap   *aiv1.UsageCap      `json:"usageCap,omitempty"`
	Conditions []metav1.Condition  `json:"conditions,omitempty"`
	Tasks      int                 `json:"tasks"`
	Stages     map[Stage]int       `json:"stages" tstype:"{ [key in Stage]?: number }"`
	CreatedAt  metav1.Time         `json:"createdAt"`
	Autopilots []AutopilotOverview `json:"autopilots,omitempty"`
	// ActiveMilestones comes from the project status: every tracked milestone.
	ActiveMilestones int32 `json:"activeMilestones,omitempty"`
	// Set is the AgentProjectSet the project is a child of, empty for an
	// explicit AgentProject.
	Set string `json:"set,omitempty"`
	// GitLab is the project's GitLab API use (the bot token's rate limit);
	// GitLabReserve is the UI server's reserve, at or below which the web shows
	// the usage as low. It is a process setting, not part of the status.
	GitLabStatus  *aiv1.GitLabProjectStatus `json:"gitLab,omitempty"`
	GitLabReserve int                       `json:"gitLabReserve"`
}

// ProjectWithCost is a project with what it cost: from agent_calls when the
// history database is connected, else the sum over its live tasks.
type ProjectWithCost struct {
	ProjectSummary `tstype:",extends"`
	Cost           `tstype:",extends"`
}

// AutopilotOverview is the state of one autopilot milestone.
type AutopilotOverview struct {
	MilestoneIID int64               `json:"milestoneIID"`
	Title        string              `json:"title"`
	Phase        aiv1.AutopilotPhase `json:"phase"`
	PausedReason string              `json:"pausedReason,omitempty"`
	// WaitingFor is the issue a paused autopilot waits for: a run is working
	// on it, and autopilot continues by itself once it passes the gate.
	WaitingFor int64 `json:"waitingFor,omitempty"`
	Done       int   `json:"done"`
	Total      int   `json:"total"`
}

// ProjectDetail is a project with its tasks grouped by milestone. Its
// cost is that of ProjectWithCost.
type ProjectDetail struct {
	ProjectSummary `tstype:",extends"`
	Cost           `tstype:",extends"`
	// Milestones, newest first.
	Milestones []Milestone `json:"milestones"`
	// Unplanned are tasks of issues without a milestone.
	Unplanned []Task `json:"unplanned"`
	// Queue is in run order; queueCommands: Desk chat on the project.
	Queue         []QueueEntry `json:"queue"`
	QueueCommands bool         `json:"queueCommands"`
	// ChatOff: the caller would chat (Desk chat on, chat grant) but the
	// project has agents.chat: false; the page says why chat is missing.
	ChatOff bool `json:"chatOff"`
	// LooseIssues: spec.looseIssues.enabled, the Loose issues tab is shown.
	LooseIssues bool `json:"looseIssues"`
	// LooseNeedsYou counts what waits for an owner on that tab: handed-over
	// problems no owner left, issues with a question, and proposals.
	LooseNeedsYou int `json:"looseNeedsYou,omitempty"`
	// Dependencies: spec.dependencyUpdates.enabled, the Dependencies tab is
	// shown.
	Dependencies bool `json:"dependencies"`
	// Finishing are the done milestones still open on GitLab, oldest first.
	Finishing []FinishingEntry `json:"finishing"`
	// Working are the issues with a run in progress, the longest running
	// first: the overview's rows without what they repeat of the project.
	Working []WorkingNow `json:"working"`
}

// Milestone groups the tasks of one milestone.
type Milestone struct {
	ID     int64  `json:"id"`
	IID    int64  `json:"iid"`
	Title  string `json:"title"`
	WebURL string `json:"webURL"`
	// Spec is the milestone's spec task, if it is planned by the agent.
	Spec *Task `json:"spec,omitempty"`
	// TrackingIssueIID is the milestone's tracking issue (its chat), 0
	// without one.
	TrackingIssueIID int64 `json:"trackingIssueIID,omitempty"`
	// Tasks are the implement tasks, by issue IID.
	Tasks []Task `json:"tasks"`
	// Work is what goes on in the milestone; absent when nothing does.
	Work *WorkState `json:"work,omitempty"`
	Cost `tstype:",extends"`
}

// TaskResponse is GET .../tasks/{task}. prompts: the agent's questions
// (Implement tasks), newest first; always an array.
type TaskResponse struct {
	Project     ProjectWithCost  `json:"project"`
	Task        Task             `json:"task"`
	Prompts     []PromptView     `json:"prompts"`
	Cost        Cost             `json:"cost"`
	Permissions *TaskPermissions `json:"permissions,omitempty"`
	Health      *TaskHealth      `json:"health,omitempty"`
}

// TaskHealth is the task's run health: step and the Stalled condition from
// the status; pod phase, restarts (summed over containers) and the newest
// last termination reason from the pod named after the task.
type TaskHealth struct {
	PodPhase        string       `json:"podPhase,omitempty"`
	Restarts        int32        `json:"restarts,omitempty"`
	LastTermination string       `json:"lastTermination,omitempty"`
	Step            string       `json:"step,omitempty"`
	StepSince       *metav1.Time `json:"stepSince,omitempty"`
	Stalled         bool         `json:"stalled,omitempty"`
	StalledReason   string       `json:"stalledReason,omitempty"`
	StalledMessage  string       `json:"stalledMessage,omitempty"`
	// Activity is what the running engine call does, absent without one or
	// from an agent image that does not report it.
	Activity *TaskActivity `json:"activity,omitempty"`
}

// TaskActivity is status.run.activity as a user may see it. The tool and its
// command are agent text: only with the transcript permission.
type TaskActivity struct {
	// Thinking: the model works and no tool call runs.
	Thinking bool `json:"thinking,omitempty"`
	// Since is when the running tool call started.
	Since *metav1.Time `json:"since,omitempty"`
	// TimeoutSeconds is the tool call's own limit, absent without one.
	TimeoutSeconds int64  `json:"timeoutSeconds,omitempty"`
	Tool           string `json:"tool,omitempty"`
	Command        string `json:"command,omitempty"`
}

// activityView is the view of a, with the command only for a user who may see
// the transcript.
func activityView(a *aiv1.RunActivity, transcript bool) *TaskActivity {
	if a == nil {
		return nil
	}
	if !a.InTool() {
		return &TaskActivity{Thinking: true}
	}
	v := &TaskActivity{Since: a.Since, TimeoutSeconds: a.TimeoutSeconds}
	if transcript {
		v.Tool, v.Command = a.Tool, a.Input
	}
	return v
}

// withoutCommand is s as every viewer of the project gets it: without the
// command that runs, also not in the Stalled condition. TaskHealth has it for
// those who may see it.
func withoutCommand(s aiv1.AgentTaskStatus) aiv1.AgentTaskStatus {
	if a := s.Run.Activity; a != nil {
		b := *a
		b.Tool, b.Input = "", ""
		s.Run.Activity = &b
	}
	s.Conditions = slices.Clone(s.Conditions) // shared with the cache
	for i := range s.Conditions {
		if s.Conditions[i].Type == aiv1.ConditionStalled {
			s.Conditions[i].Message = aiv1.StallText(s.Conditions[i])
		}
	}
	return s
}

// TaskPermissions is what the task page may offer; the endpoints check
// again. transcript: the live transcript (and prompts) of the task's runs.
// gitlab: the project's GitLab is connected to the UI (thread after
// connecting your account); steer: you may post comments. chat: Desk chat
// with the task's agent (no GitLab token). logs: the raw container logs
// (an owner subject with the steer grant). restart: an owner subject with
// chat (the Restart button sends the restart chat command).
type TaskPermissions struct {
	Transcript bool `json:"transcript"`
	GitLab     bool `json:"gitlab"`
	Steer      bool `json:"steer"`
	Chat       bool `json:"chat"`
	Logs       bool `json:"logs"`
	Restart    bool `json:"restart"`
}

// Task is an AgentTask.
type Task struct {
	Namespace  string               `json:"namespace"`
	Name       string               `json:"name"`
	Project    string               `json:"project"`
	Type       aiv1.TaskType        `json:"type"`
	Milestone  *aiv1.MilestoneRef   `json:"milestone,omitempty"`
	Issue      *aiv1.IssueRef       `json:"issue,omitempty"`
	Suspend    bool                 `json:"suspend"`
	Autopilot  bool                 `json:"autopilot"`
	RunRequest int64                `json:"runRequest"`
	RunPending bool                 `json:"runPending"`
	Stage      Stage                `json:"stage"`
	CreatedAt  metav1.Time          `json:"createdAt"`
	Status     aiv1.AgentTaskStatus `json:"status"`
	// Companions are the issue's companion merge requests in label order,
	// each with the landing state of the project's status once the home
	// change is merged; the issue and merge request cards show them as chips.
	Companions []CompanionView `json:"companions,omitempty"`
	// CIGreenSinceHold: the issue is still held while its pipeline turned
	// green since the hold (ciGreenSinceHold); the CI card shows it.
	CIGreenSinceHold bool `json:"ciGreenSinceHold,omitempty"`
	// Work is what goes on in the issue of an Implement task; absent for a
	// finished one and one that has not started. A pilot has it only while
	// something of it is in the Inbox.
	Work *WorkState `json:"work,omitempty"`
}

func gitLabRef(p *aiv1.AgentProject) GitLabRef {
	base := strings.TrimSuffix(p.Spec.GitLab.URL, "/")
	if base == "" {
		base = "https://gitlab.com"
	}
	return GitLabRef{URL: base, Project: p.Spec.GitLab.Project, WebURL: base + "/" + p.Spec.GitLab.Project}
}

// ciWindow is how long the operator may take to follow the pipeline of a
// push: its no-pipeline timeout, checked on a poll, so plus one poll
// interval. Zero without the CI loop.
func ciWindow(p *aiv1.AgentProject) time.Duration {
	if p.Spec.CI.Disabled {
		return 0
	}
	timeout, poll := p.Spec.CI.NoPipelineTimeout.Duration, p.Spec.PollInterval.Duration
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	if poll <= 0 {
		poll = time.Minute
	}
	return timeout + poll
}

// taskView is the view of t, a task of p.
func taskView(t *aiv1.AgentTask, p *aiv1.AgentProject, now time.Time) Task {
	return Task{
		Namespace:  t.Namespace,
		Name:       t.Name,
		Project:    t.Spec.ProjectRef,
		Type:       t.Spec.Type,
		Milestone:  t.Spec.Milestone,
		Issue:      t.Spec.Issue,
		Suspend:    t.Spec.Suspend,
		Autopilot:  t.Spec.Autopilot,
		RunRequest: t.Spec.RunRequest,
		RunPending: t.RunPending(),
		Stage:      stageOf(t, ciWindow(p), now),
		CreatedAt:  t.CreationTimestamp,
		Status:     withoutCommand(t.Status),
		Companions: taskCompanions(t, p),
	}
}

// setOf is the name of the AgentProjectSet p is a child of: the set label
// counts only with a controller reference to that set, so a hand-set label
// does not make an explicit AgentProject look like a child.
func setOf(p *aiv1.AgentProject) string {
	name := p.Labels[aiv1.LabelProjectSet]
	if name == "" {
		return ""
	}
	ref := metav1.GetControllerOf(p)
	if ref == nil || ref.Kind != "AgentProjectSet" || ref.Name != name {
		return ""
	}
	if gv, err := schema.ParseGroupVersion(ref.APIVersion); err != nil || gv.Group != aiv1.GroupVersion.Group {
		return ""
	}
	return name
}

// displayEngineUsage adds the display-only Mistral account reading to the UI
// view. It deliberately does not alter AgentProjectStatus.EngineUsage, which
// is also an input to runner limits and research scheduling.
func displayEngineUsage(p *aiv1.AgentProject) []aiv1.EngineUsage {
	usage := make([]aiv1.EngineUsage, 0, len(p.Status.EngineUsage)+1)
	for i := range p.Status.EngineUsage {
		usage = append(usage, *p.Status.EngineUsage[i].DeepCopy())
	}
	if p.Spec.Agents.Vibe != nil && p.Status.VibePlanUsage != nil {
		usage = aiv1.MergeEngineUsage(usage, *p.Status.VibePlanUsage.DeepCopy())
	}
	return usage
}

// summarize builds the summary of p from its tasks, without its state: that
// needs the project's Inbox, which the list reads once for all projects.
func summarize(p *aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) ProjectSummary {
	s := ProjectSummary{
		Namespace:         p.Namespace,
		Name:              p.Name,
		GitLab:            gitLabRef(p),
		Suspend:           p.Spec.Suspend,
		MaxConcurrentRuns: p.Spec.MaxConcurrentRuns,
		PollInterval:      timefmt.Duration(p.Spec.PollInterval.Duration),
		LastSyncTime:      p.Status.LastSyncTime,
		UsageLimits:       p.Status.UsageLimits,
		EngineUsage:       displayEngineUsage(p),
		EngineCredits:     p.Status.EngineCredits,
		UsageCapPercent:   p.Status.UsageCapPercent,
		Conditions:        p.Status.Conditions,
		Tasks:             len(tasks),
		Stages:            map[Stage]int{},
		CreatedAt:         p.CreationTimestamp,
		Set:               setOf(p),
		ActiveMilestones:  p.Status.ActiveMilestones,
		GitLabStatus:      p.Status.GitLab,
		GitLabReserve:     gitlab.RateLimitReserve(),
	}
	if c, ok := p.Status.UsageCapHold(now); ok {
		s.UsageCap = &c
	}
	for i := range tasks {
		t := &tasks[i]
		s.Stages[stageOf(t, ciWindow(p), now)]++
		if at := t.Status.Run.LastActivityTime; at != nil && (s.LastActivityAt == nil || at.After(s.LastActivityAt.Time)) {
			s.LastActivityAt = at
		}
		if ap := t.Status.Autopilot; ap != nil && t.Spec.Milestone != nil {
			o := AutopilotOverview{
				MilestoneIID: t.Spec.Milestone.IID,
				Title:        t.Spec.Milestone.Title,
				Phase:        ap.Phase,
				PausedReason: ap.PausedReason,
				WaitingFor:   waitingFor(ap, tasks),
				Done:         itemsDone(ap),
				Total:        len(ap.Items),
			}
			s.Autopilots = append(s.Autopilots, o)
		}
	}
	sort.Slice(s.Autopilots, func(i, j int) bool { return s.Autopilots[i].MilestoneIID > s.Autopilots[j].MilestoneIID })
	return s
}

// liveCost sums the cost of tasks, a project's cost without the history
// database.
func liveCost(tasks []aiv1.AgentTask) Cost {
	var cost float64
	for i := range tasks {
		cost += aiv1.CostOf(tasks[i].Status.Run.CostUSD)
	}
	return tasksCost(cost)
}

// detail groups the tasks of p by milestone.
func detail(p *aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) ProjectDetail {
	d := ProjectDetail{ProjectSummary: summarize(p, tasks, now), Cost: liveCost(tasks), Milestones: []Milestone{}, Unplanned: []Task{},
		LooseIssues: p.Spec.LooseIssues.Enabled, Dependencies: p.Spec.DependencyUpdates.Enabled,
		Working: runningIssues(p, tasks, WorkingNow{}, 0, now)}
	works := worksOf(p, tasks, now)
	d.State = works.project()
	works.setRunning(d.Working)
	gl := d.GitLab
	byIID := map[int64]*Milestone{}
	costs := map[int64]float64{}
	for i := range tasks {
		t := &tasks[i]
		v := taskView(t, p, now)
		v.Work = works.task(t)
		ms := t.Spec.Milestone
		switch {
		case t.Spec.Type == aiv1.TaskTypeQueue || t.Spec.Type == aiv1.TaskTypeDependencies || t.Spec.Type == aiv1.TaskTypeLessons:
			// The loose issues queue, the dependency updates and the lessons
			// are no tasks to work on: they get no cards on Unplanned.
			continue
		case ms == nil:
			d.Unplanned = append(d.Unplanned, v)
			continue
		}
		m := byIID[ms.IID]
		if m == nil {
			m = &Milestone{
				ID:     ms.ID,
				IID:    ms.IID,
				Title:  ms.Title,
				WebURL: fmt.Sprintf("%s/-/milestones/%d", gl.WebURL, ms.IID),
				Tasks:  []Task{},
			}
			byIID[ms.IID] = m
		}
		costs[ms.IID] += aiv1.CostOf(t.Status.Run.CostUSD)
		if t.Spec.Type == aiv1.TaskTypeSpec {
			m.Spec = &v
			// The spec task carries the milestone's current title.
			m.Title = ms.Title
		} else {
			m.Tasks = append(m.Tasks, v)
		}
	}
	for iid, m := range byIID {
		if st, coord := milestoneTasks(tasks, iid); st != nil {
			m.TrackingIssueIID = trackingIssueIID(st, coord)
		}
		sortTasks(m.Tasks)
		m.Cost = tasksCost(costs[iid])
		m.Work = works.milestone(iid)
		d.Milestones = append(d.Milestones, *m)
	}
	sort.Slice(d.Milestones, func(i, j int) bool { return d.Milestones[i].IID > d.Milestones[j].IID })
	sortTasks(d.Unplanned)
	d.Queue = queue(p.Status.MilestoneOrder, tasks, costs)
	for i := range d.Queue {
		d.Queue[i].Work = works.milestone(d.Queue[i].IID)
	}
	d.Finishing = finishing(tasks, gl.WebURL)
	if qt := queueTask(tasks); d.LooseIssues && qt != nil {
		d.LooseNeedsYou = looseStateOf(qt, tasks, now).needsYou(queuePilot(tasks, qt.Name))
	}
	return d
}

func sortTasks(ts []Task) {
	sort.Slice(ts, func(i, j int) bool {
		a, b := issueIID(ts[i]), issueIID(ts[j])
		if a != b {
			return a < b
		}
		return ts[i].Name < ts[j].Name
	})
}

func issueIID(t Task) int64 {
	if t.Issue == nil {
		return 0
	}
	return t.Issue.IID
}

// waitingFor returns the issue a paused autopilot waits for: the pause is
// over that issue's run, review or CI (it ends by itself), and a run is
// working on the issue now. 0 otherwise: the pause needs a human.
func waitingFor(ap *aiv1.AutopilotStatus, tasks []aiv1.AgentTask) int64 {
	if ap.Phase != aiv1.AutopilotPaused || !ap.ResumeWhenReady || ap.PausedFor == 0 {
		return 0
	}
	for i := range tasks {
		if t := &tasks[i]; t.Spec.Issue != nil && t.Spec.Issue.IID == ap.PausedFor && t.RunPending() {
			return ap.PausedFor
		}
	}
	return 0
}

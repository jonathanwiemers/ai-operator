package v1alpha1

import (
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TaskType is the kind of work an AgentTask performs.
// +kubebuilder:validation:Enum=Spec;Implement;Coordinate;Queue;Dependencies;Lessons
type TaskType string

const (
	// TaskTypeSpec turns a milestone description into implementable issues.
	TaskTypeSpec TaskType = "Spec"
	// TaskTypeImplement implements one issue as one merge request.
	TaskTypeImplement TaskType = "Implement"
	// TaskTypeCoordinate is a milestone's pilot: it answers its owners.
	TaskTypeCoordinate TaskType = "Coordinate"
	// TaskTypeQueue is the project's loose issues queue: no milestone, its
	// state is in status.autopilot.
	TaskTypeQueue TaskType = "Queue"
	// TaskTypeDependencies holds the project's Renovate merge requests and
	// their assessments, its state is in status.dependencies.
	TaskTypeDependencies TaskType = "Dependencies"
	// TaskTypeLessons proposes changes to prompts and house rules from the
	// project's evidence: one long-lived task per project, its state is in
	// status.lessons.
	TaskTypeLessons TaskType = "Lessons"
)

// QueueLane is the lane of the project's run queue a task waits in.
// +kubebuilder:validation:Enum=urgent
type QueueLane string

// QueueLaneUrgent goes ahead of every other task: the fix of a red default
// branch.
const QueueLaneUrgent QueueLane = "urgent"

// AgentTaskSpec is the desired state of an AgentTask. It is owned by the
// operator: the project controller creates tasks and bumps RunRequest
// whenever GitLab asks for (more) work.
type AgentTaskSpec struct {
	// ProjectRef is the name of the AgentProject in the same namespace.
	ProjectRef string `json:"projectRef"`

	// Type of the task.
	Type TaskType `json:"type"`

	// Milestone the task belongs to. A Coordinate task has either milestone
	// (a milestone's pilot) or queueTask (the loose issues queue's pilot).
	// +optional
	Milestone *MilestoneRef `json:"milestone,omitempty"`

	// QueueTask is the name of the Queue task a Coordinate task pilots.
	// Empty on a milestone's pilot.
	// +optional
	QueueTask string `json:"queueTask,omitempty"`

	// DependencyUpdate is set by the operator on the implement task of a
	// queue issue opened for a Renovate merge request.
	// +optional
	DependencyUpdate *DependencyUpdateRef `json:"dependencyUpdate,omitempty"`

	// Lessons is what the newest run of a Lessons task works from, set by the
	// operator with each run request.
	// +optional
	Lessons *LessonsRequest `json:"lessons,omitempty"`

	// Issue implemented by this task (Implement tasks), or the tracking
	// issue the pilot listens on (Coordinate tasks).
	// +optional
	Issue *IssueRef `json:"issue,omitempty"`

	// RunRequest is a monotonically increasing counter. Every increment asks
	// the runner for exactly one more run. The runner acknowledges by setting
	// status.run.observedRunRequest.
	// +optional
	RunRequest int64 `json:"runRequest,omitempty"`

	// QueuedBehind are the iids of the older autopilot milestones that are
	// still open, ascending (spec tasks of autopilot milestones). Set while
	// the task waits for its turn with runRequest 0; empty once its first
	// run is requested.
	// +optional
	QueuedBehind []int64 `json:"queuedBehind,omitempty"`

	// Suspend hibernates the task: its pod is deleted, the workspace is kept.
	// +optional
	Suspend bool `json:"suspend,omitempty"`

	// Autopilot is set for tasks of autopilot milestones: the agents must
	// not ask questions but take their defaults and record them.
	// +optional
	Autopilot bool `json:"autopilot,omitempty"`

	// Owners are the GitLab usernames mentioned when the task needs a human:
	// the milestone's, else the project's, else the operator's default.
	// +optional
	Owners []string `json:"owners,omitempty"`

	// OwnerSubjects are the Desk identities (OIDC username claim) that own
	// the milestone, from its "<prefix> owner-subjects …" line. Used to
	// authorize Desk accept/reject of pilot proposals. No project-level
	// or default fallback.
	// +optional
	OwnerSubjects []string `json:"ownerSubjects,omitempty"`

	// Rules are the standing rules of the milestone: its description's
	// lines "/agent rule R<n>: <kind> <text>" without "/agent rule " (spec
	// and Coordinate tasks).
	// +optional
	Rules []string `json:"rules,omitempty"`

	// BudgetUSD is the milestone's budget in USD, from its description's
	// line "/agent budget <usd>" (spec tasks). Empty: no budget. On implement
	// tasks the issue's budget, from an "/agent budget <usd>" comment on it,
	// in place of the project's budget.perIssueUSD.
	// +optional
	BudgetUSD string `json:"budgetUSD,omitempty"`

	// MaxParallel is the milestone's parallel-issue limit, from its
	// description's line "/agent parallel <n>" (spec tasks). 0 means use
	// the project's autopilot.maxParallel.
	// +optional
	MaxParallel int32 `json:"maxParallel,omitempty"`

	// FollowUpOf names what this milestone took over from another one, from
	// its description's line "/agent followup-of <iid> <numbers>" (spec
	// tasks). Nil without the line or for a malformed one.
	// +optional
	FollowUpOf *FollowUpOf `json:"followUpOf,omitempty"`

	// BudgetStop is set by the operator on implement tasks while autopilot
	// is paused for their budget (the issue's, or the milestone's for all
	// of its implement tasks). The runner starts no further agent call: a
	// run in progress ends deferred after its current call, a pending one
	// waits until the flag is cleared. Desk chat turns still run.
	// +optional
	BudgetStop bool `json:"budgetStop,omitempty"`

	// WarmUntil is written by the operator: the pod is kept up, or
	// started, until this time, also without a run or chat turn. It starts
	// no run; an idle pod costs no tokens. Suspend wins.
	// +optional
	WarmUntil *metav1.Time `json:"warmUntil,omitempty"`

	// WarmRequestedAt is written by the Desk: it keeps the pod up, or
	// starts it, for lifecycle.chatIdleTimeout from this time, like
	// WarmUntil.
	// +optional
	WarmRequestedAt *metav1.Time `json:"warmRequestedAt,omitempty"`

	// Repos are the milestone's "/agent repo <project> [merge]" lines (spec
	// tasks), each with the problem that makes the operator ignore it: a
	// malformed or repeated line, or a project that is no valid companion
	// target. Only lines without a problem count.
	// +optional
	Repos []MilestoneRepo `json:"repos,omitempty"`

	// Companions are the companion repositories the issue changes too
	// (Implement tasks), one per project, written by the operator from the
	// issue's agent-repo labels that count; empty without one. The runner
	// only reads them. Changing them requests no run.
	// +optional
	// +listType=map
	// +listMapKey=project
	Companions []CompanionSpec `json:"companions,omitempty"`

	// QueueLane is set by the operator while the task carries the fix of a
	// red default branch (urgent). Empty: the task queues by its milestone.
	// +optional
	QueueLane QueueLane `json:"queueLane,omitempty"`

	// Source records which GitLab state the operator has already turned into
	// run requests, so that every change triggers exactly one run.
	// +optional
	Source SourceState `json:"source,omitempty"`
}

// MilestoneRepo is one "/agent repo" line of a milestone.
type MilestoneRepo struct {
	// Project is the companion's full path, normalized; empty for a
	// malformed line.
	// +optional
	Project string `json:"project,omitempty"`
	// Merge: the line ends in "merge". It is parsed and ignored: autopilot
	// merges every companion of an autopilot milestone
	// (CompanionSpec.AutoMerge).
	// +optional
	Merge bool `json:"merge,omitempty"`
	// Problem says why the line is ignored; empty for a line that counts.
	// +optional
	Problem string `json:"problem,omitempty"`
	// Line is the line as written, for a line with a problem.
	// +optional
	Line string `json:"line,omitempty"`
}

// CompanionSpec is the companion repository an implement task changes in
// the same run as its home project (docs/specs/cross-repo-changes.spec.md).
type CompanionSpec struct {
	// Project is the companion's full path, normalized
	// (ResolveCompanion).
	Project string `json:"project"`
	// Paths is the allow-list of the paths the change may touch: the
	// cluster's path limits that match the project. Empty means the whole
	// tree minus the runner's fixed guard (.gitlab-ci.yml, .gitlab/,
	// .gitmodules, symlinks, submodules, merge commits, 1 MiB).
	// +optional
	Paths []string `json:"paths,omitempty"`
	// Branch is the work branch in the companion project,
	// "agent/<home-slug>-<iid>-<slug>".
	Branch string `json:"branch"`
	// AutoMerge: autopilot may merge the companion's merge request. True
	// exactly when the home issue's milestone is on autopilot.
	// +optional
	AutoMerge bool `json:"autoMerge,omitempty"`
}

// CompanionRebase is a rebase of the companion's merge request the
// autopilot asked GitLab for.
type CompanionRebase struct {
	// Project is the companion whose merge request was rebased. Empty means
	// the task's only or first companion (a status written before
	// spec.companions).
	// +optional
	Project string `json:"project,omitempty"`
	// From is the companion head that was rebased.
	From string `json:"from"`
	// Diff is the hash of the companion's change at From: the review holds
	// on the rebased head if its change hashes the same.
	// +optional
	Diff string `json:"diff,omitempty"`
	// At is when the rebase was asked for.
	// +optional
	At *metav1.Time `json:"at,omitempty"`
}

// MilestoneRef identifies a GitLab milestone.
type MilestoneRef struct {
	ID    int64  `json:"id"`
	IID   int64  `json:"iid"`
	Title string `json:"title"`
}

// FollowUpOf names follow-ups of a milestone's retrospective that another
// milestone took over.
type FollowUpOf struct {
	// MilestoneIID is the milestone whose retrospective proposed them.
	MilestoneIID int64 `json:"milestoneIID"`
	// Numbers are the follow-ups' numbers (1..9), deduplicated and sorted.
	Numbers []int `json:"numbers"`
}

// FollowUpOfStatus is what a milestone's line "/agent followup-of" took
// over.
type FollowUpOfStatus struct {
	// MilestoneIID is the milestone the line named.
	MilestoneIID int64 `json:"milestoneIID"`
	// Numbers are the follow-ups taken over, sorted: each was in the
	// retrospective and not opened, dismissed or taken by another
	// milestone.
	// +optional
	Numbers []int `json:"numbers,omitempty"`
	// Problem says what the line named that was not taken over: an unknown
	// milestone or number, or a follow-up settled otherwise. Empty when
	// all was.
	// +optional
	Problem string `json:"problem,omitempty"`
	// Noticed is set once Problem was posted on a tracking issue; another
	// problem is posted again.
	// +optional
	Noticed bool `json:"noticed,omitempty"`
}

// IssueRef identifies a GitLab issue.
type IssueRef struct {
	ID    int64  `json:"id"`
	IID   int64  `json:"iid"`
	Title string `json:"title"`
	// +optional
	WebURL string `json:"webURL,omitempty"`
}

// SourceState is the operator's bookkeeping of what it has already seen.
type SourceState struct {
	// DescriptionHash of the milestone description (Spec tasks).
	// +optional
	DescriptionHash string `json:"descriptionHash,omitempty"`

	// LastCommandNoteID is the newest "/agent" comment that was turned into a
	// run request (Implement tasks).
	// +optional
	LastCommandNoteID int64 `json:"lastCommandNoteID,omitempty"`

	// LastRoutingNoteID is the newest "/agent use" or "/agent effort"
	// comment that was applied to the issue's labels (Implement tasks).
	// +optional
	LastRoutingNoteID int64 `json:"lastRoutingNoteID,omitempty"`

	// IssueUpdatedAt / MergeRequestUpdatedAt let the operator skip fetching
	// comments when nothing changed.
	// +optional
	IssueUpdatedAt *metav1.Time `json:"issueUpdatedAt,omitempty"`
	// +optional
	MergeRequestUpdatedAt *metav1.Time `json:"mergeRequestUpdatedAt,omitempty"`

	// CIFixPipelineID is the failed pipeline the operator asked the agent to
	// fix with the latest run request.
	// +optional
	CIFixPipelineID int64 `json:"ciFixPipelineID,omitempty"`

	// CIFixProject is the project of CIFixPipelineID: the companion's full
	// path when its pipeline failed, empty for the home project.
	// +optional
	CIFixProject string `json:"ciFixProject,omitempty"`

	// CompanionRebase is the autopilot's rebase of the companion's merge
	// request, asked once per companion head (From).
	// +optional
	CompanionRebase *CompanionRebase `json:"companionRebase,omitempty"`

	// MergeBaseFor is the merge request head the operator saw conflicting
	// with the default branch. The next run merges the default branch into
	// the work branch and has the agent resolve the conflicts; it is asked
	// once per head.
	// +optional
	MergeBaseFor string `json:"mergeBaseFor,omitempty"`

	// ReviewFor is a merge request head to review again without the
	// implementer (after its reviewers failed, or "/agent review"). With a
	// companion it names both heads, "<home>+<companion>" (ReviewHeads). It is
	// asked once per head; if the branch moved on, the run is a normal one.
	// +optional
	ReviewFor string `json:"reviewFor,omitempty"`

	// PilotRun is a run request the pilot started (Implement tasks): that
	// run keeps the issue's CI fix rounds (status.run.ciRound), unlike a
	// human's.
	// +optional
	PilotRun int64 `json:"pilotRun,omitempty"`

	// InfraRetry is the run request the operator made to retry a run that
	// failed for an outside reason (run.blockReason infra), once per run
	// request: a retry that fails the same way waits for a human.
	// +optional
	InfraRetry int64 `json:"infraRetry,omitempty"`

	// AutopilotPause is the reason autopilot is paused over this issue
	// (Implement tasks), copied from the milestone's spec task, so a run
	// during the pause knows it. Empty when it is not paused over it.
	// +optional
	AutopilotPause string `json:"autopilotPause,omitempty"`

	// CompanionNotice is the agent-repo labels the operator told the issue
	// it ignores (Implement tasks), sorted and joined with newlines, so it
	// is told once per label. A label leaves it when it goes or counts.
	// +optional
	CompanionNotice string `json:"companionNotice,omitempty"`

	// LastPilotNoteID is the newest comment on the issue or its merge
	// request handed to the pilot (Implement tasks).
	// +optional
	LastPilotNoteID int64 `json:"lastPilotNoteID,omitempty"`

	// PilotMessages are the owners' messages to the pilot (Coordinate
	// tasks), each answered by the run of its request.
	// +optional
	PilotMessages []PilotMessage `json:"pilotMessages,omitempty"`

	// ChatMessages are Desk chat turns for this task's agent. Written by
	// the operator, answered by the runner, dropped by the operator once
	// the reply is stored. At most 20 queued. Kind "command" rows are
	// applied by the project reconciler, not the runner.
	// +optional
	// +kubebuilder:validation:MaxItems=20
	ChatMessages []ChatMessage `json:"chatMessages,omitempty"`

	// ChatContext is the Desk chat a fresh implementer session gets instead
	// of the comment threads on a project without GitLab input
	// (workflow.inputs [desk]): the task's last answered messages of both
	// sides, oldest first, at most 30 KiB of text. Set by the operator with
	// each run request.
	// +optional
	// +kubebuilder:validation:MaxItems=20
	ChatContext []ChatMessage `json:"chatContext,omitempty"`

	// LastChatCommandID is the newest Desk chat command (kind "command")
	// the project reconciler has applied (Implement, Spec autopilot, or
	// Coordinate tasks).
	// +optional
	LastChatCommandID int64 `json:"lastChatCommandID,omitempty"`

	// ChatAnswers are the operator's answers to Desk chat commands, keyed
	// by message ID. The chatreply reconciler copies them into
	// chat_messages and drops them with their messages. At most 20.
	// +optional
	// +kubebuilder:validation:MaxItems=20
	ChatAnswers []ChatReply `json:"chatAnswers,omitempty"`

	// PilotEvents are the events the operator woke the pilot for
	// (Coordinate tasks), each assessed by the run of its request.
	// +optional
	PilotEvents []PilotEvent `json:"pilotEvents,omitempty"`

	// PromptRefines are owners' free-text answers to action prompts
	// (Coordinate tasks), each turned by the pilot's run of its request into
	// one option or one follow-up question (status.pilot.refined).
	// +optional
	// +kubebuilder:validation:MaxItems=5
	PromptRefines []PromptRefine `json:"promptRefines,omitempty"`

	// PromptAnswers are owners' answers to the implementer's needsInput
	// prompts (Implement tasks). The runner delivers each to the agent's
	// session once, from the run of its request on.
	// +optional
	// +kubebuilder:validation:MaxItems=5
	PromptAnswers []PromptAnswerDelivery `json:"promptAnswers,omitempty"`

	// Retrospective is the run request that writes the retrospective of the
	// milestone (Coordinate tasks), once its autopilot is done.
	// +optional
	Retrospective int64 `json:"retrospective,omitempty"`

	// RetroSpend is what the milestone cost, from the history database
	// (agent_calls), set by the operator with Retrospective (Coordinate
	// tasks). Unset without the database or when its query failed: the
	// retrospective sums the live tasks then.
	// +optional
	RetroSpend *SpendSummary `json:"retroSpend,omitempty"`

	// FollowUpDraft is an owner's request for a draft of a follow-up
	// milestone from the retrospective's follow-ups (Coordinate tasks, from
	// the Desk command "draft"). The run of its request writes
	// status.pilot.followUpDraft.
	// +optional
	FollowUpDraft *FollowUpDraftRequest `json:"followUpDraft,omitempty"`

	// PilotRound is the current round of the loose issues queue's pilot
	// (Coordinate tasks with queueTask), copied by the operator from the
	// Queue task's status.autopilot.round for the runner.
	// +optional
	PilotRound *PilotRound `json:"pilotRound,omitempty"`

	// RoundNote is the run request that asks the queue's pilot for the note
	// of the round that ends (Coordinate tasks with queueTask). The run
	// answers in status.pilot.roundNote.
	// +optional
	RoundNote int64 `json:"roundNote,omitempty"`

	// PilotInstruction is an instruction an owner accepted from the pilot
	// (Implement tasks), for the run of its request.
	// +optional
	PilotInstruction *PilotInstruction `json:"pilotInstruction,omitempty"`

	// OwnerMessages are an owner's words for the running implementer, passed
	// on by the pilot; the runner reports each one in
	// status.run.deliveredMessages. The last MaxOwnerMessages are kept.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	OwnerMessages []OwnerMessage `json:"ownerMessages,omitempty"`
}

// PilotRound is the round of the queue's pilot that the runner works in.
type PilotRound struct {
	// Number is the round, from 1.
	// +kubebuilder:validation:Minimum=1
	Number int32 `json:"number"`
	// StartedAt is when the round started.
	StartedAt metav1.Time `json:"startedAt"`
	// Note is the previous round's note, empty in the first round.
	// +kubebuilder:validation:MaxLength=1500
	// +optional
	Note string `json:"note,omitempty"`
	// StartCostUSD is the pilot task's status.run.costUSD when the round
	// started, the base of the per-round budget (decimal string).
	// +optional
	StartCostUSD string `json:"startCostUSD,omitempty"`
}

// FollowUpDraftRequest asks the pilot for a draft of a follow-up milestone.
type FollowUpDraftRequest struct {
	// Request is the run request that writes the draft.
	Request int64 `json:"request"`
	// Numbers are the retrospective's follow-ups to draft from (1..9),
	// deduplicated and sorted.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=9
	Numbers []int `json:"numbers"`
	// By is the owner who asked.
	By string `json:"by"`
}

// AgentTaskStatus is the observed state of an AgentTask. The top-level fields
// are written by the operator, Run is written by the runner inside the pod.
// Both sides use merge patches so they never overwrite each other.
type AgentTaskStatus struct {
	// +optional
	Phase TaskPhase `json:"phase,omitempty"`

	// +optional
	PodName string `json:"podName,omitempty"`

	// +optional
	WorkspaceClaimName string `json:"workspaceClaimName,omitempty"`

	// +optional
	Message string `json:"message,omitempty"`

	// QueuedAt is when the task first became Queued, waiting for a run slot
	// of its project or for room on a node. It is cleared when the task
	// leaves Queued (its pod is created or it no longer waits).
	// +optional
	QueuedAt *metav1.Time `json:"queuedAt,omitempty"`

	// AgentTermination is the last time the agent container stopped while
	// its pod ran (it is restarted in place), e.g. killed for using more than
	// its memory limit. The runner names it when a run loses the agent.
	// +optional
	AgentTermination *ContainerTermination `json:"agentTermination,omitempty"`

	// AgentMemoryLimit is the agent container's memory limit for this task,
	// raised by the operator after OOM kills (see agents.maxMemory). It
	// applies while it is above the project's limit.
	// +optional
	AgentMemoryLimit string `json:"agentMemoryLimit,omitempty"`

	// +optional
	Run RunStatus `json:"run,omitempty"`

	// Experiment is the issue's experiment arm, assigned at its first
	// implement run and kept for every later run (implement tasks of a
	// project with agents.implement.experiment).
	// +optional
	Experiment *ExperimentAssignment `json:"experiment,omitempty"`

	// CI is the operator's view of the pipeline of the agent's last push.
	// +optional
	CI *CIStatus `json:"ci,omitempty"`

	// Blocked is set while the issue cannot go on for an outside reason;
	// the operator shows it with the blocked labels.
	// +optional
	Blocked *BlockedStatus `json:"blocked,omitempty"`

	// RunBlockedAt is the run.lastActivityTime of the deferral or failure
	// that last blocked the issue (run.blockReason). Each report blocks
	// once, so a block lifted by hand stays lifted.
	// +optional
	RunBlockedAt *metav1.Time `json:"runBlockedAt,omitempty"`

	// Plan is the spec agent's last plan, in plan order (spec tasks).
	// +optional
	Plan []PlannedIssue `json:"plan,omitempty"`

	// FollowUpOf is what the operator made of Spec.FollowUpOf (spec
	// tasks): the follow-ups this milestone took over.
	// +optional
	FollowUpOf *FollowUpOfStatus `json:"followUpOf,omitempty"`

	// Autopilot is the operator's queue of an autopilot milestone (spec
	// tasks).
	// +optional
	Autopilot *AutopilotStatus `json:"autopilot,omitempty"`

	// Dependencies is the state of a Dependencies task: the project's
	// Renovate merge requests and their assessments.
	// +optional
	Dependencies *DependenciesStatus `json:"dependencies,omitempty"`

	// Lessons is the result of a Lessons task's last run.
	// +optional
	Lessons *LessonsResult `json:"lessons,omitempty"`

	// Revisits tracks the "/agent revisit" comments the operator handled on
	// closed issues of the milestone and on its tracking issue (spec tasks).
	// +optional
	Revisits *RevisitStatus `json:"revisits,omitempty"`

	// Decisions is the watermark of the operator's copy of the milestone's
	// decisions into the history database (spec tasks).
	// +optional
	Decisions *DecisionSyncStatus `json:"decisions,omitempty"`

	// Pilot is the operator's bookkeeping of the milestone's pilot (spec
	// and Coordinate tasks).
	// +optional
	Pilot *PilotStatus `json:"pilot,omitempty"`

	// Chat holds the runner's replies to Desk chat messages. The operator
	// copies them into chat_messages and drops the answered messages from
	// the spec.
	// +optional
	Chat *ChatStatus `json:"chat,omitempty"`

	// Prompts are the open and recent questions to the owners, newest last,
	// at most MaxPrompts: the milestone's on spec tasks, the agent's
	// (needsInput) on Implement tasks.
	// +optional
	// +kubebuilder:validation:MaxItems=20
	Prompts []Prompt `json:"prompts,omitempty"`

	// Problems are the open problems of an autopilot milestone (spec tasks)
	// or of the loose issues queue (the Queue task), one per issue, by issue.
	// +optional
	// +listType=map
	// +listMapKey=issueIID
	Problems []ProblemStatus `json:"problems,omitempty"`

	// LastPrompt is n of the newest "Q<n>" given out.
	// +optional
	LastPrompt int64 `json:"lastPrompt,omitempty"`

	// WriteFailures are the status writes of the pilot and the operator to
	// this task that the API server rejected, one per source and error,
	// newest last, at most MaxWriteFailures.
	// +optional
	// +kubebuilder:validation:MaxItems=5
	WriteFailures []WriteFailure `json:"writeFailures,omitempty"`

	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// ConditionStalled is set on a Running task when the operator's stall check
// finds silence or a stuck pod (see lifecycle.stallAfter), or a tool call
// that runs too long (RunActivity.OverdueAt). Stalled=False with reason
// Active once a check finds a recent log line or the tool call ended; the
// condition is removed when no run is in progress.
const ConditionStalled = "Stalled"

// Stall condition reasons.
const (
	StallReasonSilent     = "Silent"
	StallReasonPodPending = "PodPending"
	StallReasonCrashLoop  = "CrashLoop"
	StallReasonOverdue    = "Overdue"
	StallReasonActive     = "Active"
)

// When a tool call is overdue, and how much CPU time a hung one uses at most.
const (
	// OverdueAfter is how long a tool call may run before it is overdue.
	OverdueAfter = 15 * time.Minute
	// OverdueGrace is how long a tool call may outlive its own limit.
	OverdueGrace = 5 * time.Minute
	// ActivityCPUWindow is the time status.run.activity.cpuSeconds covers.
	ActivityCPUWindow = 5 * time.Minute
	// OverdueIdleCPUSeconds is the CPU time in ActivityCPUWindow below which
	// the pilot takes an overdue tool call for hung.
	OverdueIdleCPUSeconds = 3
	// maxToolTimeout caps the limit a tool call may claim for itself.
	maxToolTimeout = 24 * time.Hour
)

// MaxWriteFailures and MaxWriteFailureError bound status.writeFailures.
const (
	MaxWriteFailures     = 5
	MaxWriteFailureError = 1000
)

// WriteFailure is a rejected status write: the pilot's (runner) or the
// operator's patch the API server refused, e.g. for a schema violation.
type WriteFailure struct {
	// Source is the write, e.g. "runner/recordProposal" or
	// "operator/autopilot.save".
	// +kubebuilder:validation:MaxLength=100
	Source string `json:"source"`

	// Error is the API server's error, cut to MaxWriteFailureError bytes.
	// +kubebuilder:validation:MaxLength=1000
	Error string `json:"error"`

	// Key is a hash of source and error: the same failure again only
	// bumps Count.
	// +kubebuilder:validation:MaxLength=64
	Key string `json:"key"`

	// At is the last time it failed.
	// +optional
	At *metav1.Time `json:"at,omitempty"`

	// Count is how often it failed.
	// +optional
	// +kubebuilder:validation:Minimum=0
	Count int32 `json:"count,omitempty"`
}

// ChatStatus is the runner's answers to Desk chat turns.
type ChatStatus struct {
	// Replies are answers keyed by message id, newest last, at most 20.
	// +optional
	// +kubebuilder:validation:MaxItems=20
	Replies []ChatReply `json:"replies,omitempty"`

	// LastTurnTime is when the runner last finished a chat turn.
	// +optional
	LastTurnTime *metav1.Time `json:"lastTurnTime,omitempty"`
}

// ChatReply is one answer to a ChatMessage.
type ChatReply struct {
	MessageID int64 `json:"messageID"`
	// Text is the agent's answer, made inert and cut to 16 KiB.
	// +kubebuilder:validation:MaxLength=16384
	// +optional
	Text string      `json:"text,omitempty"`
	At   metav1.Time `json:"at"`
	// Error is set when the turn did not finish normally (e.g. "interrupted",
	// "usage limit until <time>").
	// +optional
	Error string `json:"error,omitempty"`
	// PushedSHA is set when a writable turn committed and pushed.
	// +optional
	PushedSHA string `json:"pushedSHA,omitempty"`
	// Web is the web pages and searches of a plan chat turn; nil for task
	// chat and for turns without web use.
	// +optional
	Web *TurnWeb `json:"web,omitempty"`
}

// TurnWeb is what a plan chat turn looked up on the web.
type TurnWeb struct {
	// Searches are the turn's search queries, without duplicates.
	// +optional
	// +kubebuilder:validation:MaxItems=10
	// +kubebuilder:validation:items:MaxLength=200
	Searches []string `json:"searches,omitempty"`
	// Sources are the pages the turn used or opened.
	// +optional
	// +kubebuilder:validation:MaxItems=30
	Sources []WebSource `json:"sources,omitempty"`
}

// WebSource is one web page of a turn. Its text comes from web pages and is
// untrusted.
type WebSource struct {
	// +kubebuilder:validation:MaxLength=2048
	URL string `json:"url"`
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`
	// +kubebuilder:validation:MaxLength=255
	Host string `json:"host"`
	// Helpful is the rating: 3 decisive, 2 useful, 1 checked, 0 opened but
	// not used.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=3
	Helpful int32 `json:"helpful"`
	// UsedFor is what the turn used the page for.
	// +optional
	// +kubebuilder:validation:MaxLength=300
	UsedFor string `json:"usedFor,omitempty"`
	// Opened is set when the turn's stream showed the page opened.
	// +optional
	Opened bool `json:"opened,omitempty"`
	// By is who opened the page; empty when it was not opened.
	// +optional
	// +kubebuilder:validation:Enum=web;planner
	By string `json:"by,omitempty"`
}

// MaxInterruptions bounds how often one run request is started again after
// its previous attempt was interrupted.
const MaxInterruptions = 3

// RunActivity is the tool call that runs in an engine call. While the model
// thinks, only sampledAt and progressAt are set. With parallel calls it is
// the oldest one; a call that only waits for a subagent does not count.
type RunActivity struct {
	// Tool is the name of the tool, e.g. "Bash". Agent text, untrusted.
	// +optional
	// +kubebuilder:validation:MaxLength=200
	Tool string `json:"tool,omitempty"`

	// Input is the first line of the tool's input, e.g. the command, with
	// secrets redacted. Agent text, untrusted: it is shown only to users who
	// may see the transcript and never written to GitLab.
	// +optional
	// +kubebuilder:validation:MaxLength=1000
	Input string `json:"input,omitempty"`

	// Since is when the tool call started. Empty while the model thinks.
	// +optional
	Since *metav1.Time `json:"since,omitempty"`

	// TimeoutSeconds is the tool call's own time limit, absent without one.
	// +optional
	// +kubebuilder:validation:Minimum=0
	TimeoutSeconds int64 `json:"timeoutSeconds,omitempty"`

	// CPUSeconds is the CPU time that the processes in the agent container
	// used in the last 5 minutes, or since the tool call started when that is
	// later. The agent server and the engine's CLI do not count.
	// +optional
	// +kubebuilder:validation:Minimum=0
	CPUSeconds *int64 `json:"cpuSeconds,omitempty"`

	// MemoryBytes is the memory the agent container uses.
	// +optional
	// +kubebuilder:validation:Minimum=0
	MemoryBytes int64 `json:"memoryBytes,omitempty"`

	// MemoryLimitBytes is the agent container's memory limit, absent
	// without one.
	// +optional
	// +kubebuilder:validation:Minimum=0
	MemoryLimitBytes int64 `json:"memoryLimitBytes,omitempty"`

	// SampledAt is when this was measured.
	// +optional
	SampledAt *metav1.Time `json:"sampledAt,omitempty"`

	// ProgressAt is the last sign of progress: a line of the engine's
	// stream, a tool call that started or ended, or a noticeable rise of the
	// CPU time.
	// +optional
	ProgressAt *metav1.Time `json:"progressAt,omitempty"`
}

// MergeRequestChange is what a merge request changes, from the describer's
// answer. The texts are Markdown of an agent: untrusted.
type MergeRequestChange struct {
	// Why is the problem or goal, cut to 600 characters.
	// +optional
	// +kubebuilder:validation:MaxLength=600
	Why string `json:"why,omitempty"`
	// What changes for users or callers, cut to 1500 characters.
	// +optional
	// +kubebuilder:validation:MaxLength=1500
	What string `json:"what,omitempty"`
}

// RunStatus is reported by the runner.
type RunStatus struct {
	// ActiveRunRequest is the run request the runner is currently working on.
	// +optional
	ActiveRunRequest int64 `json:"activeRunRequest,omitempty"`

	// ObservedRunRequest is the last run request the runner has finished.
	// +optional
	ObservedRunRequest int64 `json:"observedRunRequest,omitempty"`

	// CurrentStep is the step the runner is working on, e.g. "9 run
	// implementer". It is empty between runs.
	// +optional
	CurrentStep string `json:"currentStep,omitempty"`

	// CurrentStepSince is when the runner started currentStep. Empty with it.
	// +optional
	CurrentStepSince *metav1.Time `json:"currentStepSince,omitempty"`

	// Activity is what the engine call in progress does right now. Absent
	// means not known: no call runs, or the agent image is too old to say.
	// +optional
	Activity *RunActivity `json:"activity,omitempty"`

	// RunCount is the number of runs performed so far.
	// +optional
	RunCount int32 `json:"runCount,omitempty"`

	// LastActivityTime is when the runner last started or finished a run.
	// +optional
	LastActivityTime *metav1.Time `json:"lastActivityTime,omitempty"`

	// LastResult of the most recent run.
	// +optional
	LastResult RunResult `json:"lastResult,omitempty"`

	// Summary of the most recent run.
	// +optional
	Summary string `json:"summary,omitempty"`

	// Questions are the questions the agent asked in the most recent run,
	// structured ones first, at most MaxQuestionDrafts: the operator makes
	// needsInput prompts of them.
	// +optional
	// +kubebuilder:validation:MaxItems=5
	Questions []QuestionDraft `json:"questions,omitempty"`

	// NeedsInputCause is why the issue got the needs-input label, written
	// before the label. Empty once a run or CI loop ends without it, and on
	// tasks of an older release.
	// +optional
	NeedsInputCause NeedsInputCause `json:"needsInputCause,omitempty"`

	// NeedsInputURL is the comment NeedsInputCause links to: the failure
	// note on the issue (runFailed) or the report on the merge request
	// (agentQuestion, nothingPushed). ciRed leaves it empty and links to
	// status.ci.pipelineURL.
	// +optional
	NeedsInputURL string `json:"needsInputURL,omitempty"`

	// Dependency is the run's report on a dependency update.
	// +optional
	Dependency *DependencyRunReport `json:"dependency,omitempty"`

	// CostUSD is the accumulated model spend of this task, as a decimal string.
	// +optional
	CostUSD string `json:"costUSD,omitempty"`

	// Branch the agent pushes to.
	// +optional
	Branch string `json:"branch,omitempty"`

	// MergeRequestIID of the agent's merge request.
	// +optional
	MergeRequestIID int64 `json:"mergeRequestIID,omitempty"`

	// MergeRequestURL of the agent's merge request.
	// +optional
	MergeRequestURL string `json:"mergeRequestURL,omitempty"`

	// Change is what the task's merge request changes: the text the operator
	// last wrote into its description on GitLab. A run writes it again only
	// when the diff changed, so a new merge request with the same diff keeps
	// it. Companion merge requests have none.
	// +optional
	Change *MergeRequestChange `json:"change,omitempty"`

	// Brief is the goal and the acceptance points of the issue the last run
	// loaded, written when it starts. Absent when the description states
	// neither.
	// +optional
	Brief *IssueBrief `json:"brief,omitempty"`

	// DeferredUntil is set when the requested run hit a usage or rate limit,
	// or its agent ran out of memory: the run is retried after this time.
	// +optional
	DeferredUntil *metav1.Time `json:"deferredUntil,omitempty"`

	// BlockReason is why the issue waits for something outside it: quota
	// while the run is deferred by a usage limit or after it gave up on
	// one; infra after it failed because the agent pod or container was
	// lost (also out of memory) or it was interrupted too often; gitlab
	// while the run is deferred by a GitLab rate limit or outage. The
	// operator blocks the issue with it.
	// +optional
	BlockReason BlockReason `json:"blockReason,omitempty"`

	// FailureKind is set when the last run ended Failed for a recorded
	// outside cause: gitlab for a transient GitLab error (429 or 5xx),
	// also once the GitLab deferrals ran out. Empty otherwise.
	// +optional
	FailureKind FailureKind `json:"failureKind,omitempty"`

	// GitLabLimitedAt is when GitLab first deferred the current chain of
	// deferrals of this run request. The note posted when the run starts
	// again reads and clears it.
	// +optional
	GitLabLimitedAt *metav1.Time `json:"gitLabLimitedAt,omitempty"`

	// GitLabRateLimit is the runner's latest reading of the GitLab rate
	// limit headers of the bot token, reported with the run status.
	// +optional
	GitLabRateLimit *GitLabRateLimitReading `json:"gitLabRateLimit,omitempty"`

	// EngineUsage is the newest usage reading per engine the runner got
	// from an agent call of this task (claude only); the project collects
	// the freshest of all tasks.
	// +optional
	EngineUsage []EngineUsage `json:"engineUsage,omitempty"`

	// UsageLimits are the limits this task's runs hit: those they went
	// around with a fallback engine, and the one that deferred the run
	// (deferred set). The operator adds the active ones to the project's
	// usage limits.
	// +optional
	UsageLimits []UsageLimit `json:"usageLimits,omitempty"`

	// Deferrals counts consecutive deferrals of the current run request; it
	// drives the exponential backoff when the reset time is unknown.
	// +optional
	Deferrals int32 `json:"deferrals,omitempty"`

	// OOMRetries counts runs of the current request started again after the
	// agent container ran out of memory.
	// +optional
	OOMRetries int32 `json:"oomRetries,omitempty"`

	// Interruptions counts runs of the current request started again because
	// the previous attempt never finished: its pod or node was lost, or the
	// runner stopped. After MaxInterruptions the run fails.
	// +optional
	Interruptions int32 `json:"interruptions,omitempty"`

	// DeliveredMessages says where each owner message went.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	DeliveredMessages []DeliveredMessage `json:"deliveredMessages,omitempty"`

	// PushedSHA is the commit the runner last pushed to the agent's branch.
	// +optional
	PushedSHA string `json:"pushedSHA,omitempty"`

	// PushedAt is when PushedSHA was pushed.
	// +optional
	PushedAt *metav1.Time `json:"pushedAt,omitempty"`

	// CommitsAhead is the number of commits on the agent's branch beyond
	// origin/<base> when the last run ended, the empty start commit and
	// checkpoints included.
	// +optional
	CommitsAhead int32 `json:"commitsAhead,omitempty"`

	// CIRound counts the CI fix runs since the last push a human asked for.
	// +optional
	CIRound int32 `json:"ciRound,omitempty"`

	// CIFixedPipelineID is the failed pipeline the last CI fix run handled.
	// +optional
	CIFixedPipelineID int64 `json:"ciFixedPipelineID,omitempty"`

	// MergedBaseFor is the head the last merge of the default branch was
	// asked for (spec.source.mergeBaseFor).
	// +optional
	MergedBaseFor string `json:"mergedBaseFor,omitempty"`

	// BlockingFindings is the number of blocker and major review findings
	// left after the last review.
	// +optional
	BlockingFindings int32 `json:"blockingFindings,omitempty"`

	// ReviewRounds are the review rounds of the last run with a review, in
	// order, those without findings too. At most 20: the oldest are dropped
	// first.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=20
	ReviewRounds []ReviewRound `json:"reviewRounds,omitempty"`

	// ReviewFindings are the findings of every review round of the last run
	// with findings, in round order and without details; run and round name
	// the entry in reviewRounds. At most 50: the oldest rounds are cut first.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=50
	ReviewFindings []ReviewFinding `json:"reviewFindings,omitempty"`

	// ReviewErrors is the number of reviewers that failed in the last review.
	// +optional
	ReviewErrors int32 `json:"reviewErrors,omitempty"`

	// ReviewErrorsTransient is set when all reviewers that failed in the
	// last review failed transiently (an outage of their service).
	// +optional
	ReviewErrorsTransient bool `json:"reviewErrorsTransient,omitempty"`

	// ReviewErrorKinds says why each reviewer failed in the last review.
	// +optional
	// +listType=atomic
	ReviewErrorKinds []ReviewError `json:"reviewErrorKinds,omitempty"`

	// ReviewedFor is the head the last re-review was asked for
	// (spec.source.reviewFor).
	// +optional
	ReviewedFor string `json:"reviewedFor,omitempty"`

	// ReviewedSHA is the commit the last review saw. Runs without a review
	// (CI fix runs) can push commits after it, so a clean review only covers
	// PushedSHA when the two are equal.
	// +optional
	ReviewedSHA string `json:"reviewedSHA,omitempty"`

	// Checkpoint is the last checkpoint pushed; compare SHA with the branch
	// head, it may be stale. Cleared when a run pushes a regular head.
	// +optional
	Checkpoint *CheckpointStatus `json:"checkpoint,omitempty"`

	// UncommittedLines are the lines (added + deleted) a failed run left
	// uncommitted in the workspace, not saved on the branch: a retry
	// discards them. Each run's end sets it again.
	// +optional
	UncommittedLines int64 `json:"uncommittedLines,omitempty"`

	// RunCheckpoints are the task's pushed checkpoints that no agent call
	// carries (a budget stop, or a lost pod or OOM kill the next pod saved
	// the work of), newest last; AppendRunCheckpoint keeps the last
	// MaxRunCheckpoints. Unlike Checkpoint they stay after a fold: the
	// operator writes each one it has not seen to its history, for the
	// checkpoint counts of the Spend tab and the Task page.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=20
	RunCheckpoints []RunCheckpoint `json:"runCheckpoints,omitempty"`

	// Companions are the companion repositories' sides of the run
	// (spec.companions), one per project: branch, last push and draft merge
	// request.
	// +optional
	// +listType=map
	// +listMapKey=project
	Companions []CompanionRun `json:"companions,omitempty"`

	// Calls are the task's newest engine calls, oldest first (AppendCalls
	// keeps the last MaxCalls). The operator writes each call it has not
	// seen yet to its history.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=50
	Calls []AgentCall `json:"calls,omitempty"`

	// LastCallSeq is the seq of the task's newest call; it keeps growing
	// across runs while Calls is trimmed.
	// +optional
	LastCallSeq int64 `json:"lastCallSeq,omitempty"`
}

// Kinds of agent calls (AgentCall.Kind).
const (
	CallKindSpec      = "spec"
	CallKindImplement = "implement"
	CallKindReview    = "review"
	CallKindFix       = "fix"
	CallKindCI        = "ci"
	CallKindConflict  = "conflict"
	CallKindDescribe  = "describe"
	CallKindPilot     = "pilot"
	CallKindRetro     = "retro"
	// CallKindFollowUpDraft is the pilot's draft of a follow-up milestone.
	CallKindFollowUpDraft = "followUpDraft"
	CallKindChat          = "chat"
	CallKindResearch      = "research"
	CallKindPlan          = "plan"
	CallKindAssess        = "assess"
	CallKindLessons       = "lessons"
	CallKindJob           = "job"
)

// Sources of an agent call's cost (AgentCall.CostSource).
const (
	CostReported  = "reported"
	CostEstimated = "estimated"
	CostUnknown   = "unknown"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=at
// +kubebuilder:printcolumn:name="Type",type=string,JSONPath=`.spec.type`
// +kubebuilder:printcolumn:name="Issue",type=integer,JSONPath=`.spec.issue.iid`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Step",type=string,JSONPath=`.status.run.currentStep`
// +kubebuilder:printcolumn:name="Result",type=string,JSONPath=`.status.run.lastResult`
// +kubebuilder:printcolumn:name="Runs",type=integer,JSONPath=`.status.run.runCount`
// +kubebuilder:printcolumn:name="Cost",type=string,JSONPath=`.status.run.costUSD`
// +kubebuilder:printcolumn:name="CI",type=string,JSONPath=`.status.ci.state`
// +kubebuilder:printcolumn:name="Retry",type=date,JSONPath=`.status.run.deferredUntil`,priority=1
// +kubebuilder:printcolumn:name="MR",type=string,JSONPath=`.status.run.mergeRequestURL`,priority=1
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// AgentTask is one unit of agent work: planning a milestone or implementing
// an issue. It owns the agent pod and the workspace PVC.
type AgentTask struct {
	metav1.TypeMeta   `json:",inline" tstype:",extends"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AgentTaskSpec   `json:"spec,omitempty"`
	Status AgentTaskStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AgentTaskList contains a list of AgentTask.
type AgentTaskList struct {
	metav1.TypeMeta `json:",inline" tstype:",extends"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentTask `json:"items"`
}

func init() {
	SchemeBuilder.Register(&AgentTask{}, &AgentTaskList{})
}

// RunPending reports whether a run has been requested that the runner has not
// finished yet.
func (t *AgentTask) RunPending() bool {
	return t.Spec.RunRequest > t.Status.Run.ObservedRunRequest
}

// WarmUntil returns until when the pod is kept warm: the later of
// spec.warmUntil and spec.warmRequestedAt plus chatIdleTimeout. Zero
// without either.
func (t *AgentTask) WarmUntil(chatIdleTimeout time.Duration) time.Time {
	var until time.Time
	if w := t.Spec.WarmUntil; w != nil {
		until = w.Time
	}
	if r := t.Spec.WarmRequestedAt; r != nil && r.Add(chatIdleTimeout).After(until) {
		until = r.Add(chatIdleTimeout)
	}
	return until
}

// HasChatTurns reports whether the task has unanswered Desk chat messages
// that need the agent pod (message or interrupt). Commands are applied by
// the project reconciler and do not keep a pod.
func (t *AgentTask) HasChatTurns() bool {
	for _, m := range t.Spec.Source.ChatMessages {
		if m.Kind != "command" {
			return true
		}
	}
	return false
}

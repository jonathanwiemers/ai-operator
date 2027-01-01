package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PlannedIssue is one issue of a milestone plan.
type PlannedIssue struct {
	// Key is the planner's stable identifier of the issue.
	Key   string `json:"key"`
	IID   int64  `json:"iid"`
	Title string `json:"title,omitempty"`
	// DependsOn are the IIDs of planned issues that must be merged first.
	// +optional
	DependsOn []int64 `json:"dependsOn,omitempty"`
	// Linked are the dependencies the operator linked as GitLab issue
	// links; only these are unlinked when the plan drops them.
	// +optional
	Linked []int64 `json:"linked,omitempty"`
	// Release is the planner's decision to release the default branch after
	// this issue is merged.
	// +optional
	Release bool `json:"release,omitempty"`
	// ReleaseWhy is the planner's one-line reason for Release.
	// +optional
	ReleaseWhy string `json:"releaseWhy,omitempty"`
	// Profile is the agent profile (tier) the planner picked for the issue;
	// empty when it picked none the project knows.
	// +optional
	Profile string `json:"profile,omitempty"`
	// ProfileWhy is the planner's one-line reason for Profile.
	// +optional
	ProfileWhy string `json:"profileWhy,omitempty"`
	// MissingCompanions are the companion projects the plan gave this issue
	// although the milestone has no `/agent repo` line for them, one per
	// project. Autopilot holds the pending issue (companionMissing) while one
	// is set.
	// +optional
	// +listType=map
	// +listMapKey=project
	MissingCompanions []MissingCompanion `json:"missingCompanions,omitempty"`
	// Brief is the issue's goal and acceptance points, read from its
	// description after the plan was applied. Absent when it states neither.
	// +optional
	Brief *IssueBrief `json:"brief,omitempty"`
}

// IssueBrief is what an issue is for, read from its description. The texts
// are Markdown of the planner or a human: untrusted.
type IssueBrief struct {
	// Goal is what the description's section "Goal" says first, else the
	// first paragraph that says more than the issue's place in the plan, cut
	// to 300 characters. Absent when there is none.
	// +optional
	// +kubebuilder:validation:MaxLength=300
	Goal string `json:"goal,omitempty"`
	// Acceptance are the list items under the description's headings that
	// name acceptance: the first 12, each cut to 240 characters.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=12
	// +kubebuilder:validation:items:MaxLength=240
	Acceptance []string `json:"acceptance,omitempty"`
	// AcceptanceLeftOut is the number of list items after the first 12.
	// +optional
	AcceptanceLeftOut int32 `json:"acceptanceLeftOut,omitempty"`
}

// MissingCompanion is a companion project the plan gave an issue without a
// milestone line for it.
type MissingCompanion struct {
	// Project is the companion as the cluster's list names it, or as the plan
	// wrote it when it is not listed.
	Project string `json:"project"`
}

// AutopilotPhase is the state of an autopilot milestone.
// +kubebuilder:validation:Enum=Running;Paused;Done;Off
type AutopilotPhase string

const (
	// AutopilotRunning: the operator works through the queue.
	AutopilotRunning AutopilotPhase = "Running"
	// AutopilotPaused: something needs a human; "/agent resume" continues.
	AutopilotPaused AutopilotPhase = "Paused"
	// AutopilotDone: every planned issue is merged or skipped.
	AutopilotDone AutopilotPhase = "Done"
	// AutopilotOff: the marker was removed from the milestone.
	AutopilotOff AutopilotPhase = "Off"
)

// MergeOverride lets the merge gate skip its review checks for one head:
// failed or missing reviews and blocking findings. CI, the MR state and
// approvals still apply.
type MergeOverride struct {
	IssueIID int64 `json:"issueIID"`
	// SHA is the head it was given for.
	SHA string `json:"sha"`
	// By is who decided it.
	By string      `json:"by"`
	At metav1.Time `json:"at"`
}

// ReviewErrorKind is why one reviewer failed.
// +kubebuilder:validation:Enum=usageLimit;transient;other
type ReviewErrorKind string

const (
	// ReviewErrorUsageLimit: the reviewer's engine hit its usage limit.
	ReviewErrorUsageLimit ReviewErrorKind = "usageLimit"
	// ReviewErrorTransient: an outage of the reviewer's service.
	ReviewErrorTransient ReviewErrorKind = "transient"
	// ReviewErrorOther: any other failure.
	ReviewErrorOther ReviewErrorKind = "other"
)

// ReviewError is one reviewer's failure in the last review.
type ReviewError struct {
	Reviewer ReviewerKind    `json:"reviewer"`
	Kind     ReviewErrorKind `json:"kind"`
	// Engine is the limited engine (kind usageLimit).
	// +optional
	Engine Engine `json:"engine,omitempty"`
	// ResetAt is when the limit resets, if the engine said so.
	// +optional
	ResetAt *metav1.Time `json:"resetAt,omitempty"`
}

// ReviewFinding is one finding of a review round, without its detail and
// suggestion: those stay in the merge request comments. The fields hold agent
// output, so the schema does not restrict them: one odd value must not fail
// the whole status patch.
type ReviewFinding struct {
	// Run is the task's run (RunCount after it) the finding belongs to.
	Run int64 `json:"run"`
	// Round is the number of the finding's round in reviewRounds. Runs of an
	// older release numbered only the rounds with findings.
	Round int32 `json:"round"`
	// At is when the round's reviewers finished.
	At metav1.Time `json:"at"`
	// Reviewer is the reviewer that found it, e.g. bugbot.
	Reviewer string `json:"reviewer"`
	// Severity as the reviewer gave it: blocker, major, minor or nit.
	Severity string `json:"severity"`
	// Blocking is set when the finding had to be fixed before the merge.
	// +optional
	Blocking bool `json:"blocking,omitempty"`
	// Title is cut to 200 characters.
	Title string `json:"title"`
	// File is cut to 300 characters.
	// +optional
	File string `json:"file,omitempty"`
	// +optional
	Line int64 `json:"line,omitempty"`
}

// ReviewRound is one review round of a run, with or without findings. It
// counts what the reviewers said; the check of the areas file is not in it.
type ReviewRound struct {
	// Run is the task's run (RunCount after it) the round belongs to.
	Run int64 `json:"run"`
	// Round numbers the run's review rounds, starting at 1. A run that starts
	// again continues after its earlier rounds.
	Round int32 `json:"round"`
	// At is when the round's reviewers finished.
	At metav1.Time `json:"at"`
	// Blocking is the number of blocker and major findings.
	// +optional
	Blocking int32 `json:"blocking,omitempty"`
	// Other is the number of the other findings.
	// +optional
	Other int32 `json:"other,omitempty"`
	// Reviewers is the number of reviewers asked.
	// +optional
	Reviewers int32 `json:"reviewers,omitempty"`
	// Errors is the number of reviewers that failed. A round without
	// findings is clean only when it is 0; when it equals reviewers, nobody
	// reviewed.
	// +optional
	Errors int32 `json:"errors,omitempty"`
}

// PauseKind is why autopilot paused.
// +kubebuilder:validation:Enum=owner;cycle;stuck;needsInput;runFailed;findings;reviewErrors;notReviewed;ciRed;ciCanceled;mergeRequest;mainRed;config;budget;companion;emptyPlan;release;stalled;companionMissing
type PauseKind string

const (
	// PauseOwner: the pause command.
	PauseOwner PauseKind = "owner"
	// PauseCycle: the plan has a dependency cycle.
	PauseCycle PauseKind = "cycle"
	// PauseStuck: no queued issue can start.
	PauseStuck PauseKind = "stuck"
	// PauseNeedsInput: the active issue has the needs-input label.
	PauseNeedsInput PauseKind = "needsInput"
	// PauseRunFailed: the active issue's last run did not succeed.
	PauseRunFailed PauseKind = "runFailed"
	// PauseFindings: blocking review findings remain.
	PauseFindings PauseKind = "findings"
	// PauseReviewErrors: reviewers failed (status.run.reviewErrorKinds).
	PauseReviewErrors PauseKind = "reviewErrors"
	// PauseNotReviewed: the head, or the companion head, was pushed after the
	// last review.
	PauseNotReviewed PauseKind = "notReviewed"
	// PauseCIRed: CI of the MR is red.
	PauseCIRed PauseKind = "ciRed"
	// PauseCICanceled: the MR's pipeline was canceled.
	PauseCICanceled PauseKind = "ciCanceled"
	// PauseMergeRequest: the MR cannot be merged (state, draft, approvals,
	// discussions, conflicts, a moved head, GitLab refused).
	PauseMergeRequest PauseKind = "mergeRequest"
	// PauseMainRed: the default branch is red (merge freeze).
	PauseMainRed PauseKind = "mainRed"
	// PauseConfig: the project or issue setup does not allow a merge (no
	// workflow label, no reviewers, no pushed MR).
	PauseConfig PauseKind = "config"
	// PauseBudget: the milestone spent its budget (spec.budgetUSD).
	PauseBudget PauseKind = "budget"
	// PauseCompanion: the companion's merge request cannot go on (closed, a
	// conflict a rebase did not fix, another blocking merge status, a moved
	// head). A red companion pipeline pauses with ciRed.
	PauseCompanion PauseKind = "companion"
	// PauseEmptyPlan: the planning run succeeded but planned no issues.
	PauseEmptyPlan PauseKind = "emptyPlan"
	// PauseRelease: the final release failed twice.
	PauseRelease PauseKind = "release"
	// PauseStalled: the active issue's run is stalled and the pilot's
	// restarts did not help or the interruption cap is reached.
	PauseStalled PauseKind = "stalled"
	// PauseCompanionMissing: the plan gives a pending issue a companion
	// project the milestone has no `/agent repo` line for; the issue is held
	// before it starts.
	PauseCompanionMissing PauseKind = "companionMissing"
)

// PauseResolver is who ended a pause (status.autopilot.resumedBy, the
// autopilot.resumed history event).
// +kubebuilder:validation:Enum=operator;pilot;owner;selfHealed;laterRun
type PauseResolver string

const (
	// ResolvedByOperator: an automatic exit (the cause went away).
	ResolvedByOperator PauseResolver = "operator"
	// ResolvedByPilot: the pilot's own action (managed autonomy).
	ResolvedByPilot PauseResolver = "pilot"
	// ResolvedByOwner: an owner's command or answered prompt.
	ResolvedByOwner PauseResolver = "owner"
	// ResolvedBySelfHealed: the operator rebased a BaseFailing MR onto a
	// green default branch.
	ResolvedBySelfHealed PauseResolver = "selfHealed"
	// ResolvedByLaterRun: a later run of the paused issue made it pass the
	// merge gate.
	ResolvedByLaterRun PauseResolver = "laterRun"
)

// Known reports whether r is one of the PauseResolver values.
func (r PauseResolver) Known() bool {
	switch r {
	case ResolvedByOperator, ResolvedByPilot, ResolvedByOwner, ResolvedBySelfHealed, ResolvedByLaterRun:
		return true
	}
	return false
}

// PauseResumeVia is how a pause ended (status.autopilot.resumedVia, the
// autopilot.resumed history event), next to who ended it (PauseResolver).
// +kubebuilder:validation:Enum=reReview;takeover;push;mergedByHand;closedByHand;command;causeGone;selfHealed
type PauseResumeVia string

const (
	// ResumedViaReReview: a review-only run the autopilot asked for (e.g.
	// after a rebase) passed the merge gate on the head it was asked for.
	ResumedViaReReview PauseResumeVia = "reReview"
	// ResumedViaTakeover: a run an owner's (or the pilot's) command started
	// made the issue pass the merge gate.
	ResumedViaTakeover PauseResumeVia = "takeover"
	// ResumedViaPush: a human pushed, and a later run reviewed that head.
	ResumedViaPush PauseResumeVia = "push"
	// ResumedViaMergedByHand: the merge request was merged by hand.
	ResumedViaMergedByHand PauseResumeVia = "mergedByHand"
	// ResumedViaClosedByHand: the issue was closed by hand.
	ResumedViaClosedByHand PauseResumeVia = "closedByHand"
	// ResumedViaCommand: `resume` or another owner or pilot command
	// (`merge`, `rebase`, `mergeBase`, `endMilestone`, turning autopilot
	// off).
	ResumedViaCommand PauseResumeVia = "command"
	// ResumedViaCauseGone: another automatic exit, the cause went away
	// (green default branch, raised budget, a companion that can go on).
	ResumedViaCauseGone PauseResumeVia = "causeGone"
	// ResumedViaSelfHealed: the operator rebased a BaseFailing MR onto a
	// green default branch.
	ResumedViaSelfHealed PauseResumeVia = "selfHealed"
)

// PauseRunByAutopilot is status.autopilot.pauseRunBy for a run the
// autopilot itself asked for. A person's command records "@name", the
// pilot "the pilot", so it cannot be mistaken for one.
const PauseRunByAutopilot = "autopilot"

// AutopilotItemState is the state of one issue in the queue.
// +kubebuilder:validation:Enum=Pending;Active;Merged;Skipped;Left
type AutopilotItemState string

const (
	// AutopilotItemLeft: the issue left the loose issues queue without being
	// merged. Only the Queue task uses it.
	AutopilotItemLeft    AutopilotItemState = "Left"
	AutopilotItemPending AutopilotItemState = "Pending"
	AutopilotItemActive  AutopilotItemState = "Active"
	AutopilotItemMerged  AutopilotItemState = "Merged"
	AutopilotItemSkipped AutopilotItemState = "Skipped"
)

// AutopilotStatus is the queue of an autopilot milestone.
type AutopilotStatus struct {
	Phase AutopilotPhase `json:"phase"`

	// MaxParallel is the effective limit of how many issues of this
	// milestone may run at the same time, as of the last poll.
	// +optional
	MaxParallel int32 `json:"maxParallel,omitempty"`

	// Landing is the IID of the item that lands (rebase, CI, merge); at most
	// one per milestone, 0: none.
	// +optional
	Landing int64 `json:"landing,omitempty"`

	// TrackingIssueIID is the bot's tracking issue of the milestone.
	// +optional
	TrackingIssueIID int64 `json:"trackingIssueIID,omitempty"`

	// Reason why the milestone is paused.
	// +optional
	PausedReason string `json:"pausedReason,omitempty"`

	// PauseKind is the cause of the pause, for the Desk's pause card. Empty
	// for a pause from before it was recorded.
	// +optional
	PauseKind PauseKind `json:"pauseKind,omitempty"`

	// PausedFor is the active issue the pause is about. Autopilot continues
	// by itself once that issue is merged or closed by hand, and, with
	// ResumeWhenReady, once it passes the merge gate again (a later run
	// fixed it).
	// +optional
	PausedFor int64 `json:"pausedFor,omitempty"`

	// ResumeWhenReady: the pause is over PausedFor's run, review or CI.
	// +optional
	ResumeWhenReady bool `json:"resumeWhenReady,omitempty"`

	// MergeCause is what blocks the merge request of a mergeRequest pause,
	// when GitLab can be asked again whether it is gone: "closed", "target",
	// "draft" or GitLab's detailed_merge_status. Autopilot continues by
	// itself once it is. Empty for a merge GitLab refused or forbade, and for
	// a pause from before it was recorded: those wait for a resume.
	// +optional
	MergeCause string `json:"mergeCause,omitempty"`

	// MergeOverride is an owner's decision to merge one head of an issue
	// without a full review (the `merge` command). A new head voids it.
	// +optional
	MergeOverride *MergeOverride `json:"mergeOverride,omitempty"`

	// Items in queue order: dependencies first, ties in plan order.
	// +optional
	Items []AutopilotItem `json:"items,omitempty"`

	// MainRedFix is the main-red issue (mainHealth.autoFix) this milestone
	// drives through the merge gate while the default branch is red.
	// +optional
	MainRedFix *AutopilotItem `json:"mainRedFix,omitempty"`

	// LastCommandNoteID is the newest command on the tracking issue the
	// operator has handled.
	// +optional
	LastCommandNoteID int64 `json:"lastCommandNoteID,omitempty"`

	// LastPilotCommand is the newest queue command from the pilot handled
	// (status.pilot.commands).
	// +optional
	LastPilotCommand int64 `json:"lastPilotCommand,omitempty"`

	// LastPilotRelease is the Seq of the newest release decision of the
	// pilot handled (the Coordinate task's status.pilot.releaseDecisions),
	// applied or refused.
	// +optional
	LastPilotRelease int64 `json:"lastPilotRelease,omitempty"`

	// TrackingHash is the hash of the tracking issue's last rendered
	// description, so it is only edited when it changes.
	// +optional
	TrackingHash string `json:"trackingHash,omitempty"`
	// CloseWaitsFor are the open issues a done milestone was last reported
	// to wait for before autopilot closes it.
	// +optional
	CloseWaitsFor []int64 `json:"closeWaitsFor,omitempty"`
	// CloseWaitsForCompanions are the companion merge requests of the
	// milestone ("<project>!<iid>") that had not landed (merged or closed)
	// when last reported: while there are any, autopilot is not done and does
	// not close the milestone.
	// +optional
	CloseWaitsForCompanions []string `json:"closeWaitsForCompanions,omitempty"`

	// Budget is the milestone's budget and its spend, refreshed every poll
	// while the milestone has a budget line.
	// +optional
	Budget *BudgetStatus `json:"budget,omitempty"`

	// StateHash is a hash of the queue's state (items, CI states, MR
	// heads, main health, phase and pause reason); StateChangedAt is when
	// it last changed. A pause it has not changed in for pilot.stuckAfter
	// is assessed by the pilot.
	// +optional
	StateHash string `json:"stateHash,omitempty"`
	// +optional
	StateChangedAt *metav1.Time `json:"stateChangedAt,omitempty"`

	// PausedAt is when the current pause started; unset while running.
	// +optional
	PausedAt *metav1.Time `json:"pausedAt,omitempty"`

	// ResumedBy is who ended the last pause; cleared by the next pause.
	// +optional
	ResumedBy PauseResolver `json:"resumedBy,omitempty"`

	// ResumedVia is how the last pause ended; set and cleared with
	// ResumedBy. Empty for a pause that ended before it was recorded.
	// +optional
	ResumedVia PauseResumeVia `json:"resumedVia,omitempty"`

	// PauseRunBy is who asked for the newest run of PausedFor during the
	// pause: PauseRunByAutopilot for the autopilot's own (a review-only run
	// after a rebase, a re-review), else the person ("@alice") or the pilot
	// whose command started it. A later run that ends the pause tells
	// resumedVia from it. Cleared when the pause ends or moves to another
	// issue.
	// +optional
	PauseRunBy string `json:"pauseRunBy,omitempty"`

	// PauseRunHead is the pushed head of PausedFor when the pause started,
	// then the head the newest run during the pause was asked for: a later
	// run passing on another head took over someone's push.
	// +optional
	PauseRunHead string `json:"pauseRunHead,omitempty"`

	// PauseInputHead, PauseInputRunRequest, PauseRefusedHead and
	// ResumeRefused are ItemHold's InputHead, InputRunRequest, RefusedHead
	// and ResumeRefused for a needsInput pause over PausedFor (a limit of 1).
	// Cleared when the pause ends or becomes another kind.
	// +optional
	PauseInputHead string `json:"pauseInputHead,omitempty"`
	// +optional
	PauseInputRunRequest int64 `json:"pauseInputRunRequest,omitempty"`
	// +optional
	PauseRefusedHead string `json:"pauseRefusedHead,omitempty"`
	// +optional
	ResumeRefused string `json:"resumeRefused,omitempty"`

	// RepoNotices are the milestone's "/agent repo" lines (as written) the
	// operator has named on the tracking issue as ignored, so each is named
	// once. A line that is fixed or removed leaves the list.
	// +optional
	RepoNotices []string `json:"repoNotices,omitempty"`

	// Releases are the milestone's release decisions, oldest first (at most
	// MaxMilestoneReleases).
	// +optional
	Releases []ReleaseRecord `json:"releases,omitempty"`

	// FrozenAt is, on the loose issues queue only, when its freeze began:
	// the default branch is red with mainHealth.freezeAutopilot, so the
	// queue starts and merges nothing. Unset while not frozen.
	// +optional
	FrozenAt *metav1.Time `json:"frozenAt,omitempty"`

	// Round is the current round of the queue's pilot. Only the Queue task
	// uses it.
	// +optional
	Round *LooseRound `json:"round,omitempty"`
}

// LooseRound is a round of the loose issues queue's pilot. It ends after
// looseIssues.pilot.roundIssues finished queue issues or roundHours, and the
// next round starts with a fresh session and budget.
type LooseRound struct {
	// Number is the round, from 1.
	// +kubebuilder:validation:Minimum=1
	Number int32 `json:"number"`
	// StartedAt is when the round started.
	StartedAt metav1.Time `json:"startedAt"`
	// Finished counts the queue issues merged or left since StartedAt.
	// +optional
	Finished int32 `json:"finished,omitempty"`
	// CostUSD is what the queue's pilot spent in this round (decimal string).
	// +optional
	CostUSD string `json:"costUSD,omitempty"`
	// StartCostUSD is the pilot task's status.run.costUSD when the round
	// started, the base of the per-round budget (decimal string).
	// +optional
	StartCostUSD string `json:"startCostUSD,omitempty"`
	// Note is the previous round's note.
	// +kubebuilder:validation:MaxLength=1500
	// +optional
	Note string `json:"note,omitempty"`
	// NoteRequest is the pilot's run request for this round's note while the
	// round ends, 0 otherwise.
	// +optional
	NoteRequest int64 `json:"noteRequest,omitempty"`
}

// BudgetStatus is the budget of an autopilot milestone and what it spent,
// from the history database (agent_calls).
type BudgetStatus struct {
	// LimitUSD is the budget (spec.budgetUSD).
	LimitUSD string `json:"limitUSD"`
	// SpentUSD is the milestone's spend; empty while it cannot be read
	// (no database, or the query failed).
	// +optional
	SpentUSD string `json:"spentUSD,omitempty"`
	// WarnedAt is when the owners were told that 80 % of the budget is
	// spent.
	// +optional
	WarnedAt *metav1.Time `json:"warnedAt,omitempty"`
}

// LineCount is a number of added and deleted lines.
type LineCount struct {
	Added   int64 `json:"added"`
	Deleted int64 `json:"deleted"`
}

// MergedLines are the lines a merge request merged, split by the category of
// each file's path: generated, tests, docs, and production for the rest.
type MergedLines struct {
	Production LineCount `json:"production"`
	Tests      LineCount `json:"tests"`
	Docs       LineCount `json:"docs"`
	Generated  LineCount `json:"generated"`
	// Partial is set when GitLab returned some file's diff without its
	// content (collapsed or too large); those lines are not counted.
	// +optional
	Partial bool `json:"partial,omitempty"`
}

// AutopilotItem is one issue in the queue of an autopilot milestone.
type AutopilotItem struct {
	IID   int64              `json:"iid"`
	State AutopilotItemState `json:"state"`

	// Title is the issue's title as of the last poll, untrusted text. Set on
	// the loose issues queue only.
	// +optional
	Title string `json:"title,omitempty"`

	// LeftReason is why the issue left the queue. Set on the loose issues
	// queue only.
	// +optional
	LeftReason string `json:"leftReason,omitempty"`

	// LeftAt is when the issue left the queue. Set on the loose issues queue
	// only.
	// +optional
	LeftAt *metav1.Time `json:"leftAt,omitempty"`

	// TakenBy is who took the issue: "@user" or "login via the Desk". Set on
	// the loose issues queue only.
	// +optional
	TakenBy string `json:"takenBy,omitempty"`

	// TakenAt is when the issue was taken. Set on the loose issues queue
	// only.
	// +optional
	TakenAt *metav1.Time `json:"takenAt,omitempty"`

	// MergeRequestIID and MergeRequestURL of the issue's merge request.
	// +optional
	MergeRequestIID int64 `json:"mergeRequestIID,omitempty"`
	// +optional
	MergeRequestURL string `json:"mergeRequestURL,omitempty"`

	// MergedSHA is the commit the merge request was merged as.
	// +optional
	MergedSHA string `json:"mergedSHA,omitempty"`

	// MergedAt is when autopilot recorded the merge; the newest one is the
	// milestone's last merge, which the final release must contain.
	// +optional
	MergedAt *metav1.Time `json:"mergedAt,omitempty"`

	// MergedLines are the lines the merge request merged, by category,
	// counted once from its GitLab diff when autopilot recorded the merge.
	// Unset when the count failed or the MR merged before lines were
	// counted.
	// +optional
	MergedLines *MergedLines `json:"mergedLines,omitempty"`

	// RebasedFrom is the head the operator asked GitLab to rebase; set
	// while the rebase is in progress.
	// +optional
	RebasedFrom string `json:"rebasedFrom,omitempty"`

	// Rebases counts the rebases of this item. There is no limit: GitLab only
	// asks for another one after the default branch moved.
	// +optional
	Rebases int32 `json:"rebases,omitempty"`

	// RebasedDiff is a hash of the reviewed change, taken before the rebase.
	// The rebased head is only treated as reviewed if its change hashes the
	// same, i.e. the rebase moved the change without changing it.
	// +optional
	RebasedDiff string `json:"rebasedDiff,omitempty"`

	// RebasedAt is when the rebase was requested.
	// +optional
	RebasedAt *metav1.Time `json:"rebasedAt,omitempty"`

	// ReadyAt is when the item last became ready to land: its head passed
	// the merge gate. Ready items land one at a time in this order.
	// +optional
	ReadyAt *metav1.Time `json:"readyAt,omitempty"`

	// MergeWaitSince is since when GitLab has not let the landing item merge
	// though it passed the merge gate, with a status it should settle by
	// itself (such as checking). After lifecycle.stallAfter it is held.
	// +optional
	MergeWaitSince *metav1.Time `json:"mergeWaitSince,omitempty"`

	// AutoReReviews counts the rebases of this item that changed the
	// reviewed change mechanically (the same commits, a small interdiff or
	// one in files the default branch changed too), after which the
	// reviewers checked the rebased head again without a pause. At most 2;
	// the next such rebase pauses.
	// +optional
	AutoReReviews int32 `json:"autoReReviews,omitempty"`

	// AutoReReviewHead is the rebased head the last automatic re-review was
	// asked for.
	// +optional
	AutoReReviewHead string `json:"autoReReviewHead,omitempty"`

	// HealedOn is the commit of the green default branch the operator last
	// rebased the MR onto because its CI failed with the default branch
	// (BaseFailing); once per such commit.
	// +optional
	HealedOn string `json:"healedOn,omitempty"`

	// JobsRetry is the last time an owner or the pilot had the failed jobs
	// of the MR's red head pipeline run again; a rebase asked for an MR
	// already on the default branch's head turns into that retry.
	// +optional
	JobsRetry *ItemJobsRetry `json:"jobsRetry,omitempty"`

	// MarkedReady is set once the operator marked the draft MR ready, or
	// found it ready, to run CI. A draft again after that is a human holding
	// it, or a run that left problems.
	// +optional
	MarkedReady bool `json:"markedReady,omitempty"`

	// Decisions recorded on the issue, collected when it was merged: the
	// newest 20; the full history is in the history database.
	// +optional
	Decisions []DecisionRef `json:"decisions,omitempty"`

	// RevisitOf is set for follow-up issues the operator created to revisit
	// a decision of a merged issue: the decision's ID.
	// +optional
	RevisitOf string `json:"revisitOf,omitempty"`

	// FlakyFix is set for a flaky job's issue handed to the agent
	// (fixFlaky, mainHealth.autoFixFlaky): not in the plan, it stays on a
	// re-plan.
	// +optional
	FlakyFix bool `json:"flakyFix,omitempty"`

	// StartAnyway is set by an owner's startAnyway: a skipped dependency
	// counts as met for this item. Pending dependencies and issue links
	// still hold it back.
	// +optional
	StartAnyway bool `json:"startAnyway,omitempty"`

	// WaitsFor are the issues an owner made this pending one wait for
	// (waitFor), until each is closed: in the queue or any other of the
	// project. An owner's startAnyway ends them.
	// +kubebuilder:validation:MaxItems=10
	// +optional
	WaitsFor []int64 `json:"waitsFor,omitempty"`

	// Budget is the issue's budget (its implement task's spec.budgetUSD,
	// else the project's budget.perIssueUSD) and its spend, refreshed every
	// poll while the issue has one; warnedAt is unused.
	// +optional
	Budget *BudgetStatus `json:"budget,omitempty"`

	// BudgetAlertedAt is when autopilot posted the spend heads-up of this
	// issue for the threshold BudgetAlertedUSD (the project's
	// budget.perIssueAlertUSD, or 80 % of the issue's budget). Another
	// threshold re-arms it.
	// +optional
	BudgetAlertedAt *metav1.Time `json:"budgetAlertedAt,omitempty"`
	// +optional
	BudgetAlertedUSD string `json:"budgetAlertedUSD,omitempty"`

	// Hold is set while a problem of this issue holds it (an item kind,
	// PauseKind.ItemKind): autopilot does not drive it and its slot is free;
	// the other issues go on.
	// +optional
	Hold *ItemHold `json:"hold,omitempty"`
}

// ItemJobsRetry records a retry of the failed jobs of an issue's MR.
type ItemJobsRetry struct {
	// Head is the MR's head commit the pipeline ran for.
	Head string `json:"head"`
	// PipelineID is the pipeline whose failed jobs run again.
	PipelineID int64 `json:"pipelineID"`
	// At is when the retry was asked for.
	At metav1.Time `json:"at"`
}

// ItemHold is a hold on one issue of an autopilot milestone, the per-issue
// counterpart of a milestone pause.
type ItemHold struct {
	// Kind is the cause, one of PauseKind's item kinds.
	Kind PauseKind `json:"kind"`
	// Reason says what holds the issue, for the tracking issue and the Desk.
	Reason string `json:"reason"`
	// Since is when the hold started.
	Since metav1.Time `json:"since"`

	// StartHead and StartRunRequest are the issue's pushed head and its
	// implement task's spec.runRequest at Since: another head or a higher
	// request is new since the hold began. StartRunRequest is 0 when they
	// were not recorded (no task yet, or a hold from before the fields).
	// +optional
	StartHead string `json:"startHead,omitempty"`
	// +optional
	StartRunRequest int64 `json:"startRunRequest,omitempty"`

	// ResumeWhenReady: the hold is over the item's run, review or CI, so a
	// later run that passes the merge gate ends it.
	// +optional
	ResumeWhenReady bool `json:"resumeWhenReady,omitempty"`

	// OnItsWaySince is when the operator saw that the cause of the hold is
	// fixed and the merge gate lacks only the end of a pipeline: of the
	// pushed head, or of a companion's. The issue then needs nobody. The hold
	// stays until the gate passes. Empty while that is not so; checked every
	// poll.
	// +optional
	OnItsWaySince *metav1.Time `json:"onItsWaySince,omitempty"`

	// MergeCause is AutopilotStatus.MergeCause for a mergeRequest hold.
	// +optional
	MergeCause string `json:"mergeCause,omitempty"`

	// RunBy and RunHead are AutopilotStatus.PauseRunBy and PauseRunHead for
	// this item: who asked for its newest run during the hold, and the
	// pushed head when the hold started, then the head that run was asked
	// for.
	// +optional
	RunBy string `json:"runBy,omitempty"`
	// +optional
	RunHead string `json:"runHead,omitempty"`

	// ResumeRemedy is what a resume of a ciRed hold starts, for the Desk:
	// "rebase" when the MR is behind the default branch, "retryJobs" when
	// its head pipeline is red and its failed jobs did not run again for
	// this head and pipeline yet, empty when a resume only lifts the hold.
	// Refreshed every poll.
	// +optional
	// +kubebuilder:validation:Enum=rebase;retryJobs
	ResumeRemedy string `json:"resumeRemedy,omitempty"`

	// InputHead and InputRunRequest are, for a needsInput hold, the issue's
	// pushed head and its implement task's spec.runRequest when the hold
	// started (or when a later run confirmed it). While both are unchanged
	// and no run is pending, a resume is refused: nothing new came in.
	// +optional
	InputHead string `json:"inputHead,omitempty"`
	// +optional
	InputRunRequest int64 `json:"inputRunRequest,omitempty"`
	// RefusedHead is the head a refusal of a resume was posted for on the
	// tracking issue ("none" when nothing was pushed), so each head gets it
	// once.
	// +optional
	RefusedHead string `json:"refusedHead,omitempty"`
	// ResumeRefused says why a resume of this hold is refused, for the
	// Desk; empty when a resume lifts it. Refreshed every poll.
	// +optional
	ResumeRefused string `json:"resumeRefused,omitempty"`
}

// DecisionSyncStatus is the watermark of the decision copy.
type DecisionSyncStatus struct {
	// CheckedAt is when the operator last read every issue of the milestone
	// that had changed; the next read starts there (minus the clock skew).
	CheckedAt metav1.Time `json:"checkedAt"`
}

// RevisitStatus is the watermark of handled revisit comments.
type RevisitStatus struct {
	// Since is when the operator started watching; older comments are
	// ignored.
	Since metav1.Time `json:"since"`
	// CheckedAt is the time of the last check.
	CheckedAt metav1.Time `json:"checkedAt"`
	// LastNoteIDs is the newest handled comment per issue IID.
	// +optional
	LastNoteIDs map[string]int64 `json:"lastNoteIDs,omitempty"`
	// LastPilotCommand is the newest revisit from the pilot handled
	// (status.pilot.commands).
	// +optional
	LastPilotCommand int64 `json:"lastPilotCommand,omitempty"`
}

// DecisionRef points to a decision recorded on an issue.
type DecisionRef struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	URL   string `json:"url,omitempty"`
	// +optional
	Superseded bool `json:"superseded,omitempty"`
}

// NeedsInputCause is why an issue got the needs-input label.
// +kubebuilder:validation:Enum=ciRed;runFailed;agentQuestion;nothingPushed;dependencyHold
type NeedsInputCause string

const (
	// NeedsInputCIRed: CI stayed red after the fix rounds (status.ci).
	NeedsInputCIRed NeedsInputCause = "ciRed"
	// NeedsInputRunFailed: the run failed (status.run.summary).
	NeedsInputRunFailed NeedsInputCause = "runFailed"
	// NeedsInputAgentQuestion: the agent asked (status.run.questions).
	NeedsInputAgentQuestion NeedsInputCause = "agentQuestion"
	// NeedsInputNothingPushed: the run succeeded but its merge request has
	// no pushed head, so the issue stays out of review.
	NeedsInputNothingPushed NeedsInputCause = "nothingPushed"
	// NeedsInputDependencyHold: a dependency fix grew beyond what may merge
	// alone (status.run.dependency.holdReason).
	NeedsInputDependencyHold NeedsInputCause = "dependencyHold"
)

// BlockReason is why an issue is blocked; it is the suffix of its reason label.
// +kubebuilder:validation:Enum=infra;main-red;quota;gitlab
type BlockReason string

const (
	// BlockInfra: an engine or reviewer outage, a lost agent pod.
	BlockInfra BlockReason = "infra"
	// BlockMainRed: autopilot does not merge while the default branch is red.
	BlockMainRed BlockReason = "main-red"
	// BlockQuota: a usage limit defers the run.
	BlockQuota BlockReason = "quota"
	// BlockGitLab: a GitLab rate limit or outage (429, 5xx) defers the run.
	BlockGitLab BlockReason = "gitlab"
)

// Defers is true for the reasons a pending deferred run keeps: the run
// waits for a limit to pass (quota, gitlab) and starts again by itself.
func (b BlockReason) Defers() bool {
	return b == BlockQuota || b == BlockGitLab
}

// BlockedStatus is an issue's block.
type BlockedStatus struct {
	Reason BlockReason `json:"reason"`
	// +optional
	Message string      `json:"message,omitempty"`
	Since   metav1.Time `json:"since"`
	// RestoreLabel is the workflow label the blocked label replaced.
	// +optional
	RestoreLabel string `json:"restoreLabel,omitempty"`
	// Applied is set once the issue carries the blocked labels. An applied
	// block whose issue lost the blocked label was lifted by a human.
	// +optional
	Applied bool `json:"applied,omitempty"`
}

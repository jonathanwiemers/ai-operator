package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// LessonsRequest is what the operator hands a lessons run: agent pods have no
// database access, so the evidence travels in the task.
type LessonsRequest struct {
	// Digest is the evidence of the last 90 days, as JSON. Its texts are
	// untrusted data.
	// +kubebuilder:validation:MaxLength=65536
	Digest string `json:"digest"`

	// PastTitles are the titles of the open, dismissed and expired proposals
	// of the last 90 days, which the run must not repeat.
	// +optional
	PastTitles []string `json:"pastTitles,omitempty"`

	// Live are the lessons whose problem the run looks for in the digest: the
	// project's newest that are live, name no CI jobs and can still change
	// their verdict. Their texts are untrusted data.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Live []LiveLesson `json:"live,omitempty"`

	// OperatorTarget allows proposals with target operator.
	// +optional
	OperatorTarget bool `json:"operatorTarget,omitempty"`

	// RequestedAt is when the operator asked for the run.
	RequestedAt metav1.Time `json:"requestedAt"`
}

// LiveLesson is an accepted lesson whose problem a run looks for.
type LiveLesson struct {
	// ID of the lesson.
	ID int64 `json:"id"`

	// Title of the lesson.
	// +kubebuilder:validation:MaxLength=120
	Title string `json:"title"`

	// Problem is what the lesson should prevent, or its why when it names no
	// problem.
	// +kubebuilder:validation:MaxLength=1000
	Problem string `json:"problem"`
}

// LessonsResult is the outcome of a lessons run: the proposals that passed the
// checks.
type LessonsResult struct {
	// Request is the run request the result belongs to.
	Request int64 `json:"request"`

	// Proposals are the valid proposals.
	// +kubebuilder:validation:MaxItems=5
	// +optional
	Proposals []LessonProposal `json:"proposals,omitempty"`

	// Recurrences are the marks: which evidence shows the problem of a lesson
	// in the request's live again.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Recurrences []LessonRecurrence `json:"recurrences,omitempty"`

	// Dropped are the reasons of the proposals and marks that failed a check.
	// +optional
	Dropped []string `json:"dropped,omitempty"`
}

// LessonRecurrence is the evidence that shows the problem of an earlier
// lesson, from before the lesson as well as after.
type LessonRecurrence struct {
	// Lesson is the lesson's id.
	Lesson int64 `json:"lesson"`

	// Refs are the refs (E<n>) of the digest's items.
	Refs []string `json:"refs"`
}

// LessonTarget is what a proposal changes.
// +kubebuilder:validation:Enum=repo;operator
type LessonTarget string

const (
	// LessonTargetRepo is the project's own guidance: files in its
	// repository, or the role instructions of its AgentProject.
	LessonTargetRepo LessonTarget = "repo"
	// LessonTargetOperator is the operator's built-in prompts.
	LessonTargetOperator LessonTarget = "operator"
)

// LessonMetric is the figure a proposal from before problem and jobs should
// move.
// +kubebuilder:validation:Enum=blockingFindingsPerIssue;reviewCallsPerIssue;fixCallsPerIssue;needsInputPerMilestone;ownerCasesPerMilestone;costPerMergedLine
type LessonMetric string

const (
	LessonMetricBlockingFindings LessonMetric = "blockingFindingsPerIssue"
	LessonMetricReviewCalls      LessonMetric = "reviewCallsPerIssue"
	LessonMetricFixCalls         LessonMetric = "fixCallsPerIssue"
	LessonMetricNeedsInput       LessonMetric = "needsInputPerMilestone"
	LessonMetricOwnerCases       LessonMetric = "ownerCasesPerMilestone"
	LessonMetricCostPerLine      LessonMetric = "costPerMergedLine"
)

// LessonProposal is one proposed change to prompts or house rules.
type LessonProposal struct {
	// Title of the proposal.
	// +kubebuilder:validation:MaxLength=120
	Title string `json:"title"`

	// Target is what the proposal changes.
	Target LessonTarget `json:"target"`

	// Files are the files to change, or the AgentProject field.
	// +optional
	Files []string `json:"files,omitempty"`

	// Change is the exact text to add or replace.
	// +kubebuilder:validation:MaxLength=2000
	Change string `json:"change"`

	// Why the change helps.
	// +kubebuilder:validation:MaxLength=1000
	Why string `json:"why"`

	// Evidence are the refs (E<n>) of the digest's items it rests on.
	// +optional
	Evidence []string `json:"evidence,omitempty"`

	// Problem names in one sentence what the change should prevent, so that a
	// later run recognises it. A run's check asks for it; proposals from
	// before the field have none.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	Problem string `json:"problem,omitempty"`

	// Jobs are the refs of the cited CI job items the change should keep
	// green, empty when its problem is not that CI jobs fail.
	// +optional
	Jobs []string `json:"jobs,omitempty"`
}

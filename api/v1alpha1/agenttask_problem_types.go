package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// HandOverReason is why a problem was handed over to the owners.
// +kubebuilder:validation:Enum=triesUsed;ownersChoice;pilotUnavailable;noProgress;toDo
type HandOverReason string

const (
	// HandOverTriesUsed: the pilot has no tries left and its last look is over.
	HandOverTriesUsed HandOverReason = "triesUsed"
	// HandOverOwnersChoice: only an owner may choose the way out.
	HandOverOwnersChoice HandOverReason = "ownersChoice"
	// HandOverPilotUnavailable: there is no pilot, its budget is used up, or
	// its assessment failed.
	HandOverPilotUnavailable HandOverReason = "pilotUnavailable"
	// HandOverNoProgress: nothing moved for spec.pilot.escalateAfter.
	HandOverNoProgress HandOverReason = "noProgress"
	// HandOverToDo: an owner chose a fix by hand and has not said that it is
	// done. No comment tells them of it.
	HandOverToDo HandOverReason = "toDo"
)

// ProblemStatus is the record of one open problem of an autopilot milestone
// or of the loose issues queue: when it opened, when it last moved and
// whether the owners know. It goes when the problem ends. At most 5 KB as
// JSON.
type ProblemStatus struct {
	// IssueIID is the issue that has the problem, 0 for the milestone or the
	// queue itself.
	IssueIID int64 `json:"issueIID"`
	// Kind is the kind of trouble: a pause kind, or "blocked". Another kind
	// on the same issue changes only this field.
	Kind string `json:"kind"`
	// OpenedAt is when the operator first saw the problem.
	OpenedAt metav1.Time `json:"openedAt"`
	// LastProgressAt is when something last moved: a push, run, CI state,
	// try, answer, owner's action or the item's state. A run that is not
	// stalled and a running pipeline move it on every poll.
	LastProgressAt metav1.Time `json:"lastProgressAt"`
	// ProgressHash is a hash of the state LastProgressAt belongs to.
	// +optional
	ProgressHash string `json:"progressHash,omitempty"`
	// HandedOverAt is when the problem was handed over to the owners; unset
	// while the operator or its pilot works on it.
	// +optional
	HandedOverAt *metav1.Time `json:"handedOverAt,omitempty"`
	// HandedOverFor is why it was handed over. Set with HandedOverAt.
	// +optional
	HandedOverFor HandOverReason `json:"handedOverFor,omitempty"`
	// NoteURL is the comment on the tracking issue that told the owners.
	// +optional
	NoteURL string `json:"noteURL,omitempty"`
	// NoteHash is a hash of the text that comment shows: it is edited when
	// the text changes.
	// +optional
	NoteHash string `json:"noteHash,omitempty"`
	// LeftByOwner: an owner answered "Do nothing". The problem stays open.
	// +optional
	LeftByOwner bool `json:"leftByOwner,omitempty"`
	// OwnerActedAt is when an owner last acted on the problem (a command,
	// button or answer): a hand-over for an older cause does not come back.
	// +optional
	OwnerActedAt *metav1.Time `json:"ownerActedAt,omitempty"`
	// Summary is the newest explanation of the problem.
	// +optional
	Summary *ProblemSummary `json:"summary,omitempty"`
}

// ProblemConfidence is how sure a summary is of the cause it names.
// +kubebuilder:validation:Enum=known;likely;unknown
type ProblemConfidence string

const (
	ProblemKnown   ProblemConfidence = "known"
	ProblemLikely  ProblemConfidence = "likely"
	ProblemUnknown ProblemConfidence = "unknown"
)

// ProblemSummaryBy is who wrote a summary.
// +kubebuilder:validation:Enum=pilot;operator
type ProblemSummaryBy string

const (
	// SummaryByPilot: the pilot looked into the problem.
	SummaryByPilot ProblemSummaryBy = "pilot"
	// SummaryByOperator: made of the operator's facts, without a model call.
	SummaryByOperator ProblemSummaryBy = "operator"
)

// ProblemSummary explains a problem: what is wrong, why, and the ways to fix
// it. Its texts are untrusted.
type ProblemSummary struct {
	// What is wrong, in one sentence.
	// +kubebuilder:validation:MaxLength=300
	What string `json:"what"`
	// Why it went wrong.
	// +kubebuilder:validation:MaxLength=1500
	// +optional
	Why string `json:"why,omitempty"`
	// Confidence is how sure Why is.
	// +optional
	Confidence ProblemConfidence `json:"confidence,omitempty"`
	// Evidence supports Why, the most telling first.
	// +kubebuilder:validation:MaxItems=5
	// +optional
	Evidence []ProblemEvidence `json:"evidence,omitempty"`
	// Fixes are the ways to fix the problem, the best first.
	// +kubebuilder:validation:MaxItems=6
	// +optional
	Fixes []ProblemFix `json:"fixes,omitempty"`
	// By is who wrote the summary.
	By ProblemSummaryBy `json:"by"`
	// At is when it was written.
	At metav1.Time `json:"at"`
	// Limits says why there is no deeper analysis, e.g. that the pilot's
	// budget is used up.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	Limits string `json:"limits,omitempty"`
}

// ProblemEvidence is one fact a summary rests on.
type ProblemEvidence struct {
	// +kubebuilder:validation:MaxLength=200
	Text string `json:"text"`
	// URL shows it, on the project's GitLab or the Desk.
	// +kubebuilder:validation:MaxLength=500
	// +optional
	URL string `json:"url,omitempty"`
}

// ProblemFix is one way to fix a problem: a command, or an option of a prompt
// (PromptID and OptionID), which holds the full steps and actions. One with
// neither is done outside the operator, as its text says.
type ProblemFix struct {
	// +kubebuilder:validation:MaxLength=120
	Text string `json:"text"`
	// Command to comment on the tracking issue, e.g. "/agent unskip #12".
	// +kubebuilder:validation:MaxLength=100
	// +optional
	Command string `json:"command,omitempty"`
	// PromptID is the prompt ("Q3") with the option OptionID.
	// +kubebuilder:validation:Pattern=`^Q[1-9][0-9]*$`
	// +optional
	PromptID string `json:"promptID,omitempty"`
	// OptionID is the option ("A".."E") of PromptID.
	// +kubebuilder:validation:Pattern=`^[A-E]$`
	// +optional
	OptionID string `json:"optionID,omitempty"`
}

package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// DependencyState is where a Renovate merge request is in its assessment.
// +kubebuilder:validation:Enum=pending;assessing;assessed;notAssessed;left
type DependencyState string

const (
	// DependencyPending waits for the head's pipeline or the 30 minutes.
	DependencyPending DependencyState = "pending"
	// DependencyAssessing has an assess call running.
	DependencyAssessing DependencyState = "assessing"
	// DependencyAssessed has a verdict for AssessedSHA.
	DependencyAssessed DependencyState = "assessed"
	// DependencyNotAssessed stopped or failed; Reason says why.
	DependencyNotAssessed DependencyState = "notAssessed"
	// DependencyLeft was merged or closed.
	DependencyLeft DependencyState = "left"
)

// DependencyVerdict is the outcome of an assessment.
// +kubebuilder:validation:Enum=harmless;sameBehaviour;risky;notSensible
type DependencyVerdict string

const (
	VerdictHarmless      DependencyVerdict = "harmless"
	VerdictSameBehaviour DependencyVerdict = "sameBehaviour"
	VerdictRisky         DependencyVerdict = "risky"
	VerdictNotSensible   DependencyVerdict = "notSensible"
)

// DependenciesStatus is the state of a Dependencies task: the project's
// Renovate merge requests.
type DependenciesStatus struct {
	// Entries are the open merge requests and the last 20 that left.
	// +optional
	// +kubebuilder:validation:MaxItems=200
	Entries []DependencyEntry `json:"entries,omitempty"`

	// LastCheck is when the operator last listed the merge requests.
	// +optional
	LastCheck *metav1.Time `json:"lastCheck,omitempty"`

	// LastCommandNoteID is the newest /agent renovate note answered, so a
	// command is answered once.
	// +optional
	LastCommandNoteID int64 `json:"lastCommandNoteID,omitempty"`
}

// DependencyEntry is one Renovate merge request and its assessment.
type DependencyEntry struct {
	// MR is the merge request's IID.
	MR int64 `json:"mr"`
	// Title is the merge request's title.
	// +optional
	Title string `json:"title,omitempty"`
	// Author is the author's GitLab username.
	// +optional
	Author string `json:"author,omitempty"`
	// SourceBranch is the merge request's source branch.
	// +optional
	SourceBranch string `json:"sourceBranch,omitempty"`
	// WebURL links to the merge request on GitLab.
	// +optional
	WebURL string `json:"webURL,omitempty"`

	// HeadSHA is the head commit of the source branch.
	// +optional
	HeadSHA string `json:"headSHA,omitempty"`
	// HeadSeenAt is when the operator first saw this head; the 30-minute
	// rule counts from it.
	// +optional
	HeadSeenAt *metav1.Time `json:"headSeenAt,omitempty"`
	// PipelineStatus is GitLab's status of the head pipeline, empty for none.
	// +optional
	PipelineStatus string `json:"pipelineStatus,omitempty"`

	// State is where the entry is in its assessment.
	State DependencyState `json:"state"`
	// AssessedSHA is the head the verdict is for.
	// +optional
	AssessedSHA string `json:"assessedSHA,omitempty"`
	// Verdict is the outcome; empty until assessed.
	// +optional
	Verdict DependencyVerdict `json:"verdict,omitempty"`
	// Answers are the assessment's three answers.
	// +optional
	Answers DependencyAnswers `json:"answers,omitzero"`
	// ExtraBumps are the other dependencies the update needs.
	// +optional
	// +kubebuilder:validation:MaxItems=20
	ExtraBumps []ExtraBump `json:"extraBumps,omitempty"`
	// EstimatedLines is the agent's estimate of production lines of a fix.
	// +optional
	EstimatedLines int32 `json:"estimatedLines,omitempty"`
	// Reason is why the entry is notAssessed, or why the verdict is what it is.
	// +optional
	Reason string `json:"reason,omitempty"`
	// AssessedAt is when the assessment ended.
	// +optional
	AssessedAt *metav1.Time `json:"assessedAt,omitempty"`
	// CostUSD is the assessment's model spend, as a decimal string.
	// +optional
	CostUSD string `json:"costUSD,omitempty"`
	// NoteID is the merge request note with the assessment.
	// +optional
	NoteID int64 `json:"noteID,omitempty"`
	// LeftAt is when the merge request was merged or closed.
	// +optional
	LeftAt *metav1.Time `json:"leftAt,omitempty"`
}

// DependencyAnswers are the three questions of an assessment, each a short
// text.
type DependencyAnswers struct {
	// Sense: does the update make sense?
	// +optional
	Sense string `json:"sense,omitempty"`
	// Behaviour: is it harmless, or does it need a code change that keeps
	// the behaviour?
	// +optional
	Behaviour string `json:"behaviour,omitempty"`
	// Feasibility: if other dependencies must move too, is that feasible?
	// +optional
	Feasibility string `json:"feasibility,omitempty"`
}

// ExtraBump is another dependency an update needs to move too.
type ExtraBump struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
	// MR is the open Renovate merge request for it, if there is one.
	// +optional
	MR int64 `json:"mr,omitempty"`
}

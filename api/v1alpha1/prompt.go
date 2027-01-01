package v1alpha1

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PromptKind is what a prompt asks about.
// +kubebuilder:validation:Enum=assessment;mainHealth;needsInput;revisit;budget;proposal;companionMissing
type PromptKind string

const (
	// PromptAssessment: the pilot assessed an event (stuck, review rounds,
	// infra).
	PromptAssessment PromptKind = "assessment"
	// PromptMainHealth: the default branch is red or flaky.
	PromptMainHealth PromptKind = "mainHealth"
	// PromptNeedsInput: the agent asked a question (Implement tasks).
	PromptNeedsInput PromptKind = "needsInput"
	// PromptRevisit: an owner revisits a decision.
	PromptRevisit PromptKind = "revisit"
	// PromptBudget: the milestone's budget is nearly or fully spent.
	PromptBudget PromptKind = "budget"
	// PromptProposal: a proposal of the pilot.
	PromptProposal PromptKind = "proposal"
	// PromptCompanionMissing: pending issues are held for a companion the
	// milestone lacks (PauseCompanionMissing); the operator asks once per set.
	PromptCompanionMissing PromptKind = "companionMissing"
)

// PromptState is where a prompt is in its life.
// +kubebuilder:validation:Enum=open;answered;superseded;expired
type PromptState string

const (
	PromptOpen     PromptState = "open"
	PromptAnswered PromptState = "answered"
	// PromptSuperseded: its source resolved, or a newer prompt has the same
	// Kind and Key.
	PromptSuperseded PromptState = "superseded"
	// PromptExpired: a proposal prompt nobody answered in time.
	PromptExpired PromptState = "expired"
)

// PromptClosedReason is why a prompt closed (status prompts' closedReason).
// Prompts closed before it was recorded have none.
// +kubebuilder:validation:Enum=answered;expired;stateChanged;mainHealthy;agentRanAgain;budgetResolved;pauseOver;issueDone;replaced;ciGreen;causeFixed
type PromptClosedReason string

const (
	// ClosedAnswered: an owner's answer.
	ClosedAnswered PromptClosedReason = "answered"
	// ClosedExpired: the prompt's lifetime ran out.
	ClosedExpired PromptClosedReason = "expired"
	// ClosedStateChanged: the proposal's milestone state changed.
	ClosedStateChanged PromptClosedReason = "stateChanged"
	// ClosedMainHealthy: main is green again.
	ClosedMainHealthy PromptClosedReason = "mainHealthy"
	// ClosedAgentRanAgain: the agent ran again without the answer.
	ClosedAgentRanAgain PromptClosedReason = "agentRanAgain"
	// ClosedBudgetResolved: the budget was resolved.
	ClosedBudgetResolved PromptClosedReason = "budgetResolved"
	// ClosedPauseOver: the pause ended.
	ClosedPauseOver PromptClosedReason = "pauseOver"
	// ClosedIssueDone: the issue merged or closed.
	ClosedIssueDone PromptClosedReason = "issueDone"
	// ClosedReplaced: a newer prompt with the same Kind and Key replaced it
	// (ReplacedBy).
	ClosedReplaced PromptClosedReason = "replaced"
	// ClosedCIGreen: CI turned green, so the hold over the issue lifted.
	ClosedCIGreen PromptClosedReason = "ciGreen"
	// ClosedCauseFixed: what held the issue is fixed, and its pipeline runs.
	ClosedCauseFixed PromptClosedReason = "causeFixed"
)

// Known reports whether r is one of the PromptClosedReason values.
func (r PromptClosedReason) Known() bool {
	switch r {
	case ClosedAnswered, ClosedExpired, ClosedStateChanged, ClosedMainHealthy, ClosedAgentRanAgain,
		ClosedBudgetResolved, ClosedPauseOver, ClosedIssueDone, ClosedReplaced, ClosedCIGreen, ClosedCauseFixed:
		return true
	}
	return false
}

// Closed reports whether the prompt can no longer be answered.
func (s PromptState) Closed() bool {
	return s == PromptAnswered || s == PromptSuperseded || s == PromptExpired
}

// Bounds of a prompt; the status keeps the newest MaxPrompts.
const (
	MaxPrompts            = 20
	MaxPromptQuestion     = 1000
	MaxPromptContext      = 8 << 10
	MaxPromptOptionLabel  = 200
	MaxPromptOptionDetail = 1000
	// MaxPromptOptionConsequence bounds what an option costs or throws away.
	MaxPromptOptionConsequence = 160
	// MaxPromptOptionSteps bounds a fix by hand, in characters (the CRD's).
	MaxPromptOptionSteps = 1000
	// MaxPromptOptionChanges bounds an option's diff, in bytes: a longer one
	// is not cut but refused.
	MaxPromptOptionChanges = 8 << 10
	// MaxPromptText bounds an answer's free text and outcome.
	MaxPromptText = 4000
)

// maxPromptOptions bounds the producer's options; one option made from an
// owner's free text may follow them.
const maxPromptOptions = 4

// PromptSource is what a prompt is about and who made it.
type PromptSource struct {
	// +optional
	Kind PromptKind `json:"kind,omitempty"`
	// +optional
	IssueIID int64 `json:"issueIID,omitempty"`
	// +optional
	MRIID int64 `json:"mrIID,omitempty"`
	// Task is the AgentTask it is about, if any.
	// +optional
	Task string `json:"task,omitempty"`
	// Key is the producer's dedupe key (event key, proposal source,
	// decision id): a newer prompt with the same Kind and Key supersedes an
	// older one.
	// +optional
	Key string `json:"key,omitempty"`
	// RunRequest is the run request of Task the question came from
	// (needsInput): a newer one supersedes it.
	// +optional
	RunRequest int64 `json:"runRequest,omitempty"`
}

// PromptOption is one answer an owner can choose.
type PromptOption struct {
	// ID is "A".."E", in order.
	// +optional
	ID string `json:"id,omitempty"`
	// +optional
	Label string `json:"label,omitempty"`
	// Detail says what the option does. Untrusted.
	// +optional
	Detail string `json:"detail,omitempty"`
	// Consequence says, in one line, what the option costs or throws away.
	// Untrusted.
	// +kubebuilder:validation:MaxLength=160
	// +optional
	Consequence string `json:"consequence,omitempty"`
	// Actions run when an owner chooses it, validated like an accepted
	// proposal's; none, and no Steps: the "do nothing" option.
	// +optional
	Actions []PilotAction `json:"actions,omitempty"`
	// Steps are a fix an owner does by hand, in markdown: choosing the
	// option runs nothing, so it has no Actions. Untrusted.
	// +kubebuilder:validation:MaxLength=1000
	// +optional
	Steps string `json:"steps,omitempty"`
	// Changes is the diff of the issue descriptions its Actions replace
	// (editIssue), made by the operator.
	// +kubebuilder:validation:MaxLength=8192
	// +optional
	Changes string `json:"changes,omitempty"`
	// +optional
	Recommended bool `json:"recommended,omitempty"`
	// FromAnswer: the pilot made it from an owner's free text; it follows
	// the producer's options and waits for the owner to confirm it.
	// +optional
	FromAnswer bool `json:"fromAnswer,omitempty"`
}

// DoesNothing reports whether o is a "do nothing" option: it runs nothing
// and names no fix by hand.
func (o PromptOption) DoesNothing() bool { return len(o.Actions) == 0 && o.Steps == "" }

// AnsweredViaTimeout is a prompt answer's via when no owner answered in time
// and the operator took the recommended option (spec.pilot.answerAfter).
const AnsweredViaTimeout = "timeout"

// PromptAnswer is the answer to a prompt: an owner's, or the recommended
// option the operator took (AnsweredViaTimeout).
type PromptAnswer struct {
	// OptionID is the chosen option, empty for a free-text answer.
	// +optional
	OptionID string `json:"optionID,omitempty"`
	// Text is the owner's free text. Untrusted.
	// +optional
	Text string `json:"text,omitempty"`
	// By is the owner who answered, empty when the operator took the answer.
	By string      `json:"by"`
	At metav1.Time `json:"at"`
	// Via is where the answer came from; timeout: no owner answered, so the
	// operator took the recommended option.
	// +kubebuilder:validation:Enum=desk;gitlab;timeout
	// +optional
	Via string `json:"via,omitempty"`
	// After is how long no owner answered, for an answer via timeout.
	// +optional
	After *metav1.Duration `json:"after,omitempty"`
	// Outcome is the operator's markdown of what the chosen actions did,
	// set after they ran.
	// +optional
	Outcome string `json:"outcome,omitempty"`
	// StepsDone is when the fix by hand that the chosen option names (Steps)
	// was over. Until then it is an owner's to-do (Prompt.ToDo).
	// +optional
	StepsDone *PromptStepsDone `json:"stepsDone,omitempty"`
}

// PromptStepsDone says when and by whom an owner's fix by hand was over.
type PromptStepsDone struct {
	// By is the owner who said so, empty when the problem ended or a newer
	// question replaced the to-do.
	// +optional
	By string      `json:"by,omitempty"`
	At metav1.Time `json:"at"`
}

// Prompt is one question to the owners: a question, options (one
// recommended) and an optional free-text box.
type Prompt struct {
	// ID is "Q<n>", counted per milestone (or task).
	// +optional
	ID string `json:"id,omitempty"`
	// +optional
	Source PromptSource `json:"source,omitempty"`
	// +optional
	Question string `json:"question,omitempty"`
	// Context is markdown evidence for the question. Untrusted.
	// +optional
	Context string `json:"context,omitempty"`
	// +optional
	// +kubebuilder:validation:MaxItems=5
	Options []PromptOption `json:"options,omitempty"`
	// +optional
	AllowFreeText bool `json:"allowFreeText,omitempty"`
	// Quiet: the producer mentioned the owners itself, so the GitLab
	// comment that mirrors the prompt does not. On autopilot the operator also
	// sets it on an agent's question or a flaky job's prompt whose comment
	// mentioned nobody, until a later comment does.
	// +optional
	Quiet bool `json:"quiet,omitempty"`
	// TriesUsed: the pilot had used up its tries on the problem when it was
	// posted; its context starts with what was tried.
	// +optional
	TriesUsed bool `json:"triesUsed,omitempty"`
	// AnsweredInWords: an owner wrote a free-text answer to it, whatever the
	// pilot made of it, so the operator never takes its recommended option.
	// +optional
	AnsweredInWords bool `json:"answeredInWords,omitempty"`
	// Reopened counts how often an owner opened it again to choose another
	// answer than a fix by hand. The operator never answers such a prompt.
	// +optional
	Reopened int32 `json:"reopened,omitempty"`
	// +optional
	State PromptState `json:"state,omitempty"`
	// +optional
	Answer *PromptAnswer `json:"answer,omitempty"`
	// +optional
	PostedAt *metav1.Time `json:"postedAt,omitempty"`
	// AnswerAt is when the operator takes the recommended option unless an
	// owner answers first; unset: the prompt waits for an owner. It says
	// nothing once the prompt is closed.
	// +optional
	AnswerAt *metav1.Time `json:"answerAt,omitempty"`
	// AnswerLapsed: AnswerAt passed and the operator did not take the
	// recommended option, e.g. because it no longer applied. It never takes it
	// later: the prompt waits for an owner.
	// +optional
	AnswerLapsed bool `json:"answerLapsed,omitempty"`
	// +optional
	ClosedAt *metav1.Time `json:"closedAt,omitempty"`
	// ClosedReason is why the prompt closed.
	// +optional
	ClosedReason PromptClosedReason `json:"closedReason,omitempty"`
	// ClosedBy is who closed it: owner for an answer, otherwise who ended
	// its cause.
	// +optional
	ClosedBy PauseResolver `json:"closedBy,omitempty"`
	// ReplacedBy is the ID of the newer prompt that replaced it ("Q14").
	// +optional
	// +kubebuilder:validation:Pattern=`^Q[0-9]+$`
	ReplacedBy string `json:"replacedBy,omitempty"`
	// PostedNoteID, PostedNoteURL and MirroredState are the GitLab comment
	// that mirrors the prompt and the state it last showed.
	// +optional
	PostedNoteID int64 `json:"postedNoteID,omitempty"`
	// +optional
	PostedNoteURL string `json:"postedNoteURL,omitempty"`
	// +optional
	MirroredState PromptState `json:"mirroredState,omitempty"`
	// MirroredOptions is the OptionsDigest of the options the comment last
	// showed: an open prompt whose options changed since is edited.
	// +optional
	MirroredOptions string `json:"mirroredOptions,omitempty"`
	// PilotState is PilotState of the milestone and the options' actions
	// when a proposal prompt was made: once it changes, the proposal is
	// superseded.
	// +optional
	PilotState string `json:"pilotState,omitempty"`
	// OwnerIDs are the user IDs of the owners when it was posted: only
	// they answer it in GitLab, whoever takes their names later. [0]: there
	// were none.
	// +optional
	OwnerIDs []int64 `json:"ownerIDs,omitempty"`
}

// MaxRefines bounds spec.source.promptRefines and status.pilot.refined.
const MaxRefines = 5

// MaxRefineFollowUp bounds the pilot's follow-up question, in bytes.
const MaxRefineFollowUp = 500

// PromptRefine is an owner's free text on an action prompt, handed to the
// pilot with the prompt: the pilot makes one option of it or asks one
// follow-up question. Written by the operator.
type PromptRefine struct {
	// Prompt is the prompt's id ("Q3").
	Prompt string `json:"prompt"`
	// Question, Context and Options are the prompt's when it was answered.
	// Untrusted.
	// +optional
	Question string `json:"question,omitempty"`
	// +optional
	Context string `json:"context,omitempty"`
	// +optional
	// +kubebuilder:validation:MaxItems=5
	Options []PromptOption `json:"options,omitempty"`
	// Text is the owner's free text. Untrusted.
	// +kubebuilder:validation:MaxLength=4000
	Text string `json:"text"`
	// By is the owner who wrote it.
	// +optional
	By string `json:"by,omitempty"`
	// Request is the run request that refines it.
	Request int64 `json:"request"`
	// MessageID is the Desk chat message of the answer, 0 for another.
	// +optional
	MessageID int64 `json:"messageID,omitempty"`
}

// MaxPromptAnswers bounds spec.source.promptAnswers.
const MaxPromptAnswers = 5

// PromptAnswerDelivery is the answer to a needsInput prompt of the
// implementer (Implement tasks), written by the operator after the owner
// check, or when it took the recommended option itself. The runner hands it to the agent's session as one user turn, once.
type PromptAnswerDelivery struct {
	// Prompt is the prompt's id ("Q5").
	Prompt string `json:"prompt"`
	// Question is the prompt's question, as the agent asked it.
	// +optional
	Question string `json:"question,omitempty"`
	// OptionID and OptionLabel are the option the owner chose, empty for an
	// answer in free text only.
	// +optional
	OptionID string `json:"optionID,omitempty"`
	// +optional
	OptionLabel string `json:"optionLabel,omitempty"`
	// Text is the owner's free text.
	// +optional
	// +kubebuilder:validation:MaxLength=4000
	Text string `json:"text,omitempty"`
	// By is the owner's username, empty when the operator took the answer.
	// +optional
	By string `json:"by,omitempty"`
	// Via is timeout when no owner answered and the operator took the
	// recommended option; empty: an owner's answer.
	// +kubebuilder:validation:Enum=desk;gitlab;timeout
	// +optional
	Via string `json:"via,omitempty"`
	// After is how long no owner answered, for an answer via timeout.
	// +optional
	After *metav1.Duration `json:"after,omitempty"`
	// Request is the run request that delivers it.
	Request int64 `json:"request"`
}

// PromptRefinement is the pilot's answer to a PromptRefine: exactly one of
// Option, FollowUp and Error. Written by the runner.
type PromptRefinement struct {
	Prompt string `json:"prompt"`
	// +optional
	MessageID int64 `json:"messageID,omitempty"`
	// Request is the PromptRefine's.
	// +optional
	Request int64 `json:"request,omitempty"`
	// Option is the option the pilot made of the text (FromAnswer), its
	// actions cut to the operator's bounds; the operator validates them
	// before the owner confirms it. Untrusted.
	// +optional
	Option *PromptOption `json:"option,omitempty"`
	// FollowUp is the pilot's question back to the owner, at most
	// MaxRefineFollowUp bytes. Untrusted.
	// +optional
	FollowUp string `json:"followUp,omitempty"`
	// Error says why there is neither.
	// +optional
	Error string `json:"error,omitempty"`
}

var (
	promptID = regexp.MustCompile(`^Q[1-9][0-9]*$`)
	// replacedByID is the CRD pattern of Prompt.ReplacedBy.
	replacedByID = regexp.MustCompile(`^Q[0-9]+$`)
)

// Validate checks the prompt's shape. Whether its actions apply to the
// milestone is checked by the operator.
func (p Prompt) Validate() error {
	switch {
	case !promptID.MatchString(p.ID):
		return fmt.Errorf("prompt id %q is not Q<n>", p.ID)
	case p.Question == "":
		return errors.New("prompt has no question")
	case len(p.Question) > MaxPromptQuestion:
		return fmt.Errorf("question is longer than %d bytes", MaxPromptQuestion)
	case len(p.Context) > MaxPromptContext:
		return fmt.Errorf("context is longer than %d bytes", MaxPromptContext)
	}
	switch p.Source.Kind {
	case PromptAssessment, PromptMainHealth, PromptNeedsInput, PromptRevisit, PromptBudget, PromptProposal, PromptCompanionMissing:
	default:
		return fmt.Errorf("prompt kind %q is unknown", p.Source.Kind)
	}
	switch p.State {
	case "", PromptOpen, PromptAnswered, PromptSuperseded, PromptExpired:
	default:
		return fmt.Errorf("prompt state %q is unknown", p.State)
	}
	switch {
	case p.ClosedReason != "" && !p.ClosedReason.Known():
		return fmt.Errorf("prompt closedReason %q is unknown", p.ClosedReason)
	case p.ClosedBy != "" && !p.ClosedBy.Known():
		return fmt.Errorf("prompt closedBy %q is unknown", p.ClosedBy)
	case p.ReplacedBy != "" && !replacedByID.MatchString(p.ReplacedBy):
		return fmt.Errorf("prompt replacedBy %q is not Q<n>", p.ReplacedBy)
	}
	var producer, fromAnswer, recommended int
	acting, doNothing := false, false
	for i, o := range p.Options {
		switch want := string(rune('A' + i)); {
		case o.ID != want:
			return fmt.Errorf("option %d has id %q, want %s", i+1, o.ID, want)
		case o.Label == "":
			return fmt.Errorf("option %s has no label", o.ID)
		case len(o.Label) > MaxPromptOptionLabel:
			return fmt.Errorf("option %s: label is longer than %d bytes", o.ID, MaxPromptOptionLabel)
		case len(o.Detail) > MaxPromptOptionDetail:
			return fmt.Errorf("option %s: detail is longer than %d bytes", o.ID, MaxPromptOptionDetail)
		case len(o.Consequence) > MaxPromptOptionConsequence:
			return fmt.Errorf("option %s: consequence is longer than %d bytes", o.ID, MaxPromptOptionConsequence)
		case utf8.RuneCountInString(o.Steps) > MaxPromptOptionSteps:
			return fmt.Errorf("option %s: steps are longer than %d characters", o.ID, MaxPromptOptionSteps)
		case len(o.Changes) > MaxPromptOptionChanges:
			return fmt.Errorf("option %s: changes are longer than %d bytes", o.ID, MaxPromptOptionChanges)
		case o.Steps != "" && len(o.Actions) > 0:
			return fmt.Errorf("option %s has steps by hand and actions", o.ID)
		case fromAnswer > 0:
			return fmt.Errorf("option %s follows the option from the owner's answer", o.ID)
		case o.FromAnswer && len(o.Actions) == 0:
			return fmt.Errorf("option %s from the owner's answer has no actions", o.ID)
		}
		for _, a := range o.Actions {
			if a.Tool == "" {
				return fmt.Errorf("option %s has an action without a tool", o.ID)
			}
		}
		if o.FromAnswer {
			fromAnswer++
		} else {
			producer++
		}
		if o.Recommended {
			recommended++
		}
		acting = acting || len(o.Actions) > 0
		doNothing = doNothing || o.DoesNothing()
	}
	switch {
	case producer > maxPromptOptions:
		return fmt.Errorf("prompt has %d options, at most %d", producer, maxPromptOptions)
	case p.Source.Kind == PromptNeedsInput && len(p.Options) == 0 && !p.AllowFreeText:
		return errors.New("a question without options needs free text")
	case p.Source.Kind == PromptNeedsInput && len(p.Options) == 0:
	case producer < 2:
		return fmt.Errorf("prompt has %d options, at least 2", producer)
	case p.Source.Kind == PromptNeedsInput && recommended == 0: // the agent marked no default
	case recommended != 1:
		return fmt.Errorf("prompt has %d recommended options, want 1", recommended)
	case p.Source.Kind != PromptNeedsInput && acting && !doNothing:
		return errors.New(`prompt has no "do nothing" option`)
	}
	if a := p.Answer; a != nil {
		switch {
		case a.OptionID != "" && p.Option(a.OptionID) == nil:
			return fmt.Errorf("answer names option %q, which the prompt does not have", a.OptionID)
		case len(a.Text) > MaxPromptText:
			return fmt.Errorf("answer text is longer than %d bytes", MaxPromptText)
		case len(a.Outcome) > MaxPromptText:
			return fmt.Errorf("answer outcome is longer than %d bytes", MaxPromptText)
		}
	}
	return nil
}

// Option is the option with the id, nil if there is none.
func (p Prompt) Option(id string) *PromptOption {
	for i := range p.Options {
		if p.Options[i].ID == id {
			return &p.Options[i]
		}
	}
	return nil
}

// ToDo is the option of p that an owner chose and now does by hand, nil
// without one or once it is over.
func (p Prompt) ToDo() *PromptOption {
	if p.State != PromptAnswered || p.Answer == nil || p.Answer.StepsDone != nil {
		return nil
	}
	if o := p.Option(p.Answer.OptionID); o != nil && o.Steps != "" {
		return o
	}
	return nil
}

// TakenByOperator says that nobody answered for after (nil: not recorded), so
// the operator took the recommended option.
func TakenByOperator(after *metav1.Duration) string {
	const taken = "taken by the operator, no owner answered "
	if after == nil {
		return taken + "in time"
	}
	d := ShowDuration(after.Duration)
	if d == "" {
		return taken + "in time"
	}
	return taken + "within " + d
}

// ShowDuration is d for a reader, to the second: "2 h", "1 h 30 min"; "" for
// none.
func ShowDuration(d time.Duration) string {
	d = d.Round(time.Second)
	var parts []string
	for _, u := range []struct {
		of   time.Duration
		name string
	}{{time.Hour, "h"}, {time.Minute, "min"}, {time.Second, "s"}} {
		if n := d / u.of; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, u.name))
		}
		d %= u.of
	}
	return strings.Join(parts, " ")
}

// OptionsDigest is a short digest of what the GitLab comment shows of the
// options: id, label, detail, steps, changes, recommended and fromAnswer of each, in
// order, and AnswerAt while the operator answers then. Actions are not
// shown, so they are left out.
func (p Prompt) OptionsDigest() string {
	type shown struct {
		ID, Label, Detail       string
		Recommended, FromAnswer bool
		// Left out when empty: options without them keep their digest.
		Steps   string `json:",omitempty"`
		Changes string `json:",omitempty"`
	}
	list := make([]shown, len(p.Options))
	for i, o := range p.Options {
		list[i] = shown{o.ID, o.Label, o.Detail, o.Recommended, o.FromAnswer, o.Steps, o.Changes}
	}
	b, _ := json.Marshal(list) // strings and bools: it cannot fail
	if p.AnswerAt != nil && !p.AnswerLapsed {
		b = p.AnswerAt.UTC().AppendFormat(b, time.RFC3339)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}

// Recommended is the recommended option, nil if there is none.
func (p Prompt) Recommended() *PromptOption {
	for i := range p.Options {
		if p.Options[i].Recommended {
			return &p.Options[i]
		}
	}
	return nil
}

// MaxQuestionDrafts bounds status.run.questions.
const MaxQuestionDrafts = 5

// QuestionDraft is a question the agent asked in its last run, normalised
// by the runner: the operator makes a needsInput prompt of it. Untrusted.
type QuestionDraft struct {
	Question string `json:"question"`
	// Options are 2 to 4 options without actions ("A".."D"), at most one
	// Recommended (the agent's default); none: free text only.
	// +optional
	// +kubebuilder:validation:MaxItems=4
	Options []PromptOption `json:"options,omitempty"`
	// +optional
	AllowFreeText bool `json:"allowFreeText,omitempty"`
}

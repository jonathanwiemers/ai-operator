package ui

import (
	"fmt"
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// maxClosedPrompts bounds the answered, superseded and expired prompts a
// view shows next to the open ones.
const maxClosedPrompts = 10

// PromptView is one question to the owners. Question, context, option
// labels and details and the answer's text are untrusted: the app renders
// them as markdown without HTML.
type PromptView struct {
	ID            string             `json:"id"`
	Kind          aiv1.PromptKind    `json:"kind"`
	Question      string             `json:"question"`
	Context       string             `json:"context,omitempty"`
	Options       []PromptOptionView `json:"options"`
	AllowFreeText bool               `json:"allowFreeText"`
	State         aiv1.PromptState   `json:"state"`
	Answer        *PromptAnswerView  `json:"answer,omitempty"`
	IssueIID      int64              `json:"issueIID,omitempty"`
	MRIID         int64              `json:"mrIID,omitempty"`
	// Task is the AgentTask the prompt is about, if any.
	Task     string       `json:"task,omitempty"`
	PostedAt *metav1.Time `json:"postedAt,omitempty"`
	ClosedAt *metav1.Time `json:"closedAt,omitempty"`
	// AnswerAt is when the operator takes the recommended option unless an
	// owner answers first. Open prompts only; unset: the prompt waits.
	AnswerAt *metav1.Time `json:"answerAt,omitempty"`
	// ClosedReason, ClosedBy and ReplacedBy say why and by whom it closed;
	// prompts closed before the operator recorded them have none.
	ClosedReason aiv1.PromptClosedReason `json:"closedReason,omitempty"`
	ClosedBy     aiv1.PauseResolver      `json:"closedBy,omitempty"`
	ReplacedBy   string                  `json:"replacedBy,omitempty"`
	// CanAnswer: the prompt is open or a to-do and the user is one of its owners with
	// the Desk chat (the operator checks again).
	CanAnswer bool `json:"canAnswer"`
	// ToDo: an owner chose an option with steps and has not done them yet.
	// CanAnswer then means that the user may say it is done, or choose again.
	ToDo bool `json:"toDo,omitempty"`
	// Target is the task whose chat takes the answer command.
	Target PromptTarget `json:"target"`
}

// PromptTarget is the task that receives a prompt's answer command: the
// Coordinate task for the milestone's prompts, the Implement task for its
// agent's questions.
type PromptTarget struct {
	Namespace string `json:"namespace"`
	Task      string `json:"task"`
}

// PromptOptionView is one answer to a prompt. Actions say in plain text
// what choosing it does, Tools name their tools in the same order (the
// Desk warns on a retry that loses work). Consequence is the pilot's line
// on what it costs or throws away. Untrusted.
type PromptOptionView struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Detail      string `json:"detail,omitempty"`
	Consequence string `json:"consequence,omitempty"`
	// Steps are a fix done by hand (markdown): choosing the option runs
	// nothing.
	Steps string `json:"steps,omitempty"`
	// Changes is the diff of the issue descriptions its actions replace.
	Changes     string   `json:"changes,omitempty"`
	Actions     []string `json:"actions"`
	Tools       []string `json:"tools,omitempty"`
	Recommended bool     `json:"recommended"`
	FromAnswer  bool     `json:"fromAnswer"`
}

// PromptAnswerView is the answer to a prompt: an owner's, or via timeout the
// recommended option the operator took (By is empty).
type PromptAnswerView struct {
	OptionID string      `json:"optionID,omitempty"`
	Text     string      `json:"text,omitempty"`
	By       string      `json:"by"`
	At       metav1.Time `json:"at"`
	Via      string      `json:"via,omitempty" tstype:"'desk' | 'gitlab' | 'timeout'"`
	// After is how long no owner answered, for an answer via timeout
	// (Go duration, as on the prompt: "2h0m0s").
	After string `json:"after,omitempty"`
	// Outcome is the operator's markdown of what the chosen actions did.
	Outcome string `json:"outcome,omitempty"`
	// StepsDone is when the chosen fix by hand was over, StepsDoneBy the owner
	// who said so; empty when the problem ended first.
	StepsDone   *metav1.Time `json:"stepsDone,omitempty"`
	StepsDoneBy string       `json:"stepsDoneBy,omitempty"`
}

// promptViews returns the prompts of holder, newest first: the open ones,
// the to-dos and the newest maxClosedPrompts closed ones. Answers go to the task
// target (none: nobody can answer); user may answer when it is one of the
// holder's owner subjects and chat allows it the Desk chat.
func promptViews(holder *aiv1.AgentTask, target, user string, chat bool) []PromptView {
	owner := chat && target != "" && slices.Contains(holder.Spec.OwnerSubjects, user)
	views, closed := []PromptView{}, 0
	for _, p := range slices.Backward(holder.Status.Prompts) {
		if p.State.Closed() && p.ToDo() == nil {
			if closed++; closed > maxClosedPrompts {
				continue
			}
		}
		views = append(views, promptView(p, owner, PromptTarget{Namespace: holder.Namespace, Task: target}))
	}
	return views
}

func promptView(p aiv1.Prompt, owner bool, target PromptTarget) PromptView {
	state := p.State
	if state == "" {
		state = aiv1.PromptOpen
	}
	v := PromptView{ID: p.ID, Kind: p.Source.Kind, Question: p.Question, Context: p.Context, Options: []PromptOptionView{},
		AllowFreeText: p.AllowFreeText, State: state, IssueIID: p.Source.IssueIID, MRIID: p.Source.MRIID, Task: p.Source.Task,
		PostedAt: p.PostedAt, ClosedAt: p.ClosedAt, ClosedReason: p.ClosedReason, ClosedBy: p.ClosedBy, ReplacedBy: p.ReplacedBy, CanAnswer: owner && (!state.Closed() || p.ToDo() != nil), ToDo: p.ToDo() != nil, Target: target}
	if !state.Closed() && !p.AnswerLapsed {
		v.AnswerAt = p.AnswerAt
	}
	for _, o := range p.Options {
		ov := PromptOptionView{ID: o.ID, Label: o.Label, Detail: o.Detail, Consequence: o.Consequence, Steps: o.Steps, Changes: o.Changes, Actions: []string{}, Recommended: o.Recommended, FromAnswer: o.FromAnswer}
		for _, a := range o.Actions {
			ov.Actions = append(ov.Actions, actionText(a))
			ov.Tools = append(ov.Tools, a.Tool)
		}
		v.Options = append(v.Options, ov)
	}
	// The recommended option first, the others in their order.
	slices.SortStableFunc(v.Options, func(a, b PromptOptionView) int {
		switch {
		case a.Recommended == b.Recommended:
			return 0
		case a.Recommended:
			return -1
		}
		return 1
	})
	if a := p.Answer; a != nil {
		v.Answer = &PromptAnswerView{OptionID: a.OptionID, Text: a.Text, By: a.By, At: a.At, Via: a.Via, After: durationJSON(a.After), Outcome: a.Outcome}
		if d := a.StepsDone; d != nil {
			v.Answer.StepsDone, v.Answer.StepsDoneBy = &d.At, d.By
		}
	}
	return v
}

// durationJSON is d as JSON writes a metav1.Duration, "" when unset.
func durationJSON(d *metav1.Duration) string {
	if d == nil {
		return ""
	}
	return d.Duration.String()
}

// actionText says in plain text what a pilot action does, like the
// operator's describeAction without the markdown. The pilot's and owners'
// words in it are untrusted: the app shows them as text.
func actionText(a aiv1.PilotAction) string {
	switch a.Tool {
	case "retry":
		return fmt.Sprintf("retry #%d: a new run", a.IssueIID)
	case "reReview":
		return fmt.Sprintf("reReview #%d: its reviewers run again on the pushed head", a.IssueIID)
	case "instruct":
		if a.Text != "" {
			return fmt.Sprintf("instruct #%d with the words of %s: %s", a.IssueIID, a.Owner, a.Text)
		}
		s := fmt.Sprintf("instruct #%d: %s", a.IssueIID, a.Kind)
		if a.Note != "" {
			s += ", with the pilot's hint: " + a.Note
		}
		return s
	case "rebase":
		return fmt.Sprintf("rebase #%d: GitLab rebases its MR onto the default branch; the review holds if the change is unchanged", a.IssueIID)
	case "mergeBase":
		return fmt.Sprintf("mergeBase #%d: the agent merges the default branch into its MR", a.IssueIID)
	case "retryJobs":
		return fmt.Sprintf("retryJobs #%d: the failed jobs of its MR's red head pipeline run again", a.IssueIID)
	case "restartRun":
		return fmt.Sprintf("restartRun #%d: its stalled run starts again, counted as an interruption", a.IssueIID)
	case "skip":
		return fmt.Sprintf("skip #%d: autopilot leaves it out", a.IssueIID)
	case "unskip":
		return fmt.Sprintf("unskip #%d: it goes back to pending, and autopilot picks it once it can start", a.IssueIID)
	case "startAnyway":
		return fmt.Sprintf("startAnyway #%d: it may start although an issue it depends on was skipped", a.IssueIID)
	case "markDone":
		s := fmt.Sprintf("markDone #%d: closed as done, not merged by autopilot; the issues that wait for it can start", a.IssueIID)
		if a.Note != "" {
			s += ". The reason: " + a.Note
		}
		return s
	case "pause", "resume":
		return a.Tool + " autopilot"
	case "revisit":
		return fmt.Sprintf("revisit %s, asking for: %s", a.Decision, a.Note)
	case "openIssue":
		s := fmt.Sprintf("openIssue %q, not handed to the agent", a.Title)
		for _, iid := range a.Blocks {
			s += fmt.Sprintf("; #%d starts only once it is closed", iid)
		}
		return s
	case "editIssue":
		return fmt.Sprintf("editIssue #%d: a new description replaces its text", a.IssueIID)
	case "waitFor":
		return fmt.Sprintf("waitFor #%d: it starts only once #%d is closed", a.IssueIID, a.On)
	case "fixFlaky":
		return fmt.Sprintf("fixFlaky #%d: the flaky issue goes to the agent in this milestone", a.IssueIID)
	case "retryPipeline":
		return fmt.Sprintf("retryPipeline %d: its failed jobs run again", a.PipelineID)
	case "setRule":
		return fmt.Sprintf("setRule (%s): %s", a.Kind, a.Note)
	case "forgetRule":
		return "forgetRule " + a.Rule
	case "setTier":
		return fmt.Sprintf("setTier #%d → %s", a.IssueIID, a.Profile)
	case "editSpec":
		return "editSpec: a new spec replaces the milestone description, its command lines kept"
	}
	return a.Tool
}

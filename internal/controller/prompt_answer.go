package controller

import (
	"context"
	"fmt"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// answerPrompt handles an owner's answer (cmd) to a prompt of the
// milestone on its spec task st, given by who via the Desk or GitLab, and
// returns the reply and whether it answered (false: refused). The caller
// checked that who is an owner. The answer is recorded on st before the
// chosen option's actions go to coord.Status.Pilot.Accepted, which
// runAccepted runs at the end of the poll: a crash in between loses the
// run of the option, never runs it twice, and a second answer is refused.
// Free text, of Desk chat message msg, goes to the pilot (queueRefine);
// its reply is "", the message is answered once the pilot has. On a
// revisit prompt it becomes the option to revisit the decision with it,
// without the pilot.
// Via AnsweredViaTimeout the operator takes the option because no owner
// answered (takePromptAnswers): who is "", the case has it as the operator's,
// and its actions are the pilot's own, each counted as a try.
func (r *AgentProjectReconciler) answerPrompt(ctx context.Context, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec,
	st, coord *aiv1.AgentTask, who string, msg int64, cmd chatcmd.Command, via string) (reply string, answered bool, err error) {
	i := slices.IndexFunc(st.Status.Prompts, func(p aiv1.Prompt) bool { return p.ID == cmd.Prompt })
	if i < 0 {
		return fmt.Sprintf("There is no prompt %s.", cmd.Prompt), false, nil
	}
	p := st.Status.Prompts[i]
	if refused := answerRefused(p, cmd); refused != "" {
		return refused, false, nil
	}
	if p.Source.Kind == aiv1.PromptNeedsInput {
		// The agent's questions are answered on its task (answerQuestion).
		return fmt.Sprintf("%s is a question of the agent; answer it on its task.", p.ID), false, nil
	}
	did := store.CaseAction{Key: promptKey(st, p, msg), Actor: who, Hint: cmd.Text}
	// An answer that runs nothing leaves the pilot's tries as they are: else it
	// would look again at once at what the owner is deciding about.
	said := func() {
		did.By, did.Action = store.CaseByOwner, "answer"
		r.acted(st, p.Source.IssueIID, did)
	}
	if cmd.Text != "" && p.Source.Kind == aiv1.PromptRevisit {
		reply, added, err := r.addFromAnswer(ctx, st, p.ID, revisitFromAnswer(p.Source.Key, cmd.Text), "the option from your answer")
		if added {
			said()
		}
		return reply, err == nil, err
	}
	if cmd.Text != "" {
		// Before the pilot has it: the refinement goes once it is used, also
		// when it brought no option.
		if err := r.patchPrompts(ctx, st, func(list []aiv1.Prompt) []aiv1.Prompt {
			for j := range list {
				if list[j].ID == p.ID {
					list[j].AnsweredInWords = true
				}
			}
			return list
		}); err != nil {
			return "", false, err
		}
		reply, queued, err := r.queueRefine(ctx, coord, p, who, msg, cmd.Text)
		if queued {
			said()
			r.noteOwnerAnswered(ctx, st, p)
		}
		return reply, queued, err
	}
	o := p.Option(cmd.Option)
	if slices.ContainsFunc(o.Actions, func(a aiv1.PilotAction) bool { return a.Tool == removedAddRepo }) {
		// Posted before the answer was removed: the prompt stays open.
		return fmt.Sprintf("%s %s is gone: a companion needs no repo line any more. Choose another answer.", p.ID, o.ID), false, nil
	}
	var tasks map[int64]*aiv1.AgentTask
	if len(o.Actions) > 0 || p.Source.Kind == aiv1.PromptProposal {
		if tasks, err = r.pilotTasks(ctx, project, st); err != nil {
			return "", false, err
		}
	}
	// A proposal no longer applies once its time or the milestone's state
	// moved on; the lifetime sync closes it next poll.
	if p.Source.Kind == aiv1.PromptProposal {
		if p.PostedAt == nil || r.now().Sub(p.PostedAt.Time) >= proposalTTL {
			return fmt.Sprintf("%s no longer applies (%s).", p.ID, aiv1.PromptExpired), false, nil
		}
		if p.PilotState != "" && proposalState(st, tasks, p) != p.PilotState {
			return fmt.Sprintf("%s no longer applies (%s).", p.ID, aiv1.PromptSuperseded), false, nil
		}
	}
	now := metav1.NewTime(r.now())
	answer, closedBy := aiv1.PromptAnswer{OptionID: o.ID, By: who, At: now, Via: via}, aiv1.ResolvedByOwner
	taken := via == aiv1.AnsweredViaTimeout
	if taken {
		answer.After, closedBy = &metav1.Duration{Duration: spec.Pilot.AnswerAfterOf()}, aiv1.ResolvedByOperator
	}
	// On the server's copy: it may have been answered or closed meanwhile.
	refused := ""
	if err := r.patchPrompts(ctx, st, func(list []aiv1.Prompt) []aiv1.Prompt {
		refused = fmt.Sprintf("%s is gone from the milestone's prompts.", p.ID)
		for j := range list {
			if q := &list[j]; q.ID == p.ID {
				if refused = answerRefused(*q, cmd); refused == "" {
					q.State, q.Answer, q.ClosedAt = aiv1.PromptAnswered, &answer, &now
					q.ClosedReason, q.ClosedBy = aiv1.ClosedAnswered, closedBy
				}
			}
		}
		return list
	}); err != nil {
		return "", false, err
	}
	if refused != "" {
		return refused, false, nil
	}
	log.FromContext(ctx).Info("prompt answered", "task", st.Name, "prompt", p.ID, "option", o.ID, "by", who, "via", via)
	label := textutil.Truncate(o.Label, aiv1.MaxPromptOptionLabel)
	if len(o.Actions) == 0 {
		said()
		if !o.DoesNothing() {
			// A fix by hand: an owner's action on the problem, not "do nothing".
			return fmt.Sprintf("%s answered: %s. Nothing runs: you do it by hand. It stays under *Needs you* in the Desk as a to-do until you choose *Done, check again* there, or the problem ends.", p.ID, label), true, nil
		}
		return fmt.Sprintf("%s answered: %s.", p.ID, label), true, nil
	}
	did.Action = optionAction(o)
	if taken {
		did.By = store.CaseByOperator
		r.acted(st, p.Source.IssueIID, did)
	} else {
		did.By = store.CaseByOwner
		r.acted(st, p.Source.IssueIID, did)
		r.noteOwnerAnswered(ctx, st, p)
		r.ownerRestartsTries(ctx, st, coord, p.Source.IssueIID, did.Action)
	}
	if !taken && p.Source.Kind == aiv1.PromptMainHealth && p.Source.IssueIID != 0 {
		// What the pilot tried on the branch may count against the milestone.
		r.ownerRestartsTries(ctx, st, coord, 0, did.Action)
	}
	accepted := aiv1.PilotProposal{Prompt: p.ID, Summary: label, Actions: slices.Clone(o.Actions), AcceptedBy: who, Source: p.Source.Key,
		State: aiv1.PilotState(st, tasks, o.Actions), Trigger: p.Source.IssueIID}
	// Tried again on a fresh copy: the answer is recorded, and appending to
	// Accepted cannot run anything twice.
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		err := r.patchProposals(ctx, coord, func(ps *aiv1.PilotStatus) {
			if taken {
				accepted.Problems, ps.Tries, _ = ownTries(spec, st, tasks, ps.Tries, accepted, now.Time)
			}
			ps.Accepted = append(ps.Accepted, accepted)
		})
		if apierrors.IsConflict(err) {
			if err := r.Get(ctx, client.ObjectKeyFromObject(coord), coord); err != nil {
				return err
			}
		}
		return err
	}); err != nil {
		return "", false, err
	}
	return fmt.Sprintf("%s answered: %s. The outcome follows on the prompt.", p.ID, label), true, nil
}

// optionAction names the choice of o, which has actions, on a case: their
// tools, each once.
func optionAction(o *aiv1.PromptOption) string {
	var tools []string
	for _, a := range o.Actions {
		if !slices.Contains(tools, a.Tool) {
			tools = append(tools, a.Tool)
		}
	}
	return strings.Join(tools, ", ")
}

// queueRefine hands an owner's free text on the open action prompt p, of
// Desk chat message msg, to the pilot with a run request: the pilot makes
// one option of it or asks one follow-up question, and consumeRefined
// answers msg once it has. The prompt stays open, nothing runs before the
// owner confirms that option, and at most aiv1.MaxRefines wait.
func (r *AgentProjectReconciler) queueRefine(ctx context.Context, coord *aiv1.AgentTask, p aiv1.Prompt, who string, msg int64,
	text string) (string, bool, error) {
	full := false
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		src := &coord.Spec.Source
		if full = len(src.PromptRefines) >= aiv1.MaxRefines; full {
			return nil
		}
		coord.Spec.RunRequest++
		src.PromptRefines = append(src.PromptRefines, aiv1.PromptRefine{Prompt: p.ID, Question: p.Question, Context: p.Context,
			Options: slices.Clone(p.Options), Text: text, By: who, Request: coord.Spec.RunRequest, MessageID: msg})
		err := r.Update(ctx, coord)
		if apierrors.IsConflict(err) {
			if err := r.Get(ctx, client.ObjectKeyFromObject(coord), coord); err != nil {
				return err
			}
		}
		return err
	}); err != nil {
		return "", false, err
	}
	if full {
		return "The pilot is still working on your earlier answers; answer again once it has answered them.", false, nil
	}
	log.FromContext(ctx).Info("free-text answer handed to the pilot", "task", coord.Name, "prompt", p.ID, "by", who,
		"request", coord.Spec.RunRequest)
	return "", true, nil
}

// promptOutcome records the outcome lines of the actions of the option
// chosen on prompt id of st in its answer, for the GitLab mirror and the
// Desk. A prompt that left the status meanwhile keeps none.
func (r *AgentProjectReconciler) promptOutcome(ctx context.Context, st *aiv1.AgentTask, id string, lines []string) error {
	outcome := textutil.Truncate(strings.Join(lines, "\n"), aiv1.MaxPromptText)
	return r.patchPrompts(ctx, st, func(list []aiv1.Prompt) []aiv1.Prompt {
		for i := range list {
			if q := &list[i]; q.ID == id && q.Answer != nil {
				q.Answer.Outcome = outcome
			}
		}
		return list
	})
}

// answerRefused is why cmd cannot answer p, "" when it can.
func answerRefused(p aiv1.Prompt, cmd chatcmd.Command) string {
	switch {
	case p.State == aiv1.PromptAnswered:
		return fmt.Sprintf("%s was answered already by %s: %s.", p.ID, answerBy(p), answerLabel(p))
	case p.State.Closed():
		return fmt.Sprintf("%s no longer applies (%s).", p.ID, p.State)
	case cmd.Text != "" && !p.AllowFreeText:
		return fmt.Sprintf("%s takes no free text; pick an option.", p.ID)
	case cmd.Text != "" && p.Source.Kind == aiv1.PromptRevisit && marker.DecisionIssue(p.Source.Key) == 0:
		return fmt.Sprintf("%s names no decision to revisit; pick an option.", p.ID)
	case cmd.Text != "":
	case p.Option(cmd.Option) == nil:
		return fmt.Sprintf("%s has no option %s.", p.ID, cmd.Option)
	}
	return ""
}

// answerBy names who answered p.
func answerBy(p aiv1.Prompt) string {
	switch a := p.Answer; {
	case a != nil && a.Via == aiv1.AnsweredViaTimeout:
		return "the operator"
	case a == nil || a.By == "":
		return "an owner"
	}
	return "@" + p.Answer.By
}

// answerLabel is the chosen option's label, or the start of the owner's
// words.
func answerLabel(p aiv1.Prompt) string {
	a := p.Answer
	switch {
	case a == nil:
		return "unknown"
	case p.Option(a.OptionID) != nil:
		return textutil.Truncate(p.Option(a.OptionID).Label, aiv1.MaxPromptOptionLabel)
	}
	return fmt.Sprintf("%q", textutil.Truncate(a.Text, 200))
}

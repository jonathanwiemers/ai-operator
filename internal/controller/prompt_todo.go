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
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
	"github.com/jonathanwiemers/ai-operator/internal/timefmt"
)

// An owner who chooses an option with steps does them by hand: the prompt is
// answered, and its option is their to-do (Prompt.ToDo) until they say that it
// is done (stepsDone), choose another answer (reopenPrompt), the problem ends
// (syncToDos) or a newer question about it comes (addPrompt).

// changeToDo applies change to the to-do id of st on the server's copy, where
// it may be over meanwhile, and returns the prompt as it was before, or why not.
func (r *AgentProjectReconciler) changeToDo(ctx context.Context, st *aiv1.AgentTask, id string, change func(*aiv1.Prompt)) (was aiv1.Prompt, refused string, err error) {
	err = r.patchPrompts(ctx, st, func(list []aiv1.Prompt) []aiv1.Prompt {
		refused = fmt.Sprintf("There is no prompt %s.", id)
		for i := range list {
			q := &list[i]
			if q.ID != id {
				continue
			}
			if refused = ""; q.ToDo() == nil {
				refused = fmt.Sprintf("%s has nothing left to do by hand.", id)
				continue
			}
			was = *q.DeepCopy()
			change(q)
		}
		return list
	})
	return was, refused, err
}

// stepsDone ends the to-do id of st as done by who: the pilot looks at the
// problem again on this poll, if it is still there.
func (r *AgentProjectReconciler) stepsDone(ctx context.Context, st, coord *aiv1.AgentTask, who, id string) (string, error) {
	now := metav1.NewTime(r.now())
	// The pilot first: if that fails, the command is applied again, and only
	// an open to-do wakes it.
	again := false
	if i := slices.IndexFunc(st.Status.Prompts, func(q aiv1.Prompt) bool { return q.ID == id && q.ToDo() != nil }); i >= 0 {
		var err error
		if again, err = r.lookAgain(ctx, st, coord, st.Status.Prompts[i]); err != nil {
			return "", err
		}
	}
	p, refused, err := r.changeToDo(ctx, st, id, func(q *aiv1.Prompt) {
		q.Answer.StepsDone = &aiv1.PromptStepsDone{By: who, At: now}
	})
	if err != nil || refused != "" {
		return refused, err
	}
	log.FromContext(ctx).Info("fix by hand done", "task", st.Name, "prompt", id, "by", who)
	iid := p.Source.IssueIID
	r.acted(st, iid, store.CaseAction{Key: promptKey(st, p, 0) + "/done", Actor: who, By: store.CaseByOwner, Action: "answer",
		Hint: "done by hand: " + textutil.Truncate(p.ToDo().Label, aiv1.MaxPromptOptionLabel)})
	r.noteOwnerAnswered(ctx, st, p)
	if !again {
		return fmt.Sprintf("%s: done by hand. No problem is open about it.", id), nil
	}
	return fmt.Sprintf("%s: done by hand. If the problem is still there, the pilot looks at it again now.", id), nil
}

// lookAgain makes the problems of st that p is about new to pilot coord. Its
// tries start again (restartTries); a problem without any gets an entry, as
// only its Seq gives the event another key (againKey). It reports whether
// there is a problem.
func (r *AgentProjectReconciler) lookAgain(ctx context.Context, st, coord *aiv1.AgentTask, p aiv1.Prompt) (bool, error) {
	var keys []string
	for _, e := range st.Status.Problems {
		if problem.About(e, p) {
			keys = append(keys, problemKey(e.IssueIID, e.Kind))
		}
	}
	missing := func(ps *aiv1.PilotStatus) []string {
		return slices.DeleteFunc(slices.Clone(keys), func(k string) bool { _, ok := ps.Tries[k]; return ok })
	}
	// On a fresh copy of the pilot if the poll's is old.
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		ps := coord.Status.Pilot
		if ps == nil {
			ps = &aiv1.PilotStatus{}
		}
		if len(missing(ps)) == 0 {
			return nil
		}
		err := r.patchProposals(ctx, coord, func(ps *aiv1.PilotStatus) {
			for _, k := range missing(ps) {
				if ps.Tries == nil {
					ps.Tries = map[string]aiv1.PilotTries{}
				}
				ps.Tries[k] = aiv1.PilotTries{}
			}
		})
		if apierrors.IsConflict(err) {
			if err := r.Get(ctx, client.ObjectKeyFromObject(coord), coord); err != nil {
				return err
			}
		}
		return err
	}); err != nil {
		return false, fmt.Errorf("waking the pilot after a fix by hand: %w", err)
	}
	if err := r.restartTries(ctx, st, coord, p.Source.IssueIID); err != nil {
		return false, fmt.Errorf("waking the pilot after a fix by hand: %w", err)
	}
	return len(keys) > 0, nil
}

// reopenPrompt opens the to-do id of st again as the question it was: who does
// not do it by hand and chooses another answer. The operator takes none.
func (r *AgentProjectReconciler) reopenPrompt(ctx context.Context, st *aiv1.AgentTask, who, id string) (string, error) {
	now := metav1.NewTime(r.now())
	_, refused, err := r.changeToDo(ctx, st, id, func(q *aiv1.Prompt) {
		q.State, q.Answer, q.ClosedAt, q.ClosedReason, q.ClosedBy = aiv1.PromptOpen, nil, nil, "", ""
		q.PostedAt, q.AnswerAt, q.AnswerLapsed, q.Reopened = &now, nil, false, q.Reopened+1
	})
	if err != nil || refused != "" {
		return refused, err
	}
	log.FromContext(ctx).Info("prompt opened again instead of a fix by hand", "task", st.Name, "prompt", id, "by", who)
	return fmt.Sprintf("%s is open again: choose another answer.", id), nil
}

// syncToDos ends the to-dos of st whose problem is over: resolved says that
// their question would be, or nothing is wrong with their issue any more.
func (r *AgentProjectReconciler) syncToDos(ctx context.Context, spec aiv1.AgentProjectSpec, st *aiv1.AgentTask, issues map[int64]gitlab.Issue, tasks map[int64]*aiv1.AgentTask,
	resolved func(aiv1.Prompt) (promptClose, bool)) error {
	over := func(p aiv1.Prompt) bool {
		if p.ToDo() == nil {
			return false
		}
		if c, ok := resolved(p); ok && c.Reason != aiv1.ClosedExpired && c.Reason != aiv1.ClosedStateChanged {
			return true
		}
		return untroubled(spec, st, issues, tasks, p)
	}
	if !slices.ContainsFunc(st.Status.Prompts, over) {
		return nil
	}
	now := metav1.NewTime(r.now())
	return r.patchPrompts(ctx, st, func(list []aiv1.Prompt) []aiv1.Prompt {
		for i := range list {
			if over(list[i]) {
				list[i].Answer.StepsDone = &aiv1.PromptStepsDone{At: now}
				log.FromContext(ctx).Info("fix by hand not needed any more", "task", st.Name, "prompt", list[i].ID)
			}
		}
		return list
	})
}

// untroubled reports whether nothing is wrong any more with the issue that
// assessment p of st is about. False when it is about no issue, or about
// something that is no trouble (eventKind).
func untroubled(spec aiv1.AgentProjectSpec, st *aiv1.AgentTask, issues map[int64]gitlab.Issue, tasks map[int64]*aiv1.AgentTask, p aiv1.Prompt) bool {
	iid, key, ap := p.Source.IssueIID, eventBase(p.Source.Key), st.Status.Autopilot
	if p.Source.Kind != aiv1.PromptAssessment || iid == 0 || ap == nil || ap.Phase == aiv1.AutopilotOff ||
		strings.HasPrefix(key, rereviewPrefix) || strings.HasPrefix(key, budgetAlertPrefix) {
		return false
	}
	is, t := issues[iid], tasks[iid]
	if is.HasLabel(spec.Workflow.NeedsInputLabel) || t != nil && t.Status.Run.NeedsInputCause != "" {
		return false
	}
	return !(problemRecord{st: st, tasks: tasks}).troubled(iid)
}

// withStepsDone is text, the event of problem e of st, after what an owner did
// about it by hand since; text alone if the newest question about e asked for
// nothing of the kind.
func withStepsDone(st *aiv1.AgentTask, e aiv1.ProblemStatus, text string) string {
	for _, q := range slices.Backward(st.Status.Prompts) {
		if !problem.About(e, q) {
			continue
		}
		o := q.Option(optionOf(q.Answer))
		if o == nil || o.Steps == "" || q.Answer.StepsDone == nil || q.Answer.StepsDone.By == "" {
			break
		}
		done := fmt.Sprintf("An owner says that they did this by hand on %s (%s): %s\n\nCheck first whether the problem is gone. What follows may be from before.",
			timefmt.UTCMinute(q.Answer.StepsDone.At.Time), q.ID, textutil.Truncate(o.Label+"\n\n"+o.Steps, aiv1.MaxPromptOptionSteps))
		return textutil.Truncate(done+"\n\n"+text, maxPilotMessage-len("…"))
	}
	return text
}

// optionOf is the option a chose, "" without one.
func optionOf(a *aiv1.PromptAnswer) string {
	if a == nil {
		return ""
	}
	return a.OptionID
}

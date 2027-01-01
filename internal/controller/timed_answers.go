package controller

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// A prompt with a recommended option does not wait forever: once no owner
// answered it for spec.pilot.answerAfter, the operator takes that option,
// within the limits of waitsForOwner. The prompt says so first (answerAt), and
// every poll checks the limits again, also right before it answers. The time
// counts once: an answer that could not be taken then has lapsed
// (answerLapsed) and is an owner's, whatever happens later.

// takeGrace is how long after its time an answer is still taken when nothing
// refused it: GitLab could not be read, or an owner's comment may be unread.
const takeGrace = 15 * time.Minute

// waitsForOwner is why only an owner answers open prompt p of holder, "" when
// the operator may take its recommended option. coord is the pilot over holder
// (nil: none), tasks are the pilot's (nil for a question). Every question of a
// run waits while one of them has to. A prompt of the milestone or the loose
// issues queue waits unless the pilot could run the option on its own.
func waitsForOwner(spec aiv1.AgentProjectSpec, holder, coord *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, p aiv1.Prompt) string {
	if spec.Pilot.AnswerAfterOf() == 0 {
		return "pilot.answerAfter is 0"
	}
	if p.AnswerLapsed {
		return "its announced answer was not taken"
	}
	if p.Reopened > 0 {
		return "an owner opened it again"
	}
	switch p.Source.Kind {
	case aiv1.PromptNeedsInput:
		return questionWaits(spec, holder, coord, p)
	case aiv1.PromptAssessment, aiv1.PromptMainHealth, aiv1.PromptProposal:
	default:
		return "prompts of its kind are an owner's"
	}
	o := p.Recommended()
	iids := []int64{p.Source.IssueIID}
	if o != nil {
		for _, a := range o.Actions {
			iids = append(iids, a.IssueIID)
		}
	}
	switch {
	case coord == nil || spec.Pilot.AutonomyOf(coord) != aiv1.PilotManaged:
		return "no pilot manages"
	case p.TriesUsed:
		return "the pilot's tries are used up"
	case strings.HasPrefix(p.Source.Key, "chat/"):
		return "it came from a Desk chat"
	case explainSource(p.Source.Key):
		return "its problem is handed over to the owners"
	case o == nil || len(o.Actions) == 0:
		return "it recommends no action"
	case slices.ContainsFunc(iids, func(iid int64) bool { return takenOut(holder, iid) }):
		return "its issue is skipped or left the queue"
	case p.AnsweredInWords, slices.ContainsFunc(p.Options, func(o aiv1.PromptOption) bool { return o.FromAnswer }),
		slices.ContainsFunc(coord.Spec.Source.PromptRefines, func(rf aiv1.PromptRefine) bool { return rf.Prompt == p.ID }):
		return "an owner answers it in words"
	}
	for _, a := range o.Actions {
		if !slices.Contains(countedTools, a.Tool) || ownersAnswer(a) || a.Owner != "" || a.Text != "" {
			return actionName(a) + " is an owner's to choose"
		}
	}
	_, _, why := ownTries(spec, holder, tasks, pilotTries(coord), aiv1.PilotProposal{Source: p.Source.Key, Trigger: p.Source.IssueIID, Actions: o.Actions}, time.Time{})
	return why
}

// takenOut reports whether issue iid was skipped or left the queue of holder.
func takenOut(holder *aiv1.AgentTask, iid int64) bool {
	ap := holder.Status.Autopilot
	if ap == nil || iid == 0 {
		return false
	}
	out := func(it aiv1.AutopilotItem) bool {
		return it.IID == iid && (it.State == aiv1.AutopilotItemSkipped || it.State == aiv1.AutopilotItemLeft)
	}
	return slices.ContainsFunc(ap.Items, out) || ap.MainRedFix != nil && out(*ap.MainRedFix)
}

// ownTries counts the actions of p as the pilot's own tries at now: the problem
// of each, the tries with them (a copy), and why one may not run, "" when all
// may.
func ownTries(spec aiv1.AgentProjectSpec, st *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, tries map[string]aiv1.PilotTries,
	p aiv1.PilotProposal, now time.Time) (problems []string, next map[string]aiv1.PilotTries, why string) {
	next = map[string]aiv1.PilotTries{}
	maps.Copy(next, tries)
	for _, a := range p.Actions {
		key, refused := ownTry(spec, st, tasks, next, p, a)
		if refused != "" && why == "" {
			why = actionName(a) + ": " + refused
		}
		next[key] = addTry(next[key], a, now)
		problems = append(problems, key)
	}
	return problems, next, why
}

// questionWaits is waitsForOwner for question p of task's agent.
func questionWaits(spec aiv1.AgentProjectSpec, task, coord *aiv1.AgentTask, p aiv1.Prompt) string {
	switch {
	case spec.Pilot.Autonomy == aiv1.PilotPropose:
		return "pilot.autonomy is propose"
	case pilotStopped(coord):
		return "an owner stopped the pilot"
	case p.Source.RunRequest != task.Spec.RunRequest:
		return "a newer run is requested"
	case slices.ContainsFunc(openQuestions(task), func(q aiv1.Prompt) bool { return q.Recommended() == nil }):
		return "a question of its run recommends no option"
	}
	return ""
}

// pilotStopped reports whether an owner's "/pilot stop" holds on coord.
func pilotStopped(coord *aiv1.AgentTask) bool {
	if coord == nil || coord.Status.Pilot == nil {
		return false
	}
	o := coord.Status.Pilot.AutonomyOverride
	return o != nil && o.Autonomy != aiv1.PilotManaged
}

// openQuestions are the questions of task's agent without an answer, also
// without one that is not shown yet.
func openQuestions(task *aiv1.AgentTask) []aiv1.Prompt {
	return slices.DeleteFunc(slices.Clone(task.Status.Prompts), func(p aiv1.Prompt) bool {
		return p.Source.Kind != aiv1.PromptNeedsInput || p.State.Closed() || delivery(task.Spec.Source.PromptAnswers, p.ID) != nil
	})
}

// announceAnswers keeps answerAt of holder's open prompts: after their post by
// after, and never sooner than after from now when that is over already (a
// prompt from before the upgrade, or a "/pilot go"). A time once announced
// only moves later. The questions of a run share the time of the newest.
// waits is why a prompt waits for an owner, which clears it; the time of a
// lapsed answer stays.
func (r *AgentProjectReconciler) announceAnswers(ctx context.Context, holder *aiv1.AgentTask, after time.Duration, waits func(aiv1.Prompt) string) error {
	now := r.now()
	var asked time.Time
	for _, q := range openQuestions(holder) {
		if q.PostedAt != nil && q.PostedAt.After(asked) {
			asked = q.PostedAt.Time
		}
	}
	next := func(p aiv1.Prompt) *metav1.Time {
		if p.AnswerLapsed {
			return p.AnswerAt
		}
		if waits(p) != "" || p.PostedAt == nil {
			return nil
		}
		at := p.PostedAt.Add(after)
		if p.Source.Kind == aiv1.PromptNeedsInput {
			at = asked.Add(after)
		}
		switch {
		case p.AnswerAt != nil && !at.After(p.AnswerAt.Time):
			at = p.AnswerAt.Time
		case !at.After(now):
			at = now.Add(after)
		}
		if p.Source.Kind == aiv1.PromptProposal && !at.Before(p.PostedAt.Add(proposalTTL)) {
			return nil // it expires first
		}
		return &metav1.Time{Time: at}
	}
	due := func(p aiv1.Prompt) bool { return !p.State.Closed() && !next(p).Equal(p.AnswerAt) }
	if !slices.ContainsFunc(holder.Status.Prompts, due) {
		return nil
	}
	return r.patchPrompts(ctx, holder, func(list []aiv1.Prompt) []aiv1.Prompt {
		for i := range list {
			if q := &list[i]; due(*q) {
				q.AnswerAt = next(*q)
				log.FromContext(ctx).Info("prompt: when the recommended answer is taken", "task", holder.Name, "prompt", q.ID, "at", q.AnswerAt, "waits", waits(*q))
			}
		}
		return list
	})
}

// unread reports whether an owner's comment or command may be unread in this
// poll: a step of it failed, or comments did not reach the pilot.
func (p *projectPoll) unread() bool {
	return len(p.errs) > 0 || p.gate.unread
}

// takeQuestions answers the agents' questions that are due, each issue's
// together, and requests their runs in the same update. It runs once the poll
// has read the owners' comments and commands, on the issue as on the tracking
// issue, so whatever an owner said before wins. While something may be unread,
// also as the queue's comments wait for its round note, the answers wait for the
// next poll.
func (p *projectPoll) takeQuestions(ctx context.Context) {
	if p.unread() {
		return
	}
	for _, iid := range slices.Sorted(maps.Keys(p.implTasks)) {
		is, ok := p.issues[iid]
		if !ok || !slices.ContainsFunc(openQuestions(p.implTasks[iid]), func(q aiv1.Prompt) bool {
			return q.AnswerAt != nil && !p.r.now().Before(q.AnswerAt.Time)
		}) {
			continue
		}
		if err := p.takeQuestionsOf(ctx, is, p.implTasks[iid]); err != nil {
			p.errs = append(p.errs, fmt.Errorf("answering the questions of issue #%d: %w", iid, err))
		}
	}
}

// takeQuestionsOf is takeQuestions for issue is with its task t.
func (p *projectPoll) takeQuestionsOf(ctx context.Context, is gitlab.Issue, t *aiv1.AgentTask) error {
	r := p.r
	if p.notWorkedOn(is) != "" {
		return nil
	}
	var st *aiv1.AgentTask // whose case it is; a milestone's needs none
	if qt, it := p.queueItem(is.IID); is.Milestone == nil && it != nil {
		if roundNotePending(qt) {
			return nil
		}
		st = qt
	} else if is.Milestone == nil && is.IID == p.mainRed {
		st = p.lane
	}
	// The server's copies: the poll's may miss a stop, or an owner's answer
	// that came in since the issue was read.
	coord := p.pilotOver(is)
	if coord != nil {
		fresh := &aiv1.AgentTask{}
		if err := r.Get(ctx, client.ObjectKeyFromObject(coord), fresh); client.IgnoreNotFound(err) != nil {
			return err
		}
		coord = fresh
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(t), t); err != nil {
		return err
	}
	if slices.ContainsFunc(t.Spec.Source.ChatMessages, func(m aiv1.ChatMessage) bool {
		return m.Kind == "command" && m.ID > t.Spec.Source.LastChatCommandID
	}) {
		return nil
	}
	taken := r.takeAnswers(ctx, p.spec, t, coord)
	if len(taken) == 0 {
		return nil
	}
	err := r.requestRun(ctx, p.gl, p.spec, t, is.IID)
	if requested := (runRequestedError{}); err != nil && !errors.As(err, &requested) {
		return err // nothing is saved: the next poll takes them
	}
	for _, a := range taken {
		if st == nil {
			a.Project = store.ProjectKey{Namespace: t.Namespace, Name: t.Spec.ProjectRef}
			if is.Milestone != nil {
				a.MilestoneIID = is.Milestone.IID
			}
		}
		r.acted(st, is.IID, a)
	}
	return errors.Join(err, r.showAnswers(ctx, t))
}

// takeAnswers takes the recommended options of the open questions of task's
// agent, all of them once each one's announced time is over, in memory as
// answerQuestion does. It returns what that did for the issue's case, by the
// operator; none: nothing was taken, and no run is due.
func (r *AgentProjectReconciler) takeAnswers(ctx context.Context, spec aiv1.AgentProjectSpec, task, coord *aiv1.AgentTask) []store.CaseAction {
	open := openQuestions(task)
	if len(open) == 0 || slices.ContainsFunc(open, func(p aiv1.Prompt) bool {
		return p.AnswerAt == nil || r.now().Before(p.AnswerAt.Time) || waitsForOwner(spec, task, coord, nil, p) != ""
	}) {
		return nil
	}
	var acted []store.CaseAction
	for _, p := range open {
		_, _, did := answerQuestion(task, "", 0, chatcmd.Command{Prompt: p.ID, Option: p.Recommended().ID})
		if did == nil {
			continue
		}
		d := delivery(task.Spec.Source.PromptAnswers, p.ID)
		d.Via, d.After = aiv1.AnsweredViaTimeout, &metav1.Duration{Duration: spec.Pilot.AnswerAfterOf()}
		did.By = store.CaseByOperator
		acted = append(acted, *did)
		log.FromContext(ctx).Info("no owner answered: the recommended answer is taken", "task", task.Name, "prompt", p.ID, "option", d.OptionID)
	}
	return acted
}

// takePromptAnswers announces and takes the recommended options of the open
// prompts of st, a milestone's spec task or the Queue task, before runAccepted
// runs their actions. An option with an action that no longer applies is not
// taken: it lapses, which hands its problem over (handOver). One that GitLab
// could not be asked about is tried again on the next poll. coord is the pilot
// of st; nil: there is none, and every prompt waits for an owner.
// While unread, an owner may have answered or stopped the pilot already: it
// announces only.
func (r *AgentProjectReconciler) takePromptAnswers(ctx context.Context, gl gitlab.API, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec,
	st, coord *aiv1.AgentTask, unread bool) error {
	if !slices.ContainsFunc(st.Status.Prompts, func(p aiv1.Prompt) bool { return !p.State.Closed() }) {
		return nil
	}
	var tasks map[int64]*aiv1.AgentTask
	if coord != nil {
		var err error
		if tasks, err = r.pilotTasks(ctx, project, st); err != nil {
			return err
		}
	}
	after := spec.Pilot.AnswerAfterOf()
	waits := func(p aiv1.Prompt) string { return waitsForOwner(spec, st, coord, tasks, p) }
	if err := r.announceAnswers(ctx, st, after, waits); err != nil {
		return err
	}
	if unread {
		return nil
	}
	for _, p := range slices.Clone(st.Status.Prompts) {
		// Asked again for each: an answer before it may have used up the tries.
		if p.State.Closed() || p.AnswerAt == nil || r.now().Before(p.AnswerAt.Time) || waits(p) != "" {
			continue
		}
		logger := log.FromContext(ctx).WithValues("task", st.Name, "prompt", p.ID)
		o := p.Recommended()
		var opened []string
		if ps := coord.Status.Pilot; ps != nil {
			opened = slices.Clone(ps.OpenedIssues)
		}
		errs := r.checkAccepted(ctx, gl, project, spec, st, coord, tasks, &opened, o.Actions, "")
		if err := errors.Join(errs...); err != nil {
			if !slices.ContainsFunc(errs, func(err error) bool { return err != nil && !readFailed(err) }) {
				logger.Info("the recommended answer is not taken yet: GitLab could not be read", "option", o.ID, "error", err.Error())
				continue
			}
			logger.Info("the recommended answer is not taken: an action no longer applies", "option", o.ID, "error", err.Error())
			if err := r.lapseAnswers(ctx, st, func(q aiv1.Prompt) bool { return q.ID == p.ID }); err != nil {
				return err
			}
			continue
		}
		reply, answered, err := r.answerPrompt(ctx, project, spec, st, coord, "", 0, chatcmd.Command{Prompt: p.ID, Option: o.ID}, aiv1.AnsweredViaTimeout)
		if err != nil {
			return err
		}
		logger.Info("no owner answered in time", "option", o.ID, "taken", answered, "reply", reply)
	}
	return nil
}

// lapseAnswers marks the answers of the open prompts of holder that which
// picks as lapsed. It writes only a change.
func (r *AgentProjectReconciler) lapseAnswers(ctx context.Context, holder *aiv1.AgentTask, which func(aiv1.Prompt) bool) error {
	lapses := func(q aiv1.Prompt) bool {
		return !q.State.Closed() && q.AnswerAt != nil && !q.AnswerLapsed && which(q)
	}
	if !slices.ContainsFunc(holder.Status.Prompts, lapses) {
		return nil
	}
	return r.patchPrompts(ctx, holder, func(list []aiv1.Prompt) []aiv1.Prompt {
		for i := range list {
			if q := &list[i]; lapses(*q) {
				q.AnswerLapsed = true
				log.FromContext(ctx).Info("prompt: the recommended answer lapsed, an owner answers", "task", holder.Name, "prompt", q.ID, "at", q.AnswerAt)
			}
		}
		return list
	})
}

// lapseOverdue lapses the answers of holder that no poll took for takeGrace. It
// runs after the steps that take them, also the first poll after a downtime.
func (r *AgentProjectReconciler) lapseOverdue(ctx context.Context, holder *aiv1.AgentTask) error {
	now := r.now()
	return r.lapseAnswers(ctx, holder, func(q aiv1.Prompt) bool {
		return now.Sub(q.AnswerAt.Time) >= takeGrace && delivery(holder.Spec.Source.PromptAnswers, q.ID) == nil
	})
}

// readFailed reports whether err says that GitLab could not be read, not what
// it says: any failed call except for something that does not exist.
func readFailed(err error) bool {
	var status *gitlab.Error
	if errors.As(err, &status) {
		return !gitlab.IsNotFound(status)
	}
	var paced *gitlab.PacedError
	var network net.Error // also a deadline
	return errors.As(err, &paced) || errors.As(err, &network) || errors.Is(err, context.Canceled)
}

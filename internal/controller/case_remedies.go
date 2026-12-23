package controller

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// pilotDid records action j of proposal p, which ran, on the case of the issue
// it counts against: the pilot's own with its note as the hint, else that of
// the owner who accepted p. The answer to a prompt, an owner's or the
// operator's, is recorded already (answerPrompt). coord is the pilot of st.
func (r *AgentProjectReconciler) pilotDid(ctx context.Context, st, coord *aiv1.AgentTask, p aiv1.PilotProposal, j int) {
	if p.Prompt != "" {
		return
	}
	a := p.Actions[j]
	source := ownerMessageID(p)
	if p.Source == "" && p.ID == 0 {
		source = fmt.Sprintf("acted/%d", r.now().UnixNano()) // it runs once, so nothing repeats the key
	}
	did := store.CaseAction{Key: fmt.Sprintf("pilot/%s/%s/%s/%d", coord.Namespace, coord.Name, source, j), Action: a.Tool}
	iid := triedIssue(a, p.Trigger)
	if p.AcceptedBy == "" {
		did.By, did.Hint = store.CaseByPilot, a.Note
		r.acted(st, iid, did)
		return
	}
	did.Actor, did.Hint = p.AcceptedBy, cmp.Or(a.Text, problemWords(coord, p))
	r.ownerActed(ctx, st, coord, iid, did)
}

// problemWords is what the owner wrote in the problem chat request p comes
// from, without its "problem: #N"; "" for any other proposal.
func problemWords(coord *aiv1.AgentTask, p aiv1.PilotProposal) string {
	msgs := coord.Spec.Source.ChatMessages
	i := slices.IndexFunc(msgs, func(m aiv1.ChatMessage) bool { return p.ChatMessageID != 0 && m.ID == p.ChatMessageID })
	if i < 0 {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(msgs[i].Text), fmt.Sprintf("problem: #%d", p.Trigger)))
}

// recordEnd records how the pause or hold over issue iid (0: the milestone)
// that began at since ended, when nobody's command ended it: the operator saw
// that its cause is gone, or a person merged or closed by hand, which counts as
// the owner's. A later run is the action that started it.
func (a *autopilot) recordEnd(ctx context.Context, iid int64, since *metav1.Time, res resumption) {
	if res.by != aiv1.ResolvedByOperator {
		return
	}
	var began int64
	if since != nil {
		began = since.Unix()
	}
	did := store.CaseAction{Key: a.operatorKey("ended", iid, fmt.Sprint(began)), Actor: res.actor}
	switch res.via {
	case aiv1.ResumedViaMergedByHand:
		did.Action = "mergeByHand"
	case aiv1.ResumedViaClosedByHand:
		did.Action = "closeByHand"
	default:
		did.Action, did.By = "resume", store.CaseByOperator
		a.r.acted(a.st, iid, did)
		return
	}
	a.r.ownerActed(ctx, a.st, a.pilotTask, iid, did)
}

// recordReReview records the review-only run the operator requested of task.
func (a *autopilot) recordReReview(iid int64, task *aiv1.AgentTask) {
	a.r.acted(a.st, iid, store.CaseAction{By: store.CaseByOperator, Action: "reReview",
		Key: a.operatorKey("rereview", iid, fmt.Sprint(task.Spec.RunRequest))})
}

// operatorKey names what the operator did about issue iid; of tells two of a
// kind apart and is the same when a poll whose save was lost repeats it.
func (a *autopilot) operatorKey(what string, iid int64, of string) string {
	return fmt.Sprintf("%s/%s/%s/%d/%s", what, a.st.Namespace, a.st.Name, iid, of)
}

// mergedBy is the username of who merged mr, "" when GitLab did not say.
func mergedBy(mr *gitlab.MergeRequest) string {
	if mr.MergeUser == nil {
		return ""
	}
	return mr.MergeUser.Username
}

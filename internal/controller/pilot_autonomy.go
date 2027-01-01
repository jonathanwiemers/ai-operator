package controller

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// A pilot that manages (pilot.autonomy) runs the counted tools of its
// runs' proposals without a "yes", at most pilot.maxTriesPerProblem per
// problem (pilot_tries.go), and audits each on the tracking issue; the rest it
// proposes, pinging the owners. An owner's "/pilot stop" makes it propose.

// countedTools run without a "yes" when the pilot manages; of the queue
// tools only rebase, mergeBase, retryJobs and, where refuseOwnResume allows
// it, resume; spec edits, rules and the answerTools never do. setTier does
// within the limits of refuseOwnTier (pilot_tier.go). All but the freeTools
// use up a try.
var countedTools = []string{"retry", "reReview", "instruct", "openIssue", "fixFlaky", "retryPipeline", "retryJobs", "rebase", "mergeBase", "restartRun", "resume"}

// manage takes the actions the pilot runs on its own out of its runs'
// proposals: valid, counted tools while their problem has tries left, and a
// step to a stronger tier (steps: the tiers it may take, by issue), but not in
// an owner's pause (refuseInOwnersPause); of a
// proposal with its own options, the recommended option when all of it may
// run, or nothing. One made on a state that is gone still runs while the
// trouble it is about is the same (sameTrouble, sameOverdue). It returns the proposals left
// to post (all of an explanation: explainSource), with why a try was refused in
// their context, those to run (accepted by nobody) and the new tries, nil when
// the pilot only proposes.
func manage(spec aiv1.AgentProjectSpec, st, coord *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, limit gitLabLimit, now time.Time, proposed []aiv1.PilotProposal,
	opened *[]string, steps map[int64][]string) (rest, own []aiv1.PilotProposal, tries map[string]aiv1.PilotTries) {
	if spec.Pilot.AutonomyOf(coord) != aiv1.PilotManaged {
		return proposed, nil, nil
	}
	tries = map[string]aiv1.PilotTries{}
	if ps := coord.Status.Pilot; ps != nil {
		maps.Copy(tries, ps.Tries)
	}
	for _, p := range proposed {
		if explainSource(p.Source) {
			rest = append(rest, p) // the owners are asked, also with tries left
			continue
		}
		actions := p.Actions
		if len(p.Options) > 0 {
			// The pilot's own options: it runs the recommended one when
			// all of it runs on its own, else the owners choose.
			actions = recommendedActions(p.Options)
		}
		if len(p.Options) > 0 && len(actions) == 0 ||
			aiv1.PilotState(st, tasks, actions) != p.State && !sameTrouble(st, tasks, tries, p, actions) && !sameOverdue(coord, tasks, p, actions) {
			// Made on a state that is gone: an owner's yes could not run
			// it either.
			rest = append(rest, p)
			continue
		}
		try, tried := maps.Clone(tries), slices.Clone(*opened)
		var mine, left []aiv1.PilotAction
		var problems, refused []string
		for _, a := range tierFirst(actions) {
			a.Owner, a.Text = "", "" // only an owner's words are free text
			if slices.ContainsFunc(mine, func(b aiv1.PilotAction) bool {
				return b.IssueIID == a.IssueIID && triedAction(b, time.Time{}) == triedAction(a, time.Time{})
			}) {
				continue // twice in one go is one try
			}
			if !slices.Contains(countedTools, a.Tool) && a.Tool != "setTier" || ownersAnswer(a) || validAction(a, st, tasks, tried) != nil || validRetry(a, tasks, limit) != nil {
				left = append(left, a)
				continue
			}
			key, why := ownTry(spec, st, tasks, try, p, a)
			if a.Tool == "setTier" && why == "" {
				why = refuseOwnTier(triesOn(try, key, p.Trigger), a, steps[a.IssueIID])
			}
			if why != "" {
				left, refused = append(left, a), append(refused, fmt.Sprintf("%s: %s", actionName(a), why))
				continue
			}
			try[key] = addTry(try[key], a, now)
			if a.Tool == "setTier" {
				try[key] = tryLeft(try[key], spec.Pilot.MaxTriesPerProblem)
			}
			problems = append(problems, key)
			if a.Tool == "openIssue" {
				tried = append(tried, titleKey(a.Title))
			}
			mine = append(mine, a)
		}
		if len(refused) > 0 {
			// First, so a cut never takes it.
			p.Context = strings.TrimSpace("_The pilot does not run this on its own: " + strings.Join(refused, "; ") + "._\n\n" + p.Context)
		}
		if len(p.Options) > 0 && len(left) > 0 {
			rest = append(rest, p)
			continue
		}
		tries, *opened = try, tried
		if len(mine) > 0 {
			q := p
			q.Actions, q.Problems, q.ID, q.AcceptedBy = mine, problems, 0, ""
			q.Kind, q.Question, q.Context, q.Options = "", "", "", nil
			own = append(own, q)
		}
		if len(left) > 0 {
			p.Actions, p.State = left, aiv1.PilotState(st, tasks, left)
			rest = append(rest, p)
		}
	}
	return rest, own, tries
}

// ownTry is the problem that action a of proposal p counts against, and why the
// pilot may not run a on its own for it, "" when it may.
func ownTry(spec aiv1.AgentProjectSpec, st *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, tries map[string]aiv1.PilotTries,
	p aiv1.PilotProposal, a aiv1.PilotAction) (key, why string) {
	key = problemOf(a, p, st, tasks)
	t := triesOn(tries, key, p.Trigger)
	if a.Tool == "resume" && a.IssueIID == 0 {
		t = tries[key] // a stuck pause and a failed release have nothing in common
	}
	if a.Tool == "restartRun" && overdueStall(tasks[a.IssueIID]) != nil {
		t = withoutRestarts(t) // may run again while there are tries
	}
	why = refuseTry(t, a, spec.Pilot.MaxTriesPerProblem)
	if a.Tool == "resume" && why == "" {
		if err := refuseOwnResume(st, st.Status.Autopilot, tasks, a.IssueIID); err != nil {
			why = err.Error()
		}
	}
	if why == "" {
		why = refuseInOwnersPause(st, st.Status.Autopilot, p, a)
	}
	return key, why
}

// sameTrouble reports whether p, made on a state that is gone, still fits: the
// trouble of its issue is the one its event was about, with the same hold,
// spec and head and no try since, no owner or budget paused the queue, and all
// of actions are about that issue. What changed is then another issue of the
// queue.
func sameTrouble(st *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, tries map[string]aiv1.PilotTries, p aiv1.PilotProposal, actions []aiv1.PilotAction) bool {
	iid := p.Trigger
	t := tasks[iid]
	if ap := st.Status.Autopilot; ap == nil || ap.Phase == aiv1.AutopilotPaused &&
		(ap.PauseKind == aiv1.PauseOwner || ap.PauseKind == aiv1.PauseBudget || ap.PauseKind != aiv1.PauseStuck && ap.PausedFor != iid) {
		return false
	}
	if iid == 0 || t == nil || p.IssueState == "" || p.IssueState != aiv1.PilotIssueState(st, iid) || t.RunPending() || !slices.Contains(problem.Open(st), iid) ||
		slices.ContainsFunc(actions, func(a aiv1.PilotAction) bool { return a.Tool != "openIssue" && a.IssueIID != iid }) {
		return false
	}
	seq := triesOn(tries, problemKey(iid, problem.Kind(st, t, iid)), 0).Seq
	return sourceKey(p.Source) == againKey(fmt.Sprintf("stuck/%d/%s", iid, t.Status.Run.PushedSHA), seq)
}

// recommendedActions are the actions of the recommended option.
func recommendedActions(options []aiv1.PromptOption) []aiv1.PilotAction {
	if i := slices.IndexFunc(options, func(o aiv1.PromptOption) bool { return o.Recommended }); i >= 0 {
		return options[i].Actions
	}
	return nil
}

// auditNote is the comment on the tracking issue for actions the pilot ran
// on its own: what, why and the tries left. Agent text is inert;
// it pings nobody.
func auditNote(spec aiv1.AgentProjectSpec, coord *aiv1.AgentTask, p aiv1.PilotProposal, lines []string) string {
	var b strings.Builder
	what := "acted on its own"
	if !slices.ContainsFunc(lines, func(l string) bool { return !strings.Contains(l, " (not run: ") }) {
		what = "ran none of its own actions"
	}
	fmt.Fprintf(&b, "🧭 **The pilot %s** (`pilot.autonomy: managed`): %s\n\n**Why:** %s\n\n%s\n\n",
		what, inertLine(p.Summary, 300), inertLine(p.Why, 1000), strings.Join(lines, "\n"))
	limit := spec.Pilot.MaxTriesPerProblem
	for i, key := range p.Problems {
		if slices.Contains(p.Problems[:i], key) {
			continue
		}
		issue, kind, _ := strings.Cut(key, "/")
		what := "#" + issue
		switch {
		case issue == "0" && coord.Spec.QueueTask != "":
			what = "the loose issues queue"
		case issue == "0":
			what = "the milestone"
		}
		fmt.Fprintf(&b, "Tries left for %s (`%s`): %d of %d.\n", what, kind, max(0, limit-triesOn(coord.Status.Pilot.Tries, key, p.Trigger).Count), limit)
	}
	fmt.Fprintf(&b, "\nAn owner's `%s stop` makes the pilot propose instead.", spec.Workflow.PilotPrefix)
	return b.String()
}

// switchAutonomy handles an owner's "/pilot stop" and "/pilot go" without
// a model call: the switch is kept in the Coordinate task's status.
func (r *AgentProjectReconciler) switchAutonomy(ctx context.Context, spec aiv1.AgentProjectSpec, coord *aiv1.AgentTask, by string, stop bool) (string, error) {
	o := &aiv1.PilotAutonomyOverride{Autonomy: aiv1.PilotManaged, By: by, At: metav1.NewTime(r.now())}
	if stop {
		o.Autonomy = aiv1.PilotPropose
	}
	if err := r.patchProposals(ctx, coord, func(ps *aiv1.PilotStatus) { ps.AutonomyOverride = o }); err != nil {
		return "", err
	}
	prefix := spec.Workflow.PilotPrefix
	switch {
	case stop:
		return fmt.Sprintf("Stopped by `@%s`: the pilot proposes every action on this milestone until an owner says `%s go`.", by, prefix), nil
	case spec.Pilot.AutonomyOf(coord) == aiv1.PilotManaged:
		return fmt.Sprintf("Managed again, by `@%s`: the pilot retries, re-reviews, instructs, rebases, opens issues, resumes what is stuck and once per issue moves it to a stronger tier, on its own and with at most %d tries per problem, "+
			"each with an audit comment here.", by, spec.Pilot.MaxTriesPerProblem), nil
	}
	return "The pilot still proposes every action: `pilot.autonomy` of the project (or, unset, a milestone without autopilot) says so, and `go` cannot raise it.", nil
}

// proposalHow says how the actions of an accepted proposal came to run,
// naming the prompt they were chosen on, if any.
func proposalHow(p aiv1.PilotProposal) string {
	switch {
	case p.AcceptedBy == "" && p.Prompt != "":
		return fmt.Sprintf("prompt %s, its recommended answer taken by the operator because no owner answered", p.Prompt)
	case p.AcceptedBy == "":
		return "on its own, audited on the tracking issue"
	case p.Prompt != "":
		return fmt.Sprintf("prompt %s, answered by `@%s`", p.Prompt, p.AcceptedBy)
	case p.ChatMessageID != 0:
		return fmt.Sprintf("asked for in the Desk chat by `@%s`", p.AcceptedBy)
	case strings.HasPrefix(p.Source, "tell/"):
		return fmt.Sprintf("told by `@%s` with `/pilot tell`", p.AcceptedBy)
	}
	return fmt.Sprintf("proposal P%d, accepted by `@%s`", p.ID, p.AcceptedBy)
}

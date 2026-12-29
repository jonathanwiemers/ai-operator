package controller

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// The pilot looks again after a try that did not help: the event keys of a
// problem end with "~<seq>", the number of the tries and of the owners'
// actions on its issue (PilotTries.Seq of every kind, triesOn), which only these move. Nothing else about an
// event that comes back makes it new, so a problem costs at most one
// assessment per try, plus one, until an owner acts.

// againKey is event key base for a problem whose seq is n.
func againKey(base string, n int64) string {
	if n <= 0 {
		return base
	}
	return fmt.Sprintf("%s~%d", base, n)
}

// eventBase is the key of the event a proposal or prompt has as its source
// ("event/<key>~<seq>@<request>"), without the number of tries. Whatever
// compares or parses an event key takes it from here.
func eventBase(source string) string {
	key, _, _ := strings.Cut(strings.TrimPrefix(source, "event/"), "@")
	key, _, _ = strings.Cut(key, "~")
	return key
}

// triesOn are the tries on the problem of key, with the Seq and Actions of all
// kinds of problem of its issue: a try that fails can turn one kind into
// another (red CI into a failed run), which is news, and what ran, also a
// step to a stronger tier, counts for each. Count and LastAt stay those of the kind. The default branch is one
// problem of its own: what ran for its issue (key's, else issue) and what counts
// against the milestone (retryPipeline, fixFlaky) are taken together.
func triesOn(tries map[string]aiv1.PilotTries, key string, issue int64) aiv1.PilotTries {
	t := tries[key]
	of, kind, _ := strings.Cut(key, "/")
	oldestFirst := func(a, b aiv1.PilotTriedAction) int { return a.At.Compare(b.At.Time) }
	for k, o := range tries { // once per issue, whatever its trouble was
		if i, _, _ := strings.Cut(k, "/"); i == of || kind == string(aiv1.PauseMainRed) && issue != 0 && i == strconv.FormatInt(issue, 10) {
			t.TierRaised = t.TierRaised || o.TierRaised
		}
	}
	if kind != string(aiv1.PauseMainRed) {
		for _, k := range slices.Sorted(maps.Keys(tries)) {
			if i, other, _ := strings.Cut(k, "/"); i == of && k != key && other != string(aiv1.PauseMainRed) {
				t.Seq, t.Actions = t.Seq+tries[k].Seq, slices.Concat(t.Actions, tries[k].Actions)
			}
		}
		slices.SortStableFunc(t.Actions, oldestFirst)
		return t
	}
	if of != "0" {
		issue = 0
	} else if issue == 0 {
		return t
	}
	o := tries[problemKey(issue, kind)]
	t.Count, t.Seq = t.Count+o.Count, t.Seq+o.Seq
	if o.LastAt != nil && (t.LastAt == nil || t.LastAt.Before(o.LastAt)) {
		t.LastAt = o.LastAt
	}
	t.Actions = slices.Concat(t.Actions, o.Actions)
	slices.SortStableFunc(t.Actions, oldestFirst)
	return t
}

// triesUsed reports whether no try of t is left.
func triesUsed(t aiv1.PilotTries, limit int32) bool { return t.Count > 0 && t.Count >= limit }

// tryOver reports whether what was last done about issue iid's problem of kind
// (t: its tries) has had its effect, so that a problem still there means it did
// not help. st is the milestone's spec task or the Queue task.
func tryOver(spec aiv1.AgentProjectSpec, st, task *aiv1.AgentTask, t aiv1.PilotTries, iid int64, kind string, now time.Time) bool {
	if problem.PilotCommandWaits(st) {
		return false
	}
	switch aiv1.PauseKind(kind) {
	case aiv1.PauseStalled:
		// The stalled run itself is in progress: its restart had its effect
		// once it stalled anew, or is still marked so (as restartFailed).
		if task == nil {
			break
		}
		if c := meta.FindStatusCondition(task.Status.Conditions, aiv1.ConditionStalled); c != nil && meta.IsStatusConditionTrue(task.Status.Conditions, c.Type) {
			return t.LastAt == nil || c.LastTransitionTime.After(t.LastAt.Time) || now.Sub(t.LastAt.Time) >= restartGrace
		}
	case aiv1.PauseMainRed:
		// The branch stays red until the fix is merged: a fix under way is
		// none that failed.
		if iid == 0 {
			break
		}
		if task == nil {
			return !handedOver(t, iid)
		}
		if problem.Kind(st, task, iid) == string(aiv1.PauseStuck) && heldItem(cmp.Or(st.Status.Autopilot, &aiv1.AutopilotStatus{}), iid) == nil {
			return false
		}
	}
	return tryEnded(spec, st, task, iid, now)
}

// handedOver reports whether a fixFlaky of t gave flaky issue iid to the agent.
func handedOver(t aiv1.PilotTries, iid int64) bool {
	return slices.ContainsFunc(t.Actions, func(a aiv1.PilotTriedAction) bool {
		return a.Tool == "fixFlaky" && a.Target == strconv.FormatInt(iid, 10)
	})
}

// mainRetryRuns reports whether the pipeline of a red default branch, which the
// pilot ran again, still runs: main health stays red meanwhile, and says
// nothing when it fails again. Not knowing counts as running, until the next
// poll.
func mainRetryRuns(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, mh *aiv1.MainHealthStatus, ps *aiv1.PilotStatus) bool {
	if mh == nil || mh.State != aiv1.MainHealthRed || ps == nil || mh.PipelineID == 0 {
		return false
	}
	id := strconv.FormatInt(mh.PipelineID, 10)
	if !slices.ContainsFunc(ps.Tries[problemKey(0, string(aiv1.PauseMainRed))].Actions, func(a aiv1.PilotTriedAction) bool {
		return a.Tool == "retryPipeline" && a.Target == id
	}) {
		return false
	}
	p, err := gl.GetPipeline(ctx, spec.GitLab.Project, mh.PipelineID)
	if err != nil {
		if !gitlab.IsNotFound(err) {
			log.FromContext(ctx).Info("could not read the pipeline the pilot ran again", "pipeline", mh.PipelineID, "error", err.Error())
		}
		return !gitlab.IsNotFound(err)
	}
	return !slices.Contains([]string{"success", "failed", "canceled", "skipped", "manual"}, p.Status)
}

// maxTriedText bounds the lines of triedLines together, in bytes.
const maxTriedText = 2 << 10

// triedLines are what the pilot tried on a problem, oldest first, one line
// each: the action, its hint (cut so that every try has room) and how it ended.
// The last one still runs unless over. A step to a stronger tier from before the
// tries started again comes first. Untrusted: the pilot wrote the hints.
func triedLines(t aiv1.PilotTries, over bool) []string {
	actions := t.Actions[max(0, len(t.Actions)-aiv1.MaxPilotTriedActions):]
	var out []string
	if t.TierRaised && !slices.ContainsFunc(actions, func(a aiv1.PilotTriedAction) bool { return a.Tool == "setTier" }) {
		out = append(out, "setTier, before this problem: done, and only an owner may do it again")
		actions = actions[max(0, len(actions)-aiv1.MaxPilotTriedActions+1):] // MaxItems of PilotEvent.Tried
	}
	for i, a := range actions {
		line, end := a.Tool, ": did not help"
		switch {
		case slices.Contains(freeTools, a.Tool):
			end = ": done"
		case i == len(actions)-1 && !over:
			end = ": still running"
		}
		if a.Kind != "" {
			line += " " + a.Kind
		}
		switch a.Tool {
		case "fixFlaky":
			line += " #" + a.Target
		case "retryPipeline":
			line += " " + a.Target
		case "setTier":
			line += " to " + a.Target
		}
		const quotes = " (hint: …)\n"
		if room := maxTriedText/len(actions) - len(line) - len(end) - len(quotes); a.Hint != "" && room > 0 {
			line += " (hint: " + textutil.Truncate(a.Hint, room) + ")"
		}
		out = append(out, line+end)
	}
	return out
}

// alreadyTried is the start of the context of a prompt about issue iid that
// proposal p becomes, once the pilot has no try left on its problem (used):
// each try with its hint and how it ended, inert.
func alreadyTried(spec aiv1.AgentProjectSpec, st *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, tries map[string]aiv1.PilotTries,
	p aiv1.PilotProposal, iid int64, now time.Time) (block string, used bool) {
	key := problemOf(aiv1.PilotAction{IssueIID: iid}, p, st, tasks)
	t := triesOn(tries, key, p.Trigger)
	if !triesUsed(t, spec.Pilot.MaxTriesPerProblem) {
		return "", false
	}
	_, kind, _ := strings.Cut(key, "/")
	var b strings.Builder
	b.WriteString("**Already tried** by the pilot, which has no tries left:\n")
	for _, line := range triedLines(t, tryOver(spec, st, tasks[iid], t, iid, kind, now)) {
		b.WriteString("\n- " + inertLine(line, maxTriedText))
	}
	return b.String() + "\n\n", true
}

package controller

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// What the pilot does about a run that is stalled on an overdue tool call
// (StallReasonOverdue). The other reasons keep the rules of every problem.

// secondLookAfter is how long an overdue stall lasts before the pilot looks at
// it once more: a command that uses CPU gets this time to end.
const secondLookAfter = 15 * time.Minute

// overdueStall is condition Stalled of t while t is stalled on an overdue tool
// call, else nil.
func overdueStall(t *aiv1.AgentTask) *metav1.Condition {
	if t == nil {
		return nil
	}
	c := meta.FindStatusCondition(t.Status.Conditions, aiv1.ConditionStalled)
	if c == nil || c.Status != metav1.ConditionTrue || c.Reason != aiv1.StallReasonOverdue {
		return nil
	}
	return c
}

// stallKey is the key of the event of issue iid's stall since start, or of the
// second look at it. A number of tries follows it (againKey).
func stallKey(iid int64, start time.Time, second bool) string {
	key := fmt.Sprintf("%s%d/%d", aiv1.RunStalledEventPrefix, iid, start.Unix())
	if second {
		key += "/2"
	}
	return key
}

// sourceKey is the event key in a proposal's source, with its number of tries;
// eventBase cuts that too.
func sourceKey(source string) string {
	key, _, _ := strings.Cut(strings.TrimPrefix(source, "event/"), "@")
	return key
}

// secondLook reports whether the event of issue iid's stall (seq: the tries so
// far) is the second look at it: the stall is overdue and lasts for
// secondLookAfter, and pilot coord is done with the first event and does
// nothing about it. Once handed over it stays the second look, so there is no
// third.
func secondLook(coord *aiv1.AgentTask, iid int64, t *aiv1.AgentTask, seq int64, now time.Time) bool {
	c, ps := overdueStall(t), coord.Status.Pilot
	if c == nil || ps == nil || now.Sub(c.LastTransitionTime.Time) < secondLookAfter {
		return false
	}
	first, second := againKey(stallKey(iid, c.LastTransitionTime.Time, false), seq), againKey(stallKey(iid, c.LastTransitionTime.Time, true), seq)
	if slices.Contains(ps.Events, second) {
		return true
	}
	return slices.Contains(ps.Events, first) && len(ps.Accepted) == 0 &&
		!slices.ContainsFunc(ps.Proposed, func(p aiv1.PilotProposal) bool { return sourceKey(p.Source) == first }) &&
		!slices.ContainsFunc(coord.Spec.Source.PilotEvents, func(ev aiv1.PilotEvent) bool {
			return ev.Key == first && ev.Request > coord.Status.Run.ObservedRunRequest
		})
}

// overdueAnswer reports whether proposal p of pilot coord answers the event of
// an overdue stall (about) and whether that very stall of t, its issue's task,
// still holds.
func overdueAnswer(coord, t *aiv1.AgentTask, p aiv1.PilotProposal) (about, holds bool) {
	if c := overdueStall(t); c != nil {
		key := eventBase(p.Source)
		holds = key == stallKey(p.Trigger, c.LastTransitionTime.Time, false) || key == stallKey(p.Trigger, c.LastTransitionTime.Time, true)
	}
	return holds || slices.ContainsFunc(coord.Spec.Source.PilotEvents, func(ev aiv1.PilotEvent) bool {
		return ev.Key == sourceKey(p.Source) && aiv1.OverdueEvent(ev)
	}), holds
}

// withoutLeftAlone takes the answers out of proposed that leave an overdue
// command alone (left): the pilot recommends to do nothing, or the stall is
// over. A slow command that ends by itself is no question for the owners. Only
// for a pilot that manages: else they decide.
func withoutLeftAlone(coord *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, proposed []aiv1.PilotProposal) (rest, left []aiv1.PilotProposal) {
	for _, p := range proposed {
		nothing := slices.ContainsFunc(p.Options, func(o aiv1.PromptOption) bool { return o.Recommended && o.DoesNothing() })
		if about, holds := overdueAnswer(coord, tasks[p.Trigger], p); about && (nothing || !holds) {
			left = append(left, p)
		} else {
			rest = append(rest, p)
		}
	}
	return rest, left
}

// sameOverdue reports whether p, made on a state that is gone, still fits
// because it restarts nothing but the run whose overdue stall it answers, and
// that stall holds. What the queue did meanwhile does not matter to it.
func sameOverdue(coord *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, p aiv1.PilotProposal, actions []aiv1.PilotAction) bool {
	_, holds := overdueAnswer(coord, tasks[p.Trigger], p)
	return holds && !slices.ContainsFunc(actions, func(a aiv1.PilotAction) bool { return a.Tool != "restartRun" || a.IssueIID != p.Trigger })
}

// withoutRestarts are the tries t without its restarts, which an overdue
// command may get more than once: the run goes on from its saved work, and
// another command can hang.
func withoutRestarts(t aiv1.PilotTries) aiv1.PilotTries {
	t.Actions = slices.DeleteFunc(slices.Clone(t.Actions), func(a aiv1.PilotTriedAction) bool { return a.Tool == "restartRun" })
	return t
}

// sameStall reports whether now, the task as was a moment later, is still in
// the same stall at at, and in the same tool call when that is overdue: the
// condition can lag behind the activity.
func sameStall(was, now *aiv1.AgentTask, at time.Time) bool {
	a, b := meta.FindStatusCondition(was.Status.Conditions, aiv1.ConditionStalled), meta.FindStatusCondition(now.Status.Conditions, aiv1.ConditionStalled)
	if a == nil || b == nil || b.Status != metav1.ConditionTrue || !a.LastTransitionTime.Equal(&b.LastTransitionTime) {
		return false
	}
	if overdueStall(now) == nil {
		return true
	}
	due, runs := now.Status.Run.Activity.OverdueAt()
	return runs && !at.Before(due) && now.Status.Run.Activity.SameCall(was.Status.Run.Activity)
}

// overdueFacts are what an event says about the overdue tool call of t: how
// long it runs and what it uses, then the command. Only the pilot reads the
// command: it is untrusted and stands below the sentence that says so.
func overdueFacts(t *aiv1.AgentTask, second bool, now time.Time) (facts, command string) {
	a := t.Status.Run.Activity
	if overdueStall(t) == nil || !a.InTool() {
		return "", ""
	}
	cpu, memory := "not measured", "not measured"
	if a.CPUSeconds != nil {
		cpu = fmt.Sprintf("%d s", *a.CPUSeconds)
	}
	if a.MemoryBytes > 0 {
		memory = gib(a.MemoryBytes)
		if a.MemoryLimitBytes > 0 {
			memory += " of " + gib(a.MemoryLimitBytes)
		}
	}
	facts = fmt.Sprintf("Command: %s.\nCPU time in the last %d minutes: %s. Memory: %s.", a.Text(now), int(aiv1.ActivityCPUWindow.Minutes()), cpu, memory)
	if second {
		facts = "This is the second look: the same command still runs.\n" + facts
	}
	return facts, strings.Join(strings.Fields(strings.ReplaceAll(a.Tool+" "+a.Input, "`", "'")), " ")
}

// gib formats a number of bytes, "1.5 GiB".
func gib(n int64) string { return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30)) }

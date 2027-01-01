package controller

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// While an owner's pause is on, the operator and its pilot start nothing on
// their own in that milestone or queue, and nobody is asked:
//   - the pilot is not woken for its problems (waitsForOwnersPause), and what it
//     worked out is dropped (outdated);
//   - no problem is handed over, one whose hand-over was not told yet is taken
//     back (problemRecord.handOver), and the pause is no time without progress
//     (problemRecord.waitsForOwner);
//   - no answer is taken for an owner (projectPoll.notWorkedOn);
//   - an action that comes up all the same is refused (refuseInOwnersPause).
//
// Once the pause ends, the pilot looks at each problem anew. The red or flaky
// default branch goes on, which is everyone's, and so does a run that hangs.

// ownerPaused reports whether an owner's pause of ap is on.
func ownerPaused(ap *aiv1.AutopilotStatus) bool {
	return ap != nil && ap.Phase == aiv1.AutopilotPaused && ap.PauseKind == aiv1.PauseOwner
}

// waitsForOwnersPause reports whether the event of key about issue iid of st
// waits until an owner's pause ends. A GitLab deferral, a spend heads-up and a
// re-review do not: they are told once. Nor does the explanation
// of a problem that was handed over before.
func waitsForOwnersPause(st *aiv1.AgentTask, key string, iid int64) bool {
	ap := st.Status.Autopilot
	if !ownerPaused(ap) || iid != 0 && ap.MainRedFix != nil && ap.MainRedFix.IID == iid {
		return false
	}
	return !slices.ContainsFunc([]string{aiv1.MainRedEventPrefix, aiv1.FlakyEventPrefix, aiv1.RunStalledEventPrefix,
		gitLabEventPrefix, budgetAlertPrefix, rereviewPrefix, explainPrefix}, func(prefix string) bool { return strings.HasPrefix(key, prefix) })
}

// keyIssue is the issue in the event key "<kind>/<issue>/…", 0 without one.
func keyIssue(key string) int64 {
	_, rest, _ := strings.Cut(key, "/")
	iid, _, _ := strings.Cut(rest, "/")
	n, _ := strconv.ParseInt(iid, 10, 64)
	return n
}

// outdated sorts out the proposals of the pilot's runs whose events wait for
// the end of an owner's pause of st, or that a fix on its way outdated
// (outdatedByTheFix): they are dropped, since the event comes again if there is
// still something to ask. One of a run that is not over yet stays (later): its
// event is not forgotten before (wakePilot), so it would be lost if the pause
// ended now.
func outdated(st, coord *aiv1.AgentTask, ps []aiv1.PilotProposal) (rest, later, dropped []aiv1.PilotProposal) {
	for _, p := range ps {
		source, event := strings.CutPrefix(p.Source, "event/")
		key, request, _ := strings.Cut(source, "@")
		n, _ := strconv.ParseInt(request, 10, 64)
		switch {
		case !event || !waitsForOwnersPause(st, key, p.Trigger) && !outdatedByTheFix(st, p.Source, p.Trigger):
			rest = append(rest, p)
		case n > coord.Status.Run.ObservedRunRequest:
			later = append(later, p)
		default:
			dropped = append(dropped, p)
		}
	}
	return rest, later, dropped
}

// commandTry is the try of the pilot's own command a: the key of its problem
// and where it stands there, the newest of a's issue; -1 without one.
func commandTry(tries map[string]aiv1.PilotTries, a aiv1.PilotAction) (key string, k int) {
	k = -1
	for _, x := range slices.Sorted(maps.Keys(tries)) {
		if !strings.HasPrefix(x, fmt.Sprintf("%d/", a.IssueIID)) {
			continue
		}
		if i := lastTried(tries[x], a); i >= 0 && (k < 0 || tries[x].Actions[i].At.After(tries[key].Actions[k].At.Time)) {
			key, k = x, i
		}
	}
	return key, k
}

// refusedByOwnersPause is why command a, which the pilot coord queued on its
// own before an owner's pause, does not run in it. "" outside one, and for a
// command from within it: that was let through (refuseInOwnersPause).
func (a *autopilot) refusedByOwnersPause(coord *aiv1.AgentTask, act aiv1.PilotAction) string {
	why := refuseInOwnersPause(a.st, a.ap, aiv1.PilotProposal{}, act)
	if why == "" || coord == nil || a.ap.PausedAt == nil {
		return why
	}
	tries := pilotTries(coord)
	if key, k := commandTry(tries, act); k >= 0 && tries[key].Actions[k].At.After(a.ap.PausedAt.Time) {
		return ""
	}
	return why
}

// refundCommand gives back the try of command a, which did not run.
func (r *AgentProjectReconciler) refundCommand(ctx context.Context, coord *aiv1.AgentTask, a aiv1.PilotAction) error {
	if coord == nil {
		return nil
	}
	key, k := commandTry(pilotTries(coord), a)
	if k < 0 {
		return nil
	}
	return r.patchPilot(ctx, coord, func(ps *aiv1.PilotStatus) { ps.Tries[key] = giveBack(ps.Tries[key], k) })
}

// refuseInOwnersPause is why the pilot may not run a of p on its own on st
// while an owner's pause of ap is on, "" when it may. A restart goes on with a
// run that was under way, and a new issue starts nothing.
func refuseInOwnersPause(st *aiv1.AgentTask, ap *aiv1.AutopilotStatus, p aiv1.PilotProposal, a aiv1.PilotAction) string {
	iid := triedIssue(a, p.Trigger)
	switch {
	case !ownerPaused(ap),
		ap.MainRedFix != nil && ap.MainRedFix.IID == iid,
		strings.HasPrefix(p.Source, "event/"+aiv1.MainRedEventPrefix), strings.HasPrefix(p.Source, "event/"+aiv1.FlakyEventPrefix),
		slices.Contains([]string{"fixFlaky", "retryPipeline", "restartRun", "openIssue"}, a.Tool):
		return ""
	case st.Spec.Type == aiv1.TaskTypeQueue:
		return "an owner paused the loose issues queue"
	}
	return "an owner paused the milestone"
}

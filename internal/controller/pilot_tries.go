package controller

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// The pilot's own actions count per problem: an issue (0: the milestone)
// with one kind (problem.Kind). A new head does not start them again.

// restartGrace is how long a restarted run may stay marked as stalled
// before the restart counts as failed: the pod has to go first.
const restartGrace = 5 * time.Minute

// triesQuiet is how long a problem has to be over before its tries start
// again.
const triesQuiet = 24 * time.Hour

// problemKey is the key of status.pilot.tries for issue iid's problem.
func problemKey(iid int64, kind string) string { return fmt.Sprintf("%d/%s", iid, kind) }

// triedIssue is the issue an action counts against: its own, an openIssue
// the issue that triggered it (0: the milestone), a fixFlaky and a
// retryPipeline the milestone.
func triedIssue(a aiv1.PilotAction, trigger int64) int64 {
	switch a.Tool {
	case "openIssue":
		return trigger
	case "fixFlaky", "retryPipeline":
		return 0
	}
	return a.IssueIID
}

// problemOf is the key of the problem action a of proposal p counts
// against: mainRed for the default branch's events and tools, stalled for a
// restart (it runs on nothing else), else what problem.Kind says.
func problemOf(a aiv1.PilotAction, p aiv1.PilotProposal, st *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask) string {
	iid := triedIssue(a, p.Trigger)
	switch {
	case a.Tool == "fixFlaky" || a.Tool == "retryPipeline" ||
		strings.HasPrefix(p.Source, "event/"+aiv1.MainRedEventPrefix) || strings.HasPrefix(p.Source, "event/"+aiv1.FlakyEventPrefix):
		return problemKey(iid, string(aiv1.PauseMainRed))
	case a.Tool == "restartRun":
		return problemKey(iid, string(aiv1.PauseStalled))
	}
	return problemKey(iid, problem.Kind(st, tasks[iid], iid))
}

// triedAction is action a as status.pilot.tries keeps it. Only an instruct
// has a hint; the notes of the other tools are none.
func triedAction(a aiv1.PilotAction, at time.Time) aiv1.PilotTriedAction {
	t := aiv1.PilotTriedAction{Tool: a.Tool, At: metav1.NewTime(at)}
	switch a.Tool {
	case "instruct":
		t.Kind = a.Kind
		if hint := strings.Join(strings.Fields(a.Note), " "); hint != "" {
			t.HintHash, t.Hint = hashString(strings.ToLower(hint)), problem.OneLine(hint, aiv1.MaxPilotTriedHint)
		}
	case "openIssue":
		t.Target = titleKey(a.Title)
	case "fixFlaky":
		t.Target = strconv.FormatInt(a.IssueIID, 10)
	case "retryPipeline":
		t.Target = strconv.FormatInt(a.PipelineID, 10)
	case "setTier":
		t.Target = a.Profile
	}
	return t
}

// freeTools use up no try of the problem: they do not try to solve it, so
// they must not take a try from what does.
var freeTools = []string{"openIssue", "setTier"}

// repeatTools may run again for a problem while it has tries left: what they
// act on (the default branch, a runner, a usage limit) changes without a new
// hint. The others run once: a second time they do the same.
var repeatTools = []string{"retry", "reReview", "retryJobs", "rebase", "mergeBase"}

// triedIndex is where action a stands in t, -1 when it did not run.
func triedIndex(t aiv1.PilotTries, a aiv1.PilotAction) int {
	want := triedAction(a, time.Time{})
	return slices.IndexFunc(t.Actions, func(x aiv1.PilotTriedAction) bool {
		return x.Tool == want.Tool && x.Kind == want.Kind && x.Target == want.Target && x.HintHash == want.HintHash
	})
}

// lastTried is where the newest a stands in t, -1 when it did not run.
func lastTried(t aiv1.PilotTries, a aiv1.PilotAction) int {
	for i := range slices.Backward(t.Actions) {
		if triedIndex(aiv1.PilotTries{Actions: t.Actions[i : i+1]}, a) == 0 {
			return i
		}
	}
	return -1
}

// countActions is how many actions of t are of the kind of is.
func countActions(t aiv1.PilotTries, is func(aiv1.PilotTriedAction) bool) int {
	n := 0
	for _, x := range t.Actions {
		if is(x) {
			n++
		}
	}
	return n
}

// refuseTry is why the pilot may not run a on its own for the problem of t,
// "" when it may. A hint counts as new on a stronger tier. The issues it opens
// have a limit of their own.
func refuseTry(t aiv1.PilotTries, a aiv1.PilotAction, limit int32) string {
	if a.Tool == "instruct" {
		for i, x := range slices.Backward(t.Actions) {
			if x.Tool == "setTier" {
				t.Actions = t.Actions[i+1:]
				break
			}
		}
	}
	opened := func(x aiv1.PilotTriedAction) bool { return x.Tool == "openIssue" }
	switch {
	case a.Tool == "resume" && a.IssueIID != 0:
		// Its own rule asks for news since the hold (refuseOwnResume).
	case triedIndex(t, a) >= 0 && !slices.Contains(repeatTools, a.Tool):
		return "ran before for this problem"
	}
	switch {
	case a.Tool == "openIssue" && countActions(t, opened) >= int(limit):
		return fmt.Sprintf("the pilot opened %d issues for this problem already", limit)
	case slices.Contains(freeTools, a.Tool):
		return ""
	case t.Count >= limit:
		return "no tries left"
	}
	return ""
}

// addTry is t with a as its newest try; t's own actions stay as they are.
// The day without the problem (triesQuiet) starts anew after it: the pilot
// can also act on a problem resetTries does not see, e.g. a flaky job of a
// green default branch.
func addTry(t aiv1.PilotTries, a aiv1.PilotAction, now time.Time) aiv1.PilotTries {
	at := metav1.NewTime(now)
	t.Seq, t.LastAt, t.GoneAt = t.Seq+1, &at, nil
	if !slices.Contains(freeTools, a.Tool) {
		t.Count++
	}
	t.TierRaised = t.TierRaised || a.Tool == "setTier"
	t.Actions = append(slices.Clone(t.Actions), triedAction(a, now))
	t.Actions = t.Actions[max(0, len(t.Actions)-aiv1.MaxPilotTriedActions):]
	return t
}

// refund gives back the tries of the pilot's own actions with an error in
// errs, refused before they ran (stopped meanwhile, or no longer valid) or
// failed without effect (GitLab did not answer): the count, the
// action and its step of seq. So the event it answered is not new again: nobody
// pays for the same assessment twice, and pilot.escalateAfter hands the problem
// over if nothing else moves it.
func refund(ps *aiv1.PilotStatus, accepted []aiv1.PilotProposal, errs [][]error) {
	for i, p := range accepted {
		for j, a := range p.Actions {
			if p.AcceptedBy != "" || errs[i][j] == nil || j >= len(p.Problems) {
				continue
			}
			t := ps.Tries[p.Problems[j]]
			k := lastTried(t, a)
			if k < 0 {
				continue // the tries started again since
			}
			ps.Tries[p.Problems[j]] = giveBack(t, k)
		}
	}
}

// giveBack takes action k of t, which did not run, back out of it.
func giveBack(t aiv1.PilotTries, k int) aiv1.PilotTries {
	did := t.Actions[k]
	t.Seq, t.LastAt = max(0, t.Seq-1), nil
	if !slices.Contains(freeTools, did.Tool) {
		t.Count = max(0, t.Count-1)
	}
	if did.Tool == "setTier" {
		t.TierRaised = false
		if did.GaveTry {
			t.Count++
		}
	}
	t.Actions = slices.Delete(slices.Clone(t.Actions), k, k+1)
	if n := len(t.Actions); n > 0 {
		t.LastAt = &t.Actions[n-1].At
	}
	return t
}

// restartFailed reports whether a restart of t did not help a run stalled
// since stall: the run stalled again after it, or is still marked so.
func restartFailed(t aiv1.PilotTries, stall, now time.Time) bool {
	return slices.ContainsFunc(t.Actions, func(a aiv1.PilotTriedAction) bool {
		return a.Tool == "restartRun" && (stall.After(a.At.Time) || now.Sub(a.At.Time) >= restartGrace)
	})
}

// actionName names an action in a sentence.
func actionName(a aiv1.PilotAction) string {
	switch {
	case a.Tool == "retryPipeline":
		return fmt.Sprintf("**retryPipeline** %d", a.PipelineID)
	case a.Tool == "openIssue":
		return fmt.Sprintf("**openIssue** %q", inertLine(a.Title, 200))
	case a.Tool == "resume" && a.IssueIID == 0:
		return "**resume** of the milestone"
	}
	return fmt.Sprintf("**%s** #%d", a.Tool, a.IssueIID)
}

// pilotTries are the tries of pilot coord, nil without any.
func pilotTries(coord *aiv1.AgentTask) map[string]aiv1.PilotTries {
	if coord.Status.Pilot == nil {
		return nil
	}
	return coord.Status.Pilot.Tries
}

// resetTries keeps the tries of pilot coord in step with the problems of st
// (a milestone, or the loose issues queue), once per poll before the pilot
// is woken: they start again triesQuiet after the problem went, and go with
// an issue that merged, closed or left. It writes only a change.
func (r *AgentProjectReconciler) resetTries(ctx context.Context, gl gitlab.API, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec,
	st, coord *aiv1.AgentTask, issues map[int64]gitlab.Issue, tasks map[int64]*aiv1.AgentTask) error {
	if coord.Status.Pilot == nil || len(coord.Status.Pilot.Tries) == 0 {
		return nil
	}
	settled := map[int64]bool{}
	next := func(tries map[string]aiv1.PilotTries) (map[string]aiv1.PilotTries, bool) {
		out, changed := maps.Clone(tries), false
		for key, t := range tries {
			issue, kind, _ := strings.Cut(key, "/")
			iid, err := strconv.ParseInt(issue, 10, 64)
			if err != nil {
				continue
			}
			mainRed := kind == string(aiv1.PauseMainRed)
			// The issues of a red or flaky default branch need not be in st.
			if iid != 0 && !mainRed {
				if _, ok := settled[iid]; !ok {
					settled[iid] = r.issueSettled(ctx, gl, spec, st, project.Status.MainHealth, issues, iid)
				}
				if settled[iid] {
					delete(out, key)
					changed = true
					continue
				}
			}
			is, listed := issues[iid]
			asks := listed && is.HasLabel(spec.Workflow.NeedsInputLabel)
			there := problemHolds(st, tasks[iid], project.Status.MainHealth, iid, kind, asks)
			switch {
			case there && t.GoneAt == nil:
				continue
			case there:
				if t.Count == 0 && len(t.Actions) == 0 && r.now().Sub(t.GoneAt.Time) >= triesQuiet {
					t.Seq++ // it returned after its tries started again: new to the pilot
				}
				t.GoneAt = nil
			case t.GoneAt == nil:
				now := metav1.NewTime(r.now())
				t.GoneAt = &now
			case r.now().Sub(t.GoneAt.Time) < triesQuiet || t.Count == 0 && len(t.Actions) == 0:
				continue
			case iid != 0 && mainRed:
				// The next red default branch gets another issue.
				delete(out, key)
				changed = true
				continue
			default:
				// Seq moves only when the problem returns: another kind of
				// problem of the issue may be there, for which this is no news.
				t.Count, t.Actions = 0, nil
			}
			out[key], changed = t, true
		}
		return out, changed
	}
	if _, changed := next(coord.Status.Pilot.Tries); !changed {
		return nil
	}
	// On a fresh copy: an earlier step of the poll may have changed the task.
	if err := r.Get(ctx, client.ObjectKeyFromObject(coord), coord); err != nil {
		return err
	}
	if coord.Status.Pilot == nil {
		return nil
	}
	tries, changed := next(coord.Status.Pilot.Tries)
	if !changed {
		return nil
	}
	return r.patchPilot(ctx, coord, func(ps *aiv1.PilotStatus) { ps.Tries = tries })
}

// restartTries starts the tries on issue iid (0: the milestone) of st again,
// of every kind of problem, after an owner acted on it: the pilot may run what
// it ran before, and looks again once what the owner did had its effect and
// did not help (tryOver). The default branch is one problem (triesOn), so all
// its tries start again. coord is the
// poll's copy of the pilot; nil: it is found by name. The write is
// locked, and tried again on a fresh copy. coord becomes the server's copy, so the poll's later writes do not conflict.
func (r *AgentProjectReconciler) restartTries(ctx context.Context, st, coord *aiv1.AgentTask, iid int64) error {
	if coord == nil {
		if st == nil {
			return nil // on no autopilot's queue
		}
		name := naming.QueuePilotTask(st.Spec.ProjectRef)
		if m := st.Spec.Milestone; m != nil {
			name = naming.CoordinateTask(st.Spec.ProjectRef, m.IID, m.Title)
		}
		coord = &aiv1.AgentTask{}
		if err := r.Get(ctx, client.ObjectKey{Namespace: st.Namespace, Name: name}, coord); err != nil {
			return err
		}
	}
	issue, mainRed := strconv.FormatInt(iid, 10), string(aiv1.PauseMainRed)
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		next, changed, now := coord.DeepCopy(), false, metav1.NewTime(r.now())
		_, branch := pilotTries(next)[problemKey(iid, mainRed)]
		for key, t := range pilotTries(next) {
			if of, kind, _ := strings.Cut(key, "/"); of == issue || branch && kind == mainRed && (iid == 0 || of == "0") {
				t.Count, t.Actions, t.Seq, t.LastAt = 0, nil, t.Seq+1, &now
				next.Status.Pilot.Tries[key], changed = t, true
			}
		}
		if !changed {
			return nil
		}
		err := r.Status().Patch(ctx, next, client.MergeFromWithOptions(coord, client.MergeFromWithOptimisticLock{}))
		switch {
		case err == nil:
			*coord = *next
		case apierrors.IsConflict(err):
			if err := r.Get(ctx, client.ObjectKeyFromObject(coord), coord); err != nil {
				return err
			}
		}
		return err
	})
}

// problemHolds reports whether issue iid (0: the milestone) of st, with its
// task (nil: none), still has the problem of kind. asks: the issue has the
// needs-input label, a problem also when its task does not say why.
func problemHolds(st, task *aiv1.AgentTask, mh *aiv1.MainHealthStatus, iid int64, kind string, asks bool) bool {
	ap := st.Status.Autopilot
	if iid == 0 && ap != nil && ap.Phase == aiv1.AutopilotPaused && string(ap.PauseKind) == kind {
		return true
	}
	switch aiv1.PauseKind(kind) {
	case aiv1.PauseMainRed:
		if mh != nil && mh.State != aiv1.MainHealthGreen {
			return true
		}
	case aiv1.PauseStalled:
		if task != nil && meta.IsStatusConditionTrue(task.Status.Conditions, aiv1.ConditionStalled) {
			return true
		}
	case aiv1.PauseStuck:
		// Also what problem.Kind says when it knows of no problem.
		if !asks && !slices.Contains(problem.Open(st), iid) {
			return false
		}
	}
	return problem.Kind(st, task, iid) == kind
}

// issueSettled reports whether issue iid is out of st: merged, skipped or
// left in its queue, closed, or moved to another milestone. The issue of a
// red default branch (mh), in no milestone, is not while the branch is red,
// unless its fix is merged. issues has only
// open issues with a workflow label, so GitLab is asked about one that is
// neither there nor in the queue; when that fails, the issue stays.
func (r *AgentProjectReconciler) issueSettled(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, st *aiv1.AgentTask,
	mh *aiv1.MainHealthStatus, issues map[int64]gitlab.Issue, iid int64) bool {
	if ap := st.Status.Autopilot; ap != nil {
		items := ap.Items
		if ap.MainRedFix != nil {
			items = append(slices.Clone(items), *ap.MainRedFix)
		}
		if i := slices.IndexFunc(items, func(it aiv1.AutopilotItem) bool { return it.IID == iid }); i >= 0 {
			return finished(items[i]) || items[i].State == aiv1.AutopilotItemSkipped
		}
	}
	if st.Spec.Type == aiv1.TaskTypeQueue {
		return true
	}
	if mh != nil && mh.IssueIID == iid {
		return false
	}
	if is, ok := issues[iid]; ok {
		return !inPilotScope(st, is)
	}
	is, err := gl.GetIssue(ctx, spec.GitLab.Project, iid)
	if err != nil {
		if !gitlab.IsNotFound(err) {
			log.FromContext(ctx).Info("could not read an issue the pilot tried to help", "issue", iid, "error", err.Error())
		}
		return gitlab.IsNotFound(err)
	}
	return is.State != "opened" || !inPilotScope(st, *is)
}

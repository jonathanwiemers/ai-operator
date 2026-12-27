package controller

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// syncProblems brings status.problems of st, an autopilot milestone's spec
// task or the Queue task, up to date (problemRecord.next). It runs at the end
// of a poll, when the holds, prompts and tries are known, and writes only a
// change. pilot is st's, nil without one.
func (r *AgentProjectReconciler) syncProblems(ctx context.Context, mh *aiv1.MainHealthStatus, st, pilot *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask) error {
	rec := problemRecord{st: st, tasks: tasks, mainRed: mh != nil && mh.State == aiv1.MainHealthRed,
		now: metav1.NewTime(r.now().Truncate(time.Second))} // as the API server stores it
	if pilot != nil {
		rec.tries = pilotTries(pilot)
	}
	if equality.Semantic.DeepEqual(rec.next(), st.Status.Problems) {
		return nil
	}
	if err := r.patchTaskStatus(ctx, st, func(s *aiv1.AgentTaskStatus) error {
		s.Problems = rec.next() // of st, which is a fresh copy after a conflict
		return nil
	}); err != nil {
		return fmt.Errorf("recording the problems of %s: %w", st.Name, err)
	}
	return nil
}

// noteOwnerActed records on the open problem iid of st that an owner acted on
// it, which is progress. The tries say it too (restartTries), but only with a
// pilot.
func (r *AgentProjectReconciler) noteOwnerActed(ctx context.Context, st *aiv1.AgentTask, iid int64) {
	at := func(ps []aiv1.ProblemStatus) int {
		return slices.IndexFunc(ps, func(p aiv1.ProblemStatus) bool { return p.IssueIID == iid })
	}
	if st == nil || at(st.Status.Problems) < 0 {
		return
	}
	now := metav1.NewTime(r.now())
	if err := r.patchTaskStatus(ctx, st, func(s *aiv1.AgentTaskStatus) error {
		if i := at(s.Problems); i >= 0 {
			s.Problems[i].OwnerActedAt, s.Problems[i].LastProgressAt = &now, now
		}
		return nil
	}); err != nil {
		log.FromContext(ctx).Info("an owner's action is not on the problem's record", "issue", iid, "error", err.Error())
	}
}

// problemRecord makes the entries of status.problems of st.
type problemRecord struct {
	st      *aiv1.AgentTask
	tasks   map[int64]*aiv1.AgentTask // the implement tasks by issue
	tries   map[string]aiv1.PilotTries
	mainRed bool
	now     metav1.Time
}

// next are the entries as of now: those of the open problems, which keep
// what is recorded about them.
func (p problemRecord) next() []aiv1.ProblemStatus {
	old := map[int64]aiv1.ProblemStatus{}
	for _, e := range p.st.Status.Problems {
		old[e.IssueIID] = e
	}
	var out []aiv1.ProblemStatus
	for _, iid := range p.open() {
		was, known := old[iid]
		if p.noProblem(iid, known) {
			continue
		}
		e := *was.DeepCopy()
		if !known {
			e = aiv1.ProblemStatus{IssueIID: iid, OpenedAt: p.now, LastProgressAt: p.now}
		}
		e.Kind = problem.Kind(p.st, p.tasks[iid], iid)
		if h := p.progressHash(iid); h != e.ProgressHash || p.moves(iid) {
			e.ProgressHash, e.LastProgressAt = h, p.now
		}
		p.answers(&e)
		e.FitSummary()
		out = append(out, e)
	}
	return out
}

// open are the issues with a problem, 0 for the milestone or queue: what
// problem.Open finds, and the active issues whose task is blocked or stalled.
func (p problemRecord) open() []int64 {
	ap := p.st.Status.Autopilot
	if ap == nil || ap.Phase == aiv1.AutopilotOff || p.st.Spec.Type != aiv1.TaskTypeQueue && !p.st.Spec.Autopilot {
		return nil
	}
	out := problem.Open(p.st)
	for _, it := range p.items() {
		if t := p.tasks[it.IID]; it.State == aiv1.AutopilotItemActive && t != nil && (t.Status.Blocked != nil || isStalled(t)) {
			out = append(out, it.IID)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// items are the queue's items with the main-red fix.
func (p problemRecord) items() []aiv1.AutopilotItem {
	ap := p.st.Status.Autopilot
	if ap.MainRedFix == nil {
		return ap.Items
	}
	return append(slices.Clone(ap.Items), *ap.MainRedFix)
}

// noProblem reports whether open problem iid is none for an owner: their own
// pause, a stuck pause whose running issues are all held (each has its entry),
// or a wait that ends by itself. An issue that is held or paused for and has
// its entry (known) keeps it through a wait, with its times.
func (p problemRecord) noProblem(iid int64, known bool) bool {
	ap := p.st.Status.Autopilot
	paused := ap.Phase == aiv1.AutopilotPaused
	if iid == 0 {
		return paused && (ap.PauseKind == aiv1.PauseOwner || ap.PauseKind == aiv1.PauseStuck && (&autopilot{ap: ap}).allHeld() != nil)
	}
	if !waitEnds(p.tasks[iid]) {
		return false
	}
	return !known || heldItem(ap, iid) == nil && !(paused && ap.PausedFor == iid)
}

// waitEnds reports whether t is blocked by a wait with a known end: a run
// deferred by a limit, which starts again by itself (one that gave up on the
// limit does not), or a failed one the operator will retry.
func waitEnds(t *aiv1.AgentTask) bool {
	if t == nil || t.Status.Blocked == nil {
		return false
	}
	return t.Status.Blocked.Reason.Defers() && t.RunPending() || infraRetryAhead(t)
}

func isStalled(t *aiv1.AgentTask) bool {
	return meta.IsStatusConditionTrue(t.Status.Conditions, aiv1.ConditionStalled)
}

// moves reports whether work on iid is going on: a run that is not stalled or
// a running pipeline, for 0 of the milestone's planning or any active issue.
func (p problemRecord) moves(iid int64) bool {
	if iid != 0 {
		return taskMoves(p.tasks[iid])
	}
	return taskMoves(p.st) || slices.ContainsFunc(p.items(), func(it aiv1.AutopilotItem) bool {
		return it.State == aiv1.AutopilotItemActive && taskMoves(p.tasks[it.IID])
	})
}

func taskMoves(t *aiv1.AgentTask) bool {
	if t == nil {
		return false
	}
	run, ci := t.Status.Run, t.Status.CI
	if run.ActiveRunRequest > run.ObservedRunRequest {
		return !isStalled(t)
	}
	// CI is followed only between runs and while the issue is not blocked:
	// else its last state would count as running for ever.
	if ci == nil || t.Status.Blocked != nil || t.RunPending() || ci.SHA != run.PushedSHA {
		return false
	}
	return ci.State == aiv1.CIStateRunning || slices.ContainsFunc(ci.CompanionList(), func(c aiv1.CompanionCI) bool { return c.State == aiv1.CIStateRunning })
}

// progressHash hashes what counts as progress on iid when it changes, for 0
// of every issue. The kind and the reason of a hold or pause are left out:
// another kind of trouble keeps the times, and a reason can contain ages.
func (p problemRecord) progressHash(iid int64) string {
	var b strings.Builder
	p.writeTries(&b, iid)
	items := p.items()
	if iid == 0 {
		// Not the default branch's head: other work moves it all the time.
		fmt.Fprintf(&b, "milestone red %t\n", p.mainRed)
		writeRun(&b, p.st)
	} else {
		items = slices.DeleteFunc(slices.Clone(items), func(it aiv1.AutopilotItem) bool { return it.IID != iid })
		writeRun(&b, p.tasks[iid]) // also of an issue in no queue
	}
	for _, it := range items {
		fmt.Fprintf(&b, "%d %s !%d %s %t", it.IID, it.State, it.MergeRequestIID, it.RebasedFrom, it.StartAnyway)
		if r := it.JobsRetry; r != nil {
			fmt.Fprintf(&b, " retry %s %d %d", r.Head, r.PipelineID, r.At.Unix())
		}
		b.WriteString("\n")
		if iid == 0 {
			p.writeTries(&b, it.IID)
			writeRun(&b, p.tasks[it.IID])
		}
	}
	return hashString(b.String())
}

// writeTries writes how often the pilot tried iid or an owner acted on it, of
// every kind of problem.
func (p problemRecord) writeTries(b *strings.Builder, iid int64) {
	var n int64
	for key, t := range p.tries {
		if strings.HasPrefix(key, problemKey(iid, "")) {
			n += t.Seq
		}
	}
	fmt.Fprintf(b, "tries %d\n", n)
}

// writeRun writes t's runs, pushed heads and pipelines.
func writeRun(b *strings.Builder, t *aiv1.AgentTask) {
	if t == nil {
		return
	}
	run := t.Status.Run
	fmt.Fprintf(b, "run %d %d %d %s", t.Spec.RunRequest, run.ActiveRunRequest, run.ObservedRunRequest, run.PushedSHA)
	if c := run.Checkpoint; c != nil {
		fmt.Fprintf(b, " saved %s", c.SHA)
	}
	for _, c := range run.CompanionList() {
		fmt.Fprintf(b, " %s %s", c.Project, c.PushedSHA)
	}
	if ci := t.Status.CI; ci != nil {
		fmt.Fprintf(b, " ci %s %d", ci.State, ci.PipelineID)
		for _, c := range ci.CompanionList() {
			fmt.Fprintf(b, " %s %s %d", c.Project, c.State, c.PipelineID)
		}
	}
	b.WriteString("\n")
}

// answers counts the answers to the prompts about e as progress, and those of
// an owner as their action. They have a time of their own: hashed, a prompt
// that leaves the bounded list would look like progress.
func (p problemRecord) answers(e *aiv1.ProblemStatus) {
	count := func(q aiv1.Prompt) {
		if q.Answer == nil || q.Answer.At.Before(&e.OpenedAt) {
			return
		}
		at := q.Answer.At
		if e.LastProgressAt.Before(&at) {
			e.LastProgressAt = at
		}
		if q.Answer.By != "" && (e.OwnerActedAt == nil || e.OwnerActedAt.Before(&at)) {
			e.OwnerActedAt = &at
		}
	}
	for _, q := range p.st.Status.Prompts {
		if q.Source.IssueIID == e.IssueIID {
			count(q)
		}
	}
	if t := p.tasks[e.IssueIID]; t != nil {
		for _, q := range t.Status.Prompts {
			count(q)
		}
	}
}

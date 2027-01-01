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

// newProblemRecord is the record of st, an autopilot milestone's spec task or
// the Queue task, as of now. pilot is st's, nil without one; waits is what the
// pending issues wait for, if none can start.
func (r *AgentProjectReconciler) newProblemRecord(spec aiv1.AgentProjectSpec, mh *aiv1.MainHealthStatus, st, pilot *aiv1.AgentTask,
	tasks map[int64]*aiv1.AgentTask, waits []problem.Wait) problemRecord {
	rec := problemRecord{spec: spec, st: st, pilot: pilot, tasks: tasks, waits: waits, mainRed: mh != nil && mh.State == aiv1.MainHealthRed,
		now: metav1.NewTime(r.now().Truncate(time.Second))} // as the API server stores it
	if mh != nil {
		rec.redIssue, rec.redJobs = mh.IssueIID, mh.FailedJobs
	}
	if pilot != nil {
		rec.tries = pilotTries(pilot)
	}
	return rec
}

// syncProblems brings status.problems of rec's milestone or queue up to date
// (problemRecord.next). It runs near the end of a poll, when the holds, prompts
// and tries are known, and writes only a change. Answers that are overdue lapse
// first (lapseOverdue). The pilot's summaries move from its task into the entries.
func (r *AgentProjectReconciler) syncProblems(ctx context.Context, rec problemRecord) error {
	st, pilot, tasks := rec.st, rec.pilot, rec.tasks
	holders := []*aiv1.AgentTask{st}
	for _, iid := range rec.open() {
		if t := tasks[iid]; t != nil {
			holders = append(holders, t)
		}
	}
	for _, h := range holders {
		if err := r.lapseOverdue(ctx, h); err != nil {
			return fmt.Errorf("the overdue answers of %s: %w", h.Name, err)
		}
	}
	if !equality.Semantic.DeepEqual(rec.next(), st.Status.Problems) {
		if err := r.patchTaskStatus(ctx, st, func(s *aiv1.AgentTaskStatus) error {
			s.Problems = rec.next() // of st, which is a fresh copy after a conflict
			return nil
		}); err != nil {
			return fmt.Errorf("recording the problems of %s: %w", st.Name, err)
		}
	}
	if pilot == nil || pilot.Status.Pilot == nil {
		return nil
	}
	if err := r.dropSummaries(ctx, pilot, slices.Clone(pilot.Status.Pilot.Summaries)); err != nil {
		return fmt.Errorf("removing the summaries taken from %s: %w", pilot.Name, err)
	}
	return nil
}

// noteOwnerActed records on the open problem iid of st that an owner acted on
// it, which is progress and takes back its hand-over. The tries say it too
// (restartTries), but only with a pilot.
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
			ownerActedOn(&s.Problems[i], now)
		}
		return nil
	}); err != nil {
		log.FromContext(ctx).Info("an owner's action is not on the problem's record", "issue", iid, "error", err.Error())
	}
}

// noteOwnerAnswered is noteOwnerActed for the problems of st that an owner's
// answer to prompt q does something about.
func (r *AgentProjectReconciler) noteOwnerAnswered(ctx context.Context, st *aiv1.AgentTask, q aiv1.Prompt) {
	for _, e := range slices.Clone(st.Status.Problems) {
		if problem.ActsOn(e, q) {
			r.noteOwnerActed(ctx, st, e.IssueIID)
		}
	}
}

// problemRecord makes the entries of status.problems of st.
type problemRecord struct {
	spec      aiv1.AgentProjectSpec
	st, pilot *aiv1.AgentTask           // pilot is nil without one
	tasks     map[int64]*aiv1.AgentTask // the implement tasks by issue
	tries     map[string]aiv1.PilotTries
	waits     []problem.Wait
	mainRed   bool
	redIssue  int64    // the issue of the red default branch, until it is green
	redJobs   []string // its failed jobs
	lane      bool     // st drives the red default branch, and its pilot looks at it
	// redElsewhere: the lane's record has the entry of the red default branch.
	redElsewhere bool
	now          metav1.Time
}

// managesRed reports whether pilot (nil: none) looks after the default branch
// for lane, the milestone that drives it, and acts on its own there. Not with
// pilot.escalateAfter 0: a branch that nothing moves would never be handed
// over, so its issue mentions the owners at once.
func managesRed(spec aiv1.AgentProjectSpec, lane, pilot *aiv1.AgentTask) bool {
	if lane == nil || pilot == nil || !lane.Spec.Autopilot || spec.Pilot.EscalateAfterOf() <= 0 || spec.Pilot.AutonomyOf(pilot) != aiv1.PilotManaged {
		return false
	}
	ap := lane.Status.Autopilot
	return ap != nil && ap.Phase != aiv1.AutopilotOff && ap.Phase != aiv1.AutopilotDone && ap.TrackingIssueIID != 0
}

// hasProblem reports whether st has an entry for issue iid.
func hasProblem(st *aiv1.AgentTask, iid int64) bool {
	return st != nil && slices.ContainsFunc(st.Status.Problems, func(e aiv1.ProblemStatus) bool { return e.IssueIID == iid })
}

// redOpen reports whether the red default branch is a problem of st itself, on
// its issue: a managing pilot looks after it, so the issue mentions nobody.
// Once open it stays until the branch is green, also when the pilot stops or
// goes: someone has to hear of it. Without pilot.escalateAfter it goes, and
// tellOfUntoldRed mentions the owners.
func (p problemRecord) redOpen() bool {
	ap := p.st.Status.Autopilot
	return p.lane && p.redIssue != 0 && p.spec.Pilot.EscalateAfterOf() > 0 && ap != nil && ap.Phase != aiv1.AutopilotOff && ap.Phase != aiv1.AutopilotDone &&
		(hasProblem(p.st, p.redIssue) || managesRed(p.spec, p.st, p.pilot))
}

// isRed reports whether the problem of iid is the red default branch itself.
func (p problemRecord) isRed(iid int64) bool { return iid != 0 && iid == p.redIssue && p.redOpen() }

// kind is the kind of iid's problem: that of the red default branch, unless
// something is wrong with its fix.
func (p problemRecord) kind(iid int64) string {
	if p.isRed(iid) && !p.troubled(iid) {
		return string(aiv1.PauseMainRed)
	}
	return problem.Kind(p.st, p.tasks[iid], iid)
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
		e.Kind = p.kind(iid)
		h := p.progressHash(iid)
		if e.Kind != was.Kind || runsOf(h) != runsOf(e.ProgressHash) {
			e.LeftByOwner = false
		}
		news := known && (h != e.ProgressHash || e.Kind != was.Kind)
		if h != e.ProgressHash || p.moves(iid) || p.waitsForOwner(e) {
			e.ProgressHash, e.LastProgressAt = h, p.now
		}
		answered := p.answers(&e)
		if why := p.handOver(e); why == "" {
			clearHandOver(&e)
		} else if e.HandedOverAt == nil || (e.HandedOverFor == aiv1.HandOverToDo) != (why == aiv1.HandOverToDo) {
			clearHandOver(&e)
			e.HandedOverAt, e.HandedOverFor = p.now.DeepCopy(), why
		}
		e.Summary = p.pilotSummary(e, was, news, answered)
		p.explain(&e, was)
		out = append(out, e)
	}
	return out
}

// waitsForOwner reports whether e waits in an owner's pause, which is no time
// without progress. Once in 10 minutes will do: each is a status write.
func (p problemRecord) waitsForOwner(e aiv1.ProblemStatus) bool {
	return ownerPaused(p.st.Status.Autopilot) && !p.isRed(e.IssueIID) && p.now.Sub(e.LastProgressAt.Time) >= 10*time.Minute
}

// open are the issues with a problem, 0 for the milestone or queue: what
// problem.Open finds, the active issues whose task is blocked or stalled, and
// the red default branch (redOpen).
func (p problemRecord) open() []int64 {
	ap := p.st.Status.Autopilot
	if ap == nil || ap.Phase == aiv1.AutopilotOff || p.st.Spec.Type != aiv1.TaskTypeQueue && !p.st.Spec.Autopilot {
		return nil
	}
	out := problem.Open(p.st)
	if p.redOpen() {
		out = append(out, p.redIssue)
	}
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
// pause, a stuck pause whose running issues are all held (each has its entry)
// unless a question about it waits for an owner, or a wait that ends by itself. An issue that is held or paused for and has
// its entry (known) keeps it through a wait, with its times.
func (p problemRecord) noProblem(iid int64, known bool) bool {
	ap := p.st.Status.Autopilot
	paused := ap.Phase == aiv1.AutopilotPaused
	if iid == 0 {
		return problem.NoneOfItsOwn(ap) && !(onlyHolds(ap) && slices.ContainsFunc(p.st.Status.Prompts, func(q aiv1.Prompt) bool {
			return (!q.State.Closed() && !problem.AnswerAhead(q) || q.ToDo() != nil) && q.Source.Kind == aiv1.PromptAssessment && q.Source.IssueIID == 0
		}))
	}
	if p.isRed(iid) || !waitEnds(p.tasks[iid]) {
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
	return ci.State == aiv1.CIStateRunning || slices.ContainsFunc(ci.Companions, func(c aiv1.CompanionCI) bool { return c.State == aiv1.CIStateRunning })
}

// progressHash hashes what counts as progress on iid when it changes, for 0
// of every issue. The kind and the reason of a hold or pause are left out:
// another kind of trouble keeps the times, and a reason can contain ages. The
// runs and pushes have a hash of their own in it (runsOf).
func (p problemRecord) progressHash(iid int64) string {
	var b, runs strings.Builder
	p.writeTries(&b, iid)
	if p.isRed(iid) {
		// Not the branch's head either, but the tries on it.
		fmt.Fprintf(&b, "red tries %d\n", triesOn(p.tries, problemKey(0, string(aiv1.PauseMainRed)), iid).Seq)
	}
	items := p.items()
	if iid == 0 {
		// Not the default branch's head: other work moves it all the time.
		fmt.Fprintf(&b, "milestone red %t\n", p.mainRed)
		writeRun(&runs, &b, p.st)
	} else {
		items = slices.DeleteFunc(slices.Clone(items), func(it aiv1.AutopilotItem) bool { return it.IID != iid })
		writeRun(&runs, &b, p.tasks[iid]) // also of an issue in no queue
	}
	for _, it := range items {
		fmt.Fprintf(&b, "%d %s !%d %s %t", it.IID, it.State, it.MergeRequestIID, it.RebasedFrom, it.StartAnyway)
		if len(it.WaitsFor) > 0 {
			fmt.Fprintf(&b, " waits %v", it.WaitsFor)
		}
		if r := it.JobsRetry; r != nil {
			fmt.Fprintf(&b, " retry %s %d %d", r.Head, r.PipelineID, r.At.Unix())
		}
		b.WriteString("\n")
		if iid == 0 {
			p.writeTries(&b, it.IID)
			writeRun(&runs, &b, p.tasks[it.IID])
		}
	}
	return hashString(runs.String()) + "-" + hashString(b.String())
}

// runsOf is the part of a progressHash that only a new run or push changes.
func runsOf(hash string) string {
	runs, _, _ := strings.Cut(hash, "-")
	return runs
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

// writeRun writes t's runs and pushed heads to runs and its pipelines to b.
func writeRun(runs, b *strings.Builder, t *aiv1.AgentTask) {
	if t == nil {
		return
	}
	run := t.Status.Run
	fmt.Fprintf(runs, "run %d %d %d %s", t.Spec.RunRequest, run.ActiveRunRequest, run.ObservedRunRequest, run.PushedSHA)
	if c := run.Checkpoint; c != nil {
		fmt.Fprintf(runs, " saved %s", c.SHA)
	}
	for _, c := range run.Companions {
		fmt.Fprintf(runs, " %s %s", c.Project, c.PushedSHA)
	}
	runs.WriteString("\n")
	if ci := t.Status.CI; ci != nil {
		fmt.Fprintf(b, " ci %s %d", ci.State, ci.PipelineID)
		for _, c := range ci.Companions {
			fmt.Fprintf(b, " %s %s %d", c.Project, c.State, c.PipelineID)
		}
	}
	b.WriteString("\n")
}

// answers counts the answers to the prompts about e as progress, and those of
// an owner as their action; "Do nothing" about the problem leaves it to them, a
// fix by hand does not (DoesNothing). They have a time of their own: hashed, a
// prompt that leaves the bounded list would look like progress. It returns the
// time of the newest one.
func (p problemRecord) answers(e *aiv1.ProblemStatus) (newest metav1.Time) {
	count := func(q aiv1.Prompt) {
		if q.Answer == nil || q.Answer.At.Before(&e.OpenedAt) {
			return
		}
		at := q.Answer.At
		if newest.Before(&at) {
			newest = at
		}
		if e.LastProgressAt.Before(&at) {
			e.LastProgressAt = at
		}
		if q.Answer.By != "" && (e.OwnerActedAt == nil || e.OwnerActedAt.Before(&at)) {
			ownerActedOn(e, at)
			o := q.Option(q.Answer.OptionID)
			e.LeftByOwner = o != nil && o.DoesNothing() && problem.About(*e, q)
		}
	}
	for _, q := range p.st.Status.Prompts {
		if problem.ActsOn(*e, q) {
			count(q)
		}
	}
	if t := p.tasks[e.IssueIID]; t != nil {
		for _, q := range t.Status.Prompts {
			count(q)
		}
	}
	return newest
}

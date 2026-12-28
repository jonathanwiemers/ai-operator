package controller

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/lessons"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

const (
	// lessonsEvery is the time from one lessons run's start to the next.
	lessonsEvery = 7 * 24 * time.Hour
	// lessonsSpread is the time the projects' first runs spread over.
	lessonsSpread = 24 * time.Hour
	// lessonsDBTimeout bounds the phase's database calls together, so that a
	// hanging database leaves the sync time for its cleanup.
	lessonsDBTimeout = 30 * time.Second
	// maxLiveLessons is how many lessons a run looks for, as many as
	// spec.lessons.live holds.
	maxLiveLessons = 20
)

// LessonsDB is the research database the lessons runs read their evidence
// from and store their proposals in. Store is nil until it is ready.
type LessonsDB interface {
	Store() *store.Store
}

// lessonStore is the lessons' store, nil without a ready database.
func (r *AgentProjectReconciler) lessonStore() *store.Store {
	if r.LessonsDB == nil {
		return nil
	}
	return r.LessonsDB.Store()
}

// lessonsPhase keeps the project's Lessons task, starts its weekly run and
// stores the proposals of a finished one.
type lessonsPhase struct {
	*projectPoll
}

func (ph lessonsPhase) run(ctx context.Context) {
	if err := ph.lessons(ctx); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("lessons: %w", err))
	}
}

func (ph lessonsPhase) lessons(ctx context.Context) error {
	// Whole seconds, as the API server keeps them: record compares times.
	now := metav1.NewTime(ph.r.now().Truncate(time.Second))
	dbctx, cancel := context.WithTimeout(ctx, lessonsDBTimeout)
	defer cancel()
	s := ph.r.lessonStore()
	var settleErr error
	if s != nil {
		if _, err := s.SettleLessons(dbctx, ph.key(), now.Time, now.Add(ph.r.HistoryRetention)); err != nil {
			settleErr = fmt.Errorf("settling the proposals: %w", err)
		}
		if err := ph.checkLessons(dbctx, s, now.Time); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("lesson results: %w", err)) // holds up no run
		}
	}
	if !ph.spec.Lessons.On() {
		// Not kept, so the cleanup deletes the task.
		if st := ph.project.Status.Lessons; st != nil {
			st.NextRun = nil
		}
		return settleErr
	}
	name := naming.LessonsTask(ph.project.Name)
	var task *aiv1.AgentTask
	if i := slices.IndexFunc(ph.tasks.Items, func(t aiv1.AgentTask) bool {
		return t.Spec.Type == aiv1.TaskTypeLessons && t.Name == name
	}); i >= 0 {
		task = &ph.tasks.Items[i]
		ph.keep[name] = true
	}
	if s == nil || task != nil && !task.DeletionTimestamp.IsZero() {
		return nil
	}
	task, err := ph.syncLessonsTask(ctx, name, task)
	if err != nil || settleErr != nil {
		return errors.Join(settleErr, err)
	}
	if ph.project.Status.Lessons == nil {
		ph.project.Status.Lessons = &aiv1.LessonsProjectStatus{}
	}
	if recorded, err := ph.recordLessons(ctx, dbctx, s, task, now); err != nil || !recorded {
		return err
	}
	return ph.scheduleLessons(ctx, dbctx, s, task, now)
}

// key is the project's key in the store.
func (p *projectPoll) key() store.ProjectKey {
	return store.ProjectKey{Namespace: p.project.Namespace, Name: p.project.Name}
}

// syncLessonsTask creates the project's Lessons task when task is nil, and
// keeps its owner subjects.
func (ph lessonsPhase) syncLessonsTask(ctx context.Context, name string, task *aiv1.AgentTask) (*aiv1.AgentTask, error) {
	owners := aiv1.LessonsOwners(ph.project, ph.tasks.Items)
	if task == nil {
		t, err := ph.r.newTask(ph.project, name, aiv1.TaskTypeLessons)
		if err != nil {
			return nil, err
		}
		t.Spec.OwnerSubjects = owners
		if err := ph.r.Create(ctx, t); err != nil {
			return nil, fmt.Errorf("creating the task: %w", err)
		}
		log.FromContext(ctx).Info("lessons task created", "task", name)
		ph.keep[name] = true
		return t, nil
	}
	if slices.Equal(task.Spec.OwnerSubjects, owners) {
		return task, nil
	}
	_, err := ph.patchLessonsTask(ctx, task, func(s *aiv1.AgentTaskSpec) { s.OwnerSubjects = owners })
	return task, err
}

// patchLessonsTask writes mutate's change of the task's spec and reports
// whether it did. The cache may be behind the phase's own last write: a
// conflict changes nothing and is no error, the next sync starts again from
// the newer task.
func (ph lessonsPhase) patchLessonsTask(ctx context.Context, task *aiv1.AgentTask, mutate func(*aiv1.AgentTaskSpec)) (bool, error) {
	orig := task.DeepCopy()
	mutate(&task.Spec)
	err := ph.r.Patch(ctx, task, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
	if err == nil {
		return true, nil
	}
	orig.DeepCopyInto(task)
	if apierrors.IsConflict(err) {
		log.FromContext(ctx).V(1).Info("lessons task changed meanwhile, next sync", "task", task.Name)
		return false, nil
	}
	return false, fmt.Errorf("updating the task: %w", err)
}

// recordLessons brings status.lessons up to the task's last run and stores
// its proposals and marks once it ended. The digest in the spec marks a run
// that is not recorded: it goes last, and each step before it can be repeated.
// The status is written after the phase, so all of it that a lost write would
// miss comes from the task again. It reports whether the task is recorded.
func (ph lessonsPhase) recordLessons(ctx, dbctx context.Context, s *store.Store, task *aiv1.AgentTask, now metav1.Time) (bool, error) {
	st, req := ph.project.Status.Lessons, task.Spec.Lessons
	if req == nil {
		return true, nil
	}
	if st.LastRun == nil || st.LastRun.Before(&req.RequestedAt) {
		lessonsStarted(st, req.RequestedAt, "")
	}
	if runBusy(task) {
		return true, nil
	}
	if req.Digest != "" {
		if err := ph.storeLessons(dbctx, s, task, now.Time); err != nil {
			return false, err
		}
	}
	// A look at too little evidence since then has its own outcome.
	if st.LastRun.Equal(&req.RequestedAt) {
		st.LastOutcome = lessonsOutcome(task)
	}
	if req.Digest == "" {
		return true, nil
	}
	log.FromContext(ctx).Info("lessons run recorded", "runRequest", task.Spec.RunRequest, "outcome", lessonsOutcome(task))
	// The run's lessons are due: their counts show what it has seen at once.
	if err := ph.checkLessons(dbctx, s, now.Time); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("lesson results: %w", err)) // the next sync tries again
	}
	return ph.patchLessonsTask(ctx, task, func(s *aiv1.AgentTaskSpec) {
		s.Lessons.Digest, s.Lessons.PastTitles, s.Lessons.Live = "", nil, nil
	})
}

// lessonsResult is the result of the task's last run request, nil when that
// run left none.
func lessonsResult(task *aiv1.AgentTask) *aiv1.LessonsResult {
	if res := task.Status.Lessons; res != nil && res.Request == task.Spec.RunRequest {
		return res
	}
	return nil
}

// storeLessons stores the proposals of the task's last run and what it says
// about the lessons it was asked about. A run without a result has seen
// nothing.
func (ph lessonsPhase) storeLessons(ctx context.Context, s *store.Store, task *aiv1.AgentTask, now time.Time) error {
	res := lessonsResult(task)
	if res == nil {
		return nil
	}
	var digest lessons.Digest
	if err := json.Unmarshal([]byte(task.Spec.Lessons.Digest), &digest); err != nil {
		return fmt.Errorf("reading the digest of the last run: %w", err)
	}
	items := map[string]lessons.Item{}
	for _, it := range digest.Items {
		items[it.Ref] = it
	}
	run := fmt.Sprintf("%s/%d", task.UID, res.Request)
	if _, err := s.InsertLessons(ctx, ph.lessonProposals(run, res, items, now)); err != nil {
		return fmt.Errorf("storing the proposals: %w", err)
	}
	marks := lessonMarks(task.Spec.Lessons.Live, res, items)
	// The run read the same evidence for its proposals and cites what shows
	// their problem.
	proposed, err := s.RunLessons(ctx, ph.key(), run)
	if err != nil {
		return fmt.Errorf("reading the stored proposals: %w", err)
	}
	for _, l := range proposed {
		if len(l.Jobs) == 0 {
			marks = append(marks, store.LessonMarks{Lesson: l.ID})
		}
	}
	since := digest.From
	if n := len(digest.Items); digest.Cut && n > 0 {
		since = digest.Items[n-1].At // the oldest
	}
	if err := s.SaveLessonMarks(ctx, ph.key(), marks, since, task.Spec.Lessons.RequestedAt.Time); err != nil {
		return fmt.Errorf("storing the marks: %w", err)
	}
	return nil
}

// lessonMarks are the marks of a run for each lesson it was asked about, also
// for those it found nothing for.
func lessonMarks(live []aiv1.LiveLesson, res *aiv1.LessonsResult, items map[string]lessons.Item) []store.LessonMarks {
	var out []store.LessonMarks
	for _, l := range live {
		m := store.LessonMarks{Lesson: l.ID}
		for _, r := range res.Recurrences {
			if r.Lesson != l.ID {
				continue
			}
			for _, ref := range r.Refs {
				if it, ok := items[ref]; ok {
					m.Evidence = append(m.Evidence, store.MarkedEvidence{LessonEvidence: lessonEvidence(it), At: it.At})
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// lessonEvidence is an item of the digest as the store keeps it.
func lessonEvidence(it lessons.Item) store.LessonEvidence {
	return store.LessonEvidence{Ref: it.Ref, Kind: it.Kind, Text: it.Text, Milestones: it.Milestones, Issues: it.Issues}
}

// lessonProposals are the proposals of a run as the store keeps them, their
// refs resolved against the items of the run's digest.
func (ph lessonsPhase) lessonProposals(run string, res *aiv1.LessonsResult, items map[string]lessons.Item, now time.Time) []store.Lesson {
	var out []store.Lesson
	for _, p := range res.Proposals {
		l := store.Lesson{Namespace: ph.project.Namespace, Project: ph.project.Name,
			Run: run, CreatedAt: now, ExpiresAt: now.Add(ph.r.HistoryRetention),
			Title: p.Title, Target: string(p.Target), Files: p.Files, Change: p.Change, Why: p.Why, Problem: p.Problem}
		for _, ref := range p.Evidence {
			if it, ok := items[ref]; ok {
				l.Evidence = append(l.Evidence, lessonEvidence(it))
			}
		}
		for _, ref := range p.Jobs {
			if it, ok := items[ref]; ok && it.Kind == store.LessonCIJob {
				l.Jobs = append(l.Jobs, it.Text) // the job's name
			}
		}
		out = append(out, l)
	}
	return out
}

// lessonsOutcome is how the task's last run ended, for status.lessons.
func lessonsOutcome(task *aiv1.AgentTask) string {
	if res := lessonsResult(task); res != nil {
		return lessons.Summary(res)
	}
	out, run := "failed", task.Status.Run
	if why := oneLineText(run.Summary); run.LastResult == aiv1.RunResultFailed && why != "" {
		out += ": " + why
	}
	if run.BlockReason != "" {
		out += " (" + string(run.BlockReason) + ")"
	}
	return textutil.Truncate(out, lessons.MaxOutcome)
}

// lessonsStarted notes a run started at at; the next one is a week later.
func lessonsStarted(st *aiv1.LessonsProjectStatus, at metav1.Time, outcome string) {
	next := metav1.NewTime(at.Add(lessonsEvery))
	st.LastRun, st.NextRun, st.LastOutcome = &at, &next, outcome
}

// firstLessons is when a project without a next run gets it: within
// lessonsSpread, at an offset that is always the same for its name, and not
// before a week after its last run (lessons were switched off and on).
func firstLessons(p store.ProjectKey, last *metav1.Time, now time.Time) time.Time {
	h := fnv.New64a()
	h.Write([]byte(p.Namespace + "/" + p.Name))
	at := now.Add(time.Duration(h.Sum64()%uint64(lessonsSpread/time.Second)) * time.Second) // #nosec G115 -- below 86400
	if last != nil && last.Add(lessonsEvery).After(at) {
		return last.Add(lessonsEvery)
	}
	return at
}

// liveLessons are the lessons whose problem the next run looks for.
func liveLessons(ctx context.Context, s *store.Store, p store.ProjectKey) ([]aiv1.LiveLesson, error) {
	found, err := s.LiveLessons(ctx, p, maxLiveLessons)
	if err != nil {
		return nil, fmt.Errorf("reading the live lessons: %w", err)
	}
	var out []aiv1.LiveLesson
	for _, l := range found {
		// A lesson from before the problem was asked for has only its why.
		out = append(out, aiv1.LiveLesson{ID: l.ID, Title: l.Title, Problem: cmp.Or(l.Problem, l.Why)})
	}
	return out, nil
}

// scheduleLessons requests the next run once it is due, none is going and the
// usage cap does not hold, and answers the task's Desk commands. A Run now
// makes a run due at once, so one the cap holds starts after it. Too little
// evidence counts as a run without one.
func (ph lessonsPhase) scheduleLessons(ctx, dbctx context.Context, s *store.Store, task *aiv1.AgentTask, now metav1.Time) error {
	st := ph.project.Status.Lessons
	if st.NextRun == nil {
		next := metav1.NewTime(firstLessons(ph.key(), st.LastRun, now.Time))
		st.NextRun = &next
	}
	cmds := readLessonsCommands(task, now)
	busy := runBusy(task)
	if cmds.runNow && !busy {
		st.NextRun = &now
	}
	answer := func(reply string) error {
		if len(cmds.answers) == 0 {
			return nil
		}
		_, err := ph.patchLessonsTask(ctx, task, func(s *aiv1.AgentTaskSpec) { cmds.answer(s, reply) })
		return err
	}
	if busy || st.NextRun.After(now.Time) {
		return answer(lessonsRunning)
	}
	if hold, held := ph.project.Status.UsageCapHold(now.Time); held {
		return answer(lessonsHeld(hold))
	}
	digest, err := lessons.Build(dbctx, s, ph.key(), now.Time)
	if errors.Is(err, lessons.ErrNotEnoughEvidence) {
		lessonsStarted(st, now, err.Error())
		return answer(lessonsNotEnough())
	}
	if err != nil {
		return err
	}
	b, err := json.Marshal(digest)
	if err != nil {
		return err
	}
	past, err := s.PastLessonTitles(dbctx, ph.key(), now.Add(-lessons.Window))
	if err != nil {
		return fmt.Errorf("reading the past titles: %w", err)
	}
	live, err := liveLessons(dbctx, s, ph.key())
	if err != nil {
		return err
	}
	requested, err := ph.patchLessonsTask(ctx, task, func(s *aiv1.AgentTaskSpec) {
		s.Lessons = &aiv1.LessonsRequest{Digest: string(b), PastTitles: past, Live: live,
			OperatorTarget: ph.r.LessonsOperatorProject != "", RequestedAt: now}
		s.RunRequest++
		// In one write with the request, so a repeat neither starts a second
		// run nor answers that one is running.
		cmds.answer(s, lessonsRequested)
	})
	if requested {
		lessonsStarted(st, now, "")
		log.FromContext(ctx).Info("lessons run requested", "runRequest", task.Spec.RunRequest, "items", len(digest.Items))
	}
	return err
}

// lessonsDue reports whether the project's lessons need a full sync now, also
// while deliveries arrive (see dependenciesDue): there is no task yet, a Desk
// command waits, a run ended, or the next one is due and may start.
func (r *AgentProjectReconciler) lessonsDue(ctx context.Context, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec, now time.Time) bool {
	if !spec.Lessons.On() || r.lessonStore() == nil {
		return false
	}
	var t aiv1.AgentTask
	if err := r.Get(ctx, types.NamespacedName{Namespace: project.Namespace, Name: naming.LessonsTask(project.Name)}, &t); err != nil {
		return apierrors.IsNotFound(err)
	}
	if len(readLessonsCommands(&t, metav1.Time{}).answers) > 0 {
		return true
	}
	if runBusy(&t) {
		return false
	}
	if t.Spec.Lessons != nil && t.Spec.Lessons.Digest != "" {
		return true
	}
	st := project.Status.Lessons
	if st == nil || st.NextRun == nil {
		return true
	}
	_, held := project.Status.UsageCapHold(now)
	return !held && !st.NextRun.After(now)
}

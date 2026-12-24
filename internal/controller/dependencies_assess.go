package controller

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// assessWait is how long a pending head waits for its pipeline at most.
const assessWait = 30 * time.Minute

// finishedPipeline lists the pipeline statuses an assessment does not wait
// for; manual will not finish by itself.
var finishedPipeline = []string{"success", "failed", "canceled", "skipped", "manual"}

// assessmentDue reports whether a pending entry is assessed now: its
// pipeline finished, it has none, or its head is assessWait old.
func assessmentDue(e aiv1.DependencyEntry, now time.Time) bool {
	return e.PipelineStatus == "" || slices.Contains(finishedPipeline, e.PipelineStatus) ||
		e.HeadSeenAt == nil || now.Sub(e.HeadSeenAt.Time) >= assessWait
}

// runBusy reports whether the task has a run requested or running.
func runBusy(t *aiv1.AgentTask) bool {
	return t.RunPending() || t.Status.Run.ActiveRunRequest > t.Status.Run.ObservedRunRequest
}

// dependenciesWork reports whether the Dependencies task st belongs to has
// something for a full sync to do: an update to finish, a note to post, an
// assessment whose run ended, or a due entry while none is assessing.
func dependenciesWork(t *aiv1.AgentTask, now time.Time) bool {
	st := t.Status.Dependencies
	if st == nil {
		return false
	}
	assessing, due := false, false
	for _, e := range st.Entries {
		if unfinishedUpdate(e) {
			return true
		}
		switch e.State {
		case aiv1.DependencyAssessed:
			if e.NoteID == 0 && e.AssessedSHA == e.HeadSHA {
				return true
			}
		case aiv1.DependencyAssessing:
			assessing = true
		case aiv1.DependencyPending:
			due = due || assessmentDue(e, now)
		}
	}
	if assessing {
		return !runBusy(t)
	}
	return due
}

// dependenciesDue reports whether the project's Dependencies task needs a
// full sync now, also while deliveries arrive: a light poll does not run
// the dependencies phase, and nothing delivers the 30-minute mark or the
// end of an assessment.
func (r *AgentProjectReconciler) dependenciesDue(ctx context.Context, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec, now time.Time) bool {
	if !spec.DependencyUpdates.Enabled {
		return false
	}
	var t aiv1.AgentTask
	if err := r.Get(ctx, types.NamespacedName{Namespace: project.Namespace, Name: naming.DependenciesTask(project.Name)}, &t); err != nil {
		return false
	}
	return dependenciesWork(&t, now)
}

// scheduleAssessment starts the next assessment of the project: one entry
// at a time is assessing. An assessing entry whose run ended without
// writing it becomes notAssessed. Running pipelines of pending entries are
// read again unless listed is set (this sync listed them already).
func (p *projectPoll) scheduleAssessment(ctx context.Context, listed bool) error {
	task := p.depsTask
	if task.Status.Dependencies == nil {
		return nil
	}
	orig := task.DeepCopy()
	st := task.Status.Dependencies
	now := p.r.now()
	if i := slices.IndexFunc(st.Entries, func(e aiv1.DependencyEntry) bool { return e.State == aiv1.DependencyAssessing }); i >= 0 {
		if runBusy(task) {
			return nil
		}
		e := &st.Entries[i]
		e.State, e.Reason = aiv1.DependencyNotAssessed, runEndReason(task.Status.Run)
		log.FromContext(ctx).Info("assessment ended without a result", "mr", e.MR, "reason", e.Reason)
		return p.saveDeps(ctx, orig, "dependencies.recover")
	}
	if !listed {
		p.refreshPipelines(ctx, st, now)
	}
	next := -1
	for i, e := range st.Entries {
		if e.State == aiv1.DependencyPending && assessmentDue(e, now) &&
			(next < 0 || headSeen(e).Before(headSeen(st.Entries[next]))) {
			next = i
		}
	}
	if next < 0 {
		if equalDeps(orig, task) {
			return nil
		}
		return p.saveDeps(ctx, orig, "dependencies.pipelines")
	}
	st.Entries[next].State = aiv1.DependencyAssessing
	if err := p.saveDeps(ctx, orig, "dependencies.assess"); err != nil || task.Status.Dependencies.Entries[next].State != aiv1.DependencyAssessing {
		return err
	}
	before := task.DeepCopy()
	task.Spec.RunRequest++
	if err := p.r.Patch(ctx, task, client.MergeFrom(before)); err != nil {
		return fmt.Errorf("requesting the assessment of !%d: %w", st.Entries[next].MR, err)
	}
	log.FromContext(ctx).Info("assessment requested", "mr", st.Entries[next].MR, "runRequest", task.Spec.RunRequest)
	return nil
}

// refreshPipelines reads again the merge request of each pending entry
// whose head pipeline is still running. A failed read waits for the next
// sync.
func (p *projectPoll) refreshPipelines(ctx context.Context, st *aiv1.DependenciesStatus, now time.Time) {
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.State != aiv1.DependencyPending || assessmentDue(*e, now) {
			continue
		}
		mr, err := p.gl.GetMergeRequest(ctx, p.spec.GitLab.Project, e.MR)
		if err != nil {
			log.FromContext(ctx).Info("reading a dependency update's pipeline", "mr", e.MR, "error", err.Error())
			continue
		}
		if hp := mr.HeadPipeline; mr.SHA == e.HeadSHA && hp != nil && hp.SHA == mr.SHA {
			e.PipelineStatus = hp.Status
		}
	}
}

// runEndReason is why an assessment ended without a result: the run's
// failure or block reason, shortened.
func runEndReason(run aiv1.RunStatus) string {
	reason := "the assessment run ended without a result"
	if run.LastResult == aiv1.RunResultFailed && strings.TrimSpace(run.Summary) != "" {
		reason = "the assessment run failed: " + oneLineText(run.Summary)
	}
	if run.BlockReason != "" {
		reason += " (" + string(run.BlockReason) + ")"
	}
	return textutil.Truncate(reason, 300)
}

// oneLineText joins the lines of s with spaces.
func oneLineText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// headSeen is when e's head was first seen, the zero time when unknown.
func headSeen(e aiv1.DependencyEntry) time.Time {
	if e.HeadSeenAt == nil {
		return time.Time{}
	}
	return e.HeadSeenAt.Time
}

// equalDeps reports whether a and b have the same dependency entries.
func equalDeps(a, b *aiv1.AgentTask) bool {
	return slices.EqualFunc(a.Status.Dependencies.Entries, b.Status.Dependencies.Entries,
		func(x, y aiv1.DependencyEntry) bool {
			return x.PipelineStatus == y.PipelineStatus && x.State == y.State
		})
}

// saveDeps writes the Dependencies task's status changed since orig. The
// runner writes the same entries: a conflict is not an error, the next sync
// starts again from the newer status.
func (p *projectPoll) saveDeps(ctx context.Context, orig *aiv1.AgentTask, source string) error {
	task := p.depsTask
	err := p.r.Status().Patch(ctx, task, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
	if apierrors.IsConflict(err) {
		log.FromContext(ctx).V(1).Info("dependencies status changed meanwhile, next sync", "source", source)
		orig.DeepCopyInto(task)
		return nil
	}
	return p.r.writeFailed(ctx, task, source, err)
}

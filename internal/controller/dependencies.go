package controller

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

// maxDependencyLeft is how many merged or closed merge requests the
// Dependencies task keeps, more only while they are unfinished; the open ones
// get the rest of the maxDependencyEntries the status allows.
const (
	maxDependencyLeft    = 20
	maxDependencyEntries = 200
)

// dependencyCheck is what checkDependencies found: the open matching merge
// requests, the new ones among them and those with a new head.
type dependencyCheck struct {
	Open, New, NewHead int
}

// dependenciesPhase keeps the project's Dependencies task and lists its
// Renovate merge requests when a check is due.
type dependenciesPhase struct {
	*projectPoll
}

func (ph dependenciesPhase) run(ctx context.Context) {
	if err := ph.syncDependenciesTask(ctx); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("dependencies task: %w", err))
		return
	}
	commanded, err := ph.renovateCommands(ctx)
	if err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("renovate commands: %w", err))
	}
	if ph.depsTask == nil {
		return
	}
	due := ph.dependencyCheckDue()
	if due && !commanded {
		if _, err := ph.checkDependencies(ctx); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("dependency updates: %w", err))
			return
		}
	}
	listed := due || commanded
	if err := ph.scheduleAssessment(ctx, listed); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("scheduling an assessment: %w", err))
	}
	if err := ph.postAssessmentNotes(ctx); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("assessment notes: %w", err))
	}
	if err := ph.linkPlans(ctx); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("linking plans to dependency updates: %w", err))
	}
	if err := ph.finishDependencies(ctx); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("finishing dependency updates: %w", err))
	}
	if listed {
		if err := ph.finishOrphans(ctx); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("finishing queued issues of dependency updates: %w", err))
		}
	}
	if err := ph.handOverDependencies(ctx); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("handing over dependency updates: %w", err))
	}
	if err := ph.landDependencies(ctx, listed); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("landing dependency updates: %w", err))
	}
	if err := ph.landPlanned(ctx); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("landing planned dependency updates: %w", err))
	}
}

// dependencyMR reports whether mr is a dependency update of spec: from the
// project itself, not a fork, on the prefix and by one of the authors.
func dependencyMR(spec aiv1.DependencyUpdatesSpec, mr gitlab.MergeRequest) bool {
	return mr.SourceProjectID == mr.ProjectID && spec.Matches(mr.SourceBranch, mr.Author.Username)
}

// syncDependenciesTask keeps the project's one Dependencies task while
// spec.dependencyUpdates is enabled, with the loose issues queue's owners
// (also while the queue is off). Switched off, the task is not kept, so the
// cleanup deletes it.
func (p *projectPoll) syncDependenciesTask(ctx context.Context) error {
	if !p.spec.DependencyUpdates.Enabled {
		return nil
	}
	name := naming.DependenciesTask(p.project.Name)
	owners, subjects := p.spec.LooseIssues.Owners, p.spec.LooseIssues.OwnerSubjects
	if len(owners) == 0 {
		owners = p.owners("")
	}
	var task *aiv1.AgentTask
	for i := range p.tasks.Items {
		if t := &p.tasks.Items[i]; t.Spec.Type == aiv1.TaskTypeDependencies && t.Name == name {
			task = t
		}
	}
	if task == nil {
		t, err := p.r.newTask(p.project, name, aiv1.TaskTypeDependencies)
		if err != nil {
			return err
		}
		t.Spec.Owners, t.Spec.OwnerSubjects = owners, subjects
		if err := p.r.Create(ctx, t); err != nil {
			return fmt.Errorf("creating the dependencies task: %w", err)
		}
		log.FromContext(ctx).Info("dependencies task created", "task", name)
		p.keep[t.Name], p.depsTask = true, t
		return nil
	}
	p.keep[task.Name], p.depsTask = true, task
	if slices.Equal(task.Spec.Owners, owners) && slices.Equal(task.Spec.OwnerSubjects, subjects) {
		return nil
	}
	task.Spec.Owners, task.Spec.OwnerSubjects = owners, subjects
	if err := p.r.Update(ctx, task); err != nil {
		return fmt.Errorf("updating the owners of the dependencies task: %w", err)
	}
	return nil
}

// dependencyCheckDue reports whether this sync lists the merge requests: a
// command or a delivery on a matching branch asked for it, none was listed
// yet, or the last listing is webhook.fallbackInterval old. It takes the
// delivery flag.
func (p *projectPoll) dependencyCheckDue() bool {
	delivered := false
	if p.r.Deliveries != nil {
		delivered = p.r.Deliveries.TakeDependencies(types.NamespacedName{Namespace: p.project.Namespace, Name: p.project.Name})
	}
	st := p.depsTask.Status.Dependencies
	return p.dependencyCheckRequested || delivered || st == nil || st.LastCheck == nil ||
		p.r.now().Sub(st.LastCheck.Time) >= p.spec.Webhook.FallbackInterval.Duration
}

// checkDependencies lists the project's open merge requests and merges the
// matching ones into the Dependencies task's status: a new one or one with a
// new head is pending, one no longer open has left.
func (p *projectPoll) checkDependencies(ctx context.Context) (dependencyCheck, error) {
	var res dependencyCheck
	mrs, err := p.gl.ListOpenMergeRequests(ctx, p.spec.GitLab.Project)
	if err != nil {
		return res, fmt.Errorf("listing open merge requests: %w", err)
	}
	task := p.depsTask
	st := &aiv1.DependenciesStatus{}
	if task.Status.Dependencies != nil {
		st = task.Status.Dependencies.DeepCopy()
	}
	now := metav1.NewTime(p.r.now())
	known := map[int64]aiv1.DependencyEntry{}
	for _, e := range st.Entries {
		known[e.MR] = e
	}
	var open, left []aiv1.DependencyEntry
	listed := map[int64]bool{}
	for _, mr := range mrs {
		if !dependencyMR(p.spec.DependencyUpdates, mr) || listed[mr.IID] {
			continue
		}
		listed[mr.IID] = true
		e, ok := known[mr.IID]
		switch {
		case !ok || e.State == aiv1.DependencyLeft:
			// A reopened merge request starts over like a new one.
			e = aiv1.DependencyEntry{MR: mr.IID, State: aiv1.DependencyPending, HeadSHA: mr.SHA, HeadSeenAt: &now}
			res.New++
		case e.HeadSHA != mr.SHA:
			// The old verdict is for code that is gone; its note stays.
			e = newDependencyHead(e, mr.SHA, &now)
			res.NewHead++
		}
		e.Title, e.Author, e.SourceBranch, e.WebURL = mr.Title, mr.Author.Username, mr.SourceBranch, mr.WebURL
		e.PipelineStatus = ""
		if hp := mr.HeadPipeline; hp != nil && hp.SHA == mr.SHA {
			e.PipelineStatus = hp.Status
		}
		open = append(open, e)
	}
	res.Open = len(open)
	for _, e := range st.Entries {
		if listed[e.MR] {
			continue
		}
		if e.State != aiv1.DependencyLeft {
			e.State, e.LeftAt = aiv1.DependencyLeft, &now
		}
		left = append(left, e)
	}
	slices.SortStableFunc(open, func(a, b aiv1.DependencyEntry) int { return cmp.Compare(b.MR, a.MR) })
	slices.SortStableFunc(left, func(a, b aiv1.DependencyEntry) int { return leftAt(b).Compare(leftAt(a)) })
	left = pruneLeft(left)
	st.Entries = append(open[:min(len(open), maxDependencyEntries-max(len(left), maxDependencyLeft))], left...)
	st.LastCheck = &now
	orig := task.DeepCopy()
	task.Status.Dependencies = st
	return res, p.r.writeFailed(ctx, task, "dependencies.check", p.r.Status().Patch(ctx, task, client.MergeFrom(orig)))
}

// pruneLeft keeps every unfinished entry of left, newest first, and fills up
// with the newest finished ones to maxDependencyLeft. An unfinished one that
// is dropped would leave its queue issue open for good.
func pruneLeft(left []aiv1.DependencyEntry) []aiv1.DependencyEntry {
	free := maxDependencyLeft
	for _, e := range left {
		if unfinishedUpdate(e) {
			free--
		}
	}
	var out []aiv1.DependencyEntry
	for _, e := range left {
		if !unfinishedUpdate(e) {
			if free <= 0 {
				continue
			}
			free--
		}
		out = append(out, e)
	}
	return out
}

// newDependencyHead is old started over for head sha, seen at now. Its
// hand-over carries over (Decision 8): an issue in work goes on from its base
// commit. A waiting entry without an issue loses its reason, as the new head
// is assessed again. A planned entry keeps its plan and milestone.
func newDependencyHead(old aiv1.DependencyEntry, sha string, now *metav1.Time) aiv1.DependencyEntry {
	e := aiv1.DependencyEntry{MR: old.MR, State: aiv1.DependencyPending, HeadSHA: sha, HeadSeenAt: now,
		Issue: old.Issue, HandedOver: old.HandedOver, Handover: old.Handover, WaitingReason: old.WaitingReason, WaitingSince: old.WaitingSince,
		Plan: old.Plan, Milestone: old.Milestone, LandedMR: old.LandedMR, AcceptedBy: old.AcceptedBy, ClosedBy: old.ClosedBy, DismissedAt: old.DismissedAt}
	if e.Handover == aiv1.HandoverWaiting && e.Issue == 0 {
		e.Handover, e.WaitingReason, e.WaitingSince = "", "", nil
	}
	return e
}

// leftAt is when e left, the zero time when it has none.
func leftAt(e aiv1.DependencyEntry) time.Time {
	if e.LeftAt == nil {
		return time.Time{}
	}
	return e.LeftAt.Time
}

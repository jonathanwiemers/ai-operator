package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/lessons"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// lessonResultsTimeout bounds the check of the lessons within
// lessonsDBTimeout, so that a slow one leaves time for a due run.
const lessonResultsTimeout = lessonsDBTimeout / 2

// checkLessons updates the results of the project's lessons that are due. An
// error with one lesson does not hold up the others.
func (ph lessonsPhase) checkLessons(ctx context.Context, s *store.Store, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, lessonResultsTimeout)
	defer cancel()
	if err := ph.r.recordBuiltInPrompts(ctx, s, now); err != nil {
		return fmt.Errorf("recording the built-in prompts: %w", err)
	}
	due, err := s.DueLessons(ctx, ph.key(), now)
	if err != nil {
		return fmt.Errorf("reading the due lessons: %w", err)
	}
	var errs []error
	for _, l := range due {
		res, err := lessonResult(ctx, s, l, now)
		if err == nil {
			err = s.SaveLessonResult(ctx, ph.key(), l.ID, res)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("checking lesson %d: %w", l.ID, err))
		}
		if ctx.Err() != nil {
			break // the rest would fail alike
		}
	}
	return errors.Join(errs...)
}

// recordBuiltInPrompts records the prompts this operator runs with, once per
// start: they change with its release only.
func (r *AgentProjectReconciler) recordBuiltInPrompts(ctx context.Context, s *store.Store, now time.Time) error {
	r.promptsMu.Lock()
	defer r.promptsMu.Unlock()
	if r.promptsRecorded {
		return nil
	}
	if err := s.RecordBuiltInPrompts(ctx, r.BuiltInPrompts, now); err != nil {
		return err
	}
	r.promptsRecorded = true
	return nil
}

// lessonResult is the result of lesson l at now. An open proposal has the
// count before now only, and no verdict.
func lessonResult(ctx context.Context, s *store.Store, l store.Lesson, now time.Time) (store.LessonResult, error) {
	res := store.LessonResult{CheckedAt: &now}
	accepted := l.State == store.LessonAccepted
	if accepted {
		var err error
		if res.LandedAt, res.LiveAt, err = lessonLife(ctx, s, l, now); err != nil {
			return res, err
		}
	}
	span := lessons.Span{Landed: res.LandedAt, Live: res.LiveAt, Now: now}
	var verdict lessons.Verdict
	if res.LiveAt != nil {
		end := res.LiveAt.Add(lessons.ResultFor)
		undone, err := lessonUndone(ctx, s, l, now)
		if err != nil {
			return res, err
		}
		if undone != nil && undone.Before(end) {
			end = *undone
		}
		span.End = &end
		if !now.Before(end) {
			res.FinalAt = &end
		}
	}
	count := countLessonJobs
	if len(l.Jobs) == 0 {
		count = countLessonMilestones
	}
	if accepted || len(l.Jobs) > 0 {
		var counts lessons.Counts
		var err error
		if counts, verdict, err = count(ctx, s, l, span); err != nil {
			return res, err
		}
		if res.Counts, err = json.Marshal(counts); err != nil {
			return res, err
		}
	}
	if accepted {
		res.Verdict = string(verdict)
	}
	return res, nil
}

// lessonLife returns when the lesson's issue landed and when the lesson was
// live, nil until then. What an earlier check found stays, also when its event
// expired.
func lessonLife(ctx context.Context, s *store.Store, l store.Lesson, now time.Time) (landed, live *time.Time, err error) {
	landed, live = l.LandedAt, l.LiveAt
	if landed == nil {
		in := store.ProjectKey{Namespace: l.IssueNamespace, Name: l.IssueProject}
		if landed, err = s.LessonLanded(ctx, in, l.IssueIID, now); err != nil {
			return nil, nil, fmt.Errorf("reading its landing: %w", err)
		}
	}
	switch {
	case landed == nil || live != nil:
	case l.Target == string(aiv1.LessonTargetOperator):
		// A built-in prompt needs a release of the operator on top.
		if live, err = s.PromptChangedAfter(ctx, lessons.Prompts(l.Files), *landed); err != nil {
			return nil, nil, fmt.Errorf("reading the change of its prompt: %w", err)
		}
	default:
		live = landed
	}
	return landed, live, nil
}

// lessonUndone returns when the issue that takes the lesson back landed, nil
// without one or until then.
func lessonUndone(ctx context.Context, s *store.Store, l store.Lesson, now time.Time) (*time.Time, error) {
	if l.UndoIID == 0 {
		return nil, nil
	}
	at, err := s.LessonLanded(ctx, store.ProjectKey{Namespace: l.UndoNamespace, Name: l.UndoProject}, l.UndoIID, now)
	if err != nil {
		return nil, fmt.Errorf("reading the landing of its undo: %w", err)
	}
	return at, nil
}

// countLessonJobs counts the merged issues of the lesson's own project in
// which one of its CI jobs failed.
func countLessonJobs(ctx context.Context, s *store.Store, l store.Lesson, span lessons.Span) (lessons.Counts, lessons.Verdict, error) {
	from := span.Now
	if span.Landed != nil {
		from = *span.Landed
	}
	// The longest window before the landing also covers the chart's weeks.
	from = from.AddDate(0, 0, -slices.Max(lessons.IssueWindows))
	issues, err := s.LessonIssues(ctx, store.ProjectKey{Namespace: l.Namespace, Name: l.Project}, l.Jobs, from, span.Now)
	if err != nil {
		return lessons.Counts{}, "", fmt.Errorf("counting its CI jobs: %w", err)
	}
	obs := make([]lessons.Observation, 0, len(issues))
	for _, i := range issues {
		obs = append(obs, lessons.Observation{Started: i.Started, Case: i.Failed})
	}
	counts, verdict := lessons.Count(lessons.Issues, lessons.IssueWindows, span, obs)
	return counts, verdict, nil
}

// countLessonMilestones counts the milestones of the lesson's own project that
// a weekly run has seen, by what the runs marked and the lesson cites.
func countLessonMilestones(ctx context.Context, s *store.Store, l store.Lesson, span lessons.Span) (lessons.Counts, lessons.Verdict, error) {
	seen, err := s.LessonMilestones(ctx, l, span.Now)
	if err != nil {
		return lessons.Counts{}, "", fmt.Errorf("counting its milestones: %w", err)
	}
	obs := make([]lessons.Observation, 0, len(seen))
	for _, m := range seen {
		obs = append(obs, lessons.Observation{Started: m.Started, Case: m.Case})
	}
	counts, verdict := lessons.Count(lessons.Milestones, lessons.MilestoneWindows, span, obs)
	return counts, verdict, nil
}

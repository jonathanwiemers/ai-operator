package ui

import (
	"context"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/lessons"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// lessonChangeTitle cuts the title of another lesson in a row, in characters.
const lessonChangeTitle = 80

// lessonSpans are the times the live ones of ls are measured in: until their
// result is final, or now.
func lessonSpans(ls []store.Lesson, now time.Time) []store.LessonSpan {
	var out []store.LessonSpan
	for _, l := range ls {
		if l.LiveAt == nil {
			continue
		}
		span := store.LessonSpan{ID: l.ID, Project: store.ProjectKey{Namespace: l.Namespace, Name: l.Project}, Live: *l.LiveAt, End: now}
		if end := l.LiveAt.Add(lessons.ResultFor); end.Before(now) {
			span.End = end
		}
		if l.FinalAt != nil {
			span.End = *l.FinalAt
		}
		if l.Target == string(aiv1.LessonTargetOperator) {
			span.Prompts = lessons.Prompts(l.Files)
		}
		out = append(out, span)
	}
	return out
}

func lessonChanged(c store.LessonChanges) *LessonChanged {
	out := &LessonChanged{Items: make([]LessonChange, 0, len(c.Items)), More: c.More}
	for _, i := range c.Items {
		i.Title = truncateRunes(i.Title, lessonChangeTitle)
		out.Items = append(out.Items, LessonChange(i))
	}
	return out
}

// addRunCosts sets the cost of the last run of each project that had one.
func addRunCosts(ctx context.Context, st lessonReader, projects []LessonProject) error {
	since := map[store.ProjectKey]time.Time{}
	for _, p := range projects {
		if p.LastRun != nil {
			since[store.ProjectKey{Namespace: p.Namespace, Name: p.Name}] = p.LastRun.Time
		}
	}
	costs, err := st.LessonRunCosts(ctx, since)
	if err != nil {
		return err
	}
	for i, p := range projects {
		if cost, ok := costs[store.ProjectKey{Namespace: p.Namespace, Name: p.Name}]; ok {
			projects[i].LastCostUSD = &cost
		}
	}
	return nil
}

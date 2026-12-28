package ui

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// The views of the Lessons page, as ?view= names them. Without one the list
// is the one from before the views, which the page still reads.
const (
	lessonsDecide  = "decide"
	lessonsResults = "results"
)

// lessonPageQuery is which proposals GET /api/v1/lessons was asked for.
type lessonPageQuery struct {
	view string
	// before is the cursor of the list without a view, after the one of the
	// results.
	before int64
	after  store.LessonCursor
	// wanted is the proposal the results go on to, 0 for none.
	wanted int64
}

// readLessonPage reads ?view=, ?before= and ?lesson=, or says what is wrong
// with them.
func readLessonPage(q url.Values) (p lessonPageQuery, problem string) {
	const badCursor = "before must be the older cursor of a page"
	p.view = q.Get("view")
	before, ok := q.Get("before"), true
	switch p.view {
	case "":
		if before != "" {
			if p.before, ok = positiveID(before); !ok {
				return p, badCursor
			}
		}
	case lessonsDecide:
		if before != "" {
			return p, "the view decide has one page"
		}
	case lessonsResults:
		if before != "" {
			if p.after, ok = parseLessonCursor(before); !ok {
				return p, badCursor
			}
		}
		if id := q.Get("lesson"); id != "" {
			if p.wanted, ok = positiveID(id); !ok {
				return p, "lesson must be the id of a lesson"
			}
		}
	default:
		return p, "view must be decide or results"
	}
	return p, ""
}

func positiveID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}

// lessonCursor writes the cursor of the results, <rank>-<id>.
func lessonCursor(c store.LessonCursor) string { return fmt.Sprintf("%d-%d", c.Rank, c.ID) }

func parseLessonCursor(s string) (store.LessonCursor, bool) {
	rank, id, _ := strings.Cut(s, "-")
	r, rankOK := positiveID(rank)
	n, idOK := positiveID(id)
	if !rankOK || !idOK || r > store.MaxLessonRank {
		return store.LessonCursor{}, false
	}
	return store.LessonCursor{Rank: int(r), ID: n}, true
}

// read reads the page of the projects' proposals and its older cursor, ""
// at the end.
func (p lessonPageQuery) read(ctx context.Context, st lessonReader, projects []store.ProjectKey) ([]store.Lesson, string, error) {
	if p.view == lessonsResults {
		found, older, err := st.LessonResults(ctx, projects, p.after, p.wanted, lessonPage)
		if err != nil || older == nil {
			return found, "", err
		}
		return found, lessonCursor(*older), nil
	}
	var open []store.Lesson
	if p.before == 0 {
		var err error
		if open, err = st.OpenLessons(ctx, projects); err != nil || p.view == lessonsDecide {
			return open, "", err
		}
	}
	decided, err := st.DecidedLessons(ctx, projects, p.before, lessonPage+1)
	if err != nil {
		return nil, "", err
	}
	older := ""
	if len(decided) > lessonPage {
		decided = decided[:lessonPage]
		older = strconv.FormatInt(decided[lessonPage-1].ID, 10)
	}
	return append(open, decided...), older, nil
}

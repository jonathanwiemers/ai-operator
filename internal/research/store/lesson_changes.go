package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// maxLessonChanges is how many changes LessonChanges returns per lesson.
	maxLessonChanges = 10
	// lessonChangesBefore is how long before a lesson was live they begin.
	lessonChangesBefore = 7 * 24 * time.Hour
)

// The kinds of a LessonChange.
const (
	LessonChangeLesson = "lesson"
	LessonChangePrompt = "prompt"
	LessonChangeModel  = "model"
)

// LessonSpan is the time a live lesson of a project is measured in. Prompts
// are the roles whose built-in prompt it changes itself.
type LessonSpan struct {
	ID      int64
	Project ProjectKey
	Live    time.Time
	End     time.Time
	Prompts []string
}

// LessonChange is something else that started in a lesson's project: another
// lesson (LessonID, Title; untrusted), another built-in prompt for Role, or
// the first call of Role with Model.
type LessonChange struct {
	Kind     string
	At       time.Time
	LessonID int64
	Title    string
	Role     string
	Model    string
}

// LessonChanges are the oldest changes in the time of a lesson, and how many
// more there are.
type LessonChanges struct {
	Items []LessonChange
	More  int64
}

// LessonChanges returns what else started in the projects of the lessons,
// from 7 days before each was live to its end, by lesson. One without a
// change is not in it. The first prompt known of a role is no change. What
// the lesson itself changed is left out: its row, and its own prompts at the
// time it was live. Calls of the research pages do not count.
func (s *Store) LessonChanges(ctx context.Context, spans []LessonSpan) (map[int64]LessonChanges, error) {
	if len(spans) == 0 {
		return nil, nil
	}
	var ids []int64
	var nss, names, prompts []string
	var starts, lives, ends []time.Time
	for _, l := range spans {
		ids, nss, names = append(ids, l.ID), append(nss, l.Project.Namespace), append(names, l.Project.Name)
		starts, lives, ends = append(starts, l.Live.Add(-lessonChangesBefore)), append(lives, l.Live), append(ends, l.End)
		prompts = append(prompts, strings.Join(l.Prompts, ","))
	}
	rows, _ := s.pool.Query(ctx, `WITH l AS (
			SELECT * FROM unnest($1::bigint[], $2::text[], $3::text[], $4::timestamptz[], $5::timestamptz[], $6::timestamptz[], $7::text[])
				AS l (id, namespace, project, start, live, stop, prompts)
		), models AS (
			SELECT namespace, project, role, model, min(at) AS at FROM agent_calls
			WHERE (namespace, project) IN (SELECT namespace, project FROM l) AND at <= (SELECT max(stop) FROM l)
				AND kind <> 'research' AND role <> '' AND model <> ''
			GROUP BY namespace, project, role, model
		), changes AS (
			SELECT l.id, 'lesson' AS kind, o.live_at AS at, o.id AS lesson_id, o.title, '' AS role, '' AS model
			FROM l JOIN lesson_proposals o USING (namespace, project)
			WHERE o.id <> l.id AND o.live_at BETWEEN l.start AND l.stop
			UNION ALL
			SELECT l.id, 'prompt', b.since, 0, '', b.role, ''
			FROM l JOIN builtin_prompts b ON b.since BETWEEN l.start AND l.stop
			WHERE NOT (b.since = l.live AND b.role = ANY(string_to_array(l.prompts, ',')))
				AND EXISTS (SELECT FROM builtin_prompts e WHERE e.role = b.role AND e.since < b.since)
			UNION ALL
			SELECT l.id, 'model', m.at, 0, '', m.role, m.model
			FROM l JOIN models m USING (namespace, project) WHERE m.at BETWEEN l.start AND l.stop
		), ranked AS (
			SELECT *, row_number() OVER (PARTITION BY id ORDER BY at, kind, lesson_id, role, model) AS n,
				count(*) OVER (PARTITION BY id) AS total
			FROM changes
		)
		SELECT id, total, kind, at, lesson_id, title, role, model FROM ranked WHERE n <= $8 ORDER BY id, n`,
		ids, nss, names, starts, lives, ends, prompts, maxLessonChanges)
	out := map[int64]LessonChanges{}
	var id, total int64
	var c LessonChange
	_, err := pgx.ForEachRow(rows, []any{&id, &total, &c.Kind, &c.At, &c.LessonID, &c.Title, &c.Role, &c.Model}, func() error {
		items := append(out[id].Items, c)
		out[id] = LessonChanges{Items: items, More: total - int64(len(items))}
		return nil
	})
	return out, err
}

// LessonRunCosts sums the known cost in USD of the projects' lessons calls
// since each one's time, the start of its last run. A project without such a
// call, or with unknown costs only, is not in it.
func (s *Store) LessonRunCosts(ctx context.Context, since map[ProjectKey]time.Time) (map[ProjectKey]float64, error) {
	if len(since) == 0 {
		return nil, nil
	}
	var nss, names []string
	var starts []time.Time
	for p, at := range since {
		nss, names, starts = append(nss, p.Namespace), append(names, p.Name), append(starts, at)
	}
	rows, _ := s.pool.Query(ctx, `SELECT c.namespace, c.project, sum(c.cost_usd)::float8
		FROM unnest($1::text[], $2::text[], $3::timestamptz[]) AS p (namespace, project, since)
			JOIN agent_calls c ON c.namespace = p.namespace AND c.project = p.project AND c.at >= p.since
		WHERE c.kind = 'lessons' AND c.cost_usd IS NOT NULL
		GROUP BY c.namespace, c.project`, nss, names, starts)
	out := map[ProjectKey]float64{}
	var p ProjectKey
	var cost float64
	_, err := pgx.ForEachRow(rows, []any{&p.Namespace, &p.Name, &cost}, func() error {
		out[p] = cost
		return nil
	})
	return out, err
}

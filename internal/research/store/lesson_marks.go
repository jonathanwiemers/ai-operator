package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// LiveLessons returns the project's lessons that the weekly run counts, newest
// first and at most limit: accepted, live, without CI jobs, and with a result
// that is not final.
func (s *Store) LiveLessons(ctx context.Context, p ProjectKey, limit int) ([]Lesson, error) {
	rows, _ := s.pool.Query(ctx, `SELECT `+lessonColumns+` FROM lesson_proposals
		WHERE namespace = $1 AND project = $2 AND state = 'accepted' AND live_at IS NOT NULL AND final_at IS NULL
			AND cardinality(jobs) = 0
		ORDER BY id DESC LIMIT $3`, p.Namespace, p.Name, limit)
	return pgx.CollectRows(rows, pgx.RowToStructByName[Lesson])
}

// MarkedEvidence is an item of a digest that shows a lesson's problem, with
// the item's time. Its ref is of the digest of the run that marked it.
type MarkedEvidence struct {
	LessonEvidence
	At time.Time `json:"at"`
}

// LessonMarks is what a run says about a lesson it was asked about: the
// evidence that shows its problem, none when the run found none.
type LessonMarks struct {
	Lesson   int64
	Evidence []MarkedEvidence
}

// LessonMilestone is a finished milestone as an observation for a lesson
// without CI jobs: when it started, and whether the lesson's problem came up
// in it.
type LessonMilestone struct {
	Started time.Time
	Case    bool
}

// RunLessons returns the project's lessons that the run proposed.
func (s *Store) RunLessons(ctx context.Context, p ProjectKey, run string) ([]Lesson, error) {
	rows, _ := s.pool.Query(ctx, `SELECT `+lessonColumns+` FROM lesson_proposals
		WHERE namespace = $1 AND project = $2 AND run = $3 ORDER BY id`, p.Namespace, p.Name, run)
	return pgx.CollectRows(rows, pgx.RowToStructByName[Lesson])
}

// SaveLessonMarks stores what a run requested at at says about the project's
// lessons, in one transaction; ids of other projects are skipped. Each marked
// item goes to every milestone it comes from, unless that has one of the same
// kind and text, compared without case. The run has seen the milestones that
// started at since or later and were done before at; one that an earlier run
// has seen keeps its time. So a repeat changes nothing. The lessons are due
// for their next check at once.
func (s *Store) SaveLessonMarks(ctx context.Context, p ProjectKey, marks []LessonMarks, since, at time.Time) error {
	if len(marks) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	ids := make([]int64, 0, len(marks))
	for _, m := range marks {
		ids = append(ids, m.Lesson)
		for _, e := range m.Evidence {
			item, err := json.Marshal(e)
			if err != nil {
				return err
			}
			b.Queue(`INSERT INTO lesson_milestones AS m (lesson_id, milestone_iid, evidence)
				SELECT DISTINCT l.id, iid, jsonb_build_array($4::jsonb) FROM lesson_proposals l, unnest($5::bigint[]) AS iid
				WHERE l.namespace = $1 AND l.project = $2 AND l.id = $3
				ON CONFLICT (lesson_id, milestone_iid) DO UPDATE SET evidence = m.evidence || EXCLUDED.evidence
				WHERE NOT EXISTS (SELECT FROM jsonb_array_elements(m.evidence) AS old
					WHERE old->>'kind' = $4::jsonb->>'kind' AND lower(old->>'text') = lower($4::jsonb->>'text'))`,
				p.Namespace, p.Name, m.Lesson, item, e.Milestones)
		}
	}
	b.Queue(`INSERT INTO lesson_milestones AS old (lesson_id, milestone_iid, seen_at)
		SELECT l.id, m.iid, $5 FROM lesson_proposals l JOIN desk_milestones m USING (namespace, project)
		WHERE l.namespace = $1 AND l.project = $2 AND l.id = ANY($3) AND m.started_at >= $4 AND m.done_at < $5
		ON CONFLICT (lesson_id, milestone_iid) DO UPDATE SET seen_at = EXCLUDED.seen_at WHERE old.seen_at IS NULL`,
		p.Namespace, p.Name, ids, since, at)
	b.Queue(`UPDATE lesson_proposals SET checked_at = NULL
		WHERE namespace = $1 AND project = $2 AND id = ANY($3) AND final_at IS NULL`, p.Namespace, p.Name, ids)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tx.SendBatch(ctx, b).Close() })
}

// LessonMilestones returns the milestones of lesson l's project that a run has
// seen for it, by their start. A milestone is a case when a run marked
// evidence in it or the lesson cites it.
func (s *Store) LessonMilestones(ctx context.Context, l Lesson, now time.Time) ([]LessonMilestone, error) {
	cited := []int64{}
	for _, e := range l.Evidence {
		cited = append(cited, e.Milestones...)
	}
	rows, _ := s.pool.Query(ctx, `SELECT m.started_at, lm.evidence <> '[]' OR m.iid = ANY($4)
		FROM lesson_milestones lm JOIN desk_milestones m ON m.iid = lm.milestone_iid
		WHERE m.namespace = $1 AND m.project = $2 AND lm.lesson_id = $3 AND lm.seen_at IS NOT NULL
			AND m.started_at IS NOT NULL AND m.expires_at > $5
		ORDER BY m.started_at, m.iid`, l.Namespace, l.Project, l.ID, cited, now)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[LessonMilestone])
}

// maxLessonMarks is how many marked items LessonMarked returns per lesson.
const maxLessonMarks = 20

// LessonMarked returns the evidence the runs marked for the lessons, by
// lesson: newest first, at most 20 each. Items of the same kind and text,
// compared without case, are one: the newest, with the milestones and issues
// of all of them. A lesson without a mark is not in it.
func (s *Store) LessonMarked(ctx context.Context, lessons []int64) (map[int64][]LessonEvidence, error) {
	if len(lessons) == 0 {
		return nil, nil
	}
	rows, _ := s.pool.Query(ctx, `WITH marks AS (
			SELECT m.lesson_id, m.milestone_iid, e.item, (e.item->>'at')::timestamptz AS at, i.iid AS issue
			FROM lesson_milestones m CROSS JOIN jsonb_array_elements(m.evidence) AS e (item)
				LEFT JOIN LATERAL jsonb_array_elements_text(
					CASE jsonb_typeof(e.item->'issues') WHEN 'array' THEN e.item->'issues' ELSE '[]' END) AS i (iid) ON true
			WHERE m.lesson_id = ANY($1)
		), items AS (
			SELECT lesson_id, (array_agg(item ORDER BY at DESC, milestone_iid DESC))[1] AS item, max(at) AS at,
				array_agg(DISTINCT milestone_iid) AS milestones,
				coalesce(array_agg(DISTINCT issue::bigint) FILTER (WHERE issue IS NOT NULL), '{}') AS issues
			FROM marks GROUP BY lesson_id, item->>'kind', lower(item->>'text')
		), ranked AS (
			SELECT *, row_number() OVER (PARTITION BY lesson_id ORDER BY at DESC, item->>'kind', item->>'text') AS n FROM items
		)
		SELECT lesson_id, item->>'ref', item->>'kind', item->>'text', milestones, issues
		FROM ranked WHERE n <= $2 ORDER BY lesson_id, n`, lessons, maxLessonMarks)
	out := map[int64][]LessonEvidence{}
	for rows.Next() {
		var id int64
		var e LessonEvidence // new slices for each row
		if err := rows.Scan(&id, &e.Ref, &e.Kind, &e.Text, &e.Milestones, &e.Issues); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = append(out[id], e)
	}
	return out, rows.Err()
}

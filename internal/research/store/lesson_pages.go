package store

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// The decided proposals as the Desk's results: ordered by verdict.

// maxLessonResults is how many proposals LessonResults returns at most when
// it reads on to a wanted one.
const maxLessonResults = 200

// lessonRank orders the decided proposals: got worse, helped, no clear
// change, too early, not live yet (also one without a check), dismissed,
// expired.
const lessonRank = `CASE state WHEN 'dismissed' THEN 6 WHEN 'expired' THEN 7 ELSE
	CASE verdict WHEN 'gotWorse' THEN 1 WHEN 'helped' THEN 2 WHEN 'noChange' THEN 3 WHEN 'tooEarly' THEN 4 ELSE 5 END END`

// MaxLessonRank is the highest rank of a LessonCursor.
const MaxLessonRank = 7

// LessonCursor is a proposal's place in LessonResults: its rank by verdict,
// from 1, and its ID. The zero value is the start.
type LessonCursor struct {
	Rank int
	ID   int64
}

// LessonNumbers is how many proposals are open, and how many are decided.
type LessonNumbers struct {
	Open    int64
	Decided int64
}

// LessonResults returns the decided proposals of the projects after the
// cursor after, by verdict (lessonRank) and newest first within one, at most
// limit. When the proposal wanted (0: none) comes later, the page goes on
// until it holds it, at most 200 rows. The cursor returned is the next
// page's, nil at the end.
func (s *Store) LessonResults(ctx context.Context, projects []ProjectKey, after LessonCursor, wanted int64, limit int) ([]Lesson, *LessonCursor, error) {
	nss, names := split(projects)
	rows, _ := s.pool.Query(ctx, `WITH r AS MATERIALIZED (
			SELECT id, rank FROM (SELECT id, `+lessonRank+` AS rank FROM lesson_proposals
				WHERE state <> 'open' AND (namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[]))) d
			WHERE (rank, -id) > ($3::int, -$4::bigint)
		), page AS (
			SELECT id, rank FROM r ORDER BY rank, id DESC
			LIMIT least(greatest($6::bigint, (SELECT count(*) FROM r JOIN r w ON (r.rank, -r.id) <= (w.rank, -w.id) WHERE w.id = $5)),
				`+strconv.Itoa(maxLessonResults)+`)
		)
		SELECT `+lessonColumns+`, rank, (SELECT count(*) FROM r) > (SELECT count(*) FROM page) AS more
		FROM page JOIN lesson_proposals USING (id) ORDER BY rank, id DESC`,
		nss, names, after.Rank, after.ID, wanted, limit)
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[struct {
		Lesson
		Rank int
		More bool
	}])
	if err != nil || len(found) == 0 {
		return nil, nil, err
	}
	out := make([]Lesson, 0, len(found))
	for _, f := range found {
		out = append(out, f.Lesson)
	}
	if last := found[len(found)-1]; last.More {
		return out, &LessonCursor{Rank: last.Rank, ID: last.ID}, nil
	}
	return out, nil, nil
}

// LessonNumbers counts the proposals of the projects.
func (s *Store) LessonNumbers(ctx context.Context, projects []ProjectKey) (LessonNumbers, error) {
	nss, names := split(projects)
	rows, _ := s.pool.Query(ctx, `SELECT count(*) FILTER (WHERE state = 'open') AS open, count(*) FILTER (WHERE state <> 'open') AS decided
		FROM lesson_proposals WHERE (namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[]))`, nss, names)
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[LessonNumbers])
}

package store

import (
	"context"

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

package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// lessonCheckEvery is the least time between two checks of a lesson.
const lessonCheckEvery = time.Hour

// LessonResult is what the operator found out about a lesson: when its issue
// landed, when it was live, its verdict and counts (a lessons.Verdict and
// lessons.Counts, "" and nil without one), and when it was last checked. Once
// FinalAt is set, the end of its count, the result stays as it is.
type LessonResult struct {
	LandedAt  *time.Time
	LiveAt    *time.Time
	Verdict   string
	Counts    json.RawMessage
	CheckedAt *time.Time
	FinalAt   *time.Time
}

// RecordBuiltInPrompts adds a row for each role whose built-in prompt has
// another hash than the role's newest row, as changed at now. hashes are by
// role.
func (s *Store) RecordBuiltInPrompts(ctx context.Context, hashes map[string]string, now time.Time) error {
	var roles, values []string
	for role, hash := range hashes {
		roles, values = append(roles, role), append(values, hash)
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO builtin_prompts (role, hash, since)
		SELECT n.role, n.hash, $3 FROM unnest($1::text[], $2::text[]) AS n (role, hash)
		WHERE n.hash IS DISTINCT FROM
			(SELECT b.hash FROM builtin_prompts b WHERE b.role = n.role ORDER BY b.since DESC LIMIT 1)`,
		roles, values, now)
	return err
}

// PromptChangedAfter returns the first time after at from which on the
// operator ran with another built-in prompt for one of the roles, nil while
// there is none.
func (s *Store) PromptChangedAfter(ctx context.Context, roles []string, at time.Time) (*time.Time, error) {
	rows, _ := s.pool.Query(ctx, `SELECT min(since) FROM builtin_prompts WHERE role = ANY($1) AND since > $2`, roles, at)
	return pgx.CollectExactlyOneRow(rows, pgx.RowTo[*time.Time])
}

// DueLessons returns the project's lessons whose result is not final and was
// not checked within the last hour, the longest unchecked first: the accepted
// ones, and the open proposals that name CI jobs. An accept without its issue
// is only a claim, which can still be given back, so it is not due.
func (s *Store) DueLessons(ctx context.Context, p ProjectKey, now time.Time) ([]Lesson, error) {
	rows, _ := s.pool.Query(ctx, `SELECT `+lessonColumns+` FROM lesson_proposals
		WHERE namespace = $1 AND project = $2 AND final_at IS NULL AND (checked_at IS NULL OR checked_at <= $3)
			AND (state = 'accepted' AND issue_url <> '' OR state = 'open' AND cardinality(jobs) > 0)
		ORDER BY checked_at NULLS FIRST, id`, p.Namespace, p.Name, now.Add(-lessonCheckEvery))
	return pgx.CollectRows(rows, pgx.RowToStructByName[Lesson])
}

// SaveLessonResult stores the result of the project's lesson id. A final one
// stays as it is.
func (s *Store) SaveLessonResult(ctx context.Context, p ProjectKey, id int64, r LessonResult) error {
	_, err := s.pool.Exec(ctx, `UPDATE lesson_proposals
		SET landed_at = $4, live_at = $5, verdict = $6, counts = $7, checked_at = $8, final_at = $9
		WHERE id = $1 AND namespace = $2 AND project = $3 AND final_at IS NULL`,
		id, p.Namespace, p.Name, r.LandedAt, r.LiveAt, r.Verdict, r.Counts, r.CheckedAt, r.FinalAt)
	return err
}

package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// LessonIssueStart is a merged issue as an observation for a lesson that names CI
// jobs: when its first implement call started, and whether one of the jobs
// ever failed in it.
type LessonIssueStart struct {
	Started time.Time
	Failed  bool
}

// lessonIssuesSQL is LessonIssues's query. It starts from the calls since
// from, so an issue with an earlier one has to be taken out again.
func lessonIssuesSQL(p ProjectKey, jobs []string, from, now time.Time) costStmt {
	const (
		calls  = `FROM agent_calls WHERE namespace = $1 AND project = $2 AND kind = 'implement' AND expires_at > $5`
		events = `FROM history_events WHERE namespace = $1 AND project = $2 AND issue_iid = s.issue_iid AND expires_at > $5`
	)
	return costStmt{`WITH s AS MATERIALIZED (
			SELECT issue_iid, min(at) AS at ` + calls + ` AND at >= $4 AND issue_iid > 0 GROUP BY issue_iid
		)
		SELECT s.at, EXISTS (SELECT 1 FROM (SELECT data->'failedJobs' AS jobs ` + events + `
					AND kind = 'ci' AND data->>'state' IN ('Failed', 'Fixing')) e,
				jsonb_array_elements_text(CASE jsonb_typeof(e.jobs) WHEN 'array' THEN e.jobs ELSE '[]' END) AS job
			WHERE lower(btrim(job)) IN (SELECT lower(btrim(j)) FROM unnest($3::text[]) AS j))
		FROM s
		WHERE NOT EXISTS (SELECT 1 ` + calls + ` AND at < $4 AND issue_iid = s.issue_iid)
			AND EXISTS (SELECT 1 ` + events + ` AND ` + lessonLanded + `)
		ORDER BY s.at, s.issue_iid`,
		[]any{p.Namespace, p.Name, jobs, from, now}}
}

// LessonIssues returns the project's merged issues whose first implement call
// started at from or later, by that start, each once. An issue merged by hand
// counts as in LessonLanded. Job names are compared without case and outer
// spaces, as LessonEvidence groups them.
func (s *Store) LessonIssues(ctx context.Context, p ProjectKey, jobs []string, from, now time.Time) ([]LessonIssueStart, error) {
	st := lessonIssuesSQL(p, jobs, from, now)
	rows, _ := s.pool.Query(ctx, st.sql, st.args...)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[LessonIssueStart])
}

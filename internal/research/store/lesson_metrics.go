package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// The figures of a lesson proposal's metric before its accept and after its
// issue landed. Both are of the issues merged in a range, each measured
// whole, as FlowInRange does, so they can be compared.

// LessonBaselineFor is how long before the accept the baseline looks back.
const LessonBaselineFor = 30 * 24 * time.Hour

// The metrics of a proposal, as the CRD's LessonMetric names them.
const (
	lessonBlockingFindings = "blockingFindingsPerIssue"
	lessonReviewCalls      = "reviewCallsPerIssue"
	lessonFixCalls         = "fixCallsPerIssue"
	lessonNeedsInput       = "needsInputPerMilestone"
	lessonOwnerCases       = "ownerCasesPerMilestone"
	lessonCostPerLine      = "costPerMergedLine"
)

// LessonFigure is a metric over the issues merged in a range, and a
// proposal's stored baseline. Value is nil when there is nothing to divide
// by. Issues and Milestones are how many are behind it; issues without a
// milestone add none.
type LessonFigure struct {
	Value      *float64 `json:"value,omitempty"`
	Issues     int64    `json:"issues"`
	Milestones int64    `json:"milestones"`
}

// lessonFigureParts are the numerator and the denominator of each metric over
// the rows merged (issue_iid, milestone_iid) and calls (kind, cost_usd,
// lines).
var lessonFigureParts = map[string][2]string{
	lessonBlockingFindings: {`(SELECT count(*) FROM review_findings f JOIN merged m USING (issue_iid)
			WHERE f.namespace = $1 AND f.project = $2 AND f.blocking AND f.expires_at > $5)`, lessonIssues},
	lessonReviewCalls: {`(SELECT count(*) FROM calls WHERE kind = 'review')`, lessonIssues},
	lessonFixCalls:    {`(SELECT count(*) FROM calls WHERE kind = 'fix')`, lessonIssues},
	// An issue without a milestone is not in the divisor, so its questions
	// do not count either.
	lessonNeedsInput: {`(SELECT count(*) FROM history_events p JOIN merged m USING (issue_iid)
			WHERE p.namespace = $1 AND p.project = $2 AND p.kind = 'prompt.posted' AND p.data->>'promptKind' = 'needsInput'
				AND p.expires_at > $5 AND m.milestone_iid IS NOT NULL)`, lessonMilestones},
	// The cases an owner handled: those of the merged issues, whole, and those
	// of their milestones themselves (without an issue) that opened in the
	// range. Loose issues count as little as above.
	lessonOwnerCases: {`(SELECT count(*) FROM pilot_cases c
			WHERE c.namespace = $1 AND c.project = $2 AND c.handled_by = 'owner' AND c.expires_at > $5
				AND (c.issue_iid IN (SELECT issue_iid FROM merged WHERE milestone_iid IS NOT NULL)
					OR c.issue_iid IS NULL AND c.opened_at >= $3 AND c.opened_at < $4
						AND c.milestone_iid IN (SELECT milestone_iid FROM merged)))`, lessonMilestones},
	lessonCostPerLine: {`(SELECT coalesce(sum(cost_usd), 0) FROM calls)`,
		`(SELECT coalesce(sum(lines), 0) FROM calls WHERE kind = 'implement')`},
}

// lessonCasesSince is when the database began to hold cases: when the
// migration that creates pilot_cases ran. The history reaches further back,
// and what merged before then would count as needing no owner.
const lessonCasesSince = `(SELECT applied_at FROM schema_migrations WHERE version = 20261223160848)`

const (
	lessonIssues     = `(SELECT count(*) FROM merged)`
	lessonMilestones = `(SELECT count(DISTINCT milestone_iid) FROM merged)`
)

// lessonFigureSQL is LessonFigure's query and its arguments; false for an
// unknown metric.
func lessonFigureSQL(p ProjectKey, metric string, from, to, now time.Time) (string, []any, bool) {
	parts, ok := lessonFigureParts[metric]
	if !ok {
		return "", nil, false
	}
	since := `$3`
	if metric == lessonOwnerCases {
		since = `greatest($3, ` + lessonCasesSince + `)`
	}
	return `WITH merged AS MATERIALIZED (
			SELECT issue_iid, max(milestone_iid) AS milestone_iid FROM history_events
			WHERE namespace = $1 AND project = $2 AND at >= ` + since + ` AND at < $4 AND kind = 'merged' AND issue_iid > 0
				AND expires_at > $5
			GROUP BY issue_iid
		), calls AS (
			SELECT a.kind, a.cost_usd, a.lines_added + a.lines_deleted AS lines
			FROM agent_calls a JOIN merged m USING (issue_iid)
			WHERE a.namespace = $1 AND a.project = $2 AND a.expires_at > $5 AND a.kind <> 'research'
		)
		SELECT (` + parts[0] + `::float8 / nullif(` + parts[1] + `, 0))::float8 AS value,
			` + lessonIssues + ` AS issues, ` + lessonMilestones + ` AS milestones`,
		[]any{p.Namespace, p.Name, from, to, now}, true
}

// LessonFigure returns the project's metric over the issues merged in
// [from, to). An issue merged more than once counts once; all its findings,
// prompts, cases and calls count, also those outside the range, research
// calls never. The figure of ownerCasesPerMilestone leaves out what merged
// before the database held cases.
func (s *Store) LessonFigure(ctx context.Context, p ProjectKey, metric string, from, to, now time.Time) (LessonFigure, error) {
	sql, args, ok := lessonFigureSQL(p, metric, from, to, now)
	if !ok {
		return LessonFigure{}, fmt.Errorf("lesson: unknown metric %q", metric)
	}
	rows, _ := s.pool.Query(ctx, sql, args...)
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[LessonFigure])
}

// lessonLanded is the condition for an event that says an issue merged: its
// merged event, or its closed one with a merge request when a human merged it.
const lessonLanded = `(kind = 'merged' OR (kind = 'closed' AND mr_iid > 0))`

// LessonLanded returns when the issue of an accepted proposal landed in
// project p, nil while it has not: its first merged event or, without one,
// its first closed event with a merge request, as an issue merged by hand
// has no merged event.
func (s *Store) LessonLanded(ctx context.Context, p ProjectKey, issue int64, now time.Time) (*time.Time, error) {
	rows, _ := s.pool.Query(ctx, `SELECT at FROM history_events
		WHERE namespace = $1 AND project = $2 AND issue_iid = $3 AND expires_at > $4
			AND `+lessonLanded+`
		ORDER BY kind = 'merged' DESC, at LIMIT 1`, p.Namespace, p.Name, issue, now)
	at, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[time.Time])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &at, nil
}

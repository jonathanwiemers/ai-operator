package store

import (
	"context"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Migrations are the embedded migrations, for tests that add their own.
var Migrations fs.FS = migrations

// Pool lets tests run SQL as the store's login.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// MigrateFS migrates with the migrations/*.sql of fsys instead of the
// embedded ones.
func (s *Store) MigrateFS(ctx context.Context, fsys fs.FS, g Grants) error {
	return s.migrate(ctx, fsys, g)
}

// SpendTotalsQuery is the SQL and arguments SpendTotals runs, for EXPLAIN tests.
func SpendTotalsQuery(sc SpendScope) (string, []any, error) {
	with, args, err := spendQuery(sc)
	return with + `SELECT ` + spendTotals + ` FROM spend`, args, err
}

// SpendSinceQuery is the SQL and arguments SpendSince runs, for EXPLAIN tests.
func SpendSinceQuery(projects []ProjectKey, since time.Time) (string, []any) {
	nss, names := split(projects)
	return spendSinceSQL(), []any{nss, names, since}
}

// CostSeries is the series of Costs.
func (s *Store) CostSeries(ctx context.Context, q CostQuery, bucket, group string) ([]CostPoint, error) {
	r, err := s.Costs(ctx, q, bucket, group, CostPeriod{q.From, q.To})
	return r.Series, err
}

// CostBreakdowns is the breakdowns of Costs.
func (s *Store) CostBreakdowns(ctx context.Context, q CostQuery) (CostBreakdowns, error) {
	r, err := s.Costs(ctx, q, "day", "", CostPeriod{q.From, q.To})
	return r.CostBreakdowns, err
}

// CostsQueries is the SQL and arguments of each statement Costs runs, for
// EXPLAIN tests.
func CostsQueries(q CostQuery, bucket, group string, month CostPeriod) (sqls []string, args [][]any, err error) {
	stmts, err := costsSQL(q, bucket, group, month)
	for _, st := range stmts {
		sqls, args = append(sqls, st.sql), append(args, st.args)
	}
	return sqls, args, err
}

// CostTopQueries is the SQL and arguments of each statement CostTop runs,
// for EXPLAIN tests.
func CostTopQueries(q CostQuery, n int) (sqls []string, args [][]any) {
	for _, st := range costTopSQL(q, n) {
		sqls, args = append(sqls, st.sql), append(args, st.args)
	}
	return sqls, args
}

// MetricsQueries is the SQL and arguments of each statement Metrics runs,
// for EXPLAIN tests.
func MetricsQueries(q CostQuery) (sqls []string, args [][]any) {
	for _, st := range metricsSQL(q) {
		sqls, args = append(sqls, st.sql), append(args, st.args)
	}
	return sqls, args
}

// VersionMetricsQueries is the SQL and arguments of each statement
// VersionMetrics runs, for EXPLAIN tests.
func VersionMetricsQueries(q CostQuery) (sqls []string, args [][]any) {
	for _, st := range versionMetricsSQL(q) {
		sqls, args = append(sqls, st.sql), append(args, st.args)
	}
	return sqls, args
}

// FindingsQueries is the SQL and arguments of each statement FindingsInRange
// runs, for EXPLAIN tests.
func FindingsQueries(q CostQuery) (sqls []string, args [][]any) {
	for _, st := range findingsSQL(q) {
		sqls, args = append(sqls, st.sql), append(args, st.args)
	}
	return sqls, args
}

// CasesQueries is the SQL and arguments of each statement CasesInRange runs,
// for EXPLAIN tests.
func CasesQueries(q CostQuery, bucket string) (sqls []string, args [][]any) {
	for _, st := range casesSQL(q, bucket) {
		sqls, args = append(sqls, st.sql), append(args, st.args)
	}
	return sqls, args
}

// LessonQueries is the SQL and arguments of each statement LessonEvidence
// runs, for EXPLAIN tests.
func LessonQueries(p ProjectKey, since time.Time) (sqls []string, args [][]any) {
	for _, st := range lessonSQL(p, since) {
		sqls, args = append(sqls, st.sql), append(args, st.args)
	}
	return sqls, args
}

// PausesInRangeQuery is the SQL and arguments PausesInRange runs, for
// EXPLAIN tests.
func PausesInRangeQuery(q CostQuery, now time.Time) (string, []any) {
	return pausesInRangeSQL(q, now)
}

// SetMaxRangePauseEvents lowers what PausesInRange reads, for truncation
// tests, until the test ends.
func SetMaxRangePauseEvents(t interface{ Cleanup(func()) }, n int) {
	old := maxRangePauseEvents
	maxRangePauseEvents = n
	t.Cleanup(func() { maxRangePauseEvents = old })
}

// FlowQuery is the SQL and arguments FlowInRange runs, for EXPLAIN tests.
func FlowQuery(q CostQuery, now time.Time) (string, []any) {
	return flowSQL(q, now)
}

// PaceQuery is the SQL and arguments PaceInRange runs, for EXPLAIN tests.
func PaceQuery(q CostQuery, now time.Time) (string, []any) {
	return paceSQL(q, q.From, now)
}

// CodeQueries is the SQL and arguments of each statement CodeInRange runs,
// for EXPLAIN tests.
func CodeQueries(q CostQuery, bucket string) (sqls []string, args [][]any) {
	for _, st := range codeSQL(q, bucket) {
		sqls, args = append(sqls, st.sql), append(args, st.args)
	}
	return sqls, args
}

// SetMaxTimelineIssues lowers how many issues TimelineEvents reads, for
// truncation tests, until the test ends.
func SetMaxTimelineIssues(t interface{ Cleanup(func()) }, n int) {
	old := maxTimelineIssues
	maxTimelineIssues = n
	t.Cleanup(func() { maxTimelineIssues = old })
}

// LessonCasesQuery is the SQL and arguments LessonCases runs, for EXPLAIN
// tests.
func LessonCasesQuery(p ProjectKey, since time.Time) (string, []any) {
	st := lessonCasesSQL(p, since)
	return st.sql, st.args
}

// LessonIssuesQuery is the SQL and arguments LessonIssues runs, for EXPLAIN
// tests.
func LessonIssuesQuery(p ProjectKey, jobs []string, from, now time.Time) (string, []any) {
	st := lessonIssuesSQL(p, jobs, from, now)
	return st.sql, st.args
}

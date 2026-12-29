package store

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Cases over a range, for the Desk's Metrics page: how often an owner was
// needed. A case counts in the range, and in the bucket, where it first
// opened, also when it reopened later. It counts for who handled it
// (handled_by), so an open case counts nowhere until someone acts on it.

// CaseTotals is the cases an owner handled: Owner all of them,
// OwnerInMilestones those of a milestone (not of the loose issues queue).
// MergedMilestones is how many milestones had an issue merged in the range
// while cases were recorded, with or without a case: the divisor of the figure
// per milestone.
type CaseTotals struct {
	Owner, OwnerInMilestones, MergedMilestones int64
}

// CaseBucket is the cases that opened in one bucket by who handled them:
// Bucket is its local start date, YYYY-MM-DD.
type CaseBucket struct {
	Bucket                 string
	Owner, Pilot, Operator int64
}

// CaseKind is the closed cases of a kind, and how many the pilot handled.
type CaseKind struct {
	Kind          string
	Closed, Pilot int64
}

// CaseCause is a cause an owner handled: the cases with one fingerprint.
type CaseCause struct {
	Kind string
	// Cause is the newest case's wording; untrusted, empty when that case
	// has none.
	Cause string
	Count int64
	// Milestones is the number of distinct milestones with the cause; cases
	// without a milestone add none.
	Milestones int64
}

// CasesRange is the cases of a range: Buckets holds the buckets with cases,
// by start; Kinds the kinds with closed cases, most cases first; Causes the
// maxCaseCauses most frequent causes an owner handled, ties by text.
// RecordedSince is when the database began to record cases: a range that starts
// earlier has too few. Zero without projects.
type CasesRange struct {
	Totals  CaseTotals
	Buckets []CaseBucket
	Kinds   []CaseKind
	Causes  []CaseCause

	RecordedSince time.Time
}

// maxCaseCauses is how many causes CasesRange has at most.
const maxCaseCauses = 10

// recordedSince selects when the recording of cases began: when the migration
// that created pilot_cases ran. The oldest case does not tell: it may have
// opened before, and a quiet project has none.
const recordedSince = `SELECT applied_at FROM schema_migrations WHERE version = 20261223160848`

// casesSQL is CasesInRange's statements: totals, buckets, kinds, causes and
// the start of recording. The cases are read on pilot_cases_kind_idx, the
// merged events on history_events_kind_at_idx (the projects are compared as
// one string, as in pausesInRangeSQL). A fingerprint covers the kind, so
// grouping by both splits no cause.
func casesSQL(q CostQuery, bucket string) []costStmt {
	nss, names := split(q.Projects)
	args := []any{nss, names, q.From, q.To}
	const from = ` FROM pilot_cases
		WHERE expires_at > now() AND (namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[]))
			AND opened_at >= $3 AND opened_at < $4`
	return []costStmt{
		{`SELECT count(*), count(milestone_iid),
				(SELECT count(DISTINCT (h.namespace, h.project, h.milestone_iid)) FROM history_events h
				WHERE h.at >= greatest($3, (` + recordedSince + `)) AND h.at < $4 AND h.kind = 'merged' AND h.issue_iid > 0 AND h.milestone_iid > 0
					AND h.namespace || '/' || h.project IN (SELECT n || '/' || p FROM unnest($1::text[], $2::text[]) AS u(n, p))
					AND h.expires_at > now())` + from + ` AND handled_by = 'owner'`, args},
		{`SELECT to_char(date_trunc($5::text, opened_at AT TIME ZONE $6::text), 'YYYY-MM-DD'),
				count(*) FILTER (WHERE handled_by = 'owner'), count(*) FILTER (WHERE handled_by = 'pilot'),
				count(*) FILTER (WHERE handled_by = 'operator')` + from + ` AND handled_by <> ''
			GROUP BY 1 ORDER BY 1`, append(args[:4:4], bucket, cmp.Or(q.Loc, time.UTC).String())},
		{`SELECT kind, count(*), count(*) FILTER (WHERE handled_by = 'pilot')` + from + ` AND closed_at IS NOT NULL
			GROUP BY kind ORDER BY count(*) DESC, kind COLLATE "C"`, args},
		{`SELECT kind, cause, n, milestones FROM (
				SELECT kind, fingerprint, (array_agg(cause ORDER BY opened_at DESC, id DESC))[1] AS cause, count(*) AS n,
					count(DISTINCT (namespace, project, milestone_iid)) FILTER (WHERE milestone_iid IS NOT NULL) AS milestones` + from + `
					AND handled_by = 'owner'
				GROUP BY kind, fingerprint
			) c
			ORDER BY n DESC, cause COLLATE "C", kind COLLATE "C", fingerprint LIMIT ` + strconv.Itoa(maxCaseCauses), args},
		{recordedSince, nil},
	}
}

// CasesInRange returns the cases of q's projects that opened in
// [q.From, q.To) in one round trip, per bucket (day, week or month, in
// q.Loc, as Costs buckets), kind and cause. q's kinds and engine do not
// apply. No projects give zeros and empty slices.
func (s *Store) CasesInRange(ctx context.Context, q CostQuery, bucket string) (CasesRange, error) {
	if !costBuckets[bucket] {
		return CasesRange{}, fmt.Errorf("cases: unknown bucket %q", bucket)
	}
	out := CasesRange{Buckets: []CaseBucket{}, Kinds: []CaseKind{}, Causes: []CaseCause{}}
	if len(q.Projects) == 0 {
		return out, nil
	}
	b := &pgx.Batch{}
	for _, st := range casesSQL(q, bucket) {
		b.Queue(st.sql, st.args...)
	}
	br := s.pool.SendBatch(ctx, b)
	rows, _ := br.Query()
	var err error
	if out.Totals, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[CaseTotals]); err == nil {
		rows, _ = br.Query()
		out.Buckets, err = pgx.AppendRows(out.Buckets, rows, pgx.RowToStructByPos[CaseBucket])
	}
	if err == nil {
		rows, _ = br.Query()
		out.Kinds, err = pgx.AppendRows(out.Kinds, rows, pgx.RowToStructByPos[CaseKind])
	}
	if err == nil {
		rows, _ = br.Query()
		out.Causes, err = pgx.AppendRows(out.Causes, rows, pgx.RowToStructByPos[CaseCause])
	}
	if err == nil {
		rows, _ = br.Query()
		out.RecordedSince, err = pgx.CollectExactlyOneRow(rows, pgx.RowTo[time.Time])
	}
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return CasesRange{}, err
	}
	return out, nil
}

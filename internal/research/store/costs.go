package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Costs: the spend of many projects over time, for the Desk's Costs page.
// It sums the same rows as Spend (spendWith), per time bucket and group key.

// CostQuery selects calls of projects in [From, To).
type CostQuery struct {
	Projects []ProjectKey
	From, To time.Time
	// Loc is the time zone of the buckets, local dates; nil is UTC.
	Loc *time.Location
	// Kind and Engine keep only the calls with them, "" all. Set, they drop
	// the legacy runs, which have neither.
	Kind, Engine string
	// ExcludeKinds drops the calls of these kinds, e.g. research for viewers
	// without research access.
	ExcludeKinds []string
}

// CostPoint is the totals of one bucket and group key.
type CostPoint struct {
	// Bucket is the local start date of the bucket, YYYY-MM-DD.
	Bucket string
	// Key is the group key: namespace/name of a project, a kind, model or
	// engine; "" for legacy runs ("before calls") and for group "".
	Key    string
	Totals SpendTotals
}

// costBuckets are Costs' buckets, date_trunc's fields: a week starts on
// Monday (ISO).
var costBuckets = map[string]bool{"day": true, "week": true, "month": true}

// costGroups are the key expressions of Costs' groups over rowsWith.
var costGroups = map[string]string{
	"":        `''`,
	"project": `namespace || '/' || project`,
	"kind":    `kind`,
	"model":   `model`,
	"engine":  `engine`,
}

// costCols are the columns of spend and split that Costs reads.
const costCols = `legacy, namespace, project, at, kind, engine, coalesce(model, '') AS model, cost_usd,
	input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, subagent_calls, duration_ms, checkpoints, token_basis, lines_added, lines_deleted`

// costSQL is the common part of the cost queries over q's projects in
// [from, to): the common table expressions, q's filters and their
// arguments. The calls are selected by project and time, on
// agent_calls_project_at_idx; the filters apply to the rows of spend or
// split, so the legacy and checkpoint CTEs, which lack their columns, never
// see them.
type costSQL struct {
	with, filter string
	args         []any
}

func newCostSQL(q CostQuery, from, to time.Time) *costSQL {
	nss, names := split(q.Projects)
	c := &costSQL{
		with: spendWith(`(namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[])) AND at >= $3 AND at < $4`),
		args: []any{nss, names, from, to},
	}
	if q.Kind != "" {
		c.filter += ` AND kind = ` + c.arg(q.Kind)
	}
	if q.Engine != "" {
		c.filter += ` AND engine = ` + c.arg(q.Engine)
	}
	if len(q.ExcludeKinds) > 0 {
		c.filter += ` AND NOT kind = ANY(` + c.arg(q.ExcludeKinds) + `::text[])`
	}
	return c
}

// arg appends v to the arguments and returns its placeholder.
func (c *costSQL) arg(v any) string {
	c.args = append(c.args, v)
	return "$" + strconv.Itoa(len(c.args))
}

// bucket is the local start date of at's bucket in loc (nil is UTC), YYYY-MM-DD.
func (c *costSQL) bucket(bucket string, loc *time.Location) string {
	b, l := c.arg(bucket), c.arg(cmp.Or(loc, time.UTC).String())
	return `to_char(date_trunc(` + b + `::text, at AT TIME ZONE ` + l + `::text), 'YYYY-MM-DD')`
}

// rowsWith is the filtered calls and legacy runs as relation r, with the
// columns cols of spend (and split, byModel), without the checkpoint events
// (legacy with a checkpoint), which cost nothing; byModel splits the calls by
// model (split).
func (c *costSQL) rowsWith(cols string, byModel bool) string {
	rows := `SELECT ` + cols + ` FROM spend WHERE NOT legacy OR checkpoint = ''`
	if byModel {
		rows = `SELECT ` + cols + ` FROM split UNION ALL SELECT ` + cols + ` FROM spend WHERE legacy AND checkpoint = ''`
	}
	return `(` + rows + `) r WHERE true` + c.filter
}

// CostPeriod is the time [From, To).
type CostPeriod struct{ From, To time.Time }

// CostReport is the figures of the Costs page, see Store.Costs.
type CostReport struct {
	// Series is the range's totals per bucket and group key, ordered by both.
	Series []CostPoint
	CostBreakdowns
	// Month is the totals per day of the month's period, one series.
	Month []CostPoint
}

// CostBreakdowns is what q's calls and legacy runs cost in total and by
// project, kind, model and engine, with the totals of the previous period.
// The breakdowns are ordered by known cost, descending, then key; legacy
// runs have the key "" in ByKind, ByModel and ByEngine. ByModel splits calls
// by model as Spend.ByModel does, subagent models as their own. The cache
// read shares are Spend's: cache reads / (input + cache reads + cache
// writes), 0 without tokens.
type CostBreakdowns struct {
	// Previous is the totals of the period of equal length right before
	// From: [From-(To-From), From).
	Totals, Previous                       SpendTotals
	ByProject, ByKind, ByModel, ByEngine   []SpendBreakdown
	CacheReadShare, PreviousCacheReadShare float64
	// StepLines is the size of the range's step commits, as Spend's.
	StepLines StepLines
	// ResearchSince is the first research call among the projects still
	// stored (any time), nil without one or when research is excluded.
	ResearchSince *time.Time
}

// costStmt is one statement of a batch.
type costStmt struct {
	sql  string
	args []any
}

// countsResearch is whether q's calls may include research calls.
func countsResearch(q CostQuery) bool {
	return (q.Kind == "" || q.Kind == "research") && !slices.Contains(q.ExcludeKinds, "research")
}

// The parts of costRangeSQL's rows, in the order of the answer.
const (
	costPartTotals = iota
	costPartSeries
	costPartProject
	costPartKind
	costPartModel
	costPartEngine
)

// costsSQL is Costs' statements in the order it reads them: the range, the
// totals of the period before, the month's days and, unless research is
// excluded, the first research call.
func costsSQL(q CostQuery, bucket, group string, month CostPeriod) ([]costStmt, error) {
	if !costBuckets[bucket] {
		return nil, fmt.Errorf("costs: unknown bucket %q", bucket)
	}
	if _, ok := costGroups[group]; !ok {
		return nil, fmt.Errorf("costs: unknown group %q", group)
	}
	prev, days := newCostSQL(q, q.From.Add(-q.To.Sub(q.From)), q.From), newCostSQL(q, month.From, month.To)
	stmts := []costStmt{
		costRangeSQL(q, bucket, group),
		{prev.with + `SELECT ` + spendTotals + ` FROM ` + prev.rowsWith(costCols, false), prev.args},
		{days.with + `SELECT ` + days.bucket("day", q.Loc) + `, '', ` + spendTotals + `
			FROM ` + days.rowsWith(costCols, false) + ` GROUP BY 1 ORDER BY 1`, days.args},
	}
	if countsResearch(q) {
		// Each project's first research call, on agent_calls_project_at_idx.
		nss, names := split(q.Projects)
		stmts = append(stmts, costStmt{`SELECT min(fr.at) FROM unnest($1::text[], $2::text[]) AS p(ns, name)
			CROSS JOIN LATERAL (
				SELECT at FROM agent_calls WHERE namespace = p.ns AND project = p.name AND kind = 'research' AND expires_at > now()
				ORDER BY at LIMIT 1
			) fr`, []any{nss, names}})
	}
	return stmts, nil
}

// costRangeSQL is every figure of q's range in one statement, so the range's
// calls are built once. Each row is one part's: its costPart, bucket (series
// only), group key, the step lines (the same on every row) and spendTotals.
// The series come by bucket and key, a breakdown by known cost, descending, then key.
func costRangeSQL(q CostQuery, bucket, group string) costStmt {
	c := newCostSQL(q, q.From, q.To)
	s := c.with + `, step_lines (step_count, step_median, step_p90, step_max, step_nudges) AS (` + stepLinesSQL(c.filter) + `),
		parts (part, bucket, key, rank, ` + spendTotalsNames + `) AS (
			SELECT ` + strconv.Itoa(costPartTotals) + `, '', '', NULL::numeric, ` + spendTotals + ` FROM ` + c.rowsWith(costCols, false) + `
			UNION ALL
			SELECT ` + strconv.Itoa(costPartSeries) + `, ` + c.bucket(bucket, q.Loc) + `, ` + costGroups[group] + `, NULL, ` + spendTotals + `
			FROM ` + c.rowsWith(costCols, group == "model") + ` GROUP BY 2, 3`
	for _, b := range []struct {
		part  int
		group string
	}{{costPartProject, "project"}, {costPartKind, "kind"}, {costPartModel, "model"}, {costPartEngine, "engine"}} {
		s += `
			UNION ALL
			SELECT ` + strconv.Itoa(b.part) + `, '', ` + costGroups[b.group] + `, sum(cost_usd), ` + spendTotals + `
			FROM ` + c.rowsWith(costCols, b.group == "model") + ` GROUP BY 3`
	}
	return costStmt{s + `
		)
		SELECT part, bucket, key, step_lines.*, ` + spendTotalsNames + ` FROM parts CROSS JOIN step_lines
		ORDER BY part, bucket, rank DESC NULLS LAST, key`, c.args}
}

// Costs returns the figures of q's calls and legacy runs: the series per
// bucket (day, week or month) and group (project, kind, model, engine or ""
// for one series), the breakdowns, and the days of month, whose calls q
// filters too. It is one round trip of at most four statements, and each
// builds the calls of its period once. Group model splits calls by their
// models as Spend.ByModel does: a call counts as a call of each of its
// models, its cost and tokens add up. Checkpoint events are left out: they
// cost nothing. No projects give zero totals and empty slices.
func (s *Store) Costs(ctx context.Context, q CostQuery, bucket, group string, month CostPeriod) (CostReport, error) {
	stmts, err := costsSQL(q, bucket, group, month)
	if err != nil {
		return CostReport{}, err
	}
	out := CostReport{Series: []CostPoint{}, Month: []CostPoint{}, CostBreakdowns: CostBreakdowns{
		Totals: SpendTotals{CostUSD: USD(0)}, Previous: SpendTotals{CostUSD: USD(0)},
		ByProject: []SpendBreakdown{}, ByKind: []SpendBreakdown{}, ByModel: []SpendBreakdown{}, ByEngine: []SpendBreakdown{},
	}}
	if len(q.Projects) == 0 {
		return out, nil
	}
	b := &pgx.Batch{}
	for _, st := range stmts {
		b.Queue(st.sql, st.args...)
	}
	br := s.pool.SendBatch(ctx, b)
	err = func() error {
		rows, _ := br.Query()
		if err := out.scanRange(rows); err != nil {
			return err
		}
		var err error
		if out.Previous, err = scanTotals(br.QueryRow()); err != nil {
			return err
		}
		rows, _ = br.Query()
		if out.Month, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (CostPoint, error) {
			var p CostPoint
			var err error
			p.Totals, err = scanTotals(row, &p.Bucket, &p.Key)
			return p, err
		}); err != nil {
			return err
		}
		if countsResearch(q) {
			return br.QueryRow().Scan(&out.ResearchSince)
		}
		return nil
	}()
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return CostReport{}, err
	}
	out.CacheReadShare, out.PreviousCacheReadShare = out.Totals.cacheReadShare(), out.Previous.cacheReadShare()
	return out, nil
}

// scanRange reads the rows of costRangeSQL into r.
func (r *CostReport) scanRange(rows pgx.Rows) error {
	defer rows.Close()
	for rows.Next() {
		var part int
		var bucket, key string
		l := &r.StepLines // The same on every row.
		t, err := scanTotals(rows, &part, &bucket, &key, &l.Count, &l.Median, &l.P90, &l.Max, &l.Nudges)
		if err != nil {
			return err
		}
		switch b := (SpendBreakdown{Key: key, Totals: t}); part {
		case costPartTotals:
			r.Totals = t
		case costPartSeries:
			r.Series = append(r.Series, CostPoint{Bucket: bucket, Key: key, Totals: t})
		case costPartProject:
			r.ByProject = append(r.ByProject, b)
		case costPartKind:
			r.ByKind = append(r.ByKind, b)
		case costPartModel:
			r.ByModel = append(r.ByModel, b)
		case costPartEngine:
			r.ByEngine = append(r.ByEngine, b)
		}
	}
	return rows.Err()
}

package store

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Review findings for the Desk's Metrics page: how many each reviewer found
// by severity, and the titles that come up most often. Every round counts:
// a finding reported in two rounds is two findings, as in VersionMetrics.

// FindingCount is how many findings of a severity a reviewer had in a
// project.
type FindingCount struct {
	Namespace, Project, Reviewer, Severity string
	Count                                  int64
}

// FindingTitle is a title, compared without case and outer spaces, and how
// often it was found.
type FindingTitle struct {
	// Title is the newest finding's spelling, trimmed.
	Title string
	Count int64
	// Milestones is the number of distinct milestones with the title;
	// findings without a milestone add none.
	Milestones int64
}

// FindingsRange is the review findings of a range: the counts by project,
// reviewer and severity (most severe first), and the maxFindingTitles most
// frequent titles across the projects, ties by title.
type FindingsRange struct {
	Counts []FindingCount
	Titles []FindingTitle
}

// maxFindingTitles is how many titles FindingsRange has at most.
const maxFindingTitles = 10

// findingsSQL is FindingsInRange's statements: counts, then titles. The
// severities are those of the runner's reviewSchema, in its order.
func findingsSQL(q CostQuery) []costStmt {
	nss, names := split(q.Projects)
	args := []any{nss, names, q.From, q.To}
	const from = ` FROM review_findings
		WHERE expires_at > now() AND (namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[]))
			AND at >= $3 AND at < $4`
	return []costStmt{
		{`SELECT namespace, project, reviewer, severity, count(*)` + from + `
			GROUP BY namespace, project, reviewer, severity
			ORDER BY namespace, project, reviewer,
				array_position(ARRAY['blocker', 'major', 'minor', 'nit'], severity) NULLS LAST, severity`, args},
		{`WITH titled AS (
				SELECT id, at, namespace, project, milestone_iid, btrim(title) AS title, lower(btrim(title)) AS norm` + from + `
					AND btrim(title) <> ''
			)
			SELECT (array_agg(title ORDER BY at DESC, id DESC))[1], count(*),
				count(DISTINCT (namespace, project, milestone_iid)) FILTER (WHERE milestone_iid IS NOT NULL)
			FROM titled GROUP BY norm
			ORDER BY count(*) DESC, norm COLLATE "C" LIMIT ` + strconv.Itoa(maxFindingTitles), args},
	}
}

// FindingsInRange returns q's review findings in one round trip. Only the
// projects and the range of q apply. No projects give empty slices.
func (s *Store) FindingsInRange(ctx context.Context, q CostQuery) (FindingsRange, error) {
	out := FindingsRange{Counts: []FindingCount{}, Titles: []FindingTitle{}}
	if len(q.Projects) == 0 {
		return out, nil
	}
	b := &pgx.Batch{}
	for _, st := range findingsSQL(q) {
		b.Queue(st.sql, st.args...)
	}
	br := s.pool.SendBatch(ctx, b)
	rows, _ := br.Query()
	var err error
	if out.Counts, err = pgx.AppendRows(out.Counts, rows, pgx.RowToStructByPos[FindingCount]); err == nil {
		rows, _ = br.Query()
		out.Titles, err = pgx.AppendRows(out.Titles, rows, pgx.RowToStructByPos[FindingTitle])
	}
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return FindingsRange{}, err
	}
	return out, nil
}

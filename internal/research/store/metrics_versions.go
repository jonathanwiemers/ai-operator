package store

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Version metrics: how issues went under each prompt version and guide
// version, for the Desk's Metrics page.
//
// The unit is the issue, as in Metrics: its figures are of all its calls and
// blocking findings in the range. It counts for one version per role, that of
// the role's calls with the largest summed cost, so a role's rows never count
// an issue twice. When its calls without a version cost the most, it counts
// for none. The implement role counts by its calls of kind implement only:
// fix, CI and conflict calls run on a variant of the implementer's prompt.

// VersionGroup is the issues of one prompt version of a project's role, or of
// one guide version of a project (Role is "").
type VersionGroup struct {
	Namespace, Project, Role, Version string
	// FirstSeen and LastSeen are of all stored calls with the version, also
	// those outside the range.
	FirstSeen, LastSeen time.Time
	// Issues, ReviewCalls, BlockingFindings (each round counted), FixCalls
	// and CostUSD (known cost) are of all the group's issues, MergedLines of
	// its MergedIssues.
	Issues, MergedIssues                    int64
	ReviewCalls, BlockingFindings, FixCalls int64
	MergedLines                             int64
	CostUSD                                 float64
}

// VersionMetrics is the version groups with a call in the range, newest
// first seen first, then by project, role and version, at most
// maxVersionGroups each.
type VersionMetrics struct {
	Prompts, Guides []VersionGroup
}

// maxVersionGroups is how many rows each list of VersionMetrics has at most.
const maxVersionGroups = 200

// versionMetricsSQL is VersionMetrics' statements: prompts, then guides.
// figures is materialized: the planner expects one version and would join by
// computing all figures again for each (7 s for 106 versions, 0.2 s with it).
func versionMetricsSQL(q CostQuery) []costStmt {
	nss, names := split(q.Projects)
	args := []any{nss, names, q.From, q.To}
	const projects = `expires_at > now() AND (namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[]))`
	const inRange = projects + ` AND at >= $3 AND at < $4`
	// by groups the calls that match calls by role and version, both SQL
	// expressions on agent_calls.
	by := func(role, version, calls string) costStmt {
		return costStmt{`WITH scoped AS (
			SELECT namespace, project, issue_iid, kind, cost_usd, lines_added + lines_deleted AS lines,
				` + role + ` AS role, ` + version + ` AS version, ` + calls + ` AS counts
			FROM agent_calls WHERE ` + inRange + ` AND kind <> 'research'
		), findings AS (
			SELECT namespace, project, issue_iid, count(*) AS blocking
			FROM review_findings WHERE ` + inRange + ` AND blocking AND issue_iid IS NOT NULL
			GROUP BY namespace, project, issue_iid
		), per_issue AS (
			SELECT namespace, project, issue_iid,
				count(*) FILTER (WHERE kind = 'review') AS reviews, count(*) FILTER (WHERE kind = 'fix') AS fixes,
				coalesce(sum(lines) FILTER (WHERE kind = 'implement'), 0) AS lines, coalesce(sum(cost_usd), 0) AS cost_usd
			FROM scoped WHERE issue_iid IS NOT NULL
			GROUP BY namespace, project, issue_iid
		), issues AS (
			SELECT i.*, coalesce(f.blocking, 0) AS blocking, ` + issueMergedExpr + ` AS merged
			FROM per_issue i LEFT JOIN findings f USING (namespace, project, issue_iid)
		), ranked AS (
			SELECT namespace, project, role, version, issue_iid,
				row_number() OVER (PARTITION BY namespace, project, role, issue_iid
					ORDER BY sum(cost_usd) DESC NULLS LAST, version) AS rank
			FROM scoped WHERE counts AND issue_iid IS NOT NULL
			GROUP BY namespace, project, role, version, issue_iid
		), figures AS MATERIALIZED (
			SELECT r.namespace, r.project, r.role, r.version, count(*) AS issues, count(*) FILTER (WHERE i.merged) AS merged,
				sum(i.reviews) AS reviews, sum(i.blocking) AS blocking, sum(i.fixes) AS fixes,
				sum(i.lines) FILTER (WHERE i.merged) AS lines, sum(i.cost_usd) AS cost_usd
			FROM ranked r JOIN issues i USING (namespace, project, issue_iid)
			WHERE r.rank = 1
			GROUP BY r.namespace, r.project, r.role, r.version
		), seen AS (
			SELECT namespace, project, ` + role + ` AS role, ` + version + ` AS version, min(at) AS first, max(at) AS last
			FROM agent_calls WHERE ` + projects + ` AND kind <> 'research' AND ` + calls + ` AND ` + version + ` IS NOT NULL
			GROUP BY 1, 2, 3, 4
		)
		SELECT namespace, project, role, version, s.first, s.last, coalesce(f.issues, 0), coalesce(f.merged, 0),
			coalesce(f.reviews, 0)::bigint, coalesce(f.blocking, 0)::bigint, coalesce(f.fixes, 0)::bigint,
			coalesce(f.lines, 0)::bigint, coalesce(f.cost_usd, 0)::float8
		FROM (SELECT DISTINCT namespace, project, role, version FROM scoped WHERE counts AND version IS NOT NULL) v
			JOIN seen s USING (namespace, project, role, version)
			LEFT JOIN figures f USING (namespace, project, role, version)
		ORDER BY s.first DESC, namespace, project, role, version LIMIT ` + strconv.Itoa(maxVersionGroups), args}
	}
	return []costStmt{
		by(`role`, `prompt_version`, `(role <> 'implement' OR kind = 'implement')`),
		by(`''`, `guide_version`, `(kind = 'implement')`),
	}
}

// VersionMetrics returns q's version metrics in one round trip. Only the
// projects and the range of q apply; research calls never count. No projects
// give empty slices.
func (s *Store) VersionMetrics(ctx context.Context, q CostQuery) (VersionMetrics, error) {
	out := VersionMetrics{Prompts: []VersionGroup{}, Guides: []VersionGroup{}}
	if len(q.Projects) == 0 {
		return out, nil
	}
	b := &pgx.Batch{}
	for _, st := range versionMetricsSQL(q) {
		b.Queue(st.sql, st.args...)
	}
	br := s.pool.SendBatch(ctx, b)
	var err error
	for _, dst := range []*[]VersionGroup{&out.Prompts, &out.Guides} {
		rows, _ := br.Query()
		if *dst, err = pgx.AppendRows(*dst, rows, pgx.RowToStructByPos[VersionGroup]); err != nil {
			break
		}
	}
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return VersionMetrics{}, err
	}
	return out, nil
}

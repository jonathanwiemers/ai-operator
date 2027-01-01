package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// MilestoneQuery selects snapshot milestones. Projects is required: the
// projects the caller may see (an empty list selects nothing). State is
// open, closed or empty for both. Limit is capped at MaxMilestones, and 0
// or less means MaxMilestones.
type MilestoneQuery struct {
	Projects []ProjectKey
	State    string
	Limit    int
}

// MaxMilestones caps a milestone list.
const MaxMilestones = 200

// milestoneSelect is the list's statement without ORDER BY: $1 and $2 are
// the projects' namespaces and names, $3 the state, empty for both. The
// extra columns come after the list's and the merged line totals', before
// the spend totals; filter is ANDed to the WHERE clause.
func milestoneSelect(extra, filter string) string {
	const inProjects = `(namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[]))`
	return spendWith(inProjects+` AND milestone_iid IS NOT NULL`) + `, ` + issueLinesCTE(inProjects+` AND milestone_iid IS NOT NULL`) + `
		SELECT m.namespace, m.project, m.iid, m.title, m.web_url, m.state, m.phase,
			m.started_at, m.done_at, coalesce(m.tracking_iid, 0),
			coalesce(i.total, 0), coalesce(i.merged, 0), coalesce(f.open, 0), ` + coalescedTotals("ml") + `,
			` + extra + `coalesce(sp.cost, 0), coalesce(sp.unknown, 0), coalesce(sp.input, 0), coalesce(sp.output, 0),
			coalesce(sp.cache_read, 0), coalesce(sp.cache_write, 0), coalesce(sp.calls, 0),
			coalesce(sp.subagent_calls, 0), coalesce(sp.duration, 0), coalesce(sp.legacy, 0), coalesce(sp.unmetered, 0),
			coalesce(sp.checkpoints, 0), coalesce(sp.old_basis, 0), coalesce(sp.lines_added, 0), coalesce(sp.lines_deleted, 0)
		FROM desk_milestones m
		LEFT JOIN (
			SELECT namespace, project, milestone_iid, count(*) AS total,
				count(*) FILTER (WHERE state IN ('merged', 'skipped', 'closed')) AS merged
			FROM desk_milestone_issues WHERE ` + inProjects + ` GROUP BY 1, 2, 3
		) i ON i.namespace = m.namespace AND i.project = m.project AND i.milestone_iid = m.iid
		LEFT JOIN (
			SELECT namespace, project, milestone_iid, count(*) AS open
			FROM desk_follow_ups WHERE state = 'open' AND ` + inProjects + ` GROUP BY 1, 2, 3
		) f ON f.namespace = m.namespace AND f.project = m.project AND f.milestone_iid = m.iid
		LEFT JOIN (
			SELECT namespace, project, milestone_iid, ` + spendTotals + ` FROM spend GROUP BY 1, 2, 3
		) sp (namespace, project, milestone_iid, cost, unknown, input, output, cache_read, cache_write,
			calls, subagent_calls, duration, legacy, unmetered, checkpoints, old_basis, lines_added, lines_deleted)
			ON sp.namespace = m.namespace AND sp.project = m.project AND sp.milestone_iid = m.iid
		LEFT JOIN (
			SELECT namespace, project, milestone_iid, ` + mergedTotalsColumns + ` FROM issue_lines GROUP BY 1, 2, 3
		) ml (namespace, project, milestone_iid, ` + strings.Join(mergedTotalsNames, ", ") + `)
			ON ml.namespace = m.namespace AND ml.project = m.project AND ml.milestone_iid = m.iid
		WHERE (m.namespace, m.project) IN (SELECT * FROM unnest($1::text[], $2::text[]))
			AND ($3 = '' OR m.state = $3)` + filter
}

// scanMilestone scans a row of milestoneSelect, extra the destinations of
// its extra columns.
func scanMilestone(row pgx.Row, extra ...any) (MilestoneRow, error) {
	var m MilestoneRow
	var started, done *time.Time
	var lines MergedLineTotals
	var err error
	dest := append([]any{&m.Project.Namespace, &m.Project.Name, &m.IID, &m.Title, &m.WebURL,
		&m.State, &m.Phase, &started, &done, &m.TrackingIID, &m.Issues, &m.Merged, &m.FollowUpsOpen}, mergedTotalsDest(&lines)...)
	m.Spend, err = scanTotals(row, append(dest, extra...)...)
	m.MergedLines = lines.orNil()
	if started != nil {
		m.StartedAt = *started
	}
	if done != nil {
		m.DoneAt = *done
	}
	m.Open = m.Issues - m.Merged
	// scanTotals calls no spend at all known ($0); a milestone without
	// calls is unknown.
	if m.Spend.Calls == 0 && !m.Spend.LegacyCostUSD.Known {
		m.Spend.CostUSD.Known = false
	}
	return m, err
}

// Milestones returns the milestones q selects in one query: open ones
// first, the longest running first, then closed ones, the newest done
// first.
func (s *Store) Milestones(ctx context.Context, q MilestoneQuery) ([]MilestoneRow, error) {
	if len(q.Projects) == 0 {
		return nil, nil
	}
	if q.State != "" && q.State != "open" && q.State != "closed" {
		return nil, fmt.Errorf("milestones: unknown state %q", q.State)
	}
	if q.Limit <= 0 || q.Limit > MaxMilestones {
		q.Limit = MaxMilestones
	}
	namespaces, names := split(q.Projects)
	rows, _ := s.pool.Query(ctx, milestoneSelect("", "")+`
		ORDER BY m.state = 'closed', CASE WHEN m.state = 'open' THEN m.started_at END NULLS LAST,
			m.done_at DESC NULLS LAST, m.namespace, m.project, m.iid
		LIMIT $4`, namespaces, names, q.State, q.Limit)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (MilestoneRow, error) { return scanMilestone(row) })
}

// MilestoneDetail is one milestone with its retrospective, owners, issues
// in order, follow-ups by number and release decisions by ID. RetroPostedAt
// is zero and RetroNoteID 0 while no retrospective is stored. Issues shadows
// the row's issue count, MilestoneRow.Issues.
type MilestoneDetail struct {
	MilestoneRow
	RetroText     string
	RetroPostedAt time.Time
	RetroNoteID   int64
	Owners        []string
	OwnerSubjects []string
	Issues        []IssueFigures
	FollowUps     []FollowUpRow
	Releases      []ReleaseSnapshot
}

// Milestone returns project's milestone iid with its issues' figures in a
// fixed number of queries, however many issues it has: the milestone row,
// its follow-ups, its releases, its issues with their calls, their run and merge events
// and the milestone's pauses. ErrNotFound if it has no snapshot.
func (s *Store) Milestone(ctx context.Context, project ProjectKey, iid int64, now time.Time) (MilestoneDetail, error) {
	var d MilestoneDetail
	var posted *time.Time
	var err error
	d.MilestoneRow, err = scanMilestone(s.pool.QueryRow(ctx,
		milestoneSelect(`m.retro_text, m.retro_posted_at, coalesce(m.retro_note_id, 0), m.owners, m.owner_subjects, `,
			` AND m.iid = $4`),
		[]string{project.Namespace}, []string{project.Name}, "", iid),
		&d.RetroText, &posted, &d.RetroNoteID, &d.Owners, &d.OwnerSubjects)
	if errors.Is(err, pgx.ErrNoRows) {
		return MilestoneDetail{}, ErrNotFound
	}
	if err != nil {
		return MilestoneDetail{}, err
	}
	if posted != nil {
		d.RetroPostedAt = *posted
	}
	if d.FollowUps, err = s.followUps(ctx, project, iid); err != nil {
		return MilestoneDetail{}, err
	}
	if d.Releases, err = s.releases(ctx, project, iid); err != nil {
		return MilestoneDetail{}, err
	}
	if d.Issues, err = s.issueFigures(ctx, project, iid, 0, now); err != nil {
		return MilestoneDetail{}, err
	}
	return d, nil
}

// releaseRow is a row of desk_milestone_releases: NULL start and end times
// become ReleaseSnapshot's zero times.
type releaseRow struct {
	ReleaseSnapshot
	StartedAt *time.Time `db:"started_at"`
	EndedAt   *time.Time `db:"ended_at"`
}

// releases are the stored release decisions of project's milestone iid by
// ID.
func (s *Store) releases(ctx context.Context, p ProjectKey, iid int64) ([]ReleaseSnapshot, error) {
	rows, _ := s.pool.Query(ctx, `SELECT release_id, r.by, actor, why, coalesce(after_iid, 0) AS after_iid, sha,
			released_sha, state, reason, issues, mr_iids, version, pipeline_url, release_url, decided_at, started_at,
			ended_at
		FROM desk_milestone_releases r
		WHERE namespace = $1 AND project = $2 AND milestone_iid = $3 ORDER BY release_id`, p.Namespace, p.Name, iid)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ReleaseSnapshot, error) {
		r, err := pgx.RowToStructByName[releaseRow](row)
		if r.StartedAt != nil {
			r.ReleaseSnapshot.StartedAt = *r.StartedAt
		}
		if r.EndedAt != nil {
			r.ReleaseSnapshot.EndedAt = *r.EndedAt
		}
		return r.ReleaseSnapshot, err
	})
}

// IssueFigures returns the figures of issue in project's milestone as
// Milestone does, ErrNotFound if the milestone's snapshot lacks the issue.
func (s *Store) IssueFigures(ctx context.Context, project ProjectKey, milestone, issue int64, now time.Time) (IssueFigures, error) {
	if issue == 0 {
		return IssueFigures{}, ErrNotFound
	}
	issues, err := s.issueFigures(ctx, project, milestone, issue, now)
	if err != nil {
		return IssueFigures{}, err
	}
	if len(issues) == 0 {
		return IssueFigures{}, ErrNotFound
	}
	return issues[0], nil
}

// issueFigures returns the figures of the milestone's issues in order, of
// issue only unless it is 0, in three queries: the first reads their spend
// and merged lines.
func (s *Store) issueFigures(ctx context.Context, project ProjectKey, milestone, issue int64, now time.Time) ([]IssueFigures, error) {
	const inScope = `namespace = $1 AND project = $2 AND milestone_iid = $3 AND ($4::bigint = 0 OR issue_iid = $4)`
	rows, _ := s.pool.Query(ctx, spendWith(inScope)+`, `+issueLinesCTE(inScope)+`
		SELECT i.iid, i.title, i.state, coalesce(i.mr_iid, 0), i.mr_url, i.position,
			`+issueLineColumns("l")+`, coalesce(l.companions, '[]'::jsonb),
			coalesce(sp.cost, 0), coalesce(sp.unknown, 0), coalesce(sp.input, 0), coalesce(sp.output, 0),
			coalesce(sp.cache_read, 0), coalesce(sp.cache_write, 0), coalesce(sp.calls, 0),
			coalesce(sp.subagent_calls, 0), coalesce(sp.duration, 0), coalesce(sp.legacy, 0), coalesce(sp.unmetered, 0),
			coalesce(sp.checkpoints, 0), coalesce(sp.old_basis, 0), coalesce(sp.lines_added, 0), coalesce(sp.lines_deleted, 0)
		FROM desk_milestone_issues i
		LEFT JOIN (
			SELECT issue_iid, `+spendTotals+` FROM spend WHERE issue_iid IS NOT NULL GROUP BY 1
		) sp (issue_iid, cost, unknown, input, output, cache_read, cache_write, calls, subagent_calls, duration, legacy, unmetered, checkpoints, old_basis, lines_added, lines_deleted)
			ON sp.issue_iid = i.iid
		LEFT JOIN issue_lines l ON l.issue_iid = i.iid
		WHERE i.namespace = $1 AND i.project = $2 AND i.milestone_iid = $3 AND ($4::bigint = 0 OR i.iid = $4)
		ORDER BY i.position, i.iid`, project.Namespace, project.Name, milestone, issue)
	issues, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (IssueFigures, error) {
		var f IssueFigures
		var measured bool
		var lines MergedLines
		var err error
		dest := append([]any{&f.IID, &f.Title, &f.State, &f.MRIID, &f.MRURL, &f.Position, &measured}, lineDest(&lines)...)
		f.Spend, err = scanTotals(row, append(dest, &f.Companions)...)
		if measured {
			f.MergedLines = &lines
		}
		if len(f.Companions) == 0 {
			f.Companions = nil
		}
		if f.Spend.Calls == 0 && !f.Spend.LegacyCostUSD.Known {
			f.Spend.CostUSD.Known = false
		}
		f.AgentMS = f.Spend.DurationMS
		return f, err
	})
	if err != nil || len(issues) == 0 {
		return issues, err
	}

	type times struct {
		IssueIID         int64
		FirstRun, Merged *time.Time
	}
	rows, _ = s.pool.Query(ctx, `SELECT issue_iid, min(at) FILTER (WHERE kind = 'run.started') AS first_run,
			max(at) FILTER (WHERE kind = 'merged') AS merged
		FROM history_events
		WHERE `+inScope+` AND issue_iid IS NOT NULL AND kind IN ('run.started', 'merged') AND expires_at > $5
		GROUP BY 1`, project.Namespace, project.Name, milestone, issue, now)
	events, err := pgx.CollectRows(rows, pgx.RowToStructByName[times])
	if err != nil {
		return nil, err
	}
	byIssue := map[int64]times{}
	for _, t := range events {
		byIssue[t.IssueIID] = t
	}

	pauses, err := s.Pauses(ctx, project, milestone, now)
	if err != nil {
		return nil, err
	}
	paused := map[int64]int64{}
	for _, p := range pauses.Pauses {
		if p.Item != 0 {
			paused[p.Item] += p.Seconds
		}
	}

	for i := range issues {
		f := &issues[i]
		t := byIssue[f.IID]
		f.FirstRun, f.MergedAt = t.FirstRun, t.Merged
		f.PausedSec = paused[f.IID]
		if f.FirstRun != nil {
			end := now
			if f.MergedAt != nil {
				end = *f.MergedAt
			}
			f.WallSec = max(0, int64(end.Sub(*f.FirstRun).Seconds()))
		}
	}
	return issues, nil
}

// SetMilestoneRequirements stores the number of requirements of a
// milestone's description. It never inserts (the snapshot owns the rows) and
// reports whether a row changed: false for an unchanged count or a missing
// milestone. It runs as the owner.
func (s *Store) SetMilestoneRequirements(ctx context.Context, key ProjectKey, iid int64, n int) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE desk_milestones SET requirements = $4
		WHERE namespace = $1 AND project = $2 AND iid = $3 AND requirements IS DISTINCT FROM $4`,
		key.Namespace, key.Name, iid, n)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// isPast holds for a snapshot m of a milestone that is done.
const isPast = `(m.state = 'closed' OR m.phase = 'done')`

// DoneMilestones returns the numbers of the done milestones of projects; a
// project without any has no entry.
func (s *Store) DoneMilestones(ctx context.Context, projects []ProjectKey) (map[ProjectKey][]int64, error) {
	if len(projects) == 0 {
		return nil, nil
	}
	namespaces, names := split(projects)
	rows, err := s.pool.Query(ctx, `SELECT m.namespace, m.project, array_agg(m.iid ORDER BY m.iid) FROM desk_milestones m
		WHERE (m.namespace, m.project) IN (SELECT * FROM unnest($1::text[], $2::text[])) AND `+isPast+`
		GROUP BY 1, 2`, namespaces, names)
	if err != nil {
		return nil, err
	}
	out := map[ProjectKey][]int64{}
	var p ProjectKey
	var iids []int64
	_, err = pgx.ForEachRow(rows, []any{&p.Namespace, &p.Name, &iids}, func() error {
		out[p] = slices.Clone(iids)
		return nil
	})
	return out, err
}

// PastMilestones returns at most limit done milestones of project in one
// query: the newest end first, those without one last, then the highest number
// first.
func (s *Store) PastMilestones(ctx context.Context, project ProjectKey, limit int) ([]PastMilestone, error) {
	const inProject = `namespace = $1 AND project = $2`
	rows, _ := s.pool.Query(ctx, `SELECT m.iid, m.title, m.web_url, m.started_at, m.done_at,
			coalesce(i.merged, 0), coalesce(i.total, 0), coalesce(r.version, '')
		FROM desk_milestones m
		LEFT JOIN (
			SELECT milestone_iid, count(*) AS total, count(*) FILTER (WHERE state = 'merged') AS merged
			FROM desk_milestone_issues WHERE `+inProject+` GROUP BY 1
		) i ON i.milestone_iid = m.iid
		LEFT JOIN (
			SELECT DISTINCT ON (milestone_iid) milestone_iid, version
			FROM desk_milestone_releases
			WHERE `+inProject+` AND state IN ('Released', 'AlreadyReleased') AND version <> ''
			ORDER BY milestone_iid, release_id DESC
		) r ON r.milestone_iid = m.iid
		WHERE m.namespace = $1 AND m.project = $2 AND `+isPast+`
		ORDER BY m.done_at DESC NULLS LAST, m.iid DESC
		LIMIT $3`, project.Namespace, project.Name, limit)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (PastMilestone, error) {
		var m PastMilestone
		var started, done *time.Time
		err := row.Scan(&m.IID, &m.Title, &m.WebURL, &started, &done, &m.Merged, &m.Total, &m.Version)
		if started != nil {
			m.StartedAt = *started
		}
		if done != nil {
			m.DoneAt = *done
		}
		return m, err
	})
}

package store

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Pace over a range: how long the finished milestones of many projects took,
// for the Desk's Metrics page. A milestone counts once, at its latest merged
// event, and is measured whole: its elapsed time runs from its first
// issue's first run.started to that merge, nights and pauses included; its
// agent time is the sum of its calls' durations, so agents that worked in
// parallel add up; its lines are the merged production lines, added plus
// deleted, companions included.

// PaceMilestone is a finished milestone with measured production lines.
type PaceMilestone struct {
	Namespace, Project string
	IID                int64
	Title              string
	StartedAt          time.Time
	FinishedAt         time.Time
	// Issues is its merged issues, Lines their merged production lines.
	Issues, Lines int64
	// Calls is how many agent calls AgentMS sums: 0 before calls were
	// recorded, and then the agent time is unknown.
	Calls, AgentMS int64
}

// Elapsed is the time from the first run to the last merge, never negative.
func (m PaceMilestone) Elapsed() time.Duration {
	return max(0, m.FinishedAt.Sub(m.StartedAt))
}

// PaceFigures sums milestones. The minutes per 100 lines are the time of all
// of them over the lines of all of them, so a large milestone weighs more;
// the medians are per milestone. The agent figures are of the
// AgentMilestones, those with calls. A figure without a milestone is 0.
type PaceFigures struct {
	Milestones       int
	Lines            int64
	ElapsedMinPer100 float64
	MedianElapsedSec int64
	AgentMilestones  int
	AgentMinPer100   float64
	MedianAgentSec   int64
}

// PaceBucket is the milestones finished in one bucket: Bucket is its local
// start date, YYYY-MM-DD.
type PaceBucket struct {
	Bucket  string
	Figures PaceFigures
}

// PaceRange is the pace of a range: Buckets holds the buckets with a finished
// milestone, by start. Previous is the period of equal length right before
// it. Milestones are the range's, last finished first. Unmeasured counts the
// range's finished milestones that are in no figure: without a run start,
// without production lines, or with a merge whose lines were not counted, a
// companion's included. Partial counts those of Milestones with a merge of
// which some files were not counted: their lines are a lower bound.
type PaceRange struct {
	Buckets    []PaceBucket
	Totals     PaceFigures
	Previous   PaceFigures
	Milestones []PaceMilestone
	Unmeasured int
	Partial    int
}

// paceRow is a finished milestone as paceSQL reads it.
type paceRow struct {
	Namespace, Project string
	IID                int64
	Title              string
	StartedAt          *time.Time
	FinishedAt         time.Time
	Issues, Lines      int64
	Measured, Partial  bool
	Calls, AgentMS     int64
}

// paceSQL is PaceInRange's query and its arguments: the milestones of q's
// projects with a merged event in [from, q.To) on history_events_kind_at_idx
// (the projects are compared as one string, as in flowSQL) that the snapshot
// has as done; per milestone all its events (history_events_milestone_idx)
// and its calls (agent_calls_milestone_idx), research never. A milestone
// whose latest merge is after the range is left out.
func paceSQL(q CostQuery, from, now time.Time) (string, []any) {
	refs := make([]string, 0, len(q.Projects))
	for _, p := range q.Projects {
		refs = append(refs, p.Namespace+"/"+p.Name)
	}
	return `WITH merged AS (
			SELECT DISTINCT namespace, project, milestone_iid
			FROM history_events
			WHERE at >= $1 AND at < $2 AND kind = 'merged' AND milestone_iid > 0
				AND namespace || '/' || project = ANY($3::text[]) AND expires_at > $4
		)
		SELECT m.namespace, m.project, m.milestone_iid AS iid, d.title, e.started_at, e.finished_at, e.issues, e.lines, e.measured, e.partial,
			c.calls, c.agent_ms
		FROM merged m
		JOIN desk_milestones d ON d.namespace = m.namespace AND d.project = m.project AND d.iid = m.milestone_iid
			AND d.done_at IS NOT NULL
		CROSS JOIN LATERAL (
			SELECT min(h.at) FILTER (WHERE h.kind = 'run.started' AND h.issue_iid > 0) AS started_at,
				max(h.at) FILTER (WHERE h.kind = 'merged') AS finished_at,
				count(DISTINCT h.issue_iid) FILTER (WHERE h.kind = 'merged') AS issues,
				coalesce(bool_and(h.data ? 'lines') FILTER (WHERE h.kind IN ('merged', 'companion.merged')), false) AS measured,
				coalesce(bool_or((h.data #>> '{lines,partial}')::boolean) FILTER (WHERE h.kind IN ('merged', 'companion.merged')), false) AS partial,
				coalesce(sum(coalesce((h.data #>> '{lines,production,added}')::bigint, 0)
					+ coalesce((h.data #>> '{lines,production,deleted}')::bigint, 0))
					FILTER (WHERE h.kind IN ('merged', 'companion.merged')), 0)::bigint AS lines
			FROM history_events h
			WHERE h.namespace = m.namespace AND h.project = m.project AND h.milestone_iid = m.milestone_iid
				AND h.kind IN ('run.started', 'merged', 'companion.merged') AND h.expires_at > $4
		) e
		CROSS JOIN LATERAL (
			SELECT count(*) AS calls, coalesce(sum(a.duration_ms), 0)::bigint AS agent_ms
			FROM agent_calls a
			WHERE a.namespace = m.namespace AND a.project = m.project AND a.milestone_iid = m.milestone_iid
				AND a.expires_at > $4 AND a.kind <> 'research'
		) c
		WHERE e.finished_at < $2
		ORDER BY e.finished_at DESC, m.namespace, m.project, m.milestone_iid`,
		[]any{from, q.To, refs, now}
}

// PaceInRange returns the pace of the milestones of q's projects finished in
// [q.From, q.To), per bucket (day, week or month of the last merge, in
// q.Loc, as Costs buckets) and in total, with the totals of the period before.
// q's kinds and engine do not apply.
func (s *Store) PaceInRange(ctx context.Context, q CostQuery, bucket string, now time.Time) (PaceRange, error) {
	if !costBuckets[bucket] {
		return PaceRange{}, fmt.Errorf("pace: unknown bucket %q", bucket)
	}
	if len(q.Projects) == 0 {
		return paceRange(nil, q.From, bucket, q.Loc), nil
	}
	sql, args := paceSQL(q, q.From.Add(-q.To.Sub(q.From)), now)
	rows, _ := s.pool.Query(ctx, sql, args...)
	ms, err := pgx.CollectRows(rows, pgx.RowToStructByName[paceRow])
	if err != nil {
		return PaceRange{}, err
	}
	return paceRange(ms, q.From, bucket, q.Loc), nil
}

// paceRange sums the milestones finished since from per bucket of their last
// merge in loc (nil is UTC) and in total, and the earlier ones as the period
// before. rows come last finished first.
func paceRange(rows []paceRow, from time.Time, bucket string, loc *time.Location) PaceRange {
	loc = cmp.Or(loc, time.UTC)
	r := PaceRange{Buckets: []PaceBucket{}, Milestones: []PaceMilestone{}}
	byBucket := map[string][]PaceMilestone{}
	var before []PaceMilestone
	for _, row := range rows {
		in := !row.FinishedAt.Before(from)
		if row.StartedAt == nil || !row.Measured || row.Lines <= 0 {
			if in {
				r.Unmeasured++
			}
			continue
		}
		m := PaceMilestone{Namespace: row.Namespace, Project: row.Project, IID: row.IID, Title: row.Title,
			StartedAt: *row.StartedAt, FinishedAt: row.FinishedAt, Issues: row.Issues, Lines: row.Lines, Calls: row.Calls, AgentMS: row.AgentMS}
		if !in {
			before = append(before, m)
			continue
		}
		r.Milestones = append(r.Milestones, m)
		if row.Partial {
			r.Partial++
		}
		key := bucketStart(m.FinishedAt, bucket, loc)
		byBucket[key] = append(byBucket[key], m)
	}
	for key, ms := range byBucket {
		r.Buckets = append(r.Buckets, PaceBucket{Bucket: key, Figures: paceFigures(ms)})
	}
	slices.SortFunc(r.Buckets, func(a, b PaceBucket) int { return cmp.Compare(a.Bucket, b.Bucket) })
	r.Totals, r.Previous = paceFigures(r.Milestones), paceFigures(before)
	return r
}

// paceFigures sums ms.
func paceFigures(ms []PaceMilestone) PaceFigures {
	f := PaceFigures{Milestones: len(ms)}
	var elapsed, agent []int64
	var elapsedSum, agentSum, agentLines int64
	for _, m := range ms {
		e := m.Elapsed().Milliseconds()
		elapsed = append(elapsed, e)
		elapsedSum += e
		f.Lines += m.Lines
		if m.Calls > 0 {
			agent = append(agent, m.AgentMS)
			agentSum += m.AgentMS
			agentLines += m.Lines
		}
	}
	f.AgentMilestones = len(agent)
	f.ElapsedMinPer100, f.AgentMinPer100 = minutesPer100(elapsedSum, f.Lines), minutesPer100(agentSum, agentLines)
	f.MedianElapsedSec = int64(math.Round(median(elapsed) / 1000))
	f.MedianAgentSec = int64(math.Round(median(agent) / 1000))
	return f
}

// minutesPer100 is ms milliseconds per 100 of lines, in minutes; 0 without
// lines.
func minutesPer100(ms, lines int64) float64 {
	if lines <= 0 {
		return 0
	}
	return float64(ms) / 60_000 * 100 / float64(lines)
}

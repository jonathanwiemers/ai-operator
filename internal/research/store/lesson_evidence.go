package store

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// The evidence of a project's lessons run (internal/lessons): what went wrong
// or needed an owner, from the review findings, the history and the Desk's
// tables.

// Kinds of LessonRow.
const (
	LessonFinding  = "finding"
	LessonQuestion = "question"
	LessonRevisit  = "revisit"
	LessonProblem  = "problem"
	LessonCIJob    = "ciJob"
	LessonFollowUp = "followUp"
)

// LessonRow is one piece of evidence. Findings are grouped by title, problems
// by cause and CI jobs by name, compared without case and outer spaces; each
// question, revisit and follow-up is a row of its own.
type LessonRow struct {
	Kind string
	// Text is the title, question, cause or job name as stored, of a group
	// the newest spelling: text of agents and users.
	Text string
	// State is a prompt's (open, answered, superseded or expired) or a
	// follow-up's (the FollowUp constants), else "".
	State string
	// Answer is the label of the option that answered a prompt, "" for a
	// free-text answer, whose text the history does not keep.
	Answer string
	// Count is how often it happened: findings of every round, problems, or
	// pipelines the job failed in. Blocking is how many findings blocked.
	Count, Blocking int64
	// Milestones and Issues are where it happened, ascending, never nil. The
	// issue of a follow-up is the one it became.
	Milestones, Issues []int64
	// At is the latest occurrence.
	At time.Time
}

// maxLessonRows is how many rows LessonEvidence returns of each kind, the
// newest. It is more than a digest has room for.
const maxLessonRows = 1000

// lessonSQL is LessonEvidence's statements, one per kind.
func lessonSQL(p ProjectKey, since time.Time) []costStmt {
	const (
		scope = `namespace = $1 AND project = $2 AND at >= $3 AND expires_at > now()`
		// places are the last columns but one of every statement.
		places = `coalesce(array_agg(DISTINCT milestone_iid ORDER BY milestone_iid) FILTER (WHERE milestone_iid <> 0), '{}'),
			coalesce(array_agg(DISTINCT issue_iid ORDER BY issue_iid) FILTER (WHERE issue_iid <> 0), '{}')`
	)
	limit := ` LIMIT ` + strconv.Itoa(maxLessonRows)
	// grouped groups rows (id, at, text, occurrence, blocking, milestone_iid,
	// issue_iid) by text; rows of one occurrence count once.
	grouped := func(kind, rows string) costStmt {
		return costStmt{`SELECT '` + kind + `', (array_agg(text ORDER BY at DESC, id DESC))[1], '', '',
			count(DISTINCT occurrence), count(*) FILTER (WHERE blocking), ` + places + `, max(at)
			FROM (` + rows + `) r WHERE text <> ''
			GROUP BY lower(text) ORDER BY max(at) DESC, lower(text) COLLATE "C"` + limit, []any{p.Namespace, p.Name, since}}
	}
	// prompts are the posted prompts of a kind, each with its answer or else
	// how it closed. All events of a prompt share their key up to the state.
	prompts := func(kind, promptKind string) costStmt {
		return costStmt{`SELECT '` + kind + `', regexp_replace(p.summary, '^\S+ posted: ', ''),
			coalesce(o.data->>'state', 'open'), coalesce(o.data->>'optionLabel', ''), 1::bigint, 0::bigint,
			array_remove(ARRAY[p.milestone_iid], NULL), array_remove(ARRAY[p.issue_iid], NULL), p.at
			FROM (SELECT * FROM history_events WHERE ` + scope + `
				AND kind = 'prompt.posted' AND data->>'promptKind' = $4) p
			LEFT JOIN LATERAL (SELECT data FROM history_events o
				WHERE o.key IN (left(p.key, -4) || 'answered', left(p.key, -4) || 'superseded', left(p.key, -4) || 'expired')
					AND o.expires_at > now()
				ORDER BY o.kind = 'prompt.answered' DESC, o.id DESC LIMIT 1) o ON p.key LIKE '%/open'
			ORDER BY p.at DESC, p.id DESC` + limit, []any{p.Namespace, p.Name, since, promptKind}}
	}
	return []costStmt{
		grouped(LessonFinding, `SELECT id, at, btrim(title) AS text, id::text AS occurrence, blocking, milestone_iid, issue_iid
			FROM review_findings WHERE `+scope),
		prompts(LessonQuestion, "needsInput"),
		prompts(LessonRevisit, "revisit"),
		// A problem that came back within ReopenWithin is one row.
		grouped(LessonProblem, `SELECT id, greatest(opened_at, reopened_at) AS at, btrim(cause) AS text, id::text AS occurrence,
				false AS blocking, milestone_iid, issue_iid
			FROM desk_problems WHERE namespace = $1 AND project = $2 AND greatest(opened_at, reopened_at) >= $3`),
		// A pipeline has an event per state, e.g. Fixing, then Failed, whose
		// keys differ in the last part. BaseFailing is the target branch's
		// failure, not the merge request's.
		grouped(LessonCIJob, `SELECT id, at, btrim(job) AS text, regexp_replace(key, '/[^/]*$', '') AS occurrence,
				false AS blocking, milestone_iid, issue_iid
			FROM history_events, jsonb_array_elements_text(
				CASE jsonb_typeof(data->'failedJobs') WHEN 'array' THEN data->'failedJobs' ELSE '[]' END) AS job
			WHERE `+scope+` AND kind = 'ci' AND data->>'state' IN ('Failed', 'Fixing')`),
		// Follow-ups have no time of their own: theirs is the retrospective's.
		{`SELECT '` + LessonFollowUp + `', btrim(f.title), f.state, '', 1::bigint, 0::bigint, ARRAY[f.milestone_iid],
				CASE WHEN f.state = 'issue' AND f.target_iid <> 0 THEN ARRAY[f.target_iid] ELSE '{}' END, t.at
			FROM desk_follow_ups f
				JOIN desk_milestones m ON (m.namespace, m.project, m.iid) = (f.namespace, f.project, f.milestone_iid)
				CROSS JOIN LATERAL (SELECT coalesce(m.retro_posted_at, m.done_at, m.updated_at) AS at) t
			WHERE f.namespace = $1 AND f.project = $2 AND t.at >= $3 AND f.expires_at > now() AND m.expires_at > now()
			ORDER BY t.at DESC, f.milestone_iid DESC, f.number` + limit, []any{p.Namespace, p.Name, since}},
	}
}

// LessonEvidence returns the evidence of a project since a time in one round
// trip: by kind, in the order of the constants, then newest first, at most
// maxLessonRows of each. Rows without a milestone or issue add none to
// Milestones or Issues.
func (s *Store) LessonEvidence(ctx context.Context, p ProjectKey, since time.Time) ([]LessonRow, error) {
	b := &pgx.Batch{}
	for _, st := range lessonSQL(p, since) {
		b.Queue(st.sql, st.args...)
	}
	br := s.pool.SendBatch(ctx, b)
	out := []LessonRow{}
	var err error
	for range b.Len() {
		rows, _ := br.Query()
		if out, err = pgx.AppendRows(out, rows, pgx.RowToStructByPos[LessonRow]); err != nil {
			break
		}
	}
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

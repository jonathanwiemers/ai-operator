package store

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// LessonCase is the kind of the lessons digest's items made of a
// LessonCaseGroup.
const LessonCase = "case"

// LessonCaseGroup is a project's cases of one kind and fingerprint, as
// evidence of its lessons run: how often the cause stopped the work, and what
// was done about it.
type LessonCaseGroup struct {
	Kind string
	// Cause is the newest one that is not empty; untrusted.
	Cause string
	// Count is how many cases there are, Owner how many an owner handled.
	Count, Owner int64
	// Milestones and Issues are where they happened, ascending, never nil.
	// Cases of the loose issues queue add no milestone.
	Milestones, Issues []int64
	// At is when the latest one opened or reopened.
	At time.Time
	// Hints are the most used ones, at most maxCaseHints.
	Hints []LessonCaseHint
	// Remedies are the actions without a hint that worked, the most frequent
	// first, at most maxCaseHints.
	Remedies []LessonCaseRemedy
}

// LessonCaseHint is a hint given on the cases of a group, compared without
// case and spacing, in its newest spelling.
type LessonCaseHint struct {
	Text string `json:"text"` // untrusted
	// Used is how often it was given, Owner how often by an owner, and Worked
	// how often it solved the case.
	Used   int64 `json:"used"`
	Owner  int64 `json:"owner"`
	Worked int64 `json:"worked"`
}

// LessonCaseRemedy is an action and how often it worked without a hint.
type LessonCaseRemedy struct {
	Action string `json:"action"`
	Worked int64  `json:"worked"`
}

// maxCaseHints is how many hints and how many remedies a LessonCaseGroup has.
const maxCaseHints = 5

// lessonCasesSQL is LessonCases's query: the cases c, their groups g, the
// actions a of those, and per group the ranked hints h and remedies r.
func lessonCasesSQL(p ProjectKey, since time.Time) costStmt {
	top := strconv.Itoa(maxCaseHints)
	return costStmt{`WITH c AS (
			SELECT id, key, kind, fingerprint, btrim(cause) AS cause, handled_by, milestone_iid, issue_iid,
				greatest(opened_at, reopened_at) AS at
			FROM pilot_cases
			WHERE namespace = $1 AND project = $2 AND greatest(opened_at, reopened_at) >= $3 AND expires_at > now()
		), g AS (
			SELECT kind, fingerprint, coalesce((array_agg(cause ORDER BY at DESC, id DESC) FILTER (WHERE cause <> ''))[1], '') AS cause,
				count(*) AS n, count(*) FILTER (WHERE handled_by = 'owner') AS owner,
				coalesce(array_agg(DISTINCT milestone_iid ORDER BY milestone_iid) FILTER (WHERE milestone_iid <> 0), '{}') AS milestones,
				coalesce(array_agg(DISTINCT issue_iid ORDER BY issue_iid) FILTER (WHERE issue_iid <> 0), '{}') AS issues,
				max(at) AS latest
			FROM c GROUP BY kind, fingerprint
			ORDER BY latest DESC, kind COLLATE "C", fingerprint COLLATE "C" LIMIT ` + strconv.Itoa(maxLessonRows) + `
		), a AS (
			SELECT c.kind, c.fingerprint, a.id, a.at, a.by, a.action, a.result, btrim(regexp_replace(a.hint, '\s+', ' ', 'g')) AS hint
			FROM g JOIN c USING (kind, fingerprint) JOIN pilot_case_actions a ON a.case_key = c.key
			WHERE a.expires_at > now()
		), h AS (
			SELECT kind, fingerprint, (array_agg(hint ORDER BY at DESC, id DESC))[1] AS hint, count(*) AS used,
				count(*) FILTER (WHERE by = 'owner') AS owner, count(*) FILTER (WHERE result = 'worked') AS worked,
				row_number() OVER (PARTITION BY kind, fingerprint
					ORDER BY count(*) DESC, count(*) FILTER (WHERE result = 'worked') DESC, max(at) DESC, max(id) DESC) AS rank
			FROM a WHERE hint <> '' GROUP BY kind, fingerprint, lower(hint)
		), r AS (
			SELECT kind, fingerprint, action, count(*) AS worked,
				row_number() OVER (PARTITION BY kind, fingerprint ORDER BY count(*) DESC, action COLLATE "C") AS rank
			FROM a WHERE hint = '' AND result = 'worked' GROUP BY kind, fingerprint, action
		)
		SELECT g.kind, g.cause, g.n, g.owner, g.milestones, g.issues, g.latest, coalesce(hs.list, '[]'), coalesce(rs.list, '[]')
		FROM g
			LEFT JOIN (SELECT kind, fingerprint,
					jsonb_agg(jsonb_build_object('text', hint, 'used', used, 'owner', owner, 'worked', worked) ORDER BY rank) AS list
				FROM h WHERE rank <= ` + top + ` GROUP BY kind, fingerprint) hs USING (kind, fingerprint)
			LEFT JOIN (SELECT kind, fingerprint, jsonb_agg(jsonb_build_object('action', action, 'worked', worked) ORDER BY rank) AS list
				FROM r WHERE rank <= ` + top + ` GROUP BY kind, fingerprint) rs USING (kind, fingerprint)
		ORDER BY g.latest DESC, g.kind COLLATE "C", g.fingerprint COLLATE "C"`,
		[]any{p.Namespace, p.Name, since}}
}

// LessonCases returns a project's cases that opened or reopened at since or
// later, grouped by kind and fingerprint, the groups with the newest case
// first, at most maxLessonRows.
func (s *Store) LessonCases(ctx context.Context, p ProjectKey, since time.Time) ([]LessonCaseGroup, error) {
	st := lessonCasesSQL(p, since)
	rows, _ := s.pool.Query(ctx, st.sql, st.args...)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[LessonCaseGroup])
}

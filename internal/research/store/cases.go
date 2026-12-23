package store

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The bounds, in characters, of a case's cause and an action's hint.
const (
	maxCaseCause = 500
	maxCaseHint  = 2000
)

// CaseActor is who acted on a case, and who handled it: the highest of its
// actions' (operator, then pilot, then owner).
type CaseActor string

const (
	CaseByOwner    CaseActor = "owner"
	CaseByPilot    CaseActor = "pilot"
	CaseByOperator CaseActor = "operator"
)

// CaseResult says whether an action solved its case.
type CaseResult string

const (
	CasePending CaseResult = "pending"
	CaseWorked  CaseResult = "worked"
	CaseFailed  CaseResult = "failed"
)

// CaseScope is what a case is about: an issue of a milestone or of the loose
// issues queue (Queue, without a milestone), or the milestone itself
// (IssueIID 0). Zero IIDs are stored as NULL.
type CaseScope struct {
	MilestoneIID int64
	Queue        bool
	IssueIID     int64
}

// Case is an open problem or question that stopped the work. Key names a new
// row; a case that is open already, or reopens, keeps the key it has. So a
// key must differ each time the problem opens, e.g. by OpenedAt.
type Case struct {
	CaseScope
	Key         string
	Kind        string
	Cause       string // untrusted; cut to 500 characters
	Fingerprint string
	FailedJobs  []string
	OpenedAt    time.Time
	// TriedUntil, when set, says that everything tried up to then has ended
	// and the problem is still there: those pending actions failed.
	TriedUntil time.Time
	ExpiresAt  time.Time
}

// CaseSet is the complete list of a project's open cases at a time, over all
// its milestones and the queue: a case that is not in it has ended. Merged
// are the IIDs of issues that merged.
type CaseSet struct {
	Project ProjectKey
	At      time.Time
	Open    []Case
	Merged  []int64
}

// CaseAction is one thing done about a case. It names the case by its scope;
// an empty Kind means any. An empty Result is pending.
type CaseAction struct {
	CaseScope
	Key       string
	Project   ProjectKey
	Kind      string
	At        time.Time
	By        CaseActor
	Actor     string
	Action    string
	Hint      string // untrusted; cut to 2000 characters
	Result    CaseResult
	ExpiresAt time.Time
}

// SyncCases makes set the project's open cases, in one transaction. A case
// that is open stays, with its newest cause, fingerprint and jobs; one closed
// less than ReopenWithin ago reopens, and what was tried on it failed; any
// other is a new row. Open cases missing in set close. The pending actions of
// merged issues worked. Sets of a project must be written in order.
func (s *Store) SyncCases(ctx context.Context, set CaseSet) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		open := make([]string, 0, len(set.Open)) // not nil: NULL would close nothing
		for _, c := range set.Open {
			key, err := syncCase(ctx, tx, set, c)
			if err != nil {
				return err
			}
			open = append(open, key)
			if c.TriedUntil.IsZero() {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE pilot_case_actions SET result = 'failed'
				WHERE case_key = $1 AND result = 'pending' AND at <= $2`, key, c.TriedUntil); err != nil {
				return err
			}
		}
		// An action sets handled_by, so it is empty only without one.
		if _, err := tx.Exec(ctx, `UPDATE pilot_cases SET closed_at = $3,
				handled_by = CASE WHEN handled_by = '' THEN 'operator' ELSE handled_by END
			WHERE namespace = $1 AND project = $2 AND closed_at IS NULL AND key <> ALL($4::text[])`,
			set.Project.Namespace, set.Project.Name, set.At, open); err != nil {
			return err
		}
		if len(set.Merged) == 0 {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE pilot_case_actions SET result = 'worked'
			WHERE result = 'pending' AND case_key IN (SELECT key FROM pilot_cases
				WHERE namespace = $1 AND project = $2 AND issue_iid = ANY($3::bigint[]))`,
			set.Project.Namespace, set.Project.Name, set.Merged)
		return err
	})
}

// syncCase updates, reopens or inserts the row of c and returns its key.
func syncCase(ctx context.Context, tx pgx.Tx, set CaseSet, c Case) (string, error) {
	jobs, err := jsonArray(c.FailedJobs)
	if err != nil {
		return "", err
	}
	cause := cutText(c.Cause, maxCaseCause)
	key, closed, err := findCase(ctx, tx, set.Project, c.CaseScope, c.Kind, set.At)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		_, err = tx.Exec(ctx, `INSERT INTO pilot_cases (key, namespace, project, milestone_iid, queue, issue_iid, kind,
				cause, fingerprint, failed_jobs, opened_at, expires_at)
			VALUES ($1, $2, $3, nullif($4::bigint, 0), $5, nullif($6::bigint, 0), $7, $8, $9, $10::jsonb, $11, $12)
			ON CONFLICT DO NOTHING`,
			c.Key, set.Project.Namespace, set.Project.Name, c.MilestoneIID, c.Queue, c.IssueIID, c.Kind,
			cause, c.Fingerprint, jobs, c.OpenedAt, c.ExpiresAt)
		return c.Key, err
	case err != nil:
		return "", err
	case closed:
		if _, err := tx.Exec(ctx, `UPDATE pilot_cases SET reopened_at = $2, closed_at = NULL,
				expires_at = greatest(expires_at, $3) WHERE key = $1`, key, set.At, c.ExpiresAt); err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `UPDATE pilot_case_actions SET result = 'failed'
			WHERE case_key = $1 AND result <> 'failed'`, key); err != nil {
			return "", err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE pilot_cases SET cause = $2, fingerprint = $3, failed_jobs = $4::jsonb
		WHERE key = $1 AND (cause, fingerprint, failed_jobs) IS DISTINCT FROM ($2, $3, $4::jsonb)`,
		key, cause, c.Fingerprint, jobs)
	return key, err
}

// findCase returns the key of the newest open case of the scope and kind
// (empty: any), else of the one closed last, less than ReopenWithin before
// at, and whether it is closed. Without one it fails with pgx.ErrNoRows.
func findCase(ctx context.Context, tx pgx.Tx, p ProjectKey, sc CaseScope, kind string, at time.Time) (key string, closed bool, err error) {
	err = tx.QueryRow(ctx, `SELECT key, closed_at IS NOT NULL FROM pilot_cases
		WHERE namespace = $1 AND project = $2 AND coalesce(milestone_iid, 0) = $3 AND queue = $4
			AND coalesce(issue_iid, 0) = $5 AND ($6 = '' OR kind = $6) AND (closed_at IS NULL OR closed_at > $7)
		ORDER BY closed_at DESC NULLS FIRST, greatest(opened_at, reopened_at) DESC, id DESC LIMIT 1 FOR UPDATE`,
		p.Namespace, p.Name, sc.MilestoneIID, sc.Queue, sc.IssueIID, kind, at.Add(-ReopenWithin)).Scan(&key, &closed)
	return key, closed, err
}

// AddCaseActions writes actions and returns how many. Each is attached to the
// newest open case of its scope and kind, else to one closed less than
// ReopenWithin before it. An action without such a case is dropped, and one
// whose key is stored already is skipped. The case's handled_by rises to the
// action's By, and never falls.
func (s *Store) AddCaseActions(ctx context.Context, actions []CaseAction) (int64, error) {
	if len(actions) == 0 {
		return 0, nil
	}
	var n int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, a := range actions {
			key, _, err := findCase(ctx, tx, a.Project, a.CaseScope, a.Kind, a.At)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO pilot_case_actions (key, case_key, at, by, actor, action, hint, result, expires_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (key) DO NOTHING`,
				a.Key, key, a.At, a.By, a.Actor, a.Action, cutText(a.Hint, maxCaseHint), cmp.Or(a.Result, CasePending), a.ExpiresAt)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			n++
			if _, err := tx.Exec(ctx, `UPDATE pilot_cases SET handled_by = $2 WHERE key = $1
				AND array_position(ARRAY['', 'operator', 'pilot', 'owner'], handled_by)
					< array_position(ARRAY['', 'operator', 'pilot', 'owner'], $2::text)`, key, a.By); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// PastCase is a closed case as another problem's assessment sees it, with its
// actions, oldest first. It names nobody.
type PastCase struct {
	CaseScope
	Kind     string
	Cause    string // untrusted
	ClosedAt time.Time
	Actions  []PastAction
}

// PastAction is one thing that was done about a PastCase.
type PastAction struct {
	By     CaseActor
	Action string
	Hint   string // untrusted
	Result CaseResult
}

// PastCases returns up to limit closed cases of project and kind that opened
// at since or later: those with fingerprint first, then the newest. It reads
// no other project's cases.
func (s *Store) PastCases(ctx context.Context, project ProjectKey, kind, fingerprint string, since time.Time, limit int) ([]PastCase, error) {
	rows, err := s.pool.Query(ctx, `WITH c AS (
			SELECT id, key, coalesce(milestone_iid, 0) AS milestone, queue, coalesce(issue_iid, 0) AS issue, kind, cause,
				opened_at, closed_at, fingerprint = $4 AS same FROM pilot_cases
			WHERE namespace = $1 AND project = $2 AND kind = $3 AND closed_at IS NOT NULL AND opened_at >= $5
			ORDER BY same DESC, opened_at DESC, id DESC LIMIT $6)
		SELECT c.id, c.milestone, c.queue, c.issue, c.kind, c.cause, c.closed_at,
			coalesce(a.by, ''), coalesce(a.action, ''), coalesce(a.hint, ''), coalesce(a.result, '')
		FROM c LEFT JOIN pilot_case_actions a ON a.case_key = c.key
		ORDER BY c.same DESC, c.opened_at DESC, c.id DESC, a.at, a.id`,
		project.Namespace, project.Name, kind, fingerprint, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PastCase
	var last int64
	for rows.Next() {
		var id int64
		var c PastCase
		var a PastAction
		if err := rows.Scan(&id, &c.MilestoneIID, &c.Queue, &c.IssueIID, &c.Kind, &c.Cause, &c.ClosedAt, &a.By, &a.Action, &a.Hint, &a.Result); err != nil {
			return nil, err
		}
		if len(out) == 0 || id != last {
			out, last = append(out, c), id
		}
		if a.By != "" { // empty: a case without actions
			p := &out[len(out)-1]
			p.Actions = append(p.Actions, a)
		}
	}
	return out, rows.Err()
}

// SettleCases marks the pending actions of cases that stayed closed for
// ReopenWithin as worked and returns how many.
func (s *Store) SettleCases(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE pilot_case_actions SET result = 'worked'
		WHERE result = 'pending' AND case_key IN (SELECT key FROM pilot_cases WHERE closed_at <= $1)`, now.Add(-ReopenWithin))
	return tag.RowsAffected(), err
}

// DeleteExpiredCases deletes the cases and case actions that expired before
// now and returns how many rows. It runs as the owner.
func (s *Store) DeleteExpiredCases(ctx context.Context, now time.Time) (int64, error) {
	return s.deleteExpiredRows(ctx, now, "pilot_cases", "pilot_case_actions")
}

// cutText is s as Postgres takes it (valid UTF-8, no NUL), at most n
// characters.
func cutText(s string, n int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

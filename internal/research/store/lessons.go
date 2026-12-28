package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The proposals of the lessons runs (lesson_proposals). The operator (the
// owner) inserts, settles and deletes them; the Desk (the reader) decides
// them, with a right on the decision columns only.

// The history events of a proposal. Their summary is its title.
const (
	KindLessonProposed  = "lesson.proposed"
	KindLessonAccepted  = "lesson.accepted"
	KindLessonDismissed = "lesson.dismissed"
	KindLessonExpired   = "lesson.expired"
)

// The states of a proposal.
const (
	LessonOpen      = "open"
	LessonAccepted  = "accepted"
	LessonDismissed = "dismissed"
	LessonExpired   = "expired"
)

const (
	// LessonOpenFor is how long a proposal stays open without a decision.
	LessonOpenFor = 30 * 24 * time.Hour
	// lessonClaimFor is how long an accept or an undo may take to create its
	// issue before another one can take the proposal over.
	lessonClaimFor = time.Minute

	defaultLessonLimit = 20
	maxLessonLimit     = 100
)

// ErrLessonDecided is the error of a decision on a proposal that is decided
// already, or that another accept is working on.
var ErrLessonDecided = errors.New("the proposal is already decided")

// The errors of an undo: the lesson's verdict is not that it got worse, or it
// has an undo issue already or one that is being created.
var (
	ErrLessonNotWorse = errors.New("the lesson did not get worse")
	ErrLessonUndone   = errors.New("the lesson already has an undo issue")
)

// LessonEvidence is one item of the digest a proposal cites: its ref
// (E<n>), what it is, and the milestones and issues it comes from.
type LessonEvidence struct {
	Ref        string  `json:"ref"`
	Kind       string  `json:"kind"`
	Text       string  `json:"text"`
	Milestones []int64 `json:"milestones"`
	Issues     []int64 `json:"issues"`
}

// Lesson is a proposal of a lessons run. DecidedBy is empty for an expired
// one. Problem is what the change should prevent, "" for a proposal from
// before it was asked for; Jobs are the names of the CI jobs it should keep
// green, empty when the weekly runs look for the problem. Metric is "" for a
// newer proposal. Baseline is the metric before the accept, as JSON. The
// Issue fields say where the accepted proposal's issue landed: IssueNamespace
// and IssueProject name an AgentProject. The Undo fields are the same for the
// issue that takes the lesson back.
type Lesson struct {
	ID             int64
	Namespace      string
	Project        string
	Run            string
	CreatedAt      time.Time
	Title          string
	Target         string
	Files          []string
	Change         string
	Why            string
	Evidence       []LessonEvidence
	Problem        string
	Jobs           []string
	Metric         string
	State          string
	DecidedBy      string
	DecidedAt      *time.Time
	Reason         string
	Baseline       json.RawMessage
	IssueURL       string
	IssueNamespace string
	IssueProject   string
	IssueIID       int64
	UndoBy         string
	UndoAt         *time.Time
	UndoURL        string
	UndoNamespace  string
	UndoProject    string
	UndoIID        int64
	ExpiresAt      time.Time
	LessonResult
}

// LessonIssue is the issue an accepted proposal became, or the one that undoes
// it, in the AgentProject Project.
type LessonIssue struct {
	URL     string
	Project ProjectKey
	IID     int64
}

const lessonColumns = `id, namespace, project, run, created_at, title, target, files, change, why, evidence, problem, jobs, metric,
	state, decided_by, decided_at, reason, baseline, issue_url, issue_namespace, issue_project, issue_iid,
	undo_by, undo_at, undo_url, undo_namespace, undo_project, undo_iid, expires_at,
	landed_at, live_at, verdict, counts, checked_at, final_at`

// InsertLessons stores the proposals of a run as open, each with its
// lesson.proposed event, in one transaction, and returns how many were new.
// One the run already stored (same title) is skipped. The event expires with
// its proposal.
func (s *Store) InsertLessons(ctx context.Context, lessons []Lesson) (int64, error) {
	b := &pgx.Batch{}
	var n int64
	for _, l := range lessons {
		evidence, err := json.Marshal(nonNil(l.Evidence))
		if err != nil {
			return 0, err
		}
		b.Queue(`WITH l AS (
				INSERT INTO lesson_proposals
					(namespace, project, run, created_at, title, target, files, change, why, evidence, problem, jobs, metric, expires_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
				ON CONFLICT (namespace, project, run, title) DO NOTHING
				RETURNING *)
			INSERT INTO history_events (key, at, namespace, project, kind, summary, data, expires_at)
			SELECT 'lesson/' || id || '/proposed', created_at, namespace, project, $15, title,
				jsonb_build_object('lessonID', id, 'target', target), expires_at
			FROM l`,
			l.Namespace, l.Project, l.Run, l.CreatedAt, l.Title, l.Target, nonNil(l.Files), l.Change, l.Why, evidence,
			l.Problem, nonNil(l.Jobs), l.Metric, l.ExpiresAt, KindLessonProposed).
			Exec(func(tag pgconn.CommandTag) error { n += tag.RowsAffected(); return nil })
	}
	if b.Len() == 0 {
		return 0, nil
	}
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tx.SendBatch(ctx, b).Close() }); err != nil {
		return 0, err
	}
	return n, nil
}

// OpenLessons returns every open proposal of the projects, newest first.
func (s *Store) OpenLessons(ctx context.Context, projects []ProjectKey) ([]Lesson, error) {
	nss, names := split(projects)
	rows, _ := s.pool.Query(ctx, `SELECT `+lessonColumns+` FROM lesson_proposals
		WHERE state = 'open' AND (namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[]))
		ORDER BY id DESC`, nss, names)
	return pgx.CollectRows(rows, pgx.RowToStructByName[Lesson])
}

// DecidedLessons returns the accepted, dismissed and expired proposals of
// the projects, newest proposal first: those with an ID below before (0:
// from the newest), at most limit (0: 20, at most 100).
func (s *Store) DecidedLessons(ctx context.Context, projects []ProjectKey, before int64, limit int) ([]Lesson, error) {
	if limit <= 0 {
		limit = defaultLessonLimit
	}
	nss, names := split(projects)
	rows, _ := s.pool.Query(ctx, `SELECT `+lessonColumns+` FROM lesson_proposals
		WHERE state <> 'open' AND (namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[]))
			AND ($3::bigint = 0 OR id < $3)
		ORDER BY id DESC LIMIT $4`, nss, names, before, min(limit, maxLessonLimit))
	return pgx.CollectRows(rows, pgx.RowToStructByName[Lesson])
}

// GetLesson returns the project's proposal id, or ErrNotFound.
func (s *Store) GetLesson(ctx context.Context, p ProjectKey, id int64) (Lesson, error) {
	return s.oneLesson(ctx, `SELECT `+lessonColumns+` FROM lesson_proposals
		WHERE id = $1 AND namespace = $2 AND project = $3`, id, p.Namespace, p.Name)
}

func (s *Store) oneLesson(ctx context.Context, sql string, args ...any) (Lesson, error) {
	rows, _ := s.pool.Query(ctx, sql, args...)
	l, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Lesson])
	if errors.Is(err, pgx.ErrNoRows) {
		return Lesson{}, ErrNotFound
	}
	return l, err
}

// PastLessonTitles returns the titles of the project's proposals made since
// since, in every state, newest first and each once.
func (s *Store) PastLessonTitles(ctx context.Context, p ProjectKey, since time.Time) ([]string, error) {
	rows, _ := s.pool.Query(ctx, `SELECT title FROM lesson_proposals
		WHERE namespace = $1 AND project = $2 AND created_at >= $3
		GROUP BY title ORDER BY max(id) DESC`, p.Namespace, p.Name, since)
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// changeLesson updates the project's proposal id where cond holds, in one
// statement, so of two concurrent changes one wins. $1 to $3 are the
// proposal, args follow from $4. When cond does not hold, the error is
// ErrLessonDecided, and ErrNotFound when there is no such proposal.
func (s *Store) changeLesson(ctx context.Context, p ProjectKey, id int64, set, cond string, args ...any) (Lesson, error) {
	l, err := s.oneLesson(ctx, `UPDATE lesson_proposals SET `+set+`
		WHERE id = $1 AND namespace = $2 AND project = $3 AND (`+cond+`) RETURNING `+lessonColumns,
		append([]any{id, p.Namespace, p.Name}, args...)...)
	if !errors.Is(err, ErrNotFound) {
		return l, err
	}
	if _, err := s.GetLesson(ctx, p, id); err != nil {
		return Lesson{}, err
	}
	return Lesson{}, ErrLessonDecided
}

// AcceptLesson claims the project's proposal id for by, before its issue is
// created, and returns it as claimed. It takes an open one, or one accepted
// more than a minute ago that still has no issue, so an accept that failed
// half way can be repeated. The caller then creates the issue and calls
// SetLessonIssue, or ReopenLesson when there is none.
func (s *Store) AcceptLesson(ctx context.Context, p ProjectKey, id int64, by string, baseline json.RawMessage, now time.Time) (Lesson, error) {
	return s.changeLesson(ctx, p, id,
		`state = 'accepted', decided_by = $4, decided_at = $5, baseline = $6, reason = ''`,
		`state = 'open' OR (state = 'accepted' AND issue_url = '' AND decided_at < $7)`,
		by, now, baseline, now.Add(-lessonClaimFor))
}

// SetLessonIssue stores the issue of the project's accepted proposal id. An
// issue that is already stored stays.
func (s *Store) SetLessonIssue(ctx context.Context, p ProjectKey, id int64, issue LessonIssue) error {
	_, err := s.changeLesson(ctx, p, id,
		`issue_url = $4, issue_namespace = $5, issue_project = $6, issue_iid = $7`,
		`state = 'accepted' AND issue_url = ''`,
		issue.URL, issue.Project.Namespace, issue.Project.Name, issue.IID)
	return err
}

// ReopenLesson gives back claim, the proposal as AcceptLesson returned it,
// when no issue was created. A proposal with an issue, or one that another
// accept has taken over since, stays as it is.
func (s *Store) ReopenLesson(ctx context.Context, claim Lesson) error {
	_, err := s.changeLesson(ctx, ProjectKey{claim.Namespace, claim.Project}, claim.ID,
		`state = 'open', decided_by = '', decided_at = NULL, baseline = NULL`,
		`state = 'accepted' AND issue_url = '' AND decided_at = $4`, claim.DecidedAt)
	return err
}

// CanUndo is nil when an undo issue may be opened for l, else ErrLessonUndone
// or ErrLessonNotWorse. It does not know of a claim.
func (l Lesson) CanUndo() error {
	switch {
	case l.UndoURL != "":
		return ErrLessonUndone
	case l.State != LessonAccepted || l.Verdict != "gotWorse":
		return ErrLessonNotWorse
	}
	return nil
}

// ClaimLessonUndo claims the undo of the project's lesson id for by, before
// its issue is created, and returns the lesson as claimed. The lesson got
// worse and has no undo issue; a claim older than a minute can be taken over.
// Otherwise the error is ErrNotFound, ErrLessonNotWorse or ErrLessonUndone.
// The caller then creates the issue and calls SetLessonUndo, or
// ReleaseLessonUndo when there is none.
func (s *Store) ClaimLessonUndo(ctx context.Context, p ProjectKey, id int64, by string, now time.Time) (Lesson, error) {
	claim, err := s.changeLesson(ctx, p, id, `undo_by = $4, undo_at = $5`,
		`state = 'accepted' AND verdict = 'gotWorse' AND undo_url = '' AND (undo_at IS NULL OR undo_at < $6)`,
		by, now, now.Add(-lessonClaimFor))
	if !errors.Is(err, ErrLessonDecided) {
		return claim, err
	}
	l, err := s.GetLesson(ctx, p, id)
	if err == nil {
		err = l.CanUndo()
	}
	if err == nil {
		err = ErrLessonUndone // another claim
	}
	return Lesson{}, err
}

// SetLessonUndo stores the issue that undoes the project's lesson id. One
// that is already stored stays. The verdict may have changed since the claim.
func (s *Store) SetLessonUndo(ctx context.Context, p ProjectKey, id int64, issue LessonIssue) error {
	_, err := s.changeLesson(ctx, p, id,
		`undo_url = $4, undo_namespace = $5, undo_project = $6, undo_iid = $7`,
		`undo_at IS NOT NULL AND undo_url = ''`,
		issue.URL, issue.Project.Namespace, issue.Project.Name, issue.IID)
	return undoError(err)
}

// ReleaseLessonUndo gives back claim, the lesson as ClaimLessonUndo returned
// it, when no issue was created. One with an undo issue, or that another claim
// has taken over since, stays as it is.
func (s *Store) ReleaseLessonUndo(ctx context.Context, claim Lesson) error {
	_, err := s.changeLesson(ctx, ProjectKey{claim.Namespace, claim.Project}, claim.ID,
		`undo_by = '', undo_at = NULL`, `undo_url = '' AND undo_at = $4`, claim.UndoAt)
	return undoError(err)
}

// undoError is changeLesson's err for a change of an undo.
func undoError(err error) error {
	if errors.Is(err, ErrLessonDecided) {
		return ErrLessonUndone
	}
	return err
}

// DismissLesson dismisses the project's open proposal id; reason may be
// empty.
func (s *Store) DismissLesson(ctx context.Context, p ProjectKey, id int64, by, reason string, now time.Time) error {
	_, err := s.changeLesson(ctx, p, id,
		`state = 'dismissed', decided_by = $4, decided_at = $5, reason = $6`, `state = 'open'`, by, now, reason)
	return err
}

// SettleLessons expires the project's proposals that were open for
// LessonOpenFor and writes the missing history events of the decided ones,
// expiring at eventsExpireAt; it returns how many events it wrote. The Desk
// may not write history, so the operator calls it on every sync. An accepted
// proposal gets its event once it has its issue: before that, the accept can
// still be given back.
func (s *Store) SettleLessons(ctx context.Context, p ProjectKey, now, eventsExpireAt time.Time) (int64, error) {
	var n int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE lesson_proposals SET state = 'expired', decided_at = $3
			WHERE namespace = $1 AND project = $2 AND state = 'open' AND created_at <= $4`,
			p.Namespace, p.Name, now, now.Add(-LessonOpenFor)); err != nil {
			return err
		}
		// NOT EXISTS keeps repeats from using up event IDs, ON CONFLICT
		// covers a concurrent call.
		tag, err := tx.Exec(ctx, `INSERT INTO history_events (key, at, namespace, project, kind, actor, summary, data, expires_at)
			SELECT 'lesson/' || id || '/' || state, decided_at, namespace, project,
				CASE state WHEN 'accepted' THEN $4 WHEN 'dismissed' THEN $5 ELSE $6 END, decided_by, title,
				jsonb_strip_nulls(jsonb_build_object('lessonID', id, 'target', target,
					'by', nullif(decided_by, ''), 'reason', nullif(reason, ''), 'issueURL', nullif(issue_url, ''))),
				$3
			FROM lesson_proposals l
			WHERE namespace = $1 AND project = $2 AND state <> 'open' AND (state <> 'accepted' OR issue_url <> '')
				AND NOT EXISTS (SELECT FROM history_events WHERE key = 'lesson/' || l.id || '/' || l.state)
			ORDER BY decided_at, id
			ON CONFLICT (key) DO NOTHING`,
			p.Namespace, p.Name, eventsExpireAt, KindLessonAccepted, KindLessonDismissed, KindLessonExpired)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

// DeleteExpiredLessons deletes the proposals that expired before now
// (expires_at, the retention; not the state) and returns how many. It runs
// as the owner.
func (s *Store) DeleteExpiredLessons(ctx context.Context, now time.Time) (int64, error) {
	return s.deleteExpiredRows(ctx, now, "lesson_proposals")
}

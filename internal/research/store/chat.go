package store

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Chat of a task: messages written by the UI (chat writer) and by the
// operator (owner), read by the UI (reader).

// ChatMessage is one row of chat_messages. It is also the UI API's JSON
// (web/src/generated/store.ts): the task's path (namespace, project, task),
// the composer's retry key and the expiry stay out of it.
type ChatMessage struct {
	ID         int64     `json:"id"`
	Namespace  string    `json:"-"`
	Project    string    `json:"-"`
	Task       string    `json:"-"`
	Plan       string    `json:"-"` // AgentPlan name of a plan message (Task empty); "" for task messages
	Author     string    `json:"author,omitempty"`
	AuthorName string    `json:"authorName,omitempty"`
	Role       string    `json:"role" tstype:"ChatRole"`
	Kind       string    `json:"kind" tstype:"ChatKind"`
	Body       string    `json:"body,omitempty"`
	ReplyTo    int64     `json:"replyTo,omitempty"` // 0 when unset
	ClientKey  string    `json:"-"`
	State      string    `json:"state,omitempty" tstype:"ChatState"`
	Reason     string    `json:"reason,omitempty"`
	At         time.Time `json:"at"`
	ExpiresAt  time.Time `json:"-"`
	// Decisions are the owner's answers to a plan's decisions sent with this
	// message; nil without any.
	Decisions []DecisionAnswer `json:"decisions,omitempty"`
	// Web is the web pages and searches of a plan chat turn; nil without any.
	Web *TurnWeb `json:"web,omitempty"`
}

// TurnWeb is what a plan chat turn looked up on the web (a copy of
// aiv1.TurnWeb: the store does not import the API types).
type TurnWeb struct {
	Searches []string    `json:"searches,omitempty"`
	Sources  []WebSource `json:"sources,omitempty"`
}

// WebSource is one web page of a turn; its text is untrusted.
type WebSource struct {
	URL     string `json:"url"`
	Title   string `json:"title"`
	Host    string `json:"host"`
	Helpful int32  `json:"helpful"`
	UsedFor string `json:"usedFor,omitempty"`
	Opened  bool   `json:"opened,omitempty"`
	By      string `json:"by,omitempty"`
}

// DecisionAnswer is an owner's answer to one plan decision at the version
// the owner saw: exactly one of Keep, Option (0-based) and Other is set.
type DecisionAnswer struct {
	ID      string `json:"id"`
	Version int64  `json:"version"`
	Keep    bool   `json:"keep,omitempty"`
	Option  *int32 `json:"option,omitempty"`
	Other   string `json:"other,omitempty"`
}

// chatColumns are ChatMessage's fields by name (pgx.RowToStructByName).
const chatColumns = `id, namespace, project, task, coalesce(plan, '') AS plan, author, author_name, role, kind, body,
	coalesce(reply_to, 0) AS reply_to, coalesce(client_key, '') AS client_key, state, reason, at, expires_at, decisions, web`

var scanChat = pgx.RowToStructByName[ChatMessage]

// InsertUserMessage writes a user message in state queued. The same
// (author, client_key) again returns the existing id with created false.
// An empty ClientKey always inserts a new row (NULL in the unique key).
func (s *Store) InsertUserMessage(ctx context.Context, m ChatMessage) (id int64, created bool, err error) {
	kind := m.Kind
	if kind == "" {
		kind = "message"
	}
	var key, decisions any
	if m.ClientKey != "" {
		key = m.ClientKey
	}
	if len(m.Decisions) > 0 {
		decisions = m.Decisions
	}
	err = s.pool.QueryRow(ctx, `INSERT INTO chat_messages
		(namespace, project, task, author, author_name, role, kind, body, client_key, state, expires_at, plan, decisions)
		VALUES ($1, $2, $3, $4, $5, 'user', $6, $7, $8, 'queued', $9, nullif($10, ''), $11)
		ON CONFLICT (author, client_key) DO NOTHING
		RETURNING id`,
		m.Namespace, m.Project, m.Task, m.Author, m.AuthorName, kind, m.Body, key, m.ExpiresAt, m.Plan, decisions).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = s.pool.QueryRow(ctx, `SELECT id FROM chat_messages WHERE author = $1 AND client_key = $2`,
			m.Author, key).Scan(&id)
		return id, false, err
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// QueuedMessages returns messages in state queued, oldest first, up to limit,
// task and plan messages alike (the dispatcher routes by Plan).
func (s *Store) QueuedMessages(ctx context.Context, limit int) ([]ChatMessage, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, _ := s.pool.Query(ctx, `SELECT `+chatColumns+` FROM chat_messages
		WHERE state = 'queued' ORDER BY id LIMIT $1`, limit)
	return pgx.CollectRows(rows, scanChat)
}

// DeliveredMessages returns messages in state delivered written before
// before, oldest first, up to limit.
func (s *Store) DeliveredMessages(ctx context.Context, before time.Time, limit int) ([]ChatMessage, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, _ := s.pool.Query(ctx, `SELECT `+chatColumns+` FROM chat_messages
		WHERE state = 'delivered' AND at < $1 ORDER BY id LIMIT $2`, before, limit)
	return pgx.CollectRows(rows, scanChat)
}

// SetMessageState sets state and reason on the given ids, except on
// answered ones: a reply can land before the operator marks its message
// delivered (a re-dispatch after a crash), and answered must stay.
func (s *Store) SetMessageState(ctx context.Context, ids []int64, state, reason string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE chat_messages SET state = $1, reason = $2
		WHERE id = ANY($3) AND state <> 'answered'`,
		state, reason, ids)
	return err
}

// InsertReply writes an agent or system reply with reply_to set. A second
// reply to the same message is a no-op (created false). On insert it marks
// the replied message answered in the same transaction.
func (s *Store) InsertReply(ctx context.Context, m ChatMessage) (created bool, err error) {
	kind, state := m.Kind, m.State
	if kind == "" {
		kind = "message"
	}
	if state == "" {
		state = "answered"
	}
	var web any
	if m.Web != nil {
		web = m.Web
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO chat_messages
			(namespace, project, task, author, author_name, role, kind, body, reply_to, state, expires_at, plan, web)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, nullif($12, ''), $13)
			ON CONFLICT (reply_to) DO NOTHING`,
			m.Namespace, m.Project, m.Task, m.Author, m.AuthorName, m.Role, kind, m.Body,
			m.ReplyTo, state, m.ExpiresAt, m.Plan, web)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		created = true
		_, err = tx.Exec(ctx, `UPDATE chat_messages SET state = 'answered' WHERE id = $1`, m.ReplyTo)
		return err
	})
	return created, err
}

// ChatStream returns chat messages of the given projects, newest first, for
// the UI stream, without plan messages. before/after are (at, id) like
// Stream. tasks and roles, when set, limit to those task names (a
// milestone's tasks) and roles.
func (s *Store) ChatStream(ctx context.Context, projects []ProjectKey, tasks, roles []string, before, after *Cursor, limit int) ([]ChatMessage, error) {
	if len(projects) == 0 {
		return nil, nil
	}
	nss, names := split(projects)
	args := []any{nss, names}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	where := `plan IS NULL AND (namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[]))`
	if len(tasks) > 0 {
		where += " AND task = ANY(" + arg(tasks) + "::text[])"
	}
	if len(roles) > 0 {
		where += " AND role = ANY(" + arg(roles) + "::text[])"
	}
	order := "DESC"
	switch {
	case after != nil:
		where += " AND (at, id) > (" + arg(after.At) + ", " + arg(after.ID) + "::bigint)"
		order = "ASC"
	case before != nil && before.ID == 0:
		where += " AND at < " + arg(before.At)
	case before != nil:
		where += " AND (at, id) < (" + arg(before.At) + ", " + arg(before.ID) + "::bigint)"
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, _ := s.pool.Query(ctx, `SELECT `+chatColumns+` FROM chat_messages WHERE `+where+
		` ORDER BY at `+order+`, id `+order+` LIMIT `+arg(limit), args...)
	msgs, err := pgx.CollectRows(rows, scanChat)
	if err != nil {
		return nil, err
	}
	if order == "ASC" {
		for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
			msgs[i], msgs[j] = msgs[j], msgs[i]
		}
	}
	return msgs, nil
}

// ChatMessages returns the messages of a task (no plan messages), newest
// first. before > 0 pages older than that id; after > 0 pages newer (the
// oldest of them when there are more than limit), still returned newest
// first.
func (s *Store) ChatMessages(ctx context.Context, namespace, project, task string, before, after int64, limit int) ([]ChatMessage, error) {
	return s.chatPage(ctx, `task = $3 AND plan IS NULL`, namespace, project, task, before, after, limit)
}

// PlanMessages returns the messages of an AgentPlan, paged like ChatMessages.
func (s *Store) PlanMessages(ctx context.Context, namespace, project, plan string, before, after int64, limit int) ([]ChatMessage, error) {
	return s.chatPage(ctx, `plan = $3`, namespace, project, plan, before, after, limit)
}

// chatPage pages ChatMessages and PlanMessages; target is the condition on $3.
func (s *Store) chatPage(ctx context.Context, target, namespace, project, key string, before, after int64, limit int) ([]ChatMessage, error) {
	args := []any{namespace, project, key}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	where := `namespace = $1 AND project = $2 AND ` + target
	order := "DESC"
	switch {
	case after > 0:
		where += " AND id > " + arg(after) + "::bigint"
		order = "ASC"
	case before > 0:
		where += " AND id < " + arg(before) + "::bigint"
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, _ := s.pool.Query(ctx, `SELECT `+chatColumns+` FROM chat_messages WHERE `+where+
		` ORDER BY id `+order+` LIMIT `+arg(limit), args...)
	msgs, err := pgx.CollectRows(rows, scanChat)
	if err != nil {
		return nil, err
	}
	if order == "ASC" {
		for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
			msgs[i], msgs[j] = msgs[j], msgs[i]
		}
	}
	return msgs, nil
}

// ChatContext returns the newest limit answered messages of a task, the
// user's and the agent's (kind message: no interrupts, commands or system
// replies), oldest first: what a fresh session of the task's agent gets of
// the chat.
func (s *Store) ChatContext(ctx context.Context, namespace, project, task string, limit int) ([]ChatMessage, error) {
	rows, _ := s.pool.Query(ctx, `SELECT `+chatColumns+` FROM chat_messages
		WHERE namespace = $1 AND project = $2 AND task = $3 AND plan IS NULL AND kind = 'message'
		AND role IN ('user', 'agent') AND state = 'answered'
		ORDER BY id DESC LIMIT $4`, namespace, project, task, limit)
	msgs, err := pgx.CollectRows(rows, scanChat)
	if err != nil {
		return nil, err
	}
	slices.Reverse(msgs)
	return msgs, nil
}

// ListenChat LISTENs on channel chat on a dedicated connection and calls fn
// with each notified id until ctx ends or the connection fails. The caller
// falls back to polling and retries on error. The connection is closed, not
// returned to the pool, so no pooled connection keeps listening.
func (s *Store) ListenChat(ctx context.Context, fn func(id int64)) error {
	pc, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	conn := pc.Hijack()
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, "LISTEN chat"); err != nil {
		return err
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		id, err := strconv.ParseInt(n.Payload, 10, 64)
		if err != nil {
			continue
		}
		fn(id)
	}
}

// DeleteExpiredChat deletes chat messages that expired before now and
// returns how many. It runs as the owner.
func (s *Store) DeleteExpiredChat(ctx context.Context, now time.Time) (int64, error) {
	var total int64
	for {
		tag, err := s.pool.Exec(ctx, `DELETE FROM chat_messages WHERE id IN (
			SELECT id FROM chat_messages WHERE expires_at < $1 ORDER BY expires_at LIMIT $2)`, now, deleteBatch)
		if err != nil {
			return total, err
		}
		total += tag.RowsAffected()
		if tag.RowsAffected() < deleteBatch {
			return total, nil
		}
	}
}

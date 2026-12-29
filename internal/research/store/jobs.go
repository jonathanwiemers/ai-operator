package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// The bounds, in characters, of an ended job's texts.
const (
	maxJobTitle   = 200
	maxJobMessage = 2000
)

// JobCallback is how telling the app about its job's end went; "" is a job
// without a callback.
type JobCallback string

const (
	JobCallbackPending   JobCallback = "pending"
	JobCallbackDelivered JobCallback = "delivered"
	JobCallbackFailed    JobCallback = "failed"
)

// Job is an ended job of another app. Title, Link, Message and CallbackError
// are untrusted.
type Job struct {
	UID       string
	Namespace string
	Project   string
	Client    string
	Name      string
	Title     string
	Link      string
	Phase     string
	Message   string
	Engine    string
	Model     string
	WebSearch bool
	MCPHost   string
	// CostUSD is nil when the cost is unknown.
	CostUSD        *float64
	MaxCostUSD     float64
	TimeoutSeconds int32
	CreatedAt      time.Time
	// StartedAt is nil for a job that never ran.
	StartedAt     *time.Time
	FinishedAt    time.Time
	Callback      JobCallback
	CallbackError string
	ExpiresAt     time.Time
}

// PutJob writes an ended job. A job written before gets what can still change
// after the end: its message, its cost and its callback.
func (s *Store) PutJob(ctx context.Context, j Job) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO agent_jobs
		(uid, namespace, project, client, name, title, link, phase, message, engine, model, web_search, mcp_host,
		 cost_usd, max_cost_usd, timeout_seconds, created_at, started_at, finished_at, callback, callback_error, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13,
		 $14, $15, $16, $17, $18, $19, $20, $21, $22)
		ON CONFLICT (uid) DO UPDATE SET message = excluded.message, cost_usd = coalesce(excluded.cost_usd, agent_jobs.cost_usd),
		 callback = excluded.callback, callback_error = excluded.callback_error`,
		j.UID, j.Namespace, j.Project, j.Client, j.Name, cutText(j.Title, maxJobTitle), j.Link, j.Phase,
		cutText(j.Message, maxJobMessage), j.Engine, j.Model, j.WebSearch, j.MCPHost,
		j.CostUSD, j.MaxCostUSD, j.TimeoutSeconds, j.CreatedAt, j.StartedAt, j.FinishedAt, j.Callback,
		cutText(j.CallbackError, maxJobMessage), j.ExpiresAt)
	return err
}

// DeleteExpiredJobs deletes the jobs that expired before now and returns how
// many. It runs as the owner.
func (s *Store) DeleteExpiredJobs(ctx context.Context, now time.Time) (int64, error) {
	return s.deleteExpiredRows(ctx, now, "agent_jobs")
}

// JobQuery selects ended jobs: those of Projects (none without one), without the UIDs in Except,
// which the caller has from the cluster. Empty Client and Phase select all.
type JobQuery struct {
	Projects []ProjectKey
	Except   []string
	Client   string
	Phase    string
	// Before and BeforeUID are the last job of the page before; a zero Before
	// starts with the newest.
	Before    time.Time
	BeforeUID string
	Limit     int
}

const jobColumns = `uid, namespace, project, client, name, title, link, phase, message, engine, model, web_search, mcp_host,
	cost_usd::float8, max_cost_usd::float8, timeout_seconds, created_at, started_at, finished_at, callback, callback_error, expires_at`

func scanJob(row pgx.CollectableRow) (Job, error) {
	var j Job
	err := row.Scan(&j.UID, &j.Namespace, &j.Project, &j.Client, &j.Name, &j.Title, &j.Link, &j.Phase, &j.Message,
		&j.Engine, &j.Model, &j.WebSearch, &j.MCPHost, &j.CostUSD, &j.MaxCostUSD, &j.TimeoutSeconds, &j.CreatedAt,
		&j.StartedAt, &j.FinishedAt, &j.Callback, &j.CallbackError, &j.ExpiresAt)
	return j, err
}

// Jobs returns the jobs q selects, the newest by their creation first.
func (s *Store) Jobs(ctx context.Context, q JobQuery) ([]Job, error) {
	namespaces, names := make([]string, len(q.Projects)), make([]string, len(q.Projects))
	for i, p := range q.Projects {
		namespaces[i], names[i] = p.Namespace, p.Name
	}
	var before *time.Time
	if !q.Before.IsZero() {
		before = &q.Before
	}
	rows, err := s.pool.Query(ctx, `SELECT `+jobColumns+` FROM agent_jobs
		WHERE (namespace, project) IN (SELECT * FROM unnest($1::text[], $2::text[])) AND expires_at > now()
		 AND NOT uid = ANY($3::text[])
		 AND ($4 = '' OR client = $4) AND ($5 = '' OR phase = $5)
		 AND ($6::timestamptz IS NULL OR (created_at, uid) < ($6, $7))
		ORDER BY created_at DESC, uid DESC LIMIT $8`,
		namespaces, names, append([]string{}, q.Except...), q.Client, q.Phase, before, q.BeforeUID, q.Limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanJob)
}

// Job returns the job uid. Without one it fails with pgx.ErrNoRows.
func (s *Store) Job(ctx context.Context, uid string) (Job, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+jobColumns+` FROM agent_jobs WHERE uid = $1 AND expires_at > now()`, uid)
	if err != nil {
		return Job{}, err
	}
	return pgx.CollectExactlyOneRow(rows, scanJob)
}

// JobCalls is what a job's engine calls used, summed.
type JobCalls struct {
	Turns      int32
	DurationMS int64
	// Tools is how often the agent used each tool.
	Tools map[string]int64
}

// JobCalls sums the recorded calls under task and run 1 of project p whose
// keys start with key/.
func (s *Store) JobCalls(ctx context.Context, p ProjectKey, task, key string) (JobCalls, error) {
	out := JobCalls{Tools: map[string]int64{}}
	rows, err := s.pool.Query(ctx, `SELECT turns, duration_ms, tool_results FROM agent_calls
		WHERE namespace = $1 AND project = $2 AND task = $3 AND run = 1 AND starts_with(key, $4 || '/')`, p.Namespace, p.Name, task, key)
	if err != nil {
		return out, err
	}
	var (
		turns int32
		ms    int64
		tools []byte
	)
	_, err = pgx.ForEachRow(rows, []any{&turns, &ms, &tools}, func() error {
		out.Turns += turns
		out.DurationMS += ms
		if tools == nil {
			return nil
		}
		var used map[string]ToolResultUsage
		if err := json.Unmarshal(tools, &used); err != nil {
			return err
		}
		for name, u := range used {
			out.Tools[name] += u.Calls
		}
		return nil
	})
	return out, err
}

// JobSums is how many jobs a client started since a time and what they cost.
type JobSums struct {
	Jobs    int64
	CostUSD float64
	// CostUnknown counts the jobs that ran and whose cost is not known.
	CostUnknown int64
}

// JobSums sums the ended jobs of a client created at or after since, without
// the UIDs in except.
func (s *Store) JobSums(ctx context.Context, p ProjectKey, client string, since time.Time, except []string) (JobSums, error) {
	var out JobSums
	err := s.pool.QueryRow(ctx, `SELECT count(*), coalesce(sum(cost_usd), 0)::float8,
			count(*) FILTER (WHERE cost_usd IS NULL AND started_at IS NOT NULL)
		FROM agent_jobs WHERE namespace = $1 AND project = $2 AND client = $3 AND created_at >= $4
		 AND NOT uid = ANY($5::text[])`, p.Namespace, p.Name, client, since, append([]string{}, except...)).
		Scan(&out.Jobs, &out.CostUSD, &out.CostUnknown)
	return out, err
}

// JobEnd is how and when a job ended.
type JobEnd struct {
	Phase string
	At    time.Time
}

// LastJobEnds returns the last n ends of a client's jobs, the newest first,
// without the UIDs in except.
func (s *Store) LastJobEnds(ctx context.Context, p ProjectKey, client string, n int, except []string) ([]JobEnd, error) {
	rows, err := s.pool.Query(ctx, `SELECT phase, finished_at FROM agent_jobs
		WHERE namespace = $1 AND project = $2 AND client = $3 AND NOT uid = ANY($4::text[])
		ORDER BY finished_at DESC LIMIT $5`, p.Namespace, p.Name, client, append([]string{}, except...), n)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[JobEnd])
}

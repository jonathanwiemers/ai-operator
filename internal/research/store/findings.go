package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Finding is one finding of a review round. Zero IIDs are stored as NULL.
// Key makes writes idempotent.
type Finding struct {
	Key             string
	At              time.Time
	Namespace       string
	Project         string
	MilestoneIID    int64
	IssueIID        int64
	MergeRequestIID int64
	Task            string
	Run             int64
	Round           int32
	Reviewer        string
	Severity        string
	Blocking        bool
	Title           string
	File            string
	Line            int64
	ExpiresAt       time.Time
}

// InsertFindings writes findings, skipping those whose key is already
// stored, and returns how many it wrote.
func (s *Store) InsertFindings(ctx context.Context, findings []Finding) (int64, error) {
	if len(findings) == 0 {
		return 0, nil
	}
	b := &pgx.Batch{}
	for _, f := range findings {
		b.Queue(`INSERT INTO review_findings
			(key, at, namespace, project, milestone_iid, issue_iid, mr_iid, task, run, round,
			 reviewer, severity, blocking, title, file, line, expires_at)
			VALUES ($1, $2, $3, $4, nullif($5, 0), nullif($6, 0), nullif($7, 0), $8, $9, $10,
			 $11, $12, $13, $14, $15, $16, $17)
			ON CONFLICT (key) DO NOTHING`,
			f.Key, f.At, f.Namespace, f.Project, f.MilestoneIID, f.IssueIID, f.MergeRequestIID, f.Task, f.Run, f.Round,
			f.Reviewer, f.Severity, f.Blocking, f.Title, f.File, f.Line, f.ExpiresAt)
	}
	var n int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		br := tx.SendBatch(ctx, b)
		for range findings {
			tag, err := br.Exec()
			if err != nil {
				_ = br.Close()
				return err
			}
			n += tag.RowsAffected()
		}
		return br.Close()
	})
	return n, err
}

// DeleteExpiredFindings deletes the findings that expired before now and
// returns how many. It runs as the owner.
func (s *Store) DeleteExpiredFindings(ctx context.Context, now time.Time) (int64, error) {
	return s.deleteExpiredRows(ctx, now, "review_findings")
}

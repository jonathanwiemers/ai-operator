package store_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// TestSpendPlansReadEventsByKind: on a table filled with events of other
// kinds, the spend queries find run.finished and checkpoint events on
// history_events_kind_at_idx, and none reads all of history_events.
func TestSpendPlansReadEventsByKind(t *testing.T) {
	owner := storetest.New(t)
	fillEvents(t)
	q := store.CostQuery{Projects: []store.ProjectKey{{Namespace: "agents", Name: "shop"}, {Namespace: "agents", Name: "billing"}},
		From: time.Now().Add(-30 * 24 * time.Hour), To: time.Now()}
	type stmt struct {
		name, sql string
		args      []any
	}
	var stmts []stmt
	sql, args, err := store.SpendTotalsQuery(store.SpendScope{Namespace: "agents", Project: "shop"})
	if err != nil {
		t.Fatal(err)
	}
	stmts = append(stmts, stmt{"SpendTotals", sql, args})
	sqls, argss, err := store.CostsQueries(q, "day", "model", store.CostPeriod{From: q.From.AddDate(0, 0, -10), To: q.To})
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"range", "previous", "month"} { // The fourth, the first research call, reads no events.
		stmts = append(stmts, stmt{"Costs " + name, sqls[i], argss[i]})
	}
	sqls, argss = store.CodeQueries(q, "day")
	stmts = append(stmts, stmt{"CodeInRange", sqls[2], argss[2]})
	for _, s := range stmts {
		plan := explain(t, owner, s.sql, s.args)
		if strings.Contains(plan, "Seq Scan on history_events") {
			t.Errorf("%s reads all events:\n%s", s.name, plan)
		}
		for _, kind := range []string{"run.finished", "checkpoint"} {
			// The scan's line, then its condition.
			if !regexp.MustCompile(`history_events_kind_at_idx.*\n\s*Index Cond: .*kind = '` + regexp.QuoteMeta(kind) + `'`).MatchString(plan) {
				t.Errorf("%s does not find %s on history_events_kind_at_idx:\n%s", s.name, kind, plan)
			}
		}
	}
}

// fillEvents fills history_events of storetest.New's schema with events of 55
// days, mostly comments, and tells the planner.
func fillEvents(t *testing.T) {
	t.Helper()
	storetest.Exec(t, `INSERT INTO history_events (key, at, namespace, project, milestone_iid, issue_iid, task, kind, data, expires_at)
		SELECT 'e' || i, now() - i * interval '10 minutes', 'agents', CASE WHEN i % 2 = 0 THEN 'shop' ELSE 'billing' END, i % 20 + 1, i % 400 + 1, 't' || i,
			CASE WHEN i % 100 = 0 THEN 'run.finished' WHEN i % 100 = 1 THEN 'checkpoint' WHEN i % 100 = 2 THEN 'merged'
				WHEN i % 25 = 3 THEN 'run.started' ELSE 'comment' END,
			'{"costUSD": "0.5", "runCount": 1, "run": 1, "reason": "budget", "sha": "s"}', now() + interval '365 days'
		FROM generate_series(1, 8000) i`)
	storetest.Exec(t, `ANALYZE history_events`)
}

// explain is the plan of query as the planner picks it, unlike
// assertUsesIndex's, which rules out sequential scans.
func explain(t *testing.T, s *store.Store, query string, args []any) string {
	t.Helper()
	rows, _ := s.Pool().Query(t.Context(), `EXPLAIN `+query, args...)
	plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(plan, "\n")
}

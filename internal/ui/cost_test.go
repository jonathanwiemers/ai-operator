package ui

import (
	"context"
	"net/http"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

type taskCostResponse struct {
	Cost Cost `json:"cost"`
}

// checkCost compares the chip fields of got with want, and that a cost
// from calls carries its breakdown.
func checkCost(t *testing.T, what string, got Cost, want Cost) {
	t.Helper()
	if got.CostUSD != want.CostUSD || got.CostKnown != want.CostKnown || got.Tokens != want.Tokens || got.CostFrom != want.CostFrom ||
		(got.Spend != nil) != (got.CostFrom == CostFromCalls) {
		t.Errorf("%s cost = %+v, want %+v", what, got, want)
	}
}

// Without the database the chips sum the live tasks, as before.
func TestCostsFromTasks(t *testing.T) {
	for name, env := range map[string]*testEnv{
		"database off":           newTestEnv(t, &Config{Auth: AuthConfig{Mode: AuthNone}}),
		"database not connected": spendEnv(t, nil),
	} {
		var d ProjectDetail
		if code := env.get(t, "/api/v1/projects/team-a/shop", &d); code != http.StatusOK || len(d.Milestones) != 1 {
			t.Fatalf("%s: project: status %d, %+v", name, code, d)
		}
		checkCost(t, name+": project", d.Cost, Cost{CostUSD: "1.75", CostKnown: true, CostFrom: CostFromTasks})
		checkCost(t, name+": milestone row", d.Milestones[0].Cost, Cost{CostUSD: "1.75", CostKnown: true, CostFrom: CostFromTasks})
		var m MilestoneView
		if code := env.get(t, shopMilestone, &m); code != http.StatusOK {
			t.Fatalf("%s: milestone: status %d", name, code)
		}
		checkCost(t, name+": milestone", m.Cost, Cost{CostUSD: "1.75", CostKnown: true, CostFrom: CostFromTasks})
		var task taskCostResponse
		if code := env.get(t, shopTask, &task); code != http.StatusOK {
			t.Fatalf("%s: task: status %d", name, code)
		}
		checkCost(t, name+": task", task.Cost, Cost{CostUSD: "0.50", CostKnown: true, CostFrom: CostFromTasks})
	}
}

// With the database the chips sum agent_calls and legacy runs: a deleted
// task still counts, and the CRDs' costs do not.
func TestCostsFromCalls(t *testing.T) {
	owner, reader := readerStore(t)
	base := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	exp := base.Add(720 * time.Hour)
	usd := func(v float64) *float64 { return &v }
	call := func(key string, milestone, issue int64, task string, cost float64, in, out, cacheRead int64) store.Call {
		return store.Call{Key: key, At: base, Namespace: "team-a", Project: "shop", MilestoneIID: milestone, IssueIID: issue,
			Task: task, Run: 2, Seq: 1, Kind: "implement", Role: "implement", Engine: "claude", Model: "claude-opus-5-5",
			InputTokens: in, OutputTokens: out, CacheReadTokens: cacheRead, CostUSD: usd(cost), CostSource: "reported",
			ExpiresAt: exp}
	}
	if _, err := owner.InsertCalls(t.Context(), []store.Call{
		call("c1", 3, 42, "shop-42-add-paypal", 1.5, 1000, 200, 300000),
		// The task of #41 was deleted.
		call("c2", 3, 41, "shop-41-gone", 2, 10, 10, 0),
		// A Desk chat turn: the project's, no milestone's.
		call("c3", 0, 0, "shop-chat", 0.25, 1, 1, 0),
		// Another project.
		{Key: "c4", At: base, Namespace: "team-b", Project: "billing", MilestoneIID: 3, Task: "billing-7-invoice", Run: 1, Seq: 1,
			Kind: "implement", Engine: "claude", CostUSD: usd(9), CostSource: "reported", ExpiresAt: exp},
	}); err != nil {
		t.Fatal(err)
	}
	// Run 1 of #42 is from before agent_calls.
	if _, err := owner.InsertEvents(t.Context(), []store.Event{{Key: "e1", At: base.Add(-time.Hour), Namespace: "team-a", Project: "shop",
		MilestoneIID: 3, IssueIID: 42, Task: "shop-42-add-paypal", Kind: "run.finished",
		Data: map[string]any{"costUSD": "0.7500", "runCount": 1}, ExpiresAt: exp}}); err != nil {
		t.Fatal(err)
	}
	env := spendEnv(t, reader)
	// The milestone runs on autopilot, so it is in the queue too.
	var st aiv1.AgentTask
	if err := env.reader.Get(t.Context(), client.ObjectKey{Namespace: "team-a", Name: "shop-spec-m3-checkout"}, &st); err != nil {
		t.Fatal(err)
	}
	st.Spec.Autopilot = true
	if err := env.reader.Update(t.Context(), &st); err != nil {
		t.Fatal(err)
	}

	var d ProjectDetail
	if code := env.get(t, "/api/v1/projects/team-a/shop", &d); code != http.StatusOK || len(d.Milestones) != 1 || len(d.Queue) != 1 {
		t.Fatalf("project: status %d, %+v", code, d)
	}
	checkCost(t, "project", d.Cost, Cost{CostUSD: "4.50", CostKnown: true, Tokens: 301222, CostFrom: CostFromCalls})
	checkCost(t, "milestone row", d.Milestones[0].Cost, Cost{CostUSD: "4.25", CostKnown: true, Tokens: 301220, CostFrom: CostFromCalls})
	checkCost(t, "queue entry", d.Queue[0].Cost, d.Milestones[0].Cost)

	var m MilestoneView
	if code := env.get(t, shopMilestone, &m); code != http.StatusOK {
		t.Fatalf("milestone: status %d", code)
	}
	checkCost(t, "milestone", m.Cost, Cost{CostUSD: "4.25", CostKnown: true, Tokens: 301220, CostFrom: CostFromCalls})

	var task taskCostResponse
	if code := env.get(t, shopTask, &task); code != http.StatusOK {
		t.Fatalf("task: status %d", code)
	}
	checkCost(t, "task", task.Cost, Cost{CostUSD: "2.25", CostKnown: true, Tokens: 301200, CostFrom: CostFromCalls})
	if s := task.Cost.Spend; s == nil || s.LegacyCostUSD.String() != "0.75" || s.CacheReadTokens != 300000 || s.Calls != 1 {
		t.Errorf("task breakdown = %+v", s)
	}
}

func TestCallsCostUnknown(t *testing.T) {
	c := callsCost(store.SpendTotals{UnknownCalls: 2, Calls: 2, InputTokens: 100, OutputTokens: 50})
	if c.CostUSD != "" || c.CostKnown || c.Tokens != 150 || c.CostFrom != CostFromCalls || c.Spend == nil {
		t.Errorf("cost = %+v, want an unknown cost with 150 tokens", c)
	}
}

// projectCostKeys are the JSON fields of Cost.
var projectCostKeys = []string{"costUSD", "costKnown", "tokens", "costFrom", "spend"}

// statementCounter counts the statements of a pool, alone or in a batch.
type statementCounter struct{ n atomic.Int64 }

func (c *statementCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (c *statementCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (c *statementCounter) TraceBatchStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceBatchStartData) context.Context {
	c.n.Add(int64(d.Batch.Len()))
	return ctx
}

func (c *statementCounter) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}

func (c *statementCounter) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

// checkProjectList asks env for the project list and checks that it has the
// shop's task count and no cost.
func checkProjectList(t *testing.T, what string, env *testEnv) {
	t.Helper()
	var list []map[string]any
	if code := env.get(t, "/api/v1/projects", &list); code != http.StatusOK {
		t.Fatalf("%s: status %d", what, code)
	}
	if !slices.ContainsFunc(list, func(p map[string]any) bool { return p["name"] == "shop" && p["tasks"].(float64) > 0 }) {
		t.Errorf("%s: no shop with tasks in %v", what, list)
	}
	for _, p := range list {
		for _, k := range projectCostKeys {
			if v, ok := p[k]; ok {
				t.Errorf("%s: %v has %s: %v", what, p["name"], k, v)
			}
		}
	}
}

// The project list has no cost and answers without the history database.
func TestProjectsListWithoutStore(t *testing.T) {
	checkProjectList(t, "database off", newTestEnv(t, &Config{Auth: AuthConfig{Mode: AuthNone}}))
	checkProjectList(t, "database not connected", spendEnv(t, nil))
}

// The project list does not notice a history database that fails, and runs
// no statement on one that works; a single project's cost does.
func TestProjectsListRunsNoQuery(t *testing.T) {
	_, closed := readerStore(t)
	closed.Close()
	checkProjectList(t, "database fails", spendEnv(t, closed))

	pc, err := pgxpool.ParseConfig(os.Getenv("AI_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	var c statementCounter
	pc.ConnConfig.Tracer = &c
	st, err := store.OpenPool(t.Context(), pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	env := spendEnv(t, st)
	c.n.Store(0)
	checkProjectList(t, "counted", env)
	if n := c.n.Load(); n != 0 {
		t.Errorf("the project list ran %d statements, want 0", n)
	}
	env.get(t, "/api/v1/projects/team-a/shop", nil)
	if c.n.Load() == 0 {
		t.Error("the project ran no statement: the counter does not count")
	}
}

// The project inside the task answer keeps the project's cost, from the live
// tasks and from agent_calls.
func TestTaskProjectCost(t *testing.T) {
	var fromTasks struct {
		Project struct{ Cost } `json:"project"`
	}
	if code := spendEnv(t, nil).get(t, shopTask, &fromTasks); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	checkCost(t, "from tasks", fromTasks.Project.Cost, Cost{CostUSD: "1.75", CostKnown: true, CostFrom: CostFromTasks})

	owner, reader := readerStore(t)
	usd, at := 2.0, time.Now().Add(-time.Hour)
	if _, err := owner.InsertCalls(t.Context(), []store.Call{{Key: "p1", At: at, Namespace: "team-a", Project: "shop", Task: "shop-41-gone",
		Run: 1, Seq: 1, Kind: "implement", Engine: "claude", InputTokens: 10, CostUSD: &usd, CostSource: "reported", ExpiresAt: at.Add(720 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	var fromCalls TaskResponse
	if code := spendEnv(t, reader).get(t, shopTask, &fromCalls); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	checkCost(t, "from calls", fromCalls.Project.Cost, Cost{CostUSD: "2.00", CostKnown: true, Tokens: 10, CostFrom: CostFromCalls})
	if fromCalls.Project.Name != "shop" || fromCalls.Project.Tasks == 0 {
		t.Errorf("project = %+v", fromCalls.Project)
	}
}

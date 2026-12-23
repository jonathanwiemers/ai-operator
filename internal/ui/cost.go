package ui

import (
	"context"
	"strconv"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// Where a Cost comes from.
const (
	// CostFromCalls: summed from agent_calls and the runs before them, so
	// deleted tasks still count.
	CostFromCalls = "calls"
	// CostFromTasks: summed over the live tasks' status, without tokens,
	// when the history database is off or not connected.
	CostFromTasks = "tasks"
)

// Cost is what a project, milestone or task cost: its cost chip. CostUSD
// is "" when no cost is known (cursor calls without pricing), never
// "0.00".
type Cost struct {
	CostUSD   string `json:"costUSD"`
	CostKnown bool   `json:"costKnown"`
	// Tokens is the input, output and cache tokens together.
	Tokens   int64  `json:"tokens"`
	CostFrom string `json:"costFrom" tstype:"'calls' | 'tasks'"`
	// Spend is the breakdown of a cost from calls.
	Spend *store.SpendTotals `json:"spend,omitempty"`
}

// tasksCost is a cost summed over live tasks.
func tasksCost(usd float64) Cost {
	return Cost{CostUSD: aiv1.ShowCost(usd), CostKnown: true, CostFrom: CostFromTasks}
}

// callsCost is a cost summed from agent_calls.
func callsCost(t store.SpendTotals) Cost {
	return Cost{CostUSD: t.CostUSD.String(), CostKnown: t.CostUSD.Known, Tokens: t.Tokens(), CostFrom: CostFromCalls, Spend: &t}
}

// spendStore is the history database for costs, nil while it is off or not
// connected.
func (s *Server) spendStore() *store.Store {
	if !s.cfg.Research.Enabled() {
		return nil
	}
	return s.research.Load()
}

// storeOr returns override if set, else st as an R, else nil: a nil store
// is a nil R, never an R holding a nil pointer, as handlers check == nil to
// answer "history database off".
func storeOr[R comparable](override R, st *store.Store) R {
	var zero R
	if override != zero {
		return override
	}
	if st == nil {
		return zero
	}
	return any(st).(R)
}

// The store implements every reader storeOr turns it into, so its type
// assertion cannot fail.
var (
	_ costReader            = (*store.Store)(nil)
	_ pushStore             = (*store.Store)(nil)
	_ milestoneDetailReader = (*store.Store)(nil)
	_ pauseReader           = (*store.Store)(nil)
	_ milestoneLister       = (*store.Store)(nil)
	_ spendReader           = (*store.Store)(nil)
	_ lessonReader          = (*store.Store)(nil)
)

// projectCosts sets the costs of the project d and its milestones from
// agent_calls, in two queries. Without the history database, or when it
// fails, they stay the sums over the live tasks.
func (s *Server) projectCosts(ctx context.Context, d *ProjectDetail) {
	st := s.spendStore()
	if st == nil {
		return
	}
	sc := store.SpendScope{Namespace: d.Namespace, Project: d.Name}
	total, err := st.SpendTotals(ctx, sc)
	if err != nil {
		s.log.Error(err, "cannot read the project's spend", "namespace", d.Namespace, "project", d.Name)
		return
	}
	byMilestone, err := st.SpendChildTotals(ctx, sc)
	if err != nil {
		s.log.Error(err, "cannot read the milestones' spend", "namespace", d.Namespace, "project", d.Name)
		return
	}
	d.Cost = callsCost(total)
	for i := range d.Milestones {
		m := &d.Milestones[i]
		t, ok := byMilestone[strconv.FormatInt(m.IID, 10)]
		if !ok {
			// No calls and no runs: nothing spent, which is known.
			t.CostUSD.Known = true
		}
		m.Cost = callsCost(t)
		for j := range d.Queue {
			if d.Queue[j].IID == m.IID {
				d.Queue[j].Cost = m.Cost
			}
		}
	}
}

// projectListCosts sets the cost of each listed project from agent_calls in
// one query, without the breakdown. Without the history database, or when it
// fails (logged once), they stay the sums over the live tasks.
func (s *Server) projectListCosts(ctx context.Context, list []ProjectSummary) {
	st := s.spendStore()
	if st == nil || len(list) == 0 {
		return
	}
	keys := make([]store.ProjectKey, len(list))
	for i := range list {
		keys[i] = store.ProjectKey{Namespace: list[i].Namespace, Name: list[i].Name}
	}
	totals, err := st.SpendByProject(ctx, keys)
	if err != nil {
		s.log.Error(err, "cannot read the projects' spend")
		return
	}
	for i := range list {
		t, ok := totals[keys[i]]
		if !ok {
			// No calls and no runs: nothing spent, which is known.
			t.CostUSD.Known = true
		}
		list[i].Cost = callsCost(t)
		// The list has no room for the breakdown; the project's view has it.
		list[i].Cost.Spend = nil
	}
}

// scopeCost returns the cost of sc from agent_calls, or fallback without
// the history database or when it fails.
func (s *Server) scopeCost(ctx context.Context, sc store.SpendScope, fallback Cost) Cost {
	st := s.spendStore()
	if st == nil {
		return fallback
	}
	t, err := st.SpendTotals(ctx, sc)
	if err != nil {
		s.log.Error(err, "cannot read spend", "namespace", sc.Namespace, "project", sc.Project,
			"milestone", sc.MilestoneIID, "task", sc.Task)
		return fallback
	}
	return callsCost(t)
}

package store_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// Versions of the tests' prompts and guides.
const (
	oldPrompt, newPrompt = "aaaaaaaaaaaa", "bbbbbbbbbbbb"
	reviewPrompt         = "cccccccccccc"
	oldGuide, newGuide   = "111111111111", "222222222222"
)

// versionCall is a call of agents/shop, unless project says otherwise, at
// day plus hour, with the kind as its role unless role is set.
type versionCall struct {
	project       string
	issue         int64
	hour          int
	kind, role    string
	prompt, guide string
	cost          float64
	lines         int64
	expired       bool
}

func seedVersions(t *testing.T, owner *store.Store, day time.Time, calls []versionCall, findings []store.Finding, mergedShop ...int64) {
	t.Helper()
	exp, gone := time.Now().Add(24*time.Hour), time.Now().Add(-time.Hour)
	var rows []store.Call
	for i, c := range calls {
		cost := c.cost
		row := store.Call{Key: fmt.Sprintf("v/%d", i), At: day.Add(time.Duration(c.hour) * time.Hour), Namespace: "agents",
			Project: c.project, IssueIID: c.issue, Task: "t", Run: 1, Seq: int64(i), Kind: c.kind, Role: c.role, Engine: "claude",
			PromptVersion: c.prompt, GuideVersion: c.guide, CostUSD: &cost, CostSource: "reported", LinesAdded: c.lines, ExpiresAt: exp}
		if row.Project == "" {
			row.Project = "shop"
		}
		if row.Role == "" {
			row.Role = c.kind
		}
		if c.expired {
			row.ExpiresAt = gone
		}
		rows = append(rows, row)
	}
	if _, err := owner.InsertCalls(t.Context(), rows); err != nil {
		t.Fatal(err)
	}
	for i := range findings {
		f := &findings[i]
		f.Key, f.Namespace, f.Task, f.Run = fmt.Sprintf("f/%d", i), "agents", "t", 1
		if f.Project == "" {
			f.Project = "shop"
		}
		if f.ExpiresAt.IsZero() {
			f.ExpiresAt = exp
		}
	}
	if _, err := owner.InsertFindings(t.Context(), findings); err != nil {
		t.Fatal(err)
	}
	seedMetrics(t, owner, day, nil, map[string][]int64{"shop": mergedShop, "billing": {1}})
}

// checkVersions compares the groups, their costs rounded and times in UTC.
func checkVersions(t *testing.T, name string, got, want []store.VersionGroup) {
	t.Helper()
	for i := range got {
		got[i].CostUSD = math.Round(got[i].CostUSD*1e6) / 1e6
		got[i].FirstSeen, got[i].LastSeen = got[i].FirstSeen.UTC(), got[i].LastSeen.UTC()
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s =\n%+v\nwant\n%+v", name, got, want)
	}
}

// TestVersionMetrics: six issues of shop over two implementer prompts and
// two guides, with reviews, fixes and findings in two rounds; one issue is
// split over both versions and one is unmerged. billing has its own rows.
func TestVersionMetrics(t *testing.T) {
	owner := storetest.New(t)
	s := asReader(t, owner)
	day := time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)
	at := func(hour int) time.Time { return day.Add(time.Duration(hour) * time.Hour) }
	calls := []versionCall{
		// Before the range: the old version's first call. Only first seen.
		{issue: 1, hour: -48, kind: "implement", prompt: oldPrompt, guide: oldGuide, cost: 50, lines: 5000},
		// Issues 1 to 3 on the old version, 2 USD and 100 lines each.
		{issue: 1, hour: 1, kind: "implement", prompt: oldPrompt, guide: oldGuide, cost: 2, lines: 100},
		{issue: 2, hour: 2, kind: "implement", prompt: oldPrompt, guide: oldGuide, cost: 2, lines: 100},
		{issue: 3, hour: 3, kind: "implement", prompt: oldPrompt, guide: oldGuide, cost: 2, lines: 100},
		// Issue 4 is split: two new calls cost more than the larger old one.
		{issue: 4, hour: 4, kind: "implement", prompt: oldPrompt, guide: oldGuide, cost: 1.5, lines: 10},
		{issue: 4, hour: 5, kind: "implement", prompt: newPrompt, guide: newGuide, cost: 1, lines: 20},
		{issue: 4, hour: 6, kind: "implement", prompt: newPrompt, guide: newGuide, cost: 1, lines: 20},
		// Issue 5 on the new version; issue 6 too, but unmerged.
		{issue: 5, hour: 7, kind: "implement", prompt: newPrompt, guide: newGuide, cost: 1, lines: 50},
		{issue: 6, hour: 8, kind: "implement", prompt: newPrompt, guide: newGuide, cost: 3, lines: 400},
		// Reviews: two of issue 1, one each of 2 and 4. The fix of issue 1
		// has the implementer's role and its own prompt: no row.
		{issue: 1, hour: 9, kind: "review", prompt: reviewPrompt, guide: oldGuide, cost: 0.5},
		{issue: 1, hour: 10, kind: "fix", role: "implement", prompt: "dddddddddddd", guide: oldGuide, cost: 0.25, lines: 7},
		{issue: 1, hour: 11, kind: "review", prompt: reviewPrompt, guide: oldGuide, cost: 0.5},
		{issue: 2, hour: 12, kind: "review", prompt: reviewPrompt, guide: oldGuide, cost: 0.5},
		{issue: 4, hour: 13, kind: "review", prompt: reviewPrompt, guide: newGuide, cost: 0.5},
		// The spec role has no issue: a row with 0 issues.
		{hour: 14, kind: "spec", prompt: "eeeeeeeeeeee", cost: 9},
		// No rows: without a version, expired, research, after the range.
		{issue: 7, hour: 15, kind: "implement", cost: 1, lines: 10},
		{issue: 5, hour: 15, kind: "implement", prompt: "ffffffffffff", guide: "ffffffffffff", cost: 99, lines: 99, expired: true},
		{issue: 5, hour: 15, kind: "research", prompt: "999999999999", cost: 99},
		{issue: 5, hour: 24, kind: "implement", prompt: "888888888888", guide: "888888888888", cost: 99, lines: 99},
		// The unversioned calls of issue 8 cost the most: it counts nowhere.
		{issue: 8, hour: 15, kind: "implement", cost: 5, lines: 10},
		{issue: 8, hour: 15, kind: "implement", prompt: newPrompt, guide: newGuide, cost: 1, lines: 10},
		// The same version in another project is its own row.
		{project: "billing", issue: 1, hour: 16, kind: "implement", prompt: oldPrompt, guide: oldGuide, cost: 4, lines: 10},
	}
	findings := []store.Finding{
		// Issue 1: two blocking in round 1, one again in round 2.
		{IssueIID: 1, At: at(9), Round: 1, Blocking: true}, {IssueIID: 1, At: at(9), Round: 1, Blocking: true},
		{IssueIID: 1, At: at(9), Round: 1}, {IssueIID: 1, At: at(11), Round: 2, Blocking: true},
		{IssueIID: 4, At: at(13), Round: 1, Blocking: true},
		// Not counted: expired, out of the range, without an issue.
		{IssueIID: 2, At: at(12), Round: 1, Blocking: true, ExpiresAt: time.Now().Add(-time.Hour)},
		{IssueIID: 2, At: at(-1), Round: 1, Blocking: true}, {IssueIID: 2, At: at(24), Round: 1, Blocking: true},
		{At: at(12), Round: 1, Blocking: true},
		{Project: "billing", IssueIID: 1, At: at(17), Round: 1, Blocking: true},
	}
	seedVersions(t, owner, day, calls, findings, 1, 2, 3, 4, 5)

	shop := store.ProjectKey{Namespace: "agents", Name: "shop"}
	billing := store.ProjectKey{Namespace: "agents", Name: "billing"}
	q := store.CostQuery{Projects: []store.ProjectKey{shop, billing}, From: day, To: at(24), Kind: "review", Engine: "cursor"}
	got, err := s.VersionMetrics(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	// Old: issues 1 to 3, 6 USD and 1.75 of reviews and the fix. New: 4 (3.5
	// and a review), 5 and the unmerged 6, whose 400 lines do not count.
	oldGroup := store.VersionGroup{Namespace: "agents", Project: "shop", Role: "implement", Version: oldPrompt,
		FirstSeen: at(-48), LastSeen: at(4), Issues: 3, MergedIssues: 3, ReviewCalls: 3, BlockingFindings: 3, FixCalls: 1,
		MergedLines: 300, CostUSD: 7.75}
	newGroup := store.VersionGroup{Namespace: "agents", Project: "shop", Role: "implement", Version: newPrompt,
		FirstSeen: at(5), LastSeen: at(15), Issues: 3, MergedIssues: 2, ReviewCalls: 1, BlockingFindings: 1,
		MergedLines: 100, CostUSD: 8}
	billingGroup := store.VersionGroup{Namespace: "agents", Project: "billing", Role: "implement", Version: oldPrompt,
		FirstSeen: at(16), LastSeen: at(16), Issues: 1, MergedIssues: 1, BlockingFindings: 1, MergedLines: 10, CostUSD: 4}
	checkVersions(t, "prompts", got.Prompts, []store.VersionGroup{
		billingGroup,
		{Namespace: "agents", Project: "shop", Role: "spec", Version: "eeeeeeeeeeee", FirstSeen: at(14), LastSeen: at(14)},
		// The reviewer's version owns the issues it reviewed: 1, 2 and 4.
		{Namespace: "agents", Project: "shop", Role: "review", Version: reviewPrompt, FirstSeen: at(9), LastSeen: at(13),
			Issues: 3, MergedIssues: 3, ReviewCalls: 4, BlockingFindings: 4, FixCalls: 1, MergedLines: 250, CostUSD: 9.75},
		newGroup, oldGroup,
	})
	guide := func(g store.VersionGroup, version string) store.VersionGroup {
		g.Role, g.Version = "", version
		return g
	}
	checkVersions(t, "guides", got.Guides, []store.VersionGroup{
		guide(billingGroup, oldGuide), guide(newGroup, newGuide), guide(oldGroup, oldGuide)})

	// One project only; no projects give empty slices.
	one, err := s.VersionMetrics(t.Context(), store.CostQuery{Projects: []store.ProjectKey{billing}, From: day, To: at(24)})
	if err != nil {
		t.Fatal(err)
	}
	checkVersions(t, "billing's prompts", one.Prompts, []store.VersionGroup{billingGroup})
	none, err := s.VersionMetrics(t.Context(), store.CostQuery{From: day, To: at(24)})
	if err != nil || none.Prompts == nil || none.Guides == nil || len(none.Prompts)+len(none.Guides) != 0 {
		t.Errorf("no projects = %+v, %v", none, err)
	}
}

// TestVersionMetricsUseIndexes: both statements read agent_calls through an
// index by project and review_findings through its (namespace, project, at)
// index, not a scan of the tables.
func TestVersionMetricsUseIndexes(t *testing.T) {
	owner := storetest.New(t)
	q := store.CostQuery{Projects: []store.ProjectKey{{Namespace: "agents", Name: "shop"}},
		From: time.Now().Add(-30 * 24 * time.Hour), To: time.Now()}
	sqls, args := store.VersionMetricsQueries(q)
	if len(sqls) != 2 {
		t.Fatalf("%d statements, want 2", len(sqls))
	}
	for i, sql := range sqls {
		assertUsesIndex(t, owner.Pool(), sql, args[i], "agent_calls_project_at_idx")
		assertUsesIndex(t, owner.Pool(), sql, args[i], "review_findings_project_at_idx")
	}
}

// TestVersionMetricsComputeFiguresOnce: the plan of both statements computes
// the figures on their own, not inside the join, where they would be computed
// once per version.
func TestVersionMetricsComputeFiguresOnce(t *testing.T) {
	owner := storetest.New(t)
	sqls, args := store.VersionMetricsQueries(store.CostQuery{Projects: []store.ProjectKey{{Namespace: "agents", Name: "shop"}},
		From: time.Now().Add(-30 * 24 * time.Hour), To: time.Now()})
	for i, sql := range sqls {
		rows, _ := owner.Pool().Query(t.Context(), "EXPLAIN "+sql, args[i]...)
		plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		if text := strings.Join(plan, "\n"); !strings.Contains(text, "CTE figures") {
			t.Errorf("statement %d computes the figures inside the join:\n%s", i, text)
		}
	}
}

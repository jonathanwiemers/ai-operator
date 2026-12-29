package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// goldenProjects are the projects goldenCosts asks for; seedGoldenCosts also
// stores calls of one they leave out.
var goldenProjects = []store.ProjectKey{{Namespace: "team-a", Name: "billing"}, {Namespace: "team-a", Name: "shop"}, {Namespace: "team-b", Name: "site"}}

// seedGoldenCosts stores calls and runs from 2026-09-01 to 2026-11-08: every
// project, engine and several kinds and models, with subagent models, models
// that do not sum to their row, unknown costs, unmetered calls, step commits,
// checkpoints, and events from before agent_calls. They never expire: the
// queries compare the expiry with the database's clock.
func seedGoldenCosts(t *testing.T, owner *store.Store) {
	t.Helper()
	exp := time.Date(2999, 1, 1, 0, 0, 0, 0, time.UTC)
	start := time.Date(2026, 9, 1, 5, 30, 0, 0, time.UTC)
	usd := func(v float64) *float64 { return &v }
	projects := append([]store.ProjectKey{{Namespace: "team-b", Name: "hidden"}}, goldenProjects...)
	kinds := []string{aiv1.CallKindImplement, aiv1.CallKindReview, aiv1.CallKindFix, aiv1.CallKindImplement, aiv1.CallKindResearch, aiv1.CallKindPilot, aiv1.CallKindChat}
	var calls []store.Call
	for i := range int64(230) {
		p := projects[i*7%4]
		c := store.Call{Key: fmt.Sprintf("g%d", i), At: start.Add(time.Duration(i) * 7 * time.Hour), Namespace: p.Namespace, Project: p.Name,
			MilestoneIID: 1 + i%3, IssueIID: 10 + i%5, Task: fmt.Sprintf("%s-%d", p.Name, i), Run: 1, Seq: 1, Kind: kinds[i%7], Role: kinds[i%7],
			Engine: "claude", Model: "claude-opus-5-5", CostSource: "reported", CostUSD: usd(float64(i%11)*0.37 + 0.0101),
			InputTokens: 100 + i, OutputTokens: 20 + i%9, CacheReadTokens: 1000 * (i % 6), CacheWriteTokens: 50 * (i % 4), DurationMS: 1000 + i,
			TokenBasis: int16(i % 2), ExpiresAt: exp}
		switch i % 5 {
		case 1: // A subagent: the models sum to the row.
			c.SubagentCalls = 2
			c.Models = []store.CallModel{
				{Model: "claude-opus-5-5", InputTokens: c.InputTokens - 40, OutputTokens: c.OutputTokens - 5, CacheReadTokens: c.CacheReadTokens, CacheWriteTokens: c.CacheWriteTokens, CostUSD: usd(*c.CostUSD - 0.004)},
				{Model: "claude-haiku-5-5", InputTokens: 40, OutputTokens: 5, CostUSD: usd(0.004)},
			}
		case 2: // Tokens without a cost.
			c.Engine, c.Model, c.CostUSD, c.CostSource = "cursor", "gpt-5", nil, "unknown"
		case 3: // Models that do not sum to the row: it stays whole.
			c.Engine, c.Model = "claude-api", "claude-sonnet-5-5"
			c.Models = []store.CallModel{{Model: "claude-sonnet-5-5", InputTokens: 1, CostUSD: usd(0.5)}}
		case 4:
			if i%3 == 0 { // Neither cost nor tokens.
				c.Engine, c.Model, c.CostUSD, c.CostSource = "cursor", "auto", nil, "unknown"
				c.InputTokens, c.OutputTokens, c.CacheReadTokens, c.CacheWriteTokens = 0, 0, 0, 0
			}
		}
		if c.Kind == aiv1.CallKindImplement {
			c.LinesAdded, c.LinesDeleted, c.StepGateNudges = i*3%170, i%13, int32(i%2)
		}
		if i%17 == 0 {
			c.Checkpoint, c.CheckpointSHA = "turns", fmt.Sprintf("sha%d", i)
		}
		calls = append(calls, c)
	}
	if _, err := owner.InsertCalls(t.Context(), calls); err != nil {
		t.Fatal(err)
	}
	var events []store.Event
	event := func(kind, task string, p store.ProjectKey, at time.Time, data map[string]any) {
		events = append(events, store.Event{Key: fmt.Sprintf("h%d", len(events)), At: at, Namespace: p.Namespace, Project: p.Name,
			MilestoneIID: 1, IssueIID: 9, Task: task, Kind: kind, Data: data, ExpiresAt: exp})
	}
	for i := range 40 {
		p, at := projects[i%4], start.Add(time.Duration(i)*41*time.Hour)
		event("run.finished", fmt.Sprintf("old-%d", i), p, at, map[string]any{"costUSD": fmt.Sprintf("%d.%04d", i%4, i*137), "runCount": 1})
		event("checkpoint", fmt.Sprintf("old-%d", i), p, at, map[string]any{"run": 2, "reason": "budget", "sha": fmt.Sprintf("lost%d", i)})
		event("run.finished", fmt.Sprintf("free-%d", i), p, at, map[string]any{"runCount": 1})
	}
	// Runs and checkpoints a call already carries count once.
	for _, c := range []store.Call{calls[119], calls[170]} {
		p := store.ProjectKey{Namespace: c.Namespace, Name: c.Project}
		event("run.finished", c.Task, p, c.At, map[string]any{"costUSD": "50.0000", "runCount": 1})
		event("checkpoint", c.Task, p, c.At, map[string]any{"run": 1, "reason": "turns", "sha": c.CheckpointSHA})
	}
	if _, err := owner.InsertEvents(t.Context(), events); err != nil {
		t.Fatal(err)
	}
}

// TestCostsGolden compares every field of the Costs answer with
// testdata/costs_golden.txt, recorded from the code that ran ten statements
// (before #1262), one line per case and field. A difference is a changed
// figure: do not record the file anew to make a faster query pass.
func TestCostsGolden(t *testing.T) {
	owner, reader := readerStore(t)
	seedGoldenCosts(t, owner)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	// 30 days across the end of summer time, up to "today".
	today := time.Date(2026, 11, 8, 0, 0, 0, 0, berlin)
	base := store.CostQuery{Projects: goldenProjects, From: today.AddDate(0, 0, -29), To: today.AddDate(0, 0, 1), Loc: berlin}
	with := func(change func(*store.CostQuery)) store.CostQuery {
		q := base
		change(&q)
		return q
	}
	var got strings.Builder
	for _, c := range []struct {
		name, group, bucket string
		q                   store.CostQuery
	}{
		{"all", "project", "day", base},
		{"all by model", "model", "week", base},
		{"project", "kind", "week", with(func(q *store.CostQuery) { q.Projects = goldenProjects[1:2] })},
		{"kind", "engine", "week", with(func(q *store.CostQuery) { q.Kind = aiv1.CallKindImplement })},
		{"engine", "model", "week", with(func(q *store.CostQuery) { q.Engine = "claude" })},
		{"excluded kind", "kind", "month", with(func(q *store.CostQuery) { q.ExcludeKinds = []string{aiv1.CallKindResearch} })},
	} {
		v, err := costsView(t.Context(), reader, costParams{q: c.q, rng: "30d", group: c.group, bucket: c.bucket,
			first: c.q.From, last: today, today: today, earliest: today.AddDate(-1, 0, 0)})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if v.ResearchSince != nil { // The driver answers in the machine's zone.
			utc := v.ResearchSince.UTC()
			v.ResearchSince = &utc
		}
		fmt.Fprint(&got, goldenLines(t, c.name, v))
	}
	want, err := os.ReadFile("testdata/costs_golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	g, w := strings.Split(got.String(), "\n"), strings.Split(string(want), "\n")
	if len(g) != len(w) {
		t.Fatalf("%d lines, want %d", len(g), len(w))
	}
	for i := range g {
		if g[i] != w[i] {
			t.Errorf("line %d:\n got %s\nwant %s", i+1, g[i], w[i])
		}
	}
}

// goldenLines is v's JSON as a line "name: field: value" per field.
func goldenLines(t *testing.T, name string, v CostsView) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	d := json.NewDecoder(strings.NewReader(string(raw)))
	if _, err := d.Token(); err != nil {
		t.Fatal(err)
	}
	for d.More() {
		field, err := d.Token()
		if err != nil {
			t.Fatal(err)
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s: %s: %s\n", name, field, value)
	}
	return b.String()
}

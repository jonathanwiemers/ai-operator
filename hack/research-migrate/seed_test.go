/*
Copyright 2026 Jonathan Wiemers.

Licensed under the Apache License, Version 2.0.
*/
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"maps"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/yaml"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/lessons"
	"github.com/jonathanwiemers/ai-operator/internal/research/blocks"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// The seed's results pass the validator, so the pages show them; the
// hostile one fails, so the UI must withhold it. The seed hashes item URLs
// with sha256 in SQL, which matches blocks.URLHash only for normalized URLs.
func TestSeedResults(t *testing.T) {
	sql, err := os.ReadFile("../research-seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	good := regexp.MustCompile(`(?s)\$json\$(.*?)\$json\$`).FindAllSubmatch(sql, -1)
	if len(good) != 3 {
		t.Fatalf("%d $json$ results, want 3", len(good))
	}
	types := map[string]bool{}
	for i, m := range good {
		res, warnings, err := blocks.Validate(bytes.TrimSpace(m[1]))
		if err != nil || len(warnings) > 0 {
			t.Errorf("result %d: %v, warnings %v", i, err, warnings)
			continue
		}
		for _, b := range res.Blocks {
			types[b.Type] = true
			if b.Items == nil {
				continue
			}
			for _, it := range b.Items.Items {
				if sum := sha256.Sum256([]byte(it.URL)); !bytes.Equal(sum[:], blocks.URLHash(it.URL)) {
					t.Errorf("item URL %s is not normalized", it.URL)
				}
			}
		}
	}
	for _, typ := range []string{blocks.TypeHeading, blocks.TypeMarkdown, blocks.TypeItems, blocks.TypeTable,
		blocks.TypeStats, blocks.TypeLinks} {
		if !types[typ] {
			t.Errorf("no %s block in the seed", typ)
		}
	}
	hostile := regexp.MustCompile(`(?s)\$hostile\$(.*?)\$hostile\$`).FindAllSubmatch(sql, -1)
	if len(hostile) != 1 {
		t.Fatalf("%d $hostile$ results, want 1", len(hostile))
	}
	if _, _, err := blocks.Validate(bytes.TrimSpace(hostile[0][1])); err == nil {
		t.Error("the hostile result passes validation")
	}
}

// The seed applies to a migrated database, and the Spend tab sums its agent
// calls and the run from before token tracking; #77's run 1 counts its calls,
// not its run.finished event, and the cursor fix has no cost.
func TestSeedSpend(t *testing.T) {
	st := storetest.New(t)
	sql, err := os.ReadFile("../research-seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, string(sql))
	ctx := t.Context()
	sum := func(sc store.SpendScope) store.Spend {
		t.Helper()
		sc.Namespace, sc.Project = "research-dev", "dev"
		sp, err := st.Spend(ctx, sc)
		if err != nil {
			t.Fatal(err)
		}
		return sp
	}
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-6 {
			t.Errorf("%s: $%.4f, want $%.4f", what, got, want)
		}
	}

	p := sum(store.SpendScope{})
	near("project", p.Totals.CostUSD.USD, 11.06)
	if p.Totals.Calls != 10 || p.Totals.UnknownCalls != 1 || len(p.Children) != 2 {
		t.Errorf("project: %d calls, %d unknown, %d children", p.Totals.Calls, p.Totals.UnknownCalls, len(p.Children))
	}

	m := sum(store.SpendScope{MilestoneIID: 4})
	near("milestone", m.Totals.CostUSD.USD, 11.01)
	near("milestone legacy", m.Totals.LegacyCostUSD.USD, 1.75)
	var keys []string
	for _, c := range m.Children {
		keys = append(keys, c.Level+"/"+c.Key)
	}
	if want := []string{"issue/77", "issue/78", "milestone/4"}; !slices.Equal(keys, want) {
		t.Errorf("milestone children %v, want %v", keys, want)
	}
	if m.Totals.SubagentCalls != 2 {
		t.Errorf("milestone: %d subagent calls, want 2", m.Totals.SubagentCalls)
	}

	i := sum(store.SpendScope{MilestoneIID: 4, IssueIID: 77})
	near("#77", i.Totals.CostUSD.USD, 6.63)
	if len(i.Children) != 2 {
		t.Errorf("#77: %d runs, want 2", len(i.Children))
	}

	r := sum(store.SpendScope{MilestoneIID: 4, IssueIID: 77, Task: "dev-issue-77", Run: 2})
	if len(r.Children) != 2 || r.Totals.UnknownCalls != 1 {
		t.Fatalf("#77 run 2: %d calls, %d unknown", len(r.Children), r.Totals.UnknownCalls)
	}
	if fix := r.Children[0].Call; fix == nil || fix.CostSource != "unknown" || fix.CostUSD != nil || fix.FallbackFrom != "claude" {
		t.Errorf("#77 run 2 call 4: %+v", fix)
	}
}

// The seed's Desk milestones: a running, a paused, a waiting (running without
// an active issue) and two done ones, one with a retrospective and its three
// follow-ups, the older one without spend. The paused one shows paused time.
func TestSeedDeskMilestones(t *testing.T) {
	st := storetest.New(t)
	sql, err := os.ReadFile("../research-seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Twice in a row: the second run replaces the rows.
	storetest.Exec(t, string(sql))
	storetest.Exec(t, string(sql))
	ctx := t.Context()
	dev := store.ProjectKey{Namespace: "research-dev", Name: "dev"}
	web := store.ProjectKey{Namespace: "research-dev", Name: "web"}
	rows, err := st.Milestones(ctx, store.MilestoneQuery{Projects: []store.ProjectKey{dev, web}})
	if err != nil {
		t.Fatal(err)
	}
	type key struct {
		p   string
		iid int64
	}
	got := map[key]store.MilestoneRow{}
	for _, r := range rows {
		got[key{r.Project.Name, r.IID}] = r
	}
	if len(rows) != 5 {
		t.Fatalf("%d milestones, want 5", len(rows))
	}
	if r := got[key{"web", 2}]; r.Phase != "running" || r.Issues != 5 || r.Merged != 2 || !r.Spend.CostUSD.Known {
		t.Errorf("running: %+v", r)
	}
	if r := got[key{"web", 3}]; r.Phase != "paused" || r.State != "open" {
		t.Errorf("paused: %+v", r)
	}
	if r := got[key{"dev", 5}]; r.Phase != "running" || r.Merged != 1 {
		t.Errorf("waiting: %+v", r)
	}
	if r := got[key{"dev", 3}]; r.State != "closed" || r.Spend.CostUSD.Known {
		t.Errorf("old done milestone has spend: %+v", r)
	}
	if r := got[key{"dev", 4}]; r.State != "closed" || !r.Spend.CostUSD.Known || r.FollowUpsOpen != 1 {
		t.Errorf("done: %+v", r)
	}

	d, err := st.Milestone(ctx, dev, 4, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.RetroText, "## Leftovers") || strings.Contains(d.RetroText, "<") || d.RetroPostedAt.IsZero() {
		t.Errorf("retrospective: %q posted %v", d.RetroText, d.RetroPostedAt)
	}
	var states []string
	for _, f := range d.FollowUps {
		states = append(states, f.State)
	}
	if want := []string{"open", "issue", "dismissed"}; !slices.Equal(states, want) || d.FollowUps[1].TargetIID == 0 {
		t.Errorf("follow-ups %v: %+v", states, d.FollowUps)
	}

	p, err := st.Milestone(ctx, web, 3, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Issues) != 3 || p.Issues[0].PausedSec < 5400 || p.Issues[0].WallSec == 0 || p.Issues[0].AgentMS == 0 {
		t.Errorf("paused milestone issues: %+v", p.Issues)
	}
}

// The seed, applied twice, fills the Metrics page's version and findings
// sections: two prompt and guide versions of web with merged issues, and one
// title in three spellings and two milestones.
func TestSeedVersionsAndFindings(t *testing.T) {
	st := storetest.New(t)
	sql, err := os.ReadFile("../research-seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, string(sql))
	storetest.Exec(t, string(sql))
	q := store.CostQuery{Projects: []store.ProjectKey{{Namespace: "research-dev", Name: "web"}},
		From: time.Now().AddDate(0, 0, -7), To: time.Now()}
	v, err := st.VersionMetrics(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	for name, gs := range map[string][]store.VersionGroup{"prompt": v.Prompts, "guide": v.Guides} {
		if len(gs) != 2 {
			t.Errorf("%d %s versions, want 2", len(gs), name)
		}
		for _, g := range gs {
			if g.Issues == 0 || g.MergedIssues == 0 || g.MergedLines == 0 {
				t.Errorf("%s version without merged issues: %+v", name, g)
			}
		}
	}
	f, err := st.FindingsInRange(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	reviewers := map[string]bool{}
	for _, c := range f.Counts {
		total += c.Count
		reviewers[c.Reviewer] = true
	}
	if total != 10 || len(reviewers) != 2 {
		t.Errorf("%d findings of %d reviewers, want 10 of 2", total, len(reviewers))
	}
	if want := (store.FindingTitle{Title: "MISSING ERROR HANDLING", Count: 4, Milestones: 2}); len(f.Titles) == 0 || f.Titles[0] != want {
		t.Errorf("titles %+v, want first %+v", f.Titles, want)
	}
}

// The seed, applied twice, fills the Metrics page's cases: every handler, a
// cause that repeats across projects, the loose issues queue and an open
// case nobody acted on, which counts nowhere.
func TestSeedCases(t *testing.T) {
	st := storetest.New(t)
	sql, err := os.ReadFile("../research-seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, string(sql))
	storetest.Exec(t, string(sql))
	c, err := st.CasesInRange(t.Context(), store.CostQuery{Projects: []store.ProjectKey{
		{Namespace: "research-dev", Name: "dev"}, {Namespace: "research-dev", Name: "web"}},
		From: time.Now().AddDate(0, 0, -7), To: time.Now()}, "day")
	if err != nil {
		t.Fatal(err)
	}
	// Issues merged in dev's milestones 4 and 5 and web's 2 and 3.
	if want := (store.CaseTotals{Owner: 5, OwnerInMilestones: 4, MergedMilestones: 4}); c.Totals != want {
		t.Errorf("totals %+v, want %+v", c.Totals, want)
	}
	var sum store.CaseBucket
	for _, b := range c.Buckets {
		sum.Owner, sum.Pilot, sum.Operator = sum.Owner+b.Owner, sum.Pilot+b.Pilot, sum.Operator+b.Operator
	}
	if want := (store.CaseBucket{Owner: 5, Pilot: 2, Operator: 1}); sum != want {
		t.Errorf("buckets sum to %+v, want %+v", sum, want)
	}
	if want := (store.CaseKind{Kind: "ciRed", Closed: 3, Pilot: 1}); len(c.Kinds) != 4 || c.Kinds[0] != want {
		t.Errorf("kinds %+v, want 4, first %+v", c.Kinds, want)
	}
	if want := (store.CaseCause{Kind: "ciRed", Cause: "CI of !211 is red: lint", Count: 3, Milestones: 3}); len(c.Causes) != 3 || c.Causes[0] != want {
		t.Errorf("causes %+v, want 3, first %+v", c.Causes, want)
	}
	// Every action belongs to a case.
	if rows := storetest.Rows(t, `SELECT count(*)::text, count(c.key)::text FROM pilot_case_actions a
		LEFT JOIN pilot_cases c ON c.key = a.case_key`); rows[0][0] != "8" || rows[0][1] != "8" {
		t.Errorf("actions, with a case: %v, want 8 and 8", rows[0])
	}
}

// hack/research-dev.yaml has an AgentResearch for every research of the seed
// in its namespace, with fields the CRD knows.
func TestDevResearches(t *testing.T) {
	raw, err := os.ReadFile("../research-dev.yaml")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for doc := range bytes.SplitSeq(raw, []byte("\n---\n")) {
		var ar aiv1.AgentResearch
		if err := yaml.UnmarshalStrict(doc, &ar); err != nil {
			t.Fatal(err)
		}
		if ar.Kind == "AgentResearch" {
			if ar.Namespace != "research-dev" || ar.Spec.Prompt == "" || ar.Spec.ProjectRef == "" {
				t.Errorf("research %s/%s: %+v", ar.Namespace, ar.Name, ar.Spec)
			}
			names[ar.Name] = true
		}
	}
	sql, err := os.ReadFile("../research-seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	seeded := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\('[0-9a-f-]{36}', '([a-z-]+)'`).FindAllSubmatch(sql, -1) {
		seeded[string(m[1])] = true
	}
	if !maps.Equal(names, seeded) {
		t.Errorf("researches in research-dev.yaml %v, in the seed %v", names, seeded)
	}
}

// The seed's lessons proposals: one open, one dismissed, and one accepted
// whose issue has merged, with a baseline. Running it again replaces them.
func TestSeedLessons(t *testing.T) {
	st := storetest.New(t)
	sql, err := os.ReadFile("../research-seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, string(sql))
	storetest.Exec(t, string(sql))
	ctx, now := t.Context(), time.Now()
	web := store.ProjectKey{Namespace: "research-dev", Name: "web"}
	keys := []store.ProjectKey{{Namespace: "research-dev", Name: "dev"}, web}
	open, err := st.OpenLessons(ctx, keys)
	if err != nil || len(open) != 1 || len(open[0].Evidence) != 2 || now.Sub(open[0].CreatedAt) > store.LessonOpenFor {
		t.Errorf("open: %+v, %v", open, err)
	}
	decided, err := st.DecidedLessons(ctx, keys, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	byIssue := map[int64]store.Lesson{}
	for _, l := range decided {
		byIssue[l.IssueIID] = l
	}
	if d := byIssue[0]; len(decided) != 4 || d.State != store.LessonDismissed || d.Reason == "" || d.DecidedBy == "" {
		t.Fatalf("decided: %+v", decided)
	}
	a := byIssue[40]
	landed, err := st.LessonLanded(ctx, web, a.IssueIID, now)
	if err != nil || landed == nil || len(a.Baseline) == 0 {
		t.Fatalf("accepted: %+v, landed %v, %v", a, landed, err)
	}
	f, err := st.LessonFigure(ctx, web, a.Metric, landed.Add(time.Microsecond), now, now)
	if err != nil || f.Issues != 2 || f.Value == nil || *f.Value != 0.5 {
		t.Errorf("after: %+v, %v", f, err)
	}

	// The results are what the operator would store for these counts.
	results, _, err := st.LessonResults(ctx, keys, store.LessonCursor{}, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	var verdicts []string
	for _, l := range results {
		verdicts = append(verdicts, l.Verdict)
	}
	if want := []string{"gotWorse", "helped", "tooEarly", ""}; !slices.Equal(verdicts, want) {
		t.Errorf("verdicts %q, want %q", verdicts, want)
	}
	for _, l := range append(open, results...) {
		if l.Problem == "" {
			t.Errorf("%q names no problem", l.Title)
		}
		if l.State == store.LessonDismissed {
			continue
		}
		var c lessons.Counts
		if err := json.Unmarshal(l.Counts, &c); err != nil {
			t.Fatalf("%q: counts %s: %v", l.Title, l.Counts, err)
		}
		j := lessons.Judge(c.Before.Tally, c.After)
		if l.State == store.LessonAccepted && string(j.Verdict) != l.Verdict || c.Expected == nil || math.Abs(*c.Expected-*j.Expected) > 1e-9 ||
			c.Needed == nil || *c.Needed != *j.Needed {
			t.Errorf("%q: verdict %q, counts %s, judged %+v", l.Title, l.Verdict, l.Counts, j)
		}
		// Weeks have a Monday, and the lesson's own is the ninth.
		if len(l.Jobs) == 0 {
			continue
		}
		center := now
		if l.LiveAt != nil {
			center = *l.LiveAt
		}
		if monday, err := time.Parse(time.DateOnly, c.Weeks[8].Week); err != nil || monday.Weekday() != time.Monday ||
			center.Sub(monday) < 0 || center.Sub(monday) > 8*24*time.Hour {
			t.Errorf("%q: ninth week %+v, live %v, %v", l.Title, c.Weeks[8], l.LiveAt, err)
		}
	}
}

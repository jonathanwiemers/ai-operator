package lessons

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

var (
	shop = store.ProjectKey{Namespace: "agents", Name: "shop"}
	now  = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
)

// fakeSource returns fixed rows and records what was asked for.
type fakeSource struct {
	rows                             []store.LessonRow
	cases                            []store.LessonCaseGroup
	versions                         store.VersionMetrics
	evidenceErr, caseErr, versionErr error
	since                            time.Time
	query                            store.CostQuery
}

func (f *fakeSource) LessonEvidence(_ context.Context, _ store.ProjectKey, since time.Time) ([]store.LessonRow, error) {
	f.since = since
	return f.rows, f.evidenceErr
}

func (f *fakeSource) LessonCases(context.Context, store.ProjectKey, time.Time) ([]store.LessonCaseGroup, error) {
	return f.cases, f.caseErr
}

func (f *fakeSource) VersionMetrics(_ context.Context, q store.CostQuery) (store.VersionMetrics, error) {
	f.query = q
	return f.versions, f.versionErr
}

// problem is a row of a milestone, hours before now.
func problem(milestone int64, hours int, text string) store.LessonRow {
	return store.LessonRow{Kind: store.LessonProblem, Text: text, Count: 1, Milestones: []int64{milestone}, Issues: []int64{},
		At: now.Add(-time.Duration(hours) * time.Hour)}
}

func encode(t *testing.T, d *Digest) []byte {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLessonBuildOrderAndRoundTrip(t *testing.T) {
	local := time.FixedZone("CET", 3600)
	group := func(i int) store.VersionGroup {
		return store.VersionGroup{Role: "implement", Version: fmt.Sprintf("v%d", i), FirstSeen: now.In(local), LastSeen: now.In(local), Issues: 2, CostUSD: 1.5}
	}
	f := &fakeSource{rows: []store.LessonRow{problem(1, 3, "oldest"), problem(3, 1, "b"), problem(2, 1, "a"), problem(2, 2, "middle")}}
	for i := range maxFigures + 5 {
		f.versions.Prompts = append(f.versions.Prompts, group(i))
	}
	f.rows[0].At = f.rows[0].At.In(local)
	f.rows[0].Issues = nil
	d, err := Build(t.Context(), f, shop, now.In(local))
	if err != nil {
		t.Fatal(err)
	}
	if want := now.Add(-Window); !f.since.Equal(want) || !f.query.From.Equal(want) || !f.query.To.Equal(now) ||
		!slices.Equal(f.query.Projects, []store.ProjectKey{shop}) {
		t.Errorf("asked since %v and for %+v", f.since, f.query)
	}
	var got []string
	for _, it := range d.Items {
		got = append(got, it.Ref+" "+it.Text)
	}
	if want := []string{"E1 a", "E2 b", "E3 middle", "E4 oldest"}; !slices.Equal(got, want) || d.Cut {
		t.Errorf("items = %q, cut %v, want %q and not cut", got, d.Cut, want)
	}
	if len(d.Prompts) != maxFigures || d.Prompts[0].Version != "v0" || len(d.Guides) != 0 {
		t.Errorf("figures = %d prompts from %q, %d guides", len(d.Prompts), d.Prompts[0].Version, len(d.Guides))
	}
	b := encode(t, d)
	if strings.Contains(string(b), "null") {
		t.Errorf("JSON has a null: %s", b)
	}
	var back Digest
	if err := json.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(&back, d) {
		t.Errorf("round trip = %+v, %v\nwant %+v", back, err, d)
	}

	// The order of the rows does not matter.
	slices.Reverse(f.rows)
	again, err := Build(t.Context(), f, shop, now)
	if err != nil || string(encode(t, again)) != string(b) {
		t.Errorf("rebuilt digest differs: %v", err)
	}
}

func TestLessonBuildTexts(t *testing.T) {
	long := strings.Repeat("ä", 1000)
	row := func(kind, text, state, answer string) store.LessonRow {
		return store.LessonRow{Kind: kind, Text: text, State: state, Answer: answer, Count: 5}
	}
	blocking := row(store.LessonFinding, "Missing\r\n\ttest\u2028 now", "", "")
	blocking.Blocking = 2
	for _, tc := range []struct {
		row  store.LessonRow
		want string
	}{
		{blocking, "Missing test now (2 of 5 blocking)"},
		{row(store.LessonFinding, "Typo", "", ""), "Typo"},
		{row(store.LessonQuestion, "Which?", "answered", "This\none"), "Which? → answer: This one"},
		{row(store.LessonQuestion, "Which?", "answered", ""), "Which? → answer: free text"},
		{row(store.LessonQuestion, "Which?", "open", ""), "Which? → no answer (open)"},
		{row(store.LessonRevisit, "Revisit D1?", "superseded", ""), "Revisit D1? → no answer (superseded)"},
		{row(store.LessonFollowUp, "Split", "open", ""), "Split → open"},
		{row(store.LessonFollowUp, "Split", "dismissed", ""), "Split → dismissed"},
		{row(store.LessonFollowUp, "Split", "issue", ""), "Split → became an issue"},
		{row(store.LessonFollowUp, "Split", "milestone", ""), "Split → taken into a milestone"},
		{row(store.LessonCIJob, "test", "", ""), "test"},
		{row(store.LessonQuestion, long, "answered", long),
			strings.Repeat("ä", maxText/2) + "… → answer: " + strings.Repeat("ä", maxAnswer/2) + "…"},
	} {
		if got := item(tc.row).Text; got != tc.want {
			t.Errorf("text = %q, want %q", got, tc.want)
		}
	}
}

func TestLessonBuildCap(t *testing.T) {
	f := &fakeSource{}
	const n = 2000
	for i := range n {
		// "<" takes six bytes in JSON: the cap is of the encoded digest.
		f.rows = append(f.rows, problem(int64(i%4+1), i%1000, strings.Repeat("<", i%300)+fmt.Sprint(i)))
	}
	d, err := Build(t.Context(), f, shop, now)
	if err != nil {
		t.Fatal(err)
	}
	size := len(encode(t, d))
	if size > MaxBytes || size < MaxBytes-3000 || len(d.Items) == 0 || len(d.Items) >= n {
		t.Fatalf("%d bytes with %d items, want just under %d bytes", size, len(d.Items), MaxBytes)
	}
	if !d.Cut {
		t.Error("the digest does not say that it was cut")
	}
	for i, it := range d.Items {
		if it.Ref != fmt.Sprintf("E%d", i+1) {
			t.Fatalf("item %d has ref %s", i, it.Ref)
		}
	}
	// Everything newer than the oldest item kept is kept.
	last, newer := d.Items[len(d.Items)-1].At, 0
	for _, r := range f.rows {
		if r.At.After(last) {
			newer++
		}
	}
	if newer >= len(d.Items) || !slices.IsSortedFunc(d.Items, func(a, b Item) int { return b.At.Compare(a.At) }) {
		t.Errorf("%d rows are newer than the last of %d items", newer, len(d.Items))
	}
}

func TestLessonBuildEvidenceBar(t *testing.T) {
	two := []store.LessonRow{problem(1, 1, "a"), problem(2, 2, "b"), problem(2, 3, "c"),
		{Kind: store.LessonCIJob, Text: "no milestone", Count: 1, At: now}}
	// The third milestone is only in an item that the cap drops.
	cut := slices.Clone(two)
	for i := range 1000 {
		cut = append(cut, problem(1, 4, strings.Repeat("x", 300)+fmt.Sprint(i)))
	}
	cut = append(cut, problem(3, 5, "oldest"))
	for name, tc := range map[string]struct {
		rows []store.LessonRow
		want error
	}{
		"none":               {nil, ErrNotEnoughEvidence},
		"two":                {two, ErrNotEnoughEvidence},
		"three":              {append(slices.Clone(two), problem(3, 4, "d")), nil},
		"two within the cap": {cut, ErrNotEnoughEvidence},
	} {
		d, err := Build(t.Context(), &fakeSource{rows: tc.rows}, shop, now)
		if !errors.Is(err, tc.want) || (d == nil) != (tc.want != nil) {
			t.Errorf("%s: %+v, %v; want error %v", name, d, err, tc.want)
		}
	}
	if got := ErrNotEnoughEvidence.Error(); got != "not enough evidence" {
		t.Errorf("error text = %q", got)
	}
}

func TestLessonBuildSourceErrors(t *testing.T) {
	boom := errors.New("boom")
	for _, f := range []*fakeSource{{evidenceErr: boom}, {caseErr: boom}, {versionErr: boom}} {
		if d, err := Build(t.Context(), f, shop, now); d != nil || !errors.Is(err, boom) {
			t.Errorf("Build = %+v, %v; want boom", d, err)
		}
	}
}

// TestLessonBuildFromStore: seeded rows of all six kinds and the versions.
func TestLessonBuildFromStore(t *testing.T) {
	s := storetest.New(t)
	ctx, now := t.Context(), time.Now().UTC().Truncate(time.Second)
	exp := now.Add(time.Hour)
	at := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	finding := func(key, project string, milestone int64, at time.Time) store.Finding {
		return store.Finding{Key: key, At: at, Namespace: "agents", Project: project, MilestoneIID: milestone, IssueIID: milestone * 10,
			Task: "t", Run: 1, Title: "Missing test", Blocking: true, ExpiresAt: exp}
	}
	if _, err := s.InsertFindings(ctx, []store.Finding{finding("1", "shop", 1, at(2)), finding("2", "shop", 2, at(1)),
		finding("3", "shop", 8, now.Add(-Window-time.Second)), finding("4", "billing", 9, at(1))}); err != nil {
		t.Fatal(err)
	}
	event := func(key, kind string, h int, summary string, data map[string]any) store.Event {
		return store.Event{Key: key, Kind: kind, At: at(h), Namespace: "agents", Project: "shop", MilestoneIID: 3, IssueIID: 30,
			Summary: summary, Data: data, ExpiresAt: exp}
	}
	if _, err := s.InsertEvents(ctx, []store.Event{
		event("task/u/prompt/Q1/open", "prompt.posted", 3, "Q1 posted: Which store?", map[string]any{"promptKind": "needsInput", "state": "open"}),
		event("task/u/prompt/Q1/answered", "prompt.answered", 2, "", map[string]any{"state": "answered", "optionLabel": "Postgres"}),
		event("task/u/prompt/Q2/open", "prompt.posted", 4, "Q2 posted: Revisit D30-1?", map[string]any{"promptKind": "revisit", "state": "open"}),
		event("problem", store.KindProblemOpened, 5, "", map[string]any{"cause": "needs attention"}),
		event("task/u/ci/1/Failed", "ci", 6, "", map[string]any{"state": "Failed", "failedJobs": []string{"lint"}}),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveMilestone(ctx, store.MilestoneSnapshot{Project: shop, IID: 4, State: "closed", RetroPostedAt: at(7),
		FollowUps: []store.FollowUpSnapshot{{Number: 1, Title: "Split it", State: store.FollowUpOpen}}}, exp); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertCalls(ctx, []store.Call{{Key: "c", At: at(1), Namespace: "agents", Project: "shop", IssueIID: 30, Task: "t",
		Run: 1, Seq: 1, Kind: "implement", Role: "implement", Engine: "claude", PromptVersion: "aaaaaaaaaaaa", GuideVersion: "bbbbbbbbbbbb",
		CostSource: "unknown", ExpiresAt: exp}}); err != nil {
		t.Fatal(err)
	}
	d, err := Build(ctx, s, shop, now)
	if err != nil {
		t.Fatal(err)
	}
	three, thirty := []int64{3}, []int64{30}
	want := []Item{
		{"E1", "finding", "Missing test (2 of 2 blocking)", 2, []int64{1, 2}, []int64{10, 20}, at(1)},
		{"E2", "question", "Which store? → answer: Postgres", 1, three, thirty, at(3)},
		{"E3", "revisit", "Revisit D30-1? → no answer (open)", 1, three, thirty, at(4)},
		{"E4", "problem", "needs attention", 1, three, thirty, at(5)},
		{"E5", "ciJob", "lint", 1, three, thirty, at(6)},
		{"E6", "followUp", "Split it → open", 1, []int64{4}, []int64{}, at(7)},
	}
	if !reflect.DeepEqual(d.Items, want) {
		t.Errorf("items =\n%+v\nwant\n%+v", d.Items, want)
	}
	if len(d.Prompts) != 1 || d.Prompts[0].Version != "aaaaaaaaaaaa" || d.Prompts[0].Issues != 1 ||
		len(d.Guides) != 1 || d.Guides[0].Version != "bbbbbbbbbbbb" {
		t.Errorf("figures = %+v, %+v", d.Prompts, d.Guides)
	}
}

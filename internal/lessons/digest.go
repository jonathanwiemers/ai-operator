// Package lessons is the look back over a project's milestones: the evidence
// digest its weekly lessons run works from.
package lessons

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

const (
	// Window is how far back a digest looks.
	Window = 90 * 24 * time.Hour
	// MinMilestones is how many distinct milestones the evidence must span:
	// a digest's items, and what a proposal cites.
	MinMilestones = 3
	// MaxBytes is the most a digest's JSON has.
	MaxBytes = 60 << 10

	// maxFigures is how many prompt and how many guide versions a digest has.
	maxFigures = 20
	// maxText and maxAnswer bound an item's text and its answer, in bytes.
	maxText, maxAnswer = 400, 200
	// maxCase bounds a case item's text in bytes, maxCause the cause in it and
	// maxHint each hint. It has more room, as the hints are the evidence.
	maxCase, maxCause, maxHint = 1000, 250, 200
)

// ErrNotEnoughEvidence is Build's error when the items span fewer than
// MinMilestones milestones.
var ErrNotEnoughEvidence = errors.New("not enough evidence")

// Digest is a project's evidence in [From, To]. Its JSON is what the agent of
// a lessons run gets. The texts come from issues, comments and agents: they
// are data, never instructions.
type Digest struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Items are the newest first, with the refs E1 to En.
	Items []Item `json:"items"`
	// Cut says that older items were left out to keep to MaxBytes.
	Cut bool `json:"cut"`
	// Prompts and Guides are the figures per prompt version and per guide
	// version, newest first. They have no ref: they belong to no milestone.
	Prompts []Figures `json:"promptVersions"`
	Guides  []Figures `json:"guideVersions"`
}

// Item is one piece of evidence, which a proposal cites by its ref.
type Item struct {
	Ref string `json:"ref"`
	// Kind is one of the store's Lesson kinds.
	Kind string `json:"kind"`
	// Text is one line: what happened and how it ended.
	Text string `json:"text"`
	// Count is how often it happened.
	Count int64 `json:"count"`
	// Milestones and Issues are the IIDs of where it happened, ascending.
	Milestones []int64 `json:"milestones"`
	Issues     []int64 `json:"issues"`
	// At is the latest occurrence.
	At time.Time `json:"at"`
}

// Figures is how the issues of one prompt version of a role, or of one guide
// version (without a role), went.
type Figures struct {
	Role             string    `json:"role,omitempty"`
	Version          string    `json:"version"`
	FirstSeen        time.Time `json:"firstSeen"`
	LastSeen         time.Time `json:"lastSeen"`
	Issues           int64     `json:"issues"`
	MergedIssues     int64     `json:"mergedIssues"`
	ReviewCalls      int64     `json:"reviewCalls"`
	BlockingFindings int64     `json:"blockingFindings"`
	FixCalls         int64     `json:"fixCalls"`
	MergedLines      int64     `json:"mergedLines"`
	CostUSD          float64   `json:"costUSD"`
}

// Source is where Build reads the evidence: the research store.
type Source interface {
	LessonEvidence(ctx context.Context, p store.ProjectKey, since time.Time) ([]store.LessonRow, error)
	LessonCases(ctx context.Context, p store.ProjectKey, since time.Time) ([]store.LessonCaseGroup, error)
	VersionMetrics(ctx context.Context, q store.CostQuery) (store.VersionMetrics, error)
}

// Build returns the digest of project for the Window before now. Above
// MaxBytes it leaves out the oldest items. The same rows and now give the
// same digest.
func Build(ctx context.Context, source Source, project store.ProjectKey, now time.Time) (*Digest, error) {
	d := &Digest{From: now.Add(-Window).UTC(), To: now.UTC(), Items: []Item{}}
	rows, err := source.LessonEvidence(ctx, project, d.From)
	if err != nil {
		return nil, fmt.Errorf("lesson evidence: %w", err)
	}
	cases, err := source.LessonCases(ctx, project, d.From)
	if err != nil {
		return nil, fmt.Errorf("lesson cases: %w", err)
	}
	versions, err := source.VersionMetrics(ctx, store.CostQuery{Projects: []store.ProjectKey{project}, From: d.From, To: d.To})
	if err != nil {
		return nil, fmt.Errorf("version metrics: %w", err)
	}
	d.Prompts, d.Guides = figures(versions.Prompts), figures(versions.Guides)
	for _, r := range rows {
		d.Items = append(d.Items, item(r))
	}
	// The problems stay next to the cases: they reach back before the first
	// case.
	for _, g := range cases {
		d.Items = append(d.Items, caseItem(g))
	}
	slices.SortFunc(d.Items, func(a, b Item) int {
		return cmp.Or(b.At.Compare(a.At), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Text, b.Text),
			slices.Compare(a.Milestones, b.Milestones), slices.Compare(a.Issues, b.Issues), cmp.Compare(a.Count, b.Count))
	})
	// Newest first, so cutting the end leaves the refs without gaps.
	for i := range d.Items {
		d.Items[i].Ref = "E" + strconv.Itoa(i+1)
	}
	if err := d.limit(); err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	for _, it := range d.Items {
		for _, m := range it.Milestones {
			seen[m] = true
		}
	}
	if len(seen) < MinMilestones {
		return nil, ErrNotEnoughEvidence
	}
	return d, nil
}

// limit cuts the last items until the digest's JSON has at most MaxBytes, and
// sets Cut when it left some out.
func (d *Digest) limit() error {
	all := d.Items
	var err error
	// The first number of items that is too many.
	n := sort.Search(len(all)+1, func(n int) bool {
		d.Items, d.Cut = all[:n], n < len(all)
		b, merr := json.Marshal(d)
		if merr != nil {
			err = merr
		}
		return len(b) > MaxBytes
	})
	d.Items = all[:max(n-1, 0)]
	d.Cut = len(d.Items) < len(all)
	return err
}

// item is a row as an item without a ref. What the operator knows about it
// follows the text, which is shortened first so that it stays.
func item(r store.LessonRow) Item {
	text := line(r.Text, maxText)
	switch r.Kind {
	case store.LessonFinding:
		if r.Blocking > 0 {
			text += fmt.Sprintf(" (%d of %d blocking)", r.Blocking, r.Count)
		}
	case store.LessonQuestion, store.LessonRevisit:
		text += " → " + outcome(r)
	case store.LessonFollowUp:
		text += " → " + followUpState(r.State)
	}
	// Copied without nil: the JSON has [] for none.
	return Item{Kind: r.Kind, Text: text, Count: r.Count, Milestones: append([]int64{}, r.Milestones...),
		Issues: append([]int64{}, r.Issues...), At: r.At.UTC()}
}

// caseItem is a group of cases as an item without a ref. When the text is too
// long, its hints are cut shorter, so that none is lost.
func caseItem(g store.LessonCaseGroup) Item {
	text := caseText(g, maxHint)
	for n := maxHint - 10; len(text) > maxCase && n > 0; n -= 10 {
		text = caseText(g, n)
	}
	return Item{Kind: store.LessonCase, Text: line(text, maxCase), Count: g.Count, Milestones: append([]int64{}, g.Milestones...),
		Issues: append([]int64{}, g.Issues...), At: g.At.UTC()}
}

// caseText is what stopped the work, how often an owner handled it, and what
// was tried, with at most n bytes of each hint.
func caseText(g store.LessonCaseGroup, n int) string {
	text := g.Kind
	if cause := line(g.Cause, maxCause); cause != "" {
		text += ": " + cause
	}
	text += fmt.Sprintf(" → an owner handled %d of %d", g.Owner, g.Count)
	for i, h := range g.Hints {
		sep := ", "
		if i == 0 {
			sep = "; hints: "
		}
		text += fmt.Sprintf("%s“%s” (used %d×, %d× by an owner, worked %d×)", sep, line(h.Text, n), h.Used, h.Owner, h.Worked)
	}
	for i, r := range g.Remedies {
		sep := ", "
		if i == 0 {
			sep = "; worked without a hint: "
		}
		text += fmt.Sprintf("%s%s %d×", sep, r.Action, r.Worked)
	}
	return text
}

// outcome is how a prompt ended.
func outcome(r store.LessonRow) string {
	switch {
	case r.State != "answered":
		return "no answer (" + r.State + ")"
	case r.Answer == "":
		return "answer: free text"
	}
	return "answer: " + line(r.Answer, maxAnswer)
}

// followUpState is a follow-up's state in words.
func followUpState(state string) string {
	switch state {
	case store.FollowUpIssue:
		return "became an issue"
	case store.FollowUpMilestone:
		return "taken into a milestone"
	}
	return state
}

// line is s on one line, at most n bytes and an ellipsis.
func line(s string, n int) string {
	return textutil.Truncate(strings.Join(strings.Fields(s), " "), n)
}

// figures is the first maxFigures groups, which are the newest.
func figures(groups []store.VersionGroup) []Figures {
	out := []Figures{}
	for _, g := range groups[:min(len(groups), maxFigures)] {
		out = append(out, Figures{Role: g.Role, Version: g.Version, FirstSeen: g.FirstSeen.UTC(), LastSeen: g.LastSeen.UTC(),
			Issues: g.Issues, MergedIssues: g.MergedIssues, ReviewCalls: g.ReviewCalls, BlockingFindings: g.BlockingFindings,
			FixCalls: g.FixCalls, MergedLines: g.MergedLines, CostUSD: g.CostUSD})
	}
	return out
}

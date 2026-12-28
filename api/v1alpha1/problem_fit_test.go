package v1alpha1

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// fullProblem is an entry with every text c repeated to its limit.
func fullProblem(c string) *ProblemStatus {
	at := metav1.NewTime(time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC))
	return &ProblemStatus{IssueIID: 1213, Kind: string(PauseCompanionMissing), OpenedAt: at, LastProgressAt: at, ProgressHash: "0123456789abcdef",
		HandedOverAt: &at, HandedOverFor: HandOverPilotUnavailable, NoteURL: "https://gitlab.example/group/app/-/issues/3#note_123456", NoteHash: "0123456789abcdef", LeftByOwner: true, OwnerActedAt: &at,
		Summary: &ProblemSummary{What: strings.Repeat(c, MaxProblemWhat), Why: strings.Repeat(c, MaxProblemWhy), Confidence: ProblemUnknown, By: SummaryByOperator, At: at,
			Limits:   strings.Repeat(c, MaxProblemLimits),
			Evidence: slices.Repeat([]ProblemEvidence{{Text: strings.Repeat(c, MaxProblemEvidenceText), URL: "https://gitlab.example/" + strings.Repeat("a", 400)}}, 5),
			Fixes:    slices.Repeat([]ProblemFix{{Text: strings.Repeat(c, MaxProblemFixText), Command: "/agent " + strings.Repeat("x", 93)}}, 6)}}
}

func TestFitSummaryKeepsTheLongestEntryBelowItsLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		char  string
		fixes int // of 6
	}{
		"ascii":                 {"a", 6},
		"two bytes":             {"ü", 6},
		"three bytes":           {"語", 6},
		"four bytes":            {"🚨", 5},
		"escaped to six (html)": {"<", 2},
	} {
		t.Run(name, func(t *testing.T) {
			p := fullProblem(tc.char)
			p.FitSummary()
			raw, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			s := p.Summary
			if len(raw) > MaxProblemBytes || !utf8.Valid(raw) || strings.Contains(s.Why, "\uFFFD") {
				t.Errorf("%d bytes, want at most %d of whole characters", len(raw), MaxProblemBytes)
			}
			if s.What != strings.Repeat(tc.char, MaxProblemWhat) || len(s.Fixes) < tc.fixes {
				t.Errorf("what is wrong and the fixes stay: %d characters, %d fixes, want %d", utf8.RuneCountInString(s.What), len(s.Fixes), tc.fixes)
			}
		})
	}
}

func TestFitSummaryDropsEvidenceBeforeItCutsWhy(t *testing.T) {
	p := fullProblem("a")
	p.Summary.Fixes = p.Summary.Fixes[:3]
	for i := range p.Summary.Evidence {
		p.Summary.Evidence[i].Text = string(rune('1' + i))
	}
	p.FitSummary()
	var kept string
	for _, e := range p.Summary.Evidence {
		kept += e.Text
	}
	if kept == "" || !strings.HasPrefix("1234", kept) || len(p.Summary.Why) != MaxProblemWhy {
		t.Fatalf("evidence goes from the end and why stays whole: kept %q, why %d", kept, len(p.Summary.Why))
	}

	// Without evidence left, why is cut as little as needed.
	p = fullProblem("ü")
	p.FitSummary()
	if s := p.Summary; len(s.Evidence) != 0 || !strings.HasSuffix(s.Why, "ü…") {
		t.Fatalf("no evidence and a cut why: %d, %q", len(s.Evidence), s.Why)
	}
	p.Summary.Why = strings.TrimSuffix(p.Summary.Why, "…") + "üü…"
	if p.fits() {
		t.Error("why was cut more than needed")
	}
}

func TestFitSummaryLeavesAShortOneAndCutsLongTexts(t *testing.T) {
	short := fullProblem("a")
	short.Summary.Evidence, short.Summary.Fixes = short.Summary.Evidence[:1], short.Summary.Fixes[:1]
	want := short.DeepCopy()
	short.FitSummary()
	(&ProblemStatus{}).FitSummary() // no summary
	if !reflect.DeepEqual(short, want) {
		t.Errorf("a summary that fits is changed: %+v", short.Summary)
	}
	long := &ProblemStatus{Summary: &ProblemSummary{What: strings.Repeat("ü", 400), Evidence: []ProblemEvidence{{Text: "log", URL: strings.Repeat("a", 501)}},
		Fixes: []ProblemFix{{Text: strings.Repeat("ü", 121)}}}}
	long.FitSummary()
	if s := long.Summary; utf8.RuneCountInString(s.What) != MaxProblemWhat || s.Evidence[0].URL != "" || utf8.RuneCountInString(s.Fixes[0].Text) != MaxProblemFixText {
		t.Errorf("texts over their limits: %+v", s)
	}
}

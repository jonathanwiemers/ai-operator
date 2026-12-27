package v1alpha1

import (
	"encoding/json"
	"sort"
	"unicode/utf8"
)

// ProblemIssue is the issue a pause of ap belongs to: the rule the Desk and
// the pilot use to group a pause into an issue's problem. It is PausedFor
// when set, else the single Active item with a hold. It is 0 while ap is not
// paused, and for a pause over the whole milestone (a budget, a red default
// branch, or more than one held issue). The pause's text is not read: it may
// name an issue that waits on the held one.
func ProblemIssue(ap *AutopilotStatus) int64 {
	if ap == nil || ap.Phase != AutopilotPaused {
		return 0
	}
	if ap.PausedFor != 0 {
		return ap.PausedFor
	}
	var held int64
	for _, it := range ap.Items {
		if it.State == AutopilotItemActive && it.Hold != nil {
			if held != 0 {
				return 0
			}
			held = it.IID
		}
	}
	return held
}

// MaxProblemBytes bounds an entry of status.problems, as JSON.
const MaxProblemBytes = 5 << 10

// Limits of the texts of a ProblemSummary, in characters (the CRD's).
const (
	MaxProblemWhat         = 300
	MaxProblemWhy          = 1500
	MaxProblemLimits       = 200
	MaxProblemEvidenceText = 200
	MaxProblemEvidenceURL  = 500
	MaxProblemFixText      = 120
)

// FitSummary shortens the summary of p in place so that its texts are within
// their limits and p takes at most MaxProblemBytes as JSON: it drops evidence
// from the end, then cuts Why. Only texts of characters that take many bytes
// need more: then Limits goes, and fixes from the end. An evidence URL that is
// too long is dropped, as a cut one leads nowhere.
func (p *ProblemStatus) FitSummary() {
	s := p.Summary
	if s == nil {
		return
	}
	s.What, s.Why, s.Limits = cutChars(s.What, MaxProblemWhat), cutChars(s.Why, MaxProblemWhy), cutChars(s.Limits, MaxProblemLimits)
	for i := range s.Evidence {
		e := &s.Evidence[i]
		e.Text = cutChars(e.Text, MaxProblemEvidenceText)
		if utf8.RuneCountInString(e.URL) > MaxProblemEvidenceURL {
			e.URL = ""
		}
	}
	for i := range s.Fixes {
		s.Fixes[i].Text = cutChars(s.Fixes[i].Text, MaxProblemFixText)
	}
	for !p.fits() && len(s.Evidence) > 0 {
		s.Evidence = s.Evidence[:len(s.Evidence)-1]
	}
	if why := s.Why; !p.fits() {
		// The first length that does not fit; 0 leaves no Why at all.
		n := sort.Search(utf8.RuneCountInString(why), func(n int) bool {
			s.Why = cutChars(why, n)
			return !p.fits()
		})
		s.Why = cutChars(why, max(n-1, 0))
	}
	if !p.fits() {
		s.Limits = ""
	}
	for !p.fits() && len(s.Fixes) > 0 {
		s.Fixes = s.Fixes[:len(s.Fixes)-1]
	}
}

func (p *ProblemStatus) fits() bool {
	raw, err := json.Marshal(p)
	return err == nil && len(raw) <= MaxProblemBytes
}

// cutChars is s, cut to at most n characters; "…" marks a cut.
func cutChars(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	if n <= 0 {
		return ""
	}
	return string([]rune(s)[:n-1]) + "…"
}

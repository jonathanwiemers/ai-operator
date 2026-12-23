package ui

import (
	"net/http"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// VersionGroupView is how the issues of one prompt version of a project's
// role, or of one guide version of a project, went. An issue counts whole
// for one version per role: that of the role's calls (implement: its
// implement calls) with the largest cost. FirstSeen and LastSeen are of all
// stored calls with the version, not only the range's. The per-issue figures
// are means over Issues, 0 without issues; each review round's blocking
// findings count. CostUSD (known cost) is of all Issues, MergedLines of the
// MergedIssues, and CostPer100Lines is CostUSD per 100 of them, 0 without
// merged lines. Low: fewer than MetricsLowIssues merged issues, too few to
// compare.
type VersionGroupView struct {
	Project string `json:"project"`
	// Role is set for prompts only.
	Role                string    `json:"role,omitempty"`
	Version             string    `json:"version"`
	FirstSeen           time.Time `json:"firstSeen"`
	LastSeen            time.Time `json:"lastSeen"`
	Issues              int64     `json:"issues"`
	MergedIssues        int64     `json:"mergedIssues"`
	ReviewCallsPerIssue float64   `json:"reviewCallsPerIssue"`
	BlockingPerIssue    float64   `json:"blockingPerIssue"`
	FixCallsPerIssue    float64   `json:"fixCallsPerIssue"`
	MergedLines         int64     `json:"mergedLines"`
	CostUSD             float64   `json:"costUSD"`
	CostPer100Lines     float64   `json:"costPer100Lines"`
	Low                 bool      `json:"low"`
}

// MetricsVersionsView is the answer of GET /api/v1/metrics/versions: the
// prompt versions (by project and role) and guide versions (by project) with
// a call in the range, over the viewer's projects (or ?project=), newest
// first seen first, at most 200 each. The kind and engine filters do not
// apply, and research calls never count.
type MetricsVersionsView struct {
	Prompts []VersionGroupView `json:"prompts"`
	Guides  []VersionGroupView `json:"guides"`
}

// metricsVersions answers the Metrics page's prompt versions over the
// viewer's projects, for the parameters of costs (group, kind and engine are
// read and checked, not used).
func (s *Server) metricsVersions(w http.ResponseWriter, r *http.Request) {
	p, _, _, st, ok := s.costRequest(w, r, time.Now())
	if !ok {
		return
	}
	// An issue counts whole: only the range and the projects apply.
	m, err := st.VersionMetrics(r.Context(), store.CostQuery{Projects: p.q.Projects, From: p.q.From, To: p.q.To})
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, MetricsVersionsView{Prompts: versionGroups(m.Prompts), Guides: versionGroups(m.Guides)})
}

func versionGroups(gs []store.VersionGroup) []VersionGroupView {
	out := make([]VersionGroupView, 0, len(gs))
	for _, g := range gs {
		v := VersionGroupView{Project: g.Namespace + "/" + g.Project, Role: g.Role, Version: g.Version,
			FirstSeen: g.FirstSeen.UTC(), LastSeen: g.LastSeen.UTC(), Issues: g.Issues, MergedIssues: g.MergedIssues,
			MergedLines: g.MergedLines, CostUSD: g.CostUSD, Low: g.MergedIssues < MetricsLowIssues}
		if g.Issues > 0 {
			n := float64(g.Issues)
			v.ReviewCallsPerIssue, v.BlockingPerIssue, v.FixCallsPerIssue =
				float64(g.ReviewCalls)/n, float64(g.BlockingFindings)/n, float64(g.FixCalls)/n
		}
		if g.MergedLines > 0 {
			v.CostPer100Lines = g.CostUSD * 100 / float64(g.MergedLines)
		}
		out = append(out, v)
	}
	return out
}

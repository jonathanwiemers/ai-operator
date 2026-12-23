package ui

import (
	"net/http"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// FindingCountView is how many findings of a severity a reviewer had in a
// project (namespace/name). Each review round's findings count.
type FindingCountView struct {
	Project  string `json:"project"`
	Reviewer string `json:"reviewer"`
	Severity string `json:"severity"`
	Count    int64  `json:"count"`
}

// FindingTitleView is a finding title, spelled as in its newest finding: how
// often it was found, whatever its case and outer spaces, and in how many
// distinct milestones (0 when only outside of milestones).
type FindingTitleView struct {
	Title      string `json:"title"`
	Count      int64  `json:"count"`
	Milestones int64  `json:"milestones"`
}

// MetricsFindingsView is the answer of GET /api/v1/metrics/findings: the
// review findings of the range over the viewer's projects (or ?project=).
// Total is the sum of Counts, which are by project, reviewer and severity,
// most severe first. Titles are the 10 most frequent across the projects,
// ties by title. The kind and engine filters do not apply.
type MetricsFindingsView struct {
	Total  int64              `json:"total"`
	Counts []FindingCountView `json:"counts"`
	Titles []FindingTitleView `json:"titles"`
}

// metricsFindings answers the Metrics page's review findings over the
// viewer's projects, for the parameters of costs (group, kind and engine are
// read and checked, not used).
func (s *Server) metricsFindings(w http.ResponseWriter, r *http.Request) {
	p, _, _, st, ok := s.costRequest(w, r, time.Now())
	if !ok {
		return
	}
	f, err := st.FindingsInRange(r.Context(), store.CostQuery{Projects: p.q.Projects, From: p.q.From, To: p.q.To})
	if err != nil {
		s.internalError(w, err)
		return
	}
	v := MetricsFindingsView{Counts: make([]FindingCountView, 0, len(f.Counts)), Titles: make([]FindingTitleView, 0, len(f.Titles))}
	for _, c := range f.Counts {
		v.Total += c.Count
		v.Counts = append(v.Counts, FindingCountView{Project: c.Namespace + "/" + c.Project, Reviewer: c.Reviewer,
			Severity: c.Severity, Count: c.Count})
	}
	for _, t := range f.Titles {
		v.Titles = append(v.Titles, FindingTitleView(t))
	}
	writeJSON(w, http.StatusOK, v)
}

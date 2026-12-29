package ui

import (
	"net/http"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// PaceFiguresView is how long finished milestones took. The minutes per 100
// lines are the time of all of them over the merged production lines (added
// plus deleted, companions included) of all of them; the medians are per
// milestone. Elapsed runs from the first run on one of a milestone's issues to
// its last merge, nights and pauses included; agent is the sum of all its
// calls' durations, planning included, so agents that worked in parallel add
// up. The agent figures
// are of the agentMilestones, those with recorded calls. A figure without a
// milestone is 0.
type PaceFiguresView struct {
	Milestones       int     `json:"milestones"`
	Lines            int64   `json:"lines"`
	ElapsedMinPer100 float64 `json:"elapsedMinPer100"`
	MedianElapsedSec int64   `json:"medianElapsedSec"`
	AgentMilestones  int     `json:"agentMilestones"`
	AgentMinPer100   float64 `json:"agentMinPer100"`
	MedianAgentSec   int64   `json:"medianAgentSec"`
}

// PaceBucketView is the milestones finished in one bucket (its local start
// date, YYYY-MM-DD). A bucket without one has zeros.
type PaceBucketView struct {
	Bucket  string          `json:"bucket"`
	Figures PaceFiguresView `json:"figures"`
}

// PaceMilestoneView is a finished milestone: its merged issues, their merged
// production lines, and its times. Without recorded calls agentSec is left
// out.
type PaceMilestoneView struct {
	Namespace        string    `json:"namespace"`
	Project          string    `json:"project"`
	IID              int64     `json:"iid"`
	Title            string    `json:"title"`
	FinishedAt       time.Time `json:"finishedAt"`
	Issues           int64     `json:"issues"`
	Lines            int64     `json:"lines"`
	ElapsedSec       int64     `json:"elapsedSec"`
	ElapsedMinPer100 float64   `json:"elapsedMinPer100"`
	AgentSec         *int64    `json:"agentSec,omitempty"`
}

// MetricsPaceView is the answer of GET /api/v1/metrics/pace: how long the
// milestones took that finished in the range of local dates in TZ, From to
// To inclusive, each once, whole, at its last merge. Buckets has one entry
// per bucket start of the range: days up to 14 days, weeks up to 180, months
// above. Previous is the period of equal length before From, left out when
// the history does not reach back to its start. Milestones are the latest 50.
// Unmeasured counts the finished milestones that are in no figure: without a
// run start, or without measured production lines. Partial counts those in the
// figures with a merge of which some files were not counted: with more
// lines, their time per 100 would be lower. The kind and engine filters do not apply, and research calls
// never count.
type MetricsPaceView struct {
	Range      string              `json:"range" tstype:"'7d' | '30d' | '90d' | 'month' | 'lastMonth' | '12m' | 'custom'"`
	From       string              `json:"from"`
	To         string              `json:"to"`
	Bucket     string              `json:"bucket" tstype:"'day' | 'week' | 'month'"`
	TZ         string              `json:"tz"`
	Buckets    []PaceBucketView    `json:"buckets"`
	Totals     PaceFiguresView     `json:"totals"`
	Previous   *PaceFiguresView    `json:"previous,omitempty"`
	Milestones []PaceMilestoneView `json:"milestones"`
	Unmeasured int                 `json:"unmeasured"`
	Partial    int                 `json:"partial"`
}

// paceMilestones is how many milestones the view lists.
const paceMilestones = 50

// paceBucket is the bucket of p's range for the pace. Few milestones finish
// on one day, so weeks start earlier than for costs.
func paceBucket(p costParams) string {
	if p.bucket == "day" && dayNumber(p.last)-dayNumber(p.first)+1 > 14 {
		return "week"
	}
	return p.bucket
}

// metricsPace answers the Metrics page's Time to finish section over the
// viewer's projects, for the parameters of costs (group, kind and engine are
// read and checked, not used).
func (s *Server) metricsPace(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	p, _, _, st, ok := s.costRequest(w, r, now)
	if !ok {
		return
	}
	// A milestone counts whole: only the range and the projects apply.
	pr, err := st.PaceInRange(r.Context(), rangeQuery(p), paceBucket(p), now)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, metricsPaceView(p, pr))
}

// rangeQuery is p's store query with only its range and projects, for
// figures the kind and engine filters do not apply to.
func rangeQuery(p costParams) store.CostQuery {
	return store.CostQuery{Projects: p.q.Projects, From: p.q.From, To: p.q.To, Loc: p.q.Loc}
}

// periodBefore is q, p's rangeQuery, over the period of equal length right
// before it; ok is false when the history retention has already removed a part
// of that period, so its figures would be too low.
func periodBefore(p costParams, q store.CostQuery) (before store.CostQuery, ok bool) {
	q.From, q.To = q.From.Add(-q.To.Sub(q.From)), q.From
	return q, !q.From.Before(p.earliest)
}

// metricsPaceView turns the store's pace of p's range into the view.
func metricsPaceView(p costParams, pr store.PaceRange) MetricsPaceView {
	bucket := paceBucket(p)
	v := MetricsPaceView{
		Range: p.rng, From: p.first.Format(time.DateOnly), To: p.last.Format(time.DateOnly), Bucket: bucket, TZ: p.q.Loc.String(),
		Buckets: []PaceBucketView{}, Totals: PaceFiguresView(pr.Totals),
		Milestones: []PaceMilestoneView{}, Unmeasured: pr.Unmeasured, Partial: pr.Partial,
	}
	if _, ok := periodBefore(p, rangeQuery(p)); ok {
		before := PaceFiguresView(pr.Previous)
		v.Previous = &before
	}
	figures := map[string]store.PaceFigures{}
	for _, b := range pr.Buckets {
		figures[b.Bucket] = b.Figures
	}
	for _, start := range bucketStarts(p.first, p.last, bucket) {
		v.Buckets = append(v.Buckets, PaceBucketView{Bucket: start, Figures: PaceFiguresView(figures[start])})
	}
	for _, m := range pr.Milestones[:min(paceMilestones, len(pr.Milestones))] {
		row := PaceMilestoneView{Namespace: m.Namespace, Project: m.Project, IID: m.IID, Title: m.Title, FinishedAt: m.FinishedAt,
			Issues: m.Issues, Lines: m.Lines, ElapsedSec: int64(m.Elapsed().Seconds()),
			ElapsedMinPer100: m.Elapsed().Minutes() * 100 / float64(m.Lines)}
		if m.Calls > 0 {
			sec := m.AgentMS / 1000
			row.AgentSec = &sec
		}
		v.Milestones = append(v.Milestones, row)
	}
	return v
}

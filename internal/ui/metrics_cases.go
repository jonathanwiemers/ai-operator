package ui

import (
	"net/http"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// CaseBucketView is the cases that opened in one bucket (its local start
// date, YYYY-MM-DD) by who handled them. A bucket without cases has zeros.
type CaseBucketView struct {
	Bucket   string `json:"bucket"`
	Owner    int64  `json:"owner"`
	Pilot    int64  `json:"pilot"`
	Operator int64  `json:"operator"`
}

// CaseKindView is the closed cases of a kind: how many the pilot handled,
// and their share, 0 to 1.
type CaseKindView struct {
	Kind       string  `json:"kind"`
	Closed     int64   `json:"closed"`
	Pilot      int64   `json:"pilot"`
	PilotShare float64 `json:"pilotShare"`
}

// CaseCauseView is a cause an owner handled, worded as in its newest case
// (empty when that has none): how many cases had it, whatever their numbers,
// SHAs, URLs and quoted text, and in how many distinct milestones (0 when
// only outside of milestones).
type CaseCauseView struct {
	Kind       string `json:"kind"`
	Cause      string `json:"cause"`
	Count      int64  `json:"count"`
	Milestones int64  `json:"milestones"`
}

// MetricsCasesView is the answer of GET /api/v1/metrics/cases: how often an
// owner was needed in the viewer's projects (or ?project=). It is over the
// cases that first opened in the range of local dates in TZ, From to To
// inclusive; an open case counts once someone acted on it. Owner is the
// cases an owner handled, OwnerInMilestones those of a milestone,
// MergedMilestones the milestones with an issue merged in the range while
// cases were recorded, and OwnerPerMilestone the ratio of the two, left out
// without such a milestone. Buckets has one entry per bucket start of the
// range. Kinds are most cases first, Causes the 10 most frequent across the
// projects, ties by text.
// Previous has the same three counts of the period of equal length before
// From, left out when the history does not reach back to its start or cases
// were not recorded yet by then. The kind and engine filters do not apply.
type MetricsCasesView struct {
	Range             string           `json:"range" tstype:"'7d' | '30d' | '90d' | 'month' | 'lastMonth' | '12m' | 'custom'"`
	From              string           `json:"from"`
	To                string           `json:"to"`
	Bucket            string           `json:"bucket" tstype:"'day' | 'week' | 'month'"`
	TZ                string           `json:"tz"`
	Owner             int64            `json:"owner"`
	OwnerInMilestones int64            `json:"ownerInMilestones"`
	MergedMilestones  int64            `json:"mergedMilestones"`
	OwnerPerMilestone *float64         `json:"ownerPerMilestone,omitempty"`
	Buckets           []CaseBucketView `json:"buckets"`
	Kinds             []CaseKindView   `json:"kinds"`
	Causes            []CaseCauseView  `json:"causes"`
	Previous          *CaseTotalsView  `json:"previous,omitempty"`
}

// CaseTotalsView is a period's counts of MetricsCasesView.
type CaseTotalsView struct {
	Owner             int64 `json:"owner"`
	OwnerInMilestones int64 `json:"ownerInMilestones"`
	MergedMilestones  int64 `json:"mergedMilestones"`
}

// metricsCases answers how often an owner was needed over the viewer's
// projects, for the parameters of costs (group, kind and engine are read and
// checked, not used).
func (s *Server) metricsCases(w http.ResponseWriter, r *http.Request) {
	p, _, _, st, ok := s.costRequest(w, r, time.Now())
	if !ok {
		return
	}
	// Cases are no calls: only the range and the projects apply.
	q := rangeQuery(p)
	cr, err := st.CasesInRange(r.Context(), q, p.bucket)
	if err != nil {
		s.internalError(w, err)
		return
	}
	v := metricsCasesView(p, cr)
	if bq, ok := periodBefore(p, q); ok && !bq.From.Before(cr.RecordedSince) {
		before, err := st.CasesInRange(r.Context(), bq, p.bucket)
		if err != nil {
			s.internalError(w, err)
			return
		}
		totals := CaseTotalsView(before.Totals)
		v.Previous = &totals
	}
	writeJSON(w, http.StatusOK, v)
}

// metricsCasesView turns the store's cases of p's range into the view, without
// the period before.
func metricsCasesView(p costParams, cr store.CasesRange) MetricsCasesView {
	t := cr.Totals
	v := MetricsCasesView{
		Range: p.rng, From: p.first.Format(time.DateOnly), To: p.last.Format(time.DateOnly), Bucket: p.bucket, TZ: p.q.Loc.String(),
		Owner: t.Owner, OwnerInMilestones: t.OwnerInMilestones, MergedMilestones: t.MergedMilestones,
		Buckets: []CaseBucketView{}, Kinds: []CaseKindView{}, Causes: []CaseCauseView{},
	}
	if t.MergedMilestones > 0 {
		per := float64(t.OwnerInMilestones) / float64(t.MergedMilestones)
		v.OwnerPerMilestone = &per
	}
	byBucket := map[string]store.CaseBucket{}
	for _, b := range cr.Buckets {
		byBucket[b.Bucket] = b
	}
	for _, start := range bucketStarts(p.first, p.last, p.bucket) {
		b := byBucket[start]
		b.Bucket = start
		v.Buckets = append(v.Buckets, CaseBucketView(b))
	}
	for _, k := range cr.Kinds {
		v.Kinds = append(v.Kinds, CaseKindView{Kind: k.Kind, Closed: k.Closed, Pilot: k.Pilot,
			PilotShare: float64(k.Pilot) / float64(k.Closed)})
	}
	for _, c := range cr.Causes {
		v.Causes = append(v.Causes, CaseCauseView(c))
	}
	return v
}

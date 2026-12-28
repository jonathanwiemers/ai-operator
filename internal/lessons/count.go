package lessons

import "time"

// Unit is what a lesson is counted in.
type Unit string

const (
	Issues     Unit = "issues"
	Milestones Unit = "milestones"
)

// The windows before the landing, in days: the first with minCases cases
// counts, else the last.
var (
	IssueWindows     = []int{30, 90}
	MilestoneWindows = []int{90}
)

// ResultFor is how long after a lesson is live its verdict can change.
const ResultFor = 90 * 24 * time.Hour

// chartWeeks is how many weeks before the lesson was live Counts.Weeks begins.
const chartWeeks = 8

// Observation is a finished issue or milestone: when its work started, and
// whether the lesson's problem came up in it.
type Observation struct {
	Started time.Time
	Case    bool
}

// Span is what Count needs to know about a lesson's life. Landed and Live are
// nil until they happened. End is when the count stops; without one, or with
// one to come, it goes on until Now.
type Span struct {
	Landed, Live, End *time.Time
	Now               time.Time
}

// Counts is what a lesson's verdict rests on, as the database stores it.
// Expected and Needed are Judgement's.
type Counts struct {
	Unit     Unit     `json:"unit"`
	Before   Before   `json:"before"`
	After    Tally    `json:"after"`
	Expected *float64 `json:"expected,omitempty"`
	Needed   *int64   `json:"needed,omitempty"`
	// Weeks is empty for milestones: there are too few for a chart.
	Weeks []Week `json:"weeks"`
}

// Before is the tally of the Days before the landing.
type Before struct {
	Tally
	Days int `json:"days"`
}

// Week is the tally of a calendar week in UTC. Week is its Monday, as
// 2006-01-02.
type Week struct {
	Week string `json:"week"`
	Tally
}

// Count sums up the observations and judges them. What started in one of the
// windows before the landing, or before now without one, counts as before,
// what started once the lesson was live as after, and what started in between
// only in its week.
func Count(unit Unit, windows []int, s Span, obs []Observation) (Counts, Verdict) {
	end := s.Now
	if s.End != nil && s.End.Before(end) {
		end = *s.End
	}
	landed := end
	if s.Landed != nil {
		landed = *s.Landed
	}
	c := Counts{Unit: unit, Weeks: []Week{}}
	for _, days := range windows {
		c.Before = Before{Tally: tally(obs, landed.Add(-time.Duration(days)*24*time.Hour), landed), Days: days}
		if c.Before.Cases >= minCases {
			break
		}
	}
	live, center := s.Landed != nil && s.Live != nil, landed
	if live {
		c.After, center = tally(obs, *s.Live, end), *s.Live
	}
	j := Judge(c.Before.Tally, c.After)
	c.Expected, c.Needed = j.Expected, j.Needed
	if unit == Issues {
		c.Weeks = weeks(obs, monday(center).AddDate(0, 0, -7*chartWeeks), end)
	}
	if !live {
		return c, NotLive
	}
	return c, j.Verdict
}

// tally counts the observations that started in [from, to).
func tally(obs []Observation, from, to time.Time) Tally {
	var t Tally
	for _, o := range obs {
		if o.Started.Before(from) || !o.Started.Before(to) {
			continue
		}
		t.Total++
		if o.Case {
			t.Cases++
		}
	}
	return t
}

// weeks counts the observations per week from a Monday until end; a week
// without any has a total of 0.
func weeks(obs []Observation, from, end time.Time) []Week {
	out := []Week{}
	for ; from.Before(end); from = from.AddDate(0, 0, 7) {
		to := from.AddDate(0, 0, 7)
		if end.Before(to) {
			to = end
		}
		out = append(out, Week{Week: from.Format(time.DateOnly), Tally: tally(obs, from, to)})
	}
	return out
}

// monday is the start of t's calendar week in UTC.
func monday(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d-(int(t.UTC().Weekday())+6)%7, 0, 0, 0, 0, time.UTC)
}

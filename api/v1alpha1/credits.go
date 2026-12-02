package v1alpha1

import (
	"slices"
	"time"
)

// Credit returns the credit configured for engine.
func (a AgentsSpec) Credit(engine Engine) (EngineCreditSpec, bool) {
	i := slices.IndexFunc(a.Credits, func(c EngineCreditSpec) bool { return c.Engine == engine })
	if i < 0 {
		return EngineCreditSpec{}, false
	}
	return a.Credits[i], true
}

// CreditPeriod returns the credit period of resetDay (1–28; 0 is 1) that
// holds now: since is 00:00 UTC on resetDay of now's month, or of the
// month before when that is after now, and next is one month after since.
func CreditPeriod(resetDay int, now time.Time) (since, next time.Time) {
	resetDay = max(resetDay, 1)
	now = now.UTC()
	since = time.Date(now.Year(), now.Month(), resetDay, 0, 0, 0, 0, time.UTC)
	if since.After(now) {
		since = since.AddDate(0, -1, 0)
	}
	return since, since.AddDate(0, 1, 0)
}

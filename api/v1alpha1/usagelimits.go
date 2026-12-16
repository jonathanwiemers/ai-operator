package v1alpha1

import (
	"cmp"
	"slices"
	"time"
)

// MergeUsageLimit returns limits with l merged into its engine's limit, the
// one with the later until winning (l on a tie), sorted by engine.
func MergeUsageLimit(limits []UsageLimit, l UsageLimit) []UsageLimit {
	return mergeByEngine(limits, l, func(e UsageLimit) Engine { return e.Engine },
		func(cur, l UsageLimit) bool { return cur.Until.After(l.Until.Time) })
}

// mergeByEngine returns list with v in place of its engine's entry, unless
// that one is newer, else appended and sorted by engine.
func mergeByEngine[T any](list []T, v T, engine func(T) Engine, newer func(cur, v T) bool) []T {
	out := slices.Clone(list)
	if i := slices.IndexFunc(out, func(cur T) bool { return engine(cur) == engine(v) }); i >= 0 {
		if !newer(out[i], v) {
			out[i] = v
		}
		return out
	}
	out = append(out, v)
	slices.SortFunc(out, func(a, b T) int { return cmp.Compare(engine(a), engine(b)) })
	return out
}

// activeUsageLimits returns the limits still in effect at now, one per
// engine (the latest), sorted by engine.
func activeUsageLimits(limits []UsageLimit, now time.Time) []UsageLimit {
	var out []UsageLimit
	for _, l := range limits {
		if l.Until.After(now) {
			out = MergeUsageLimit(out, l)
		}
	}
	return out
}

// DeferringLimit returns the limit that deferred the run: the usage limit
// marked deferred.
func (s RunStatus) DeferringLimit() (UsageLimit, bool) {
	if i := slices.IndexFunc(s.UsageLimits, func(l UsageLimit) bool { return l.Deferred }); i >= 0 {
		return s.UsageLimits[i], true
	}
	return UsageLimit{}, false
}

// ActiveUsageLimits returns the run's limits still in effect at now, the
// deferring one included, one per engine.
func (s RunStatus) ActiveUsageLimits(now time.Time) []UsageLimit {
	return activeUsageLimits(s.UsageLimits, now)
}

// SetDeferringLimit merges l into the run's limits and marks its engine's
// limit as the one that deferred the run, in place of an earlier one.
func (s *RunStatus) SetDeferringLimit(l UsageLimit) {
	s.ClearDeferringLimit()
	s.UsageLimits = MergeUsageLimit(s.UsageLimits, l)
	for i := range s.UsageLimits {
		s.UsageLimits[i].Deferred = s.UsageLimits[i].Engine == l.Engine
	}
}

// ClearDeferringLimit unmarks the limit that deferred the run. The limit
// itself stays until it expires, like one the run went around.
func (s *RunStatus) ClearDeferringLimit() {
	if !slices.ContainsFunc(s.UsageLimits, func(l UsageLimit) bool { return l.Deferred }) {
		return
	}
	s.UsageLimits = slices.Clone(s.UsageLimits)
	for i := range s.UsageLimits {
		s.UsageLimits[i].Deferred = false
	}
}

// ProjectUsageLimits collects the active limits of a project's tasks and of
// the current runs of its researches (those whose projectRef is project),
// one per engine, the latest winning. The runners read them from the
// project status, so a limit one run hit makes the others wait or fall back
// instead of hitting it again.
func ProjectUsageLimits(tasks []AgentTask, researches []AgentResearch, project string, now time.Time) []UsageLimit {
	var all []UsageLimit
	for _, t := range tasks {
		all = append(all, t.Status.Run.ActiveUsageLimits(now)...)
	}
	for _, r := range researches {
		if r.Spec.ProjectRef == project && r.Status.Run != nil {
			all = append(all, r.Status.Run.UsageLimits...)
		}
	}
	limits := activeUsageLimits(all, now)
	for i := range limits {
		limits[i].Deferred = false // the project's limits defer no run of their own
	}
	return limits
}

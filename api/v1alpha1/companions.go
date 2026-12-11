package v1alpha1

import (
	"slices"
	"sort"
)

// The companion lists (spec.companions, status.run.companions,
// status.ci.companions, the plan's missingCompanions) replace single fields
// that tasks created before them still carry. For one release the readers
// below read a single field as a one-entry list. Go forbids a method named
// like a field, so the readers are called CompanionList (and
// MissingCompanionList), not Companions. None of them changes its receiver:
// a list it returns may share its backing array with the receiver's list,
// and a lookup returns a pointer to a copy of the entry.

// CompanionList returns spec.companions, or else the deprecated
// spec.companion as a one-entry list, or else nil.
func (s AgentTaskSpec) CompanionList() []CompanionSpec {
	return listOrSingle(s.Companions, s.Companion)
}

// CompanionSpecFor returns the companion of CompanionList whose project is
// project (NormalizeProject), or nil.
func (s AgentTaskSpec) CompanionSpecFor(project string) *CompanionSpec {
	return findCompanion(s.CompanionList(), project, func(c CompanionSpec) string { return c.Project })
}

// CompanionList returns status.run.companions, or else the deprecated
// status.run.companion as a one-entry list, or else nil.
func (s RunStatus) CompanionList() []CompanionRun {
	return listOrSingle(s.Companions, s.Companion)
}

// CompanionRun returns the companion side of the run whose project is
// project (NormalizeProject), or nil.
func (s RunStatus) CompanionRun(project string) *CompanionRun {
	return findCompanion(s.CompanionList(), project, func(c CompanionRun) string { return c.Project })
}

// FirstCompanion returns a copy of the first entry of CompanionList, or
// nil: the companion that code following only one companion reads.
func (s RunStatus) FirstCompanion() *CompanionRun {
	cs := s.CompanionList()
	if len(cs) == 0 {
		return nil
	}
	c := cs[0]
	return &c
}

// SetCompanionRun sets the entry of project in status.run.companions to
// rec (appended when the list has none), or removes it when rec is nil. It
// clears the deprecated status.run.companion; an entry it held moves to the
// list first, so a patch of the result writes only the list.
func (s *RunStatus) SetCompanionRun(project string, rec *CompanionRun) {
	list := slices.Clone(s.CompanionList())
	want := NormalizeProject(project)
	i := slices.IndexFunc(list, func(c CompanionRun) bool { return NormalizeProject(c.Project) == want })
	switch {
	case rec == nil && i >= 0:
		list = slices.Delete(list, i, i+1)
	case rec != nil && i >= 0:
		list[i] = *rec
	case rec != nil:
		list = append(list, *rec)
	}
	if len(list) == 0 {
		list = nil
	}
	s.Companions, s.Companion = list, nil
}

// CompanionList returns status.ci.companions, or else the deprecated
// status.ci.companion as a one-entry list, or else nil. An entry from the
// single field may have an empty Project: it is the task's only companion.
func (s *CIStatus) CompanionList() []CompanionCI {
	if s == nil {
		return nil
	}
	return listOrSingle(s.Companions, s.Companion)
}

// CompanionCI returns the pipeline status of the companion whose project is
// project (NormalizeProject), or nil. Without the list it falls back to the
// deprecated single field when its project matches or is empty (written
// before CompanionCI had a project).
func (s *CIStatus) CompanionCI(project string) *CompanionCI {
	if s == nil {
		return nil
	}
	if len(s.Companions) > 0 {
		return findCompanion(s.Companions, project, func(c CompanionCI) string { return c.Project })
	}
	if c := s.Companion; c != nil && (c.Project == "" || NormalizeProject(c.Project) == NormalizeProject(project)) {
		out := *c
		return &out
	}
	return nil
}

// MissingCompanionList returns the projects of missingCompanions, or else
// the deprecated missingCompanion as a one-entry list, or else nil.
func (p PlannedIssue) MissingCompanionList() []string {
	if len(p.MissingCompanions) > 0 {
		out := make([]string, len(p.MissingCompanions))
		for i, m := range p.MissingCompanions {
			out[i] = m.Project
		}
		return out
	}
	if p.MissingCompanion != "" {
		return []string{p.MissingCompanion}
	}
	return nil
}

// listOrSingle returns list when it is non-empty, else a one-entry list of
// a copy of *single, else nil.
func listOrSingle[T any](list []T, single *T) []T {
	if len(list) > 0 {
		return list
	}
	if single != nil {
		return []T{*single}
	}
	return nil
}

// findCompanion returns a copy of the first entry of list whose project
// (by key) equals project after NormalizeProject, or nil.
func findCompanion[T any](list []T, project string, key func(T) string) *T {
	want := NormalizeProject(project)
	for _, c := range list {
		if NormalizeProject(key(c)) == want {
			return &c
		}
	}
	return nil
}

// companionsByProject returns a copy of the run's companions sorted by
// project, the order of the review key.
func (s RunStatus) companionsByProject() []CompanionRun {
	cs := append([]CompanionRun(nil), s.CompanionList()...)
	sort.SliceStable(cs, func(i, j int) bool {
		return NormalizeProject(cs[i].Project) < NormalizeProject(cs[j].Project)
	})
	return cs
}

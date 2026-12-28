package v1alpha1

import (
	"slices"
	"sort"
)

// CompanionSpecFor returns a copy of the entry of spec.companions whose
// project is project (NormalizeProject), or nil.
func (s AgentTaskSpec) CompanionSpecFor(project string) *CompanionSpec {
	return findCompanion(s.Companions, project, func(c CompanionSpec) string { return c.Project })
}

// CompanionRun returns a copy of the companion side of the run whose project
// is project (NormalizeProject), or nil.
func (s RunStatus) CompanionRun(project string) *CompanionRun {
	return findCompanion(s.Companions, project, func(c CompanionRun) string { return c.Project })
}

// SetCompanionRun sets the entry of project in status.run.companions to
// rec (appended when the list has none), or removes it when rec is nil.
func (s *RunStatus) SetCompanionRun(project string, rec *CompanionRun) {
	list := slices.Clone(s.Companions)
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
	s.Companions = list
}

// CompanionCI returns a copy of the pipeline status of the companion whose
// project is project (NormalizeProject), or nil.
func (s *CIStatus) CompanionCI(project string) *CompanionCI {
	if s == nil {
		return nil
	}
	return findCompanion(s.Companions, project, func(c CompanionCI) string { return c.Project })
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
	cs := slices.Clone(s.Companions)
	sort.SliceStable(cs, func(i, j int) bool {
		return NormalizeProject(cs[i].Project) < NormalizeProject(cs[j].Project)
	})
	return cs
}

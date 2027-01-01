package v1alpha1

import (
	"fmt"
	"regexp"
	"slices"
)

// ConditionVibeValid reports whether a project's Vibe engine references have
// the required opt-in block and model aliases.
const ConditionVibeValid = "VibeValid"

var vibeAliasPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

// VibeErrors returns configuration errors for Vibe engine references. The
// installation-level broker check is reported separately by the controller.
func (s AgentProjectSpec) VibeErrors() []string {
	var errs []string
	roles := map[string]RoleSpec{
		"spec": s.Agents.Spec.RoleSpec, "pilot": s.Agents.Pilot, "implement": s.Agents.Implement.RoleSpec,
		"review": s.Agents.Review.RoleSpec, "describe": s.Agents.Describe.RoleSpec, "lessons": s.Lessons.Agent,
	}
	for _, profile := range s.Agents.Profiles {
		roles["profile "+profile.Name] = profile.RoleSpec
	}
	if conflict := s.Agents.Implement.Conflict; conflict != nil {
		roles["implement.conflict"] = conflict.RoleSpec
	}
	for name, role := range roles {
		if role.Engine == EngineVibe || role.Fallback != nil && role.Fallback.Engine == EngineVibe {
			if s.Agents.Vibe == nil {
				errs = append(errs, fmt.Sprintf("%s uses vibe but agents.vibe is not configured", name))
				continue
			}
			if role.Engine == EngineVibe && !s.vibeModelKnown(role.Model) {
				errs = append(errs, fmt.Sprintf("%s names unknown Vibe model %q", name, role.Model))
			}
			if role.Fallback != nil && role.Fallback.Engine == EngineVibe && !s.vibeModelKnown(role.Fallback.Model) {
				errs = append(errs, fmt.Sprintf("%s fallback names unknown Vibe model %q", name, role.Fallback.Model))
			}
		}
	}
	for _, model := range s.Agents.Models {
		if model.Engine == EngineVibe && s.Agents.Vibe == nil {
			errs = append(errs, "agents.models names vibe but agents.vibe is not configured")
		}
	}
	if s.Agents.Vibe != nil {
		seen := map[string]bool{}
		for _, model := range s.Agents.Vibe.Models {
			if !vibeAliasPattern.MatchString(model.Alias) {
				errs = append(errs, fmt.Sprintf("invalid Vibe model alias %q", model.Alias))
			}
			if seen[model.Alias] {
				errs = append(errs, fmt.Sprintf("duplicate Vibe model alias %q", model.Alias))
			}
			seen[model.Alias] = true
			if model.Name == "" {
				errs = append(errs, fmt.Sprintf("Vibe model alias %q has an empty name", model.Alias))
			}
		}
	}
	slices.Sort(errs)
	return errs
}

func (s AgentProjectSpec) vibeModelKnown(model string) bool {
	if model == "" || s.Agents.Vibe == nil || len(s.Agents.Vibe.Models) == 0 {
		return true
	}
	for _, candidate := range s.Agents.Vibe.Models {
		if candidate.Alias == model {
			return true
		}
	}
	return false
}

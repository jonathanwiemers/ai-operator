package runner

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jonathanwiemers/ai-operator/internal/lessons"
)

func TestBuiltInPromptsCoverEveryRole(t *testing.T) {
	got := BuiltInPrompts()
	if want := slices.Sorted(slices.Values(lessons.PromptRoles)); !slices.Equal(slices.Sorted(maps.Keys(got)), want) {
		t.Fatalf("roles %q, want %q", slices.Sorted(maps.Keys(got)), want)
	}
	// Each version covers the role's prompts in full, so a change of any of
	// them changes it.
	for role, prompts := range map[string][]string{
		"spec":          {specSystemPrompt},
		"implement":     {implementSystemPrompt, stepsNoteText},
		"review":        {bugbotSystemPrompt, securitySystemPrompt},
		"describe":      {describeSystemPrompt},
		"pilot":         {pilotSystemPrompt, pilotRulesPrompt, pilotQueuePrompt, draftSystemPrompt, dependencyAssessSystem},
		"retrospective": {retroSystemPrompt},
		"plan":          {planSystemPrompt},
		"research":      {researchSystemPrompt},
		"lessons":       {lessonsSystemPrompt},
	} {
		if got[role] != promptsVersion(prompts) {
			t.Errorf("%s: version %q does not cover its prompts", role, got[role])
		}
		for i := range prompts {
			changed := slices.Clone(prompts)
			changed[i] = strings.TrimSuffix(changed[i], ".") + "!"
			if promptsVersion(changed) == got[role] {
				t.Errorf("%s: a change of prompt %d keeps the version", role, i)
			}
		}
	}
}

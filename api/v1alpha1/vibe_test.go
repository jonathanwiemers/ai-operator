package v1alpha1

import "testing"

func TestVibeModelsAreRoutableByAlias(t *testing.T) {
	spec := AgentProjectSpec{Agents: AgentsSpec{
		Models: []ModelOption{},
		Vibe:   &VibeSpec{Models: []VibeModel{{Alias: "large", Name: "mistral-large-4-0"}}},
	}}
	option, ok := spec.FindModel(EngineVibe, "large")
	if !ok || option.Engine != EngineVibe || option.Model != "large" || option.Alias != "large" {
		t.Fatalf("FindModel(vibe/large) = %+v, %v", option, ok)
	}
	if _, ok := spec.FindModel(EngineVibe, "mistral-large-4-0"); ok {
		t.Fatal("the model ID unexpectedly replaced the configured alias")
	}
}

func TestVibeModelsAreNotResearchCandidates(t *testing.T) {
	spec := AgentProjectSpec{Agents: AgentsSpec{
		Vibe: &VibeSpec{Models: []VibeModel{{Alias: "large", Name: "mistral-large-4-0"}}},
	}}
	if _, err := spec.ResolveResearchAgent(ResearchAgent{Engine: EngineVibe, Model: "large"}); err == nil {
		t.Fatal("Vibe was accepted for a research run with different tool restrictions")
	}
}

func TestVibeErrorsRequireOptInAndUniqueAliases(t *testing.T) {
	spec := AgentProjectSpec{}
	spec.Agents.Implement.Engine = EngineVibe
	if errs := spec.VibeErrors(); len(errs) == 0 {
		t.Fatal("Vibe role without agents.vibe was accepted")
	}
	spec.Agents.Vibe = &VibeSpec{Models: []VibeModel{{Alias: "large", Name: "one"}, {Alias: "large", Name: "two"}}}
	if errs := spec.VibeErrors(); len(errs) != 1 {
		t.Fatalf("duplicate alias errors = %v", errs)
	}
	spec.Agents.Vibe.Models[1].Alias = "medium"
	if errs := spec.VibeErrors(); len(errs) != 0 {
		t.Fatalf("valid Vibe config errors = %v", errs)
	}
	spec.Agents.Implement.Model = "typo"
	if errs := spec.VibeErrors(); len(errs) == 0 {
		t.Fatal("unknown Vibe model alias was accepted")
	}
}

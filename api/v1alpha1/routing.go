package v1alpha1

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Efforts are the effort levels, least first.
var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// ValidEffort reports whether e is an effort level.
func ValidEffort(e string) bool { return slices.Contains(Efforts, e) }

// DefaultModels are the models an issue may switch to when an AgentProject
// lists none.
func DefaultModels() []ModelOption {
	return []ModelOption{
		{Engine: EngineClaude, Model: "opus", Alias: "opus"},
		{Engine: EngineClaude, Model: "sonnet", Alias: "sonnet"},
		{Engine: EngineClaude, Model: "haiku", Alias: "haiku"},
	}
}

// Name is how commands and labels refer to the model: its alias, else the
// model itself.
func (o ModelOption) Name() string {
	if o.Alias != "" {
		return o.Alias
	}
	return o.Model
}

// String is "<engine>/<name>", the value of a model label.
func (o ModelOption) String() string { return string(o.Engine) + "/" + o.Name() }

// called reports whether name is the model's name or alias.
func (o ModelOption) called(name string) bool {
	return strings.EqualFold(o.Model, name) || o.Alias != "" && strings.EqualFold(o.Alias, name)
}

// AllowedModels are agents.models plus the engines and models the profiles
// and agents.implement use.
func (s AgentProjectSpec) AllowedModels() []ModelOption {
	out := slices.Clone(s.Agents.Models)
	add := func(r RoleSpec) {
		if r.Engine == "" || r.Model == "" {
			return
		}
		for _, o := range out {
			if o.Engine == r.Engine && o.Model == r.Model {
				return
			}
		}
		out = append(out, ModelOption{Engine: r.Engine, Model: r.Model})
	}
	for _, p := range s.Agents.Profiles {
		add(p.RoleSpec)
	}
	add(s.Agents.Implement.RoleSpec)
	return out
}

// FindModel returns the allowed model of an engine by its model name or
// alias. claude-api allows the claude models too: they are returned with
// engine claude-api, after the models listed for claude-api itself.
func (s AgentProjectSpec) FindModel(engine Engine, name string) (ModelOption, bool) {
	var shared *ModelOption
	for _, o := range s.AllowedModels() {
		if !o.called(name) {
			continue
		}
		switch {
		case o.Engine == engine:
			return o, true
		case engine == EngineClaudeAPI && o.Engine == EngineClaude && shared == nil:
			o.Engine = EngineClaudeAPI
			shared = &o
		}
	}
	if shared != nil {
		return *shared, true
	}
	return ModelOption{}, false
}

// JobModel returns the allowed model an AgentJob runs on, by its model name or
// alias: on claude, else on claude-api. Jobs run on these engines only, as
// they have a spend cap and a strict MCP configuration.
func (s AgentProjectSpec) JobModel(name string) (ModelOption, error) {
	for _, engine := range []Engine{EngineClaude, EngineClaudeAPI} {
		if o, ok := s.FindModel(engine, name); ok {
			return o, nil
		}
	}
	for _, o := range s.AllowedModels() {
		if o.called(name) {
			return ModelOption{}, fmt.Errorf("the model %s runs on the engine %s; jobs run on claude only", name, o.Engine)
		}
	}
	return ModelOption{}, fmt.Errorf("the project does not allow the model %s", name)
}

// FallbackRole returns the role to run while role's engine is limited: the
// role with its fallback's engine, model and effort. It refuses a fallback
// on the role's own engine and one that names no allowed model.
func (s AgentProjectSpec) FallbackRole(role RoleSpec) (RoleSpec, error) {
	fb := role.Fallback
	switch {
	case fb == nil:
		return RoleSpec{}, fmt.Errorf("no fallback")
	case fb.Engine == role.Engine:
		return RoleSpec{}, fmt.Errorf("the fallback %s/%s runs on the role's own engine", fb.Engine, fb.Model)
	}
	o, ok := s.FindModel(fb.Engine, fb.Model)
	if !ok {
		return RoleSpec{}, fmt.Errorf("the fallback %s/%s is not an allowed model", fb.Engine, fb.Model)
	}
	role.Engine, role.Model, role.Effort, role.Fallback = o.Engine, o.Model, "", nil
	if o.Engine.ClaudeCLI() {
		role.Effort = fb.Effort
	}
	return role, nil
}

// FallbackErrors says which roles have a fallback FallbackRole refuses.
func (s AgentProjectSpec) FallbackErrors() []string {
	a := s.Agents
	roles := map[string]RoleSpec{"spec": a.Spec.RoleSpec, "pilot": a.Pilot, "implement": a.Implement.RoleSpec, "review": a.Review.RoleSpec, "describe": a.Describe.RoleSpec, "lessons": s.Lessons.Agent}
	for _, p := range a.Profiles {
		roles["profile "+p.Name] = p.RoleSpec
	}
	if c := a.Implement.Conflict; c != nil {
		roles["implement.conflict"] = c.RoleSpec
	}
	var errs []string
	for name, r := range roles {
		if r.Fallback == nil {
			continue
		}
		if _, err := s.FallbackRole(r); err != nil {
			errs = append(errs, name+": "+err.Error())
		}
	}
	slices.Sort(errs)
	return errs
}

// ModelLabel returns the label that selects a model.
func (s AgentProjectSpec) ModelLabel(o ModelOption) string {
	return s.Workflow.ModelLabelPrefix + o.String()
}

// EffortLabel returns the label that selects an effort.
func (s AgentProjectSpec) EffortLabel(effort string) string {
	return s.Workflow.EffortLabelPrefix + effort
}

// CapEffort lowers an effort to agents.maxEffort; lowered tells whether it
// did.
func (s AgentProjectSpec) CapEffort(effort string) (string, bool) {
	limit := slices.Index(Efforts, s.Agents.MaxEffort)
	if limit >= 0 && slices.Index(Efforts, effort) > limit {
		return s.Agents.MaxEffort, true
	}
	return effort, false
}

// labelValue returns the value of the issue's first label with prefix.
func labelValue(labels []string, prefix string) (string, bool) {
	for _, l := range labels {
		if v, ok := strings.CutPrefix(l, prefix); ok {
			return v, true
		}
	}
	return "", false
}

// IssueRole returns the implementing role for an issue with the given
// labels: its profile's (or agents.implement), with the engine and model of
// its model label and the effort of its effort label. notes say which labels
// were ignored or lowered, for the run's report.
func (s AgentProjectSpec) IssueRole(labels []string) (role RoleSpec, profile string, notes []string) {
	role, profile = s.ImplementRole(labels)
	if v, ok := labelValue(labels, s.Workflow.ModelLabelPrefix); ok {
		engine, name, _ := strings.Cut(v, "/")
		if o, found := s.FindModel(Engine(engine), name); found {
			role.Engine, role.Model = o.Engine, o.Model
		} else {
			notes = append(notes, fmt.Sprintf("The label `%s%s` names no allowed model, so it is ignored.", s.Workflow.ModelLabelPrefix, v))
		}
	}
	if v, ok := labelValue(labels, s.Workflow.EffortLabelPrefix); ok {
		switch capped, lowered := s.CapEffort(v); {
		case !ValidEffort(v):
			notes = append(notes, fmt.Sprintf("The label `%s%s` is no effort level (%s), so it is ignored.", s.Workflow.EffortLabelPrefix, v, strings.Join(Efforts, ", ")))
		case !role.Engine.ClaudeCLI():
			notes = append(notes, fmt.Sprintf("The effort `%s` is ignored: the %s engine has no effort setting.", v, role.Engine))
		default:
			if lowered {
				notes = append(notes, fmt.Sprintf("The effort `%s` is above the project's maximum, so `%s` is used.", v, capped))
			}
			role.Effort = capped
		}
	}
	return role, profile, notes
}

// ConflictRole returns the role of the calls that resolve merge conflicts
// for an issue whose implementer runs on impl (IssueRole): the fields set in
// agents.implement.conflict over impl, and whether the call starts a fresh
// session. ok is false without a conflict role: impl resolves the conflicts
// in its own session. A model and effort of another engine than the
// conflict role's are not inherited, nor a fallback on the conflict role's
// own engine; a claude role without a model gets the default model.
func (s AgentProjectSpec) ConflictRole(impl RoleSpec) (role RoleSpec, fresh, ok bool) {
	c := s.Agents.Implement.Conflict
	if c == nil {
		return impl, false, false
	}
	o := c.RoleSpec
	role = impl
	if o.Engine != "" && o.Engine != impl.Engine {
		role.Engine, role.Model, role.Effort = o.Engine, "", ""
	}
	if role.Fallback != nil && role.Fallback.Engine == role.Engine {
		role.Fallback = nil
	}
	role.Model = cmp.Or(o.Model, role.Model)
	role.Effort = cmp.Or(o.Effort, role.Effort)
	role.MaxBudgetUSD = cmp.Or(o.MaxBudgetUSD, role.MaxBudgetUSD)
	role.Instructions = cmp.Or(o.Instructions, role.Instructions)
	if o.AllowedTools != nil {
		role.AllowedTools = o.AllowedTools
	}
	if o.Fallback != nil {
		role.Fallback = o.Fallback
	}
	if o.Subagents != nil {
		role.Subagents = o.Subagents
	}
	if o.ReadGate != nil {
		role.ReadGate = o.ReadGate
	}
	if o.BashMaxOutputChars != nil {
		role.BashMaxOutputChars = o.BashMaxOutputChars
	}
	return role.WithDefaults(), c.Fresh(), true
}

// Where CompanionRole found the claude role of a run with a companion.
const (
	CompanionRoleOwn       = ""
	CompanionRoleFallback  = "fallback"
	CompanionRoleImplement = "agents.implement"
)

// CompanionRole returns the implementer role for a run with a companion
// repository: only claude can work on the second checkout (--add-dir). A
// claude role stays. A cursor role runs on its fallback if that is claude
// (and an allowed model), else on agents.implement if that is claude; via
// says which (CompanionRole*). Without either it is an error. The role
// returned keeps a fallback only if it is claude, so a usage limit cannot
// move the run back to cursor.
func (s AgentProjectSpec) CompanionRole(role RoleSpec) (_ RoleSpec, via string, _ error) {
	claudeOnly := func(r RoleSpec) RoleSpec {
		if r.Fallback != nil && !r.Fallback.Engine.ClaudeCLI() {
			r.Fallback = nil
		}
		return r
	}
	if role.Engine.ClaudeCLI() {
		return claudeOnly(role), CompanionRoleOwn, nil
	}
	if role.Fallback != nil && role.Fallback.Engine.ClaudeCLI() {
		if fb, err := s.FallbackRole(role); err == nil {
			return fb, CompanionRoleFallback, nil
		}
	}
	if impl := s.Agents.Implement.RoleSpec; impl.Engine.ClaudeCLI() {
		return claudeOnly(impl), CompanionRoleImplement, nil
	}
	return RoleSpec{}, "", fmt.Errorf("the implementer runs on `%s/%s`, which cannot work on a second checkout, and neither its fallback nor agents.implement is a claude engine",
		role.Engine, role.Model)
}

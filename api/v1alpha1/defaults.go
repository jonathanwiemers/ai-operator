package v1alpha1

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// The CRD carries the same defaults via +kubebuilder:default markers; these
// helpers make the code independent of whether the API server applied them.

const (
	DefaultModel           = "claude-opus-5-5"
	DefaultLightModel      = "claude-sonnet-5-5"
	DefaultSpecMarker      = "/agent spec"
	DefaultAutopilotMarker = "/agent autopilot"
	DefaultCommandPrefix   = "/agent"
	DefaultPilotPrefix     = "/pilot"
	DefaultServiceAccount  = "ai-operator-agent"
	DefaultPollInterval    = time.Minute
	DefaultIdleTimeout     = time.Minute
	DefaultChatIdleTimeout = 15 * time.Minute
	DefaultProblemWarmMax  = 2 * time.Hour
	DefaultRetentionPeriod = 7 * 24 * time.Hour
	DefaultMaxRunsPerTask  = 20

	DefaultUsageLimitBackoff    = 5 * time.Minute
	DefaultMaxUsageLimitBackoff = time.Hour
	DefaultInfraRetryAfter      = 30 * time.Minute
	DefaultStallAfter           = 30 * time.Minute
	DefaultStallCheckInterval   = 5 * time.Minute
	DefaultMaxConcurrent        = 3
	DefaultMaxParallel          = 3
	DefaultMaxMRLines           = 300
	DefaultCIFixRounds          = 2
	DefaultNoPipelineTimeout    = 10 * time.Minute
	DefaultCIInfraMaxRetries    = 6
	DefaultCIInfraBackoff       = 2 * time.Minute
	MaxCIInfraBackoff           = 30 * time.Minute // caps the doubling infra backoff
	DefaultMainHealthInterval   = 5 * time.Minute
	DefaultReviewIters          = 2
	DefaultReviewRetries        = 2
	DefaultReviewRetryAfter     = 15 * time.Minute
	DefaultMaxEffort            = "high"
	DefaultSpecEffort           = "high"
	DefaultImplementEffort      = "medium"
	DefaultReviewEffort         = "medium"
	DefaultPilotEffort          = "medium"
	DefaultDescribeEffort       = "low"
	DefaultPilotBudgetUSD       = "20"
	DefaultPilotInterventions   = 2
	DefaultPilotStuckAfter      = 30 * time.Minute
	DefaultPilotEscalateAfter   = 2 * time.Hour
	DefaultWebhookFallback      = 10 * time.Minute
	DefaultWebhookSilence       = 30 * time.Minute
	DefaultReleaseMinInterval   = 15 * time.Minute
	DefaultMaxUnreleasedAge     = 24 * time.Hour
)

// DefaultCheckpointMaxFileBytes is checkpoint.maxFileBytes: 5 MiB.
const DefaultCheckpointMaxFileBytes = 5 << 20

// WithDefaults returns a copy of the workflow labels with defaults filled in.
func (w WorkflowSpec) WithDefaults() WorkflowSpec {
	def := func(s *string, v string) {
		if *s == "" {
			*s = v
		}
	}
	def(&w.DraftLabel, "agent::draft")
	def(&w.ReadyLabel, "agent::ready")
	def(&w.WorkingLabel, "agent::working")
	def(&w.NeedsInputLabel, "agent::needs-input")
	def(&w.ReviewLabel, "agent::review")
	def(&w.DoneLabel, "agent::done")
	def(&w.BlockedLabel, "agent::blocked")
	def(&w.BlockedReasonPrefix, "agent-blocked::")
	def(&w.GeneratedLabel, "ai-generated")
	def(&w.ProfileLabelPrefix, "agent-profile::")
	def(&w.ModelLabelPrefix, "agent-model::")
	def(&w.EffortLabelPrefix, "agent-effort::")
	def(&w.CommandPrefix, DefaultCommandPrefix)
	def(&w.PilotPrefix, DefaultPilotPrefix)
	if w.CommandsFrom == "" {
		w.CommandsFrom = CommandsFromMembers
	}
	if w.AssignBot == nil {
		t := true
		w.AssignBot = &t
	}
	if w.ResolveConflicts == nil {
		t := true
		w.ResolveConflicts = &t
	}
	if w.StepCommits == nil {
		t := true
		w.StepCommits = &t
	}
	if w.ConventionalCommits == nil {
		f := false
		w.ConventionalCommits = &f
	}
	if len(w.CommitTypes) == 0 {
		w.CommitTypes = []string{"feat", "fix", "refactor", "perf", "test", "docs", "build", "ci", "chore", "style", "revert"}
	} else if !slices.Contains(w.CommitTypes, "chore") {
		w.CommitTypes = append(slices.Clone(w.CommitTypes), "chore")
	}
	// An empty release mode stays empty: it means Auto.
	if w.Release.MinInterval == nil {
		w.Release.MinInterval = &metav1.Duration{Duration: DefaultReleaseMinInterval}
	}
	if w.Release.MaxUnreleasedAge == nil {
		w.Release.MaxUnreleasedAge = &metav1.Duration{Duration: DefaultMaxUnreleasedAge}
	}
	return w
}

// ActiveLabels are the labels that mean "an agent task exists for this issue".
func (w WorkflowSpec) ActiveLabels() []string {
	return []string{w.ReadyLabel, w.WorkingLabel, w.NeedsInputLabel, w.ReviewLabel, w.BlockedLabel}
}

// Takes reports whether instructions may be given through in. An unset list
// means both inputs; WithDefaults leaves it nil so existing objects stay
// unchanged.
func (w WorkflowSpec) Takes(in InputSource) bool {
	if len(w.Inputs) == 0 {
		return true
	}
	for _, i := range w.Inputs {
		if i == in {
			return true
		}
	}
	return false
}

// Autopilot returns the effective autopilot marker; empty disables autopilot.
func (m MilestoneSelector) Autopilot() string {
	if m.AutopilotMarker == nil {
		return DefaultAutopilotMarker
	}
	return *m.AutopilotMarker
}

// Marker returns the effective spec marker.
func (m MilestoneSelector) Marker() string {
	if m.SpecMarker == nil {
		return DefaultSpecMarker
	}
	return *m.SpecMarker
}

// WithDefaults fills in role defaults using the strong default model.
func (r RoleSpec) WithDefaults() RoleSpec {
	return r.withDefaultModel(DefaultModel)
}

func (r RoleSpec) withDefaultModel(model string) RoleSpec {
	if r.Engine == "" {
		r.Engine = EngineClaude
	}
	if r.Model == "" && r.Engine.ClaudeCLI() {
		r.Model = model
	}
	return r
}

// withDefaultEffort sets effort on a claude role that sets none; other
// engines have no effort setting. RoleSpec.WithDefaults leaves the effort
// alone, so the conflict role and research keep theirs.
func (r RoleSpec) withDefaultEffort(effort string) RoleSpec {
	if r.Effort == "" && r.Engine.ClaudeCLI() {
		r.Effort = effort
	}
	return r
}

// WithDefaults fills in the implementer's defaults. The conflict role is
// left as it is: it follows the implementer (ConflictRole).
func (i ImplementSpec) WithDefaults() ImplementSpec {
	i.RoleSpec = i.RoleSpec.WithDefaults().withDefaultEffort(DefaultImplementEffort)
	if i.StepSession == "" {
		i.StepSession = StepSessionResume
	}
	if i.Conflict != nil && i.Conflict.FreshSession == nil {
		c := *i.Conflict
		fresh := true
		c.FreshSession = &fresh
		i.Conflict = &c
	}
	return i
}

// WithDefaults fills in review defaults. Reviews run on the light model.
func (r ReviewSpec) WithDefaults() ReviewSpec {
	r.RoleSpec = r.RoleSpec.withDefaultModel(DefaultLightModel).withDefaultEffort(DefaultReviewEffort)
	if r.Reviewers == nil {
		r.Reviewers = []ReviewerKind{ReviewerBugbot, ReviewerSecurity}
	}
	if r.MaxIterations == nil {
		n := int32(DefaultReviewIters)
		r.MaxIterations = &n
	}
	if r.Retries == nil {
		n := int32(DefaultReviewRetries)
		r.Retries = &n
	}
	if r.RetryAfter.Duration == 0 {
		r.RetryAfter = metav1.Duration{Duration: DefaultReviewRetryAfter}
	}
	return r
}

// WithDefaults fills in lifecycle defaults.
func (l LifecycleSpec) WithDefaults() LifecycleSpec {
	if l.IdleTimeout.Duration == 0 {
		l.IdleTimeout = metav1.Duration{Duration: DefaultIdleTimeout}
	}
	if l.ChatIdleTimeout.Duration == 0 {
		l.ChatIdleTimeout = metav1.Duration{Duration: DefaultChatIdleTimeout}
	}
	if l.ProblemWarmMax.Duration == 0 {
		l.ProblemWarmMax = metav1.Duration{Duration: DefaultProblemWarmMax}
	}
	if l.RetentionPeriod.Duration == 0 {
		l.RetentionPeriod = metav1.Duration{Duration: DefaultRetentionPeriod}
	}
	if l.MaxRunsPerTask == 0 {
		l.MaxRunsPerTask = DefaultMaxRunsPerTask
	}
	if l.UsageLimitBackoff.Duration == 0 {
		l.UsageLimitBackoff = metav1.Duration{Duration: DefaultUsageLimitBackoff}
	}
	if l.MaxUsageLimitBackoff.Duration == 0 {
		l.MaxUsageLimitBackoff = metav1.Duration{Duration: DefaultMaxUsageLimitBackoff}
	}
	if l.InfraRetryAfter.Duration == 0 {
		l.InfraRetryAfter = metav1.Duration{Duration: DefaultInfraRetryAfter}
	}
	if l.StallAfter.Duration == 0 {
		l.StallAfter = metav1.Duration{Duration: DefaultStallAfter}
	}
	if l.StallCheckInterval.Duration == 0 {
		l.StallCheckInterval = metav1.Duration{Duration: DefaultStallCheckInterval}
	}
	return l
}

// WithDefaults returns a copy of the spec with all defaults filled in.
func (s AgentProjectSpec) WithDefaults() AgentProjectSpec {
	if s.GitLab.URL == "" {
		s.GitLab.URL = "https://gitlab.com"
	}
	s.Workflow = s.Workflow.WithDefaults()
	s.Lifecycle = s.Lifecycle.WithDefaults()
	s.CI = s.CI.WithDefaults()
	s.MainHealth = s.MainHealth.WithDefaults()
	if s.Checkpoint.MaxFileBytes == nil {
		n := int64(DefaultCheckpointMaxFileBytes)
		s.Checkpoint.MaxFileBytes = &n
	}
	s.Agents.Spec.RoleSpec = s.Agents.Spec.RoleSpec.WithDefaults().withDefaultEffort(DefaultSpecEffort)
	s.Agents.Implement = s.Agents.Implement.WithDefaults()
	if len(s.Agents.Profiles) == 0 {
		s.Agents.Profiles = DefaultProfiles()
	}
	profiles := make([]AgentProfile, len(s.Agents.Profiles))
	for i, p := range s.Agents.Profiles {
		p.RoleSpec = p.RoleSpec.WithDefaults().withDefaultEffort(DefaultImplementEffort)
		profiles[i] = p
	}
	s.Agents.Profiles = profiles
	s.Agents.Review = s.Agents.Review.WithDefaults()
	s.Agents.Describe.RoleSpec = s.Agents.Describe.RoleSpec.withDefaultModel(DefaultLightModel).withDefaultEffort(DefaultDescribeEffort)
	s.Agents.Pilot = s.Agents.Pilot.withDefaultModel(DefaultLightModel).withDefaultEffort(DefaultPilotEffort)
	if s.Pilot.MaxBudgetUSD == "" {
		s.Pilot.MaxBudgetUSD = DefaultPilotBudgetUSD
	}
	if s.Pilot.MaxInterventionsPerIssue <= 0 {
		s.Pilot.MaxInterventionsPerIssue = DefaultPilotInterventions
	}
	if s.Pilot.Mention == nil {
		t := true
		s.Pilot.Mention = &t
	}
	s.Notify = s.Notify.WithDefaults()
	if s.Agents.Models == nil {
		s.Agents.Models = DefaultModels()
	}
	if s.Agents.MaxEffort == "" {
		s.Agents.MaxEffort = DefaultMaxEffort
	}
	if s.Agents.ServiceAccountName == "" {
		s.Agents.ServiceAccountName = DefaultServiceAccount
	}
	if s.Agents.WorkspaceSize.IsZero() {
		s.Agents.WorkspaceSize = resource.MustParse("10Gi")
	}
	if s.Agents.ImagePullPolicy == "" {
		s.Agents.ImagePullPolicy = "IfNotPresent"
	}
	if s.Webhook.FallbackInterval.Duration == 0 {
		s.Webhook.FallbackInterval = metav1.Duration{Duration: DefaultWebhookFallback}
	}
	if s.Webhook.SilenceThreshold.Duration == 0 {
		s.Webhook.SilenceThreshold = metav1.Duration{Duration: DefaultWebhookSilence}
	}
	if s.PollInterval.Duration == 0 {
		s.PollInterval = metav1.Duration{Duration: DefaultPollInterval}
	}
	if s.MaxConcurrentRuns == 0 {
		s.MaxConcurrentRuns = DefaultMaxConcurrent
	}
	if s.Autopilot == nil {
		s.Autopilot = &AutopilotSpec{}
	} else {
		ap := *s.Autopilot
		s.Autopilot = &ap
	}
	if s.Autopilot.MaxParallel == 0 {
		s.Autopilot.MaxParallel = DefaultMaxParallel
	}
	if s.DependencyUpdates.Enabled {
		s.DependencyUpdates.BranchPrefix = s.DependencyUpdates.Prefix()
		s.DependencyUpdates.MaxAssessmentUSD = s.DependencyUpdates.Budget()
	}
	return s
}

// DefaultProfiles are used when an AgentProject defines no profiles: the
// four implementer tiers, lowest first. Their descriptions are the rubric
// the planner picks a tier by.
func DefaultProfiles() []AgentProfile {
	return []AgentProfile{
		{
			Name:        "fast",
			Description: "Follows an existing pattern, touches a few files, adds no new API, type or migration, leaves no decision open (docs, config, tests of existing code, small UI changes).",
			RoleSpec:    RoleSpec{Engine: EngineClaude, Model: DefaultLightModel, Effort: "medium"},
		},
		{
			Name:        "balanced",
			Description: "New logic in one package or one area of the UI, with a clear spec and some edge cases.",
			RoleSpec:    RoleSpec{Engine: EngineClaude, Model: DefaultLightModel, Effort: "high"},
		},
		{
			Name:        "strong",
			Description: "Crosses layers (for example API, controller and Desk), changes a CRD or the store schema, or needs design within the issue.",
			RoleSpec:    RoleSpec{Engine: EngineClaude, Model: DefaultModel, Effort: "medium"},
		},
		{
			Name:        "deep",
			Description: "Concurrency, reconcile or state-machine logic, security, spend accounting, stream parsing, changes that can lose data, or work whose earlier attempt failed.",
			RoleSpec:    RoleSpec{Engine: EngineClaude, Model: DefaultModel, Effort: "high"},
		},
	}
}

// Profile returns the profile with the given name.
func (s AgentProjectSpec) Profile(name string) (AgentProfile, bool) {
	for _, p := range s.Agents.Profiles {
		if p.Name == name {
			return p, true
		}
	}
	return AgentProfile{}, false
}

// Setting describes a profile's engine, model and effort: "<model>, effort
// <effort>" on claude, which has efforts ("claude-api, <model>, effort
// <effort>" on claude-api), else "<engine>, <model>".
func (p AgentProfile) Setting() string {
	if p.Engine.ClaudeCLI() || p.Engine == "" {
		s := p.Model
		if p.Effort != "" {
			s = fmt.Sprintf("%s, effort %s", p.Model, p.Effort)
		}
		if p.Engine == EngineClaudeAPI {
			s = fmt.Sprintf("%s, %s", p.Engine, s)
		}
		return s
	}
	if p.Model == "" {
		return string(p.Engine)
	}
	return fmt.Sprintf("%s, %s", p.Engine, p.Model)
}

// ProfileLabel returns the label that selects a profile.
func (s AgentProjectSpec) ProfileLabel(name string) string {
	return s.Workflow.ProfileLabelPrefix + name
}

// ImplementRole returns the implementing role for an issue with the given
// labels and the name of the selected profile ("" for agents.implement).
// Unknown profile names fall back to agents.implement.
func (s AgentProjectSpec) ImplementRole(labels []string) (RoleSpec, string) {
	for _, l := range labels {
		if name, ok := strings.CutPrefix(l, s.Workflow.ProfileLabelPrefix); ok {
			if p, ok := s.Profile(name); ok {
				return p.RoleSpec, p.Name
			}
		}
	}
	return s.Agents.Implement.RoleSpec, ""
}

// MaxMRLines returns the project's size budget per merge request in
// production lines: houseRules.maxMRLines, else DefaultMaxMRLines. 0 means
// no budget.
func (s AgentProjectSpec) MaxMRLines() int {
	if s.HouseRules == nil || s.HouseRules.MaxMRLines == nil {
		return DefaultMaxMRLines
	}
	return max(int(*s.HouseRules.MaxMRLines), 0)
}

// HouseConstraints returns the project's further house rules.
func (s AgentProjectSpec) HouseConstraints() []string {
	if s.HouseRules == nil {
		return nil
	}
	return s.HouseRules.Constraints
}

// MaxStepLines returns the step-size gate's limit for the implementer of
// the given profile (ImplementRole's name, "" for agents.implement): the
// profile's maxStepLines, else agents.implement's. 0 means off.
func (s AgentProjectSpec) MaxStepLines(profile string) int {
	n := s.Agents.Implement.MaxStepLines
	if p, ok := s.Profile(profile); ok && profile != "" && p.MaxStepLines != nil {
		n = p.MaxStepLines
	}
	if n == nil || *n < 1 {
		return 0
	}
	return int(*n)
}

// ProfileOf returns the profile label name an issue carries, if any.
func (s AgentProjectSpec) ProfileOf(labels []string) string {
	for _, l := range labels {
		if name, ok := strings.CutPrefix(l, s.Workflow.ProfileLabelPrefix); ok {
			return name
		}
	}
	return ""
}

// Backoff returns the wait before retrying after the given number of
// consecutive deferrals (1 for the first one).
func (l LifecycleSpec) Backoff(deferrals int32) time.Duration {
	d := l.UsageLimitBackoff.Duration
	for i := int32(1); i < deferrals && d < l.MaxUsageLimitBackoff.Duration; i++ {
		d *= 2
	}
	return min(d, l.MaxUsageLimitBackoff.Duration)
}

// MergeEngineUsage returns list with u in place of its engine's reading,
// unless that one is newer, sorted by engine.
func MergeEngineUsage(list []EngineUsage, u EngineUsage) []EngineUsage {
	out := slices.Clone(list)
	for i, cur := range out {
		if cur.Engine == u.Engine {
			if !cur.ObservedAt.After(u.ObservedAt.Time) {
				out[i] = u
			}
			return out
		}
	}
	out = append(out, u)
	slices.SortFunc(out, func(a, b EngineUsage) int { return strings.Compare(string(a.Engine), string(b.Engine)) })
	return out
}

// ActiveUsageLimit returns the limit of an engine that is still in effect.
func (s AgentProjectStatus) ActiveUsageLimit(engine Engine, now time.Time) (UsageLimit, bool) {
	active := activeUsageLimits(s.UsageLimits, now)
	if i := slices.IndexFunc(active, func(l UsageLimit) bool { return l.Engine == engine }); i >= 0 {
		return active[i], true
	}
	return UsageLimit{}, false
}

// FullestWindow returns the fullest usage window of an engine's readings
// that has not reset since: only windows with a reset time after now count.
// Of equally full windows the first wins.
func (s AgentProjectStatus) FullestWindow(engine Engine, now time.Time) (UsageWindow, bool) {
	var fullest UsageWindow
	found := false
	for _, u := range s.EngineUsage {
		for _, w := range u.Windows {
			if u.Engine != engine || w.ResetsAt == nil || !w.ResetsAt.After(now) || found && w.Percent <= fullest.Percent {
				continue
			}
			fullest, found = w, true
		}
	}
	return fullest, found
}

// AllNotifyEvents are the events that mention the owners by default.
var AllNotifyEvents = []NotifyEvent{NotifyFailed, NotifyNeedsInput, NotifyCIFailed, NotifyReview, NotifyAutopilotPaused, NotifyAutopilotDone, NotifyMainRed, NotifyBlocked}

// WithDefaults fills in notification defaults.
func (n NotifySpec) WithDefaults() NotifySpec {
	if n.Events == nil {
		n.Events = AllNotifyEvents
	}
	if n.RequestReview == nil {
		t := true
		n.RequestReview = &t
	}
	return n
}

// Wants reports whether the event mentions the owners.
func (n NotifySpec) Wants(e NotifyEvent) bool {
	return slices.Contains(n.Events, e)
}

// WithDefaults fills in CI defaults.
func (c CISpec) WithDefaults() CISpec {
	if c.MaxFixRounds == nil {
		n := int32(DefaultCIFixRounds)
		c.MaxFixRounds = &n
	}
	if c.RetryFailedJobs == nil {
		t := true
		c.RetryFailedJobs = &t
	}
	if c.PipelineOnReady == nil {
		t := true
		c.PipelineOnReady = &t
	}
	if c.NoPipelineTimeout.Duration == 0 {
		c.NoPipelineTimeout = metav1.Duration{Duration: DefaultNoPipelineTimeout}
	}
	var in CIInfraSpec
	if c.InfraFailures != nil {
		in = *c.InfraFailures
	}
	in = in.WithDefaults()
	c.InfraFailures = &in
	return c
}

// DefaultCIInfraFailureReasons are the GitLab failure_reason values of the
// runner's failures.
var DefaultCIInfraFailureReasons = []string{"runner_system_failure", "stuck_or_timeout_failure"}

// DefaultCIInfraLogPatterns are log lines of the runner's failures: DNS
// and an OOM-killed runner pod.
var DefaultCIInfraLogPatterns = []string{"EAI_AGAIN", "error resolving DNS", "Temporary failure in name resolution", "OOMKilled"}

// WithDefaults fills in the defaults of the infra failure check; a list
// that is set replaces its default.
func (c CIInfraSpec) WithDefaults() CIInfraSpec {
	if c.FailureReasons == nil {
		c.FailureReasons = slices.Clone(DefaultCIInfraFailureReasons)
	}
	if c.LogPatterns == nil {
		c.LogPatterns = slices.Clone(DefaultCIInfraLogPatterns)
	}
	if c.MaxRetries == nil {
		n := int32(DefaultCIInfraMaxRetries)
		c.MaxRetries = &n
	}
	if c.Backoff.Duration == 0 {
		c.Backoff = metav1.Duration{Duration: DefaultCIInfraBackoff}
	}
	return c
}

// InfraBackoff is the wait before infra retry n+1 (n done): Backoff,
// doubled per retry, at most MaxCIInfraBackoff.
func (c CIInfraSpec) InfraBackoff(n int32) time.Duration {
	d := c.Backoff.Duration
	for range n {
		if d *= 2; d >= MaxCIInfraBackoff {
			return MaxCIInfraBackoff
		}
	}
	return min(d, MaxCIInfraBackoff)
}

// WithDefaults fills in main health defaults.
func (m MainHealthSpec) WithDefaults() MainHealthSpec {
	if m.Interval.Duration == 0 {
		m.Interval = metav1.Duration{Duration: DefaultMainHealthInterval}
	}
	t := true
	if m.RetryFailedJobs == nil {
		m.RetryFailedJobs = &t
	}
	if m.RetryCanceled == nil {
		m.RetryCanceled = &t
	}
	if m.Issue == nil {
		m.Issue = &t
	}
	if m.FreezeAutopilot == nil {
		m.FreezeAutopilot = &t
	}
	return m
}

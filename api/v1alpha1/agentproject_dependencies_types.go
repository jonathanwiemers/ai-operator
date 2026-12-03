package v1alpha1

import "strings"

// Defaults of DependencyUpdatesSpec, for objects that skipped API defaulting.
const (
	DefaultDependencyBranchPrefix = "renovate/"
	DefaultDependencyBudgetUSD    = "1.00"
)

// DependencyUpdatesSpec configures the assessment of the project's Renovate
// merge requests. It is one AgentTask of type Dependencies per AgentProject.
type DependencyUpdatesSpec struct {
	// Enabled turns the assessment on.
	// +optional
	Enabled bool `json:"enabled,omitempty"`

	// BranchPrefix is what the source branch of a dependency update merge
	// request starts with.
	// +kubebuilder:default="renovate/"
	// +kubebuilder:validation:MinLength=1
	// +optional
	BranchPrefix string `json:"branchPrefix,omitempty"`

	// Authors are the GitLab usernames Renovate opens its merge requests as,
	// for example renovate-bot. Empty: the branch alone decides. Matching
	// ignores case.
	// +listType=set
	// +kubebuilder:validation:MaxItems=20
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:Pattern=`^[A-Za-z0-9_.-]+$`
	// +optional
	Authors []string `json:"authors,omitempty"`

	// MaxAssessmentUSD stops one assessment at this spend, as a decimal
	// string.
	// +kubebuilder:default="1.00"
	// +kubebuilder:validation:Pattern=`^[0-9]+(\.[0-9]+)?$`
	// +optional
	MaxAssessmentUSD string `json:"maxAssessmentUSD,omitempty"`
}

// Prefix is BranchPrefix, or "renovate/" when unset.
func (d DependencyUpdatesSpec) Prefix() string {
	if d.BranchPrefix == "" {
		return DefaultDependencyBranchPrefix
	}
	return d.BranchPrefix
}

// Budget is MaxAssessmentUSD, or "1.00" when unset.
func (d DependencyUpdatesSpec) Budget() string {
	if d.MaxAssessmentUSD == "" {
		return DefaultDependencyBudgetUSD
	}
	return d.MaxAssessmentUSD
}

// Matches reports whether a merge request counts as a dependency update: its
// source branch starts with the prefix and, when Authors is set, its author is
// one of them (ignoring case).
func (d DependencyUpdatesSpec) Matches(sourceBranch, authorUsername string) bool {
	if !strings.HasPrefix(sourceBranch, d.Prefix()) {
		return false
	}
	if len(d.Authors) == 0 {
		return true
	}
	for _, a := range d.Authors {
		if strings.EqualFold(a, authorUsername) {
			return true
		}
	}
	return false
}

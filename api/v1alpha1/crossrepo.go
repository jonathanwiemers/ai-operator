package v1alpha1

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jonathanwiemers/ai-operator/internal/pathspec"
	"github.com/jonathanwiemers/ai-operator/internal/projectglob"
)

// CrossRepoSpec lets the project's issues change a companion repository in
// the same run as their home change (docs/specs/cross-repo-changes.spec.md).
// A target is used only when the cluster allows its project
// (--cross-repo-allowed-projects, the chart's crossRepo.allowedProjects)
// and does not exclude it (--cross-repo-never-projects, the chart's
// crossRepo.neverProjects); condition CrossRepoReady names the targets that
// are dropped.
type CrossRepoSpec struct {
	// Targets are the companion repositories the project's issues may
	// change.
	// +kubebuilder:validation:MinItems=1
	Targets []CrossRepoTarget `json:"targets"`
}

// CrossRepoTarget is one companion repository and what may change in it.
type CrossRepoTarget struct {
	// Project is the companion's full path, e.g. "my-group/infra/cluster".
	// It must be in the cluster's allow-list, not in its never-list and
	// must not be the home project.
	// +kubebuilder:validation:MinLength=1
	Project string `json:"project"`

	// Paths is the gitignore-style allow-list of the paths a companion
	// change may touch: "*" and "?" within a segment, "**" for any number
	// of segments, a trailing "/" for a directory, a leading or inner "/"
	// anchors to the root. No "!" negation. A pattern must not match
	// .gitlab-ci.yml, anything under .gitlab/ or the whole tree.
	// +kubebuilder:validation:MinItems=1
	Paths []string `json:"paths"`

	// AutoMerge is the ceiling for autopilot: only with it may a milestone
	// line "/agent repo <project> merge" let autopilot merge the companion
	// MR. Otherwise the owners are asked to merge.
	// +kubebuilder:default=false
	// +optional
	AutoMerge bool `json:"autoMerge,omitempty"`

	// TokenSecretRef points to the token for the companion project.
	// Default: spec.gitlab.tokenSecretRef.
	// +optional
	TokenSecretRef *corev1.SecretKeySelector `json:"tokenSecretRef,omitempty"`
}

// ConditionCrossRepoReady is the AgentProject condition that tells whether
// every spec.crossRepo target is valid: True, reason TargetsValid, or False,
// reason InvalidTargets, naming each dropped target and why. It is absent
// without spec.crossRepo.
const ConditionCrossRepoReady = "CrossRepoReady"

// crossRepoProbes are the paths no companion pattern may match, with the
// reason a match gives: the CI configuration, and the whole tree (a
// top-level file or a file in a top-level directory).
var crossRepoProbes = []struct{ path, reason string }{
	{".gitlab-ci.yml", "matches .gitlab-ci.yml"},
	{".gitlab/x", "matches .gitlab/"},
	{"zz-probe", "matches the whole tree"},
	{"zz-probe/x", "matches the whole tree"},
}

// NormalizeProject is the form projects are compared in: GitLab paths are
// case-insensitive, without leading or trailing "/".
func NormalizeProject(p string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(p), "/"))
}

// ValidateCrossRepo returns the spec's valid companion targets, in order,
// and one problem per reason a target is dropped, each naming the target's
// project. allowed is the cluster's allow-list: empty, every target is
// invalid (the feature is off). never is the cluster's never-list: the
// projects whose content must stay out of agent pods, invalid even when
// allowed. Entries of both lists are full paths or project globs
// (internal/projectglob); an invalid glob is compared as an exact path.
func ValidateCrossRepo(spec AgentProjectSpec, allowed, never []string) (valid []CrossRepoTarget, problems []string) {
	if spec.CrossRepo == nil {
		return nil, nil
	}
	off := !slices.ContainsFunc(allowed, func(p string) bool { return NormalizeProject(p) != "" })
	home := NormalizeProject(spec.GitLab.Project)
	seen := map[string]bool{}
	for _, t := range spec.CrossRepo.Targets {
		project := NormalizeProject(t.Project)
		var reasons []string
		switch {
		case project == "":
			reasons = append(reasons, "the project is empty")
		case off:
			reasons = append(reasons, "cross-repo changes are off in this cluster (--cross-repo-allowed-projects is empty)")
		case !projectglob.MatchAny(allowed, project):
			reasons = append(reasons, "not in the cluster's allow-list (--cross-repo-allowed-projects)")
		}
		if project != "" && project == home {
			reasons = append(reasons, "is the home project")
		}
		if project != "" && projectglob.MatchAny(never, project) {
			reasons = append(reasons, "is never a valid target (--cross-repo-never-projects)")
		}
		if project != "" && seen[project] {
			reasons = append(reasons, "duplicates an earlier target")
		}
		seen[project] = true
		reasons = append(reasons, crossRepoPathProblems(t.Paths)...)
		if len(reasons) == 0 {
			valid = append(valid, t)
			continue
		}
		for _, r := range reasons {
			problems = append(problems, fmt.Sprintf("%s: %s", t.Project, r))
		}
	}
	return valid, problems
}

// crossRepoPathProblems checks a target's paths: non-empty, each pattern
// compiles and matches none of the probes.
func crossRepoPathProblems(paths []string) []string {
	if len(paths) == 0 {
		return []string{"paths is empty"}
	}
	var out []string
	for i, p := range paths {
		m, err := pathspec.Compile([]string{p})
		if err != nil {
			out = append(out, fmt.Sprintf("paths[%d]: %v", i, err))
			continue
		}
		reported := map[string]bool{}
		for _, probe := range crossRepoProbes {
			if m.Match(probe.path) && !reported[probe.reason] {
				reported[probe.reason] = true
				out = append(out, fmt.Sprintf("paths[%d] %q %s", i, p, probe.reason))
			}
		}
	}
	return out
}

// PathLimit narrows what a companion change may touch in the projects its
// Project glob matches, in every home project: the cluster's
// crossRepo.pathLimits (--cross-repo-path-limits, a JSON list). It is a plain
// Go type, not part of a CRD.
type PathLimit struct {
	// Project is a full path or a project glob (internal/projectglob).
	Project string `json:"project"`
	// Paths are gitignore-style patterns, as CrossRepoTarget.Paths: none
	// may match .gitlab-ci.yml, anything under .gitlab/ or the whole tree.
	Paths []string `json:"paths"`
}

// ParsePathLimits parses --cross-repo-path-limits: a JSON list of
// PathLimit, empty (or blank) for none. Unknown fields, a missing or invalid
// project glob, empty paths and a pattern crossRepoPathProblems refuses are
// errors naming the entry.
func ParsePathLimits(s string) ([]PathLimit, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.DisallowUnknownFields()
	var limits []PathLimit
	if err := dec.Decode(&limits); err != nil {
		return nil, fmt.Errorf("not a JSON list of {project, paths}: %w", err)
	}
	if dec.More() {
		return nil, errors.New("not a JSON list of {project, paths}: trailing data after the list")
	}
	for i, l := range limits {
		if NormalizeProject(l.Project) == "" {
			return nil, fmt.Errorf("entry %d: the project is empty", i)
		}
		if err := projectglob.Validate(l.Project); err != nil {
			return nil, fmt.Errorf("entry %d (%s): %w", i, l.Project, err)
		}
		if problems := crossRepoPathProblems(l.Paths); len(problems) > 0 {
			return nil, fmt.Errorf("entry %d (%s): %s", i, l.Project, strings.Join(problems, "; "))
		}
	}
	return limits, nil
}

// ResolveCompanion decides whether project may be a companion of the home
// project under the cluster's lists: allowed (--cross-repo-allowed-projects,
// empty turns cross-repo changes off) and never
// (--cross-repo-never-projects, which wins over allowed), both full paths or
// project globs. Granted, it returns the companion's Project (normalized)
// and Paths, the union in order of the Paths of every limit whose Project
// matches, nil when none does: the whole tree minus the runner's fixed
// guard. Refused, it returns a zero spec and the reason. It does not ask
// GitLab whether the project exists.
func ResolveCompanion(home, project string, allowed, never []string, limits []PathLimit) (CompanionSpec, string) {
	p := NormalizeProject(project)
	switch {
	case p == "":
		return CompanionSpec{}, "the project is empty"
	case !slices.ContainsFunc(allowed, func(a string) bool { return NormalizeProject(a) != "" }):
		return CompanionSpec{}, "cross-repo changes are off in this cluster (--cross-repo-allowed-projects is empty)"
	case p == NormalizeProject(home):
		return CompanionSpec{}, "is the home project"
	case projectglob.MatchAny(never, p):
		return CompanionSpec{}, "is never a valid target (--cross-repo-never-projects)"
	case !projectglob.MatchAny(allowed, p):
		return CompanionSpec{}, "not in the cluster's allow-list (--cross-repo-allowed-projects)"
	}
	var paths []string
	for _, l := range limits {
		if !projectglob.MatchAny([]string{l.Project}, p) {
			continue
		}
		for _, path := range l.Paths {
			if !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}
	return CompanionSpec{Project: p, Paths: paths}, ""
}

// RepoLabelPrefix is the scoped label that gives an issue its companion
// repository: "agent-repo::<project>", e.g.
// "agent-repo::my-group/infra/cluster". Being scoped, an issue has at most
// one.
const RepoLabelPrefix = "agent-repo::"

// CompanionMRLabel marks the merge request the runner opens in a companion
// project.
const CompanionMRLabel = "agent::companion"

// FindCrossRepoTarget returns the target of project among targets,
// compared as NormalizeProject does.
func FindCrossRepoTarget(targets []CrossRepoTarget, project string) (CrossRepoTarget, bool) {
	p := NormalizeProject(project)
	for _, t := range targets {
		if p != "" && NormalizeProject(t.Project) == p {
			return t, true
		}
	}
	return CrossRepoTarget{}, false
}

// ReviewHeads is what spec.source.reviewFor names for a re-review: the
// pushed home head, and with a companion that has a pushed head
// "<home>+<companion>". A new companion head with the home head unchanged
// is a new review key, so it is reviewed again (also by "/agent review").
func ReviewHeads(home, companion string) string {
	if companion == "" {
		return home
	}
	return home + "+" + companion
}

// ReviewKey is ReviewHeads of the pushed heads in the status: the review
// key a re-review of the task's current change asks for.
func (s RunStatus) ReviewKey() string {
	var companion string
	if c := s.Companion; c != nil {
		companion = c.PushedSHA
	}
	return ReviewHeads(s.PushedSHA, companion)
}

// FullyReviewed reports whether the last review saw the pushed head and left
// nothing to look at again: another review cannot change the outcome.
func (s RunStatus) FullyReviewed() bool {
	return s.PushedSHA != "" && s.ReviewedSHA == s.PushedSHA && s.LastResult == RunResultSucceeded &&
		s.ReviewErrors == 0 && s.BlockingFindings == 0 && !s.CompanionUnreviewed()
}

// CompanionUnreviewed reports whether the companion's pushed head is not
// the one the last review saw. Without a pushed companion head it is false.
func (s RunStatus) CompanionUnreviewed() bool {
	c := s.Companion
	return c != nil && c.PushedSHA != "" && c.ReviewedSHA != c.PushedSHA
}

// LandingState is where a companion merge request stands after its home
// merge (status.companions[].state).
// +kubebuilder:validation:Enum=waitingRelease;rebasing;waitingCI;ready;merging;merged;closed;blocked
type LandingState string

const (
	// LandingWaitingRelease: the home change is merged, but not live yet
	// (no release that contains it runs, or no tag contains it).
	LandingWaitingRelease LandingState = "waitingRelease"
	// LandingRebasing: GitLab rebases the companion merge request.
	LandingRebasing LandingState = "rebasing"
	// LandingWaitingCI: the home change is live; the companion waits for a
	// green pipeline on its head, or for GitLab to check it.
	LandingWaitingCI LandingState = "waitingCI"
	// LandingReady: the companion can land: live, rebased if it had to be,
	// green on its head and mergeable. Without autopilot's switches it stays
	// here until the owners merge or close it.
	LandingReady LandingState = "ready"
	// LandingMerging: autopilot merges it, then follows its default
	// branch's pipeline of the merge commit.
	LandingMerging LandingState = "merging"
	// LandingMerged: it was merged.
	LandingMerged LandingState = "merged"
	// LandingClosed: it was closed without a merge (or is gone).
	LandingClosed LandingState = "closed"
	// LandingBlocked: a human must act (a conflict a rebase did not resolve,
	// a red pipeline, someone's push, an approval, a merge GitLab refused
	// twice, a red default branch after autopilot's merge); reason says why.
	LandingBlocked LandingState = "blocked"
)

// Ended reports whether the companion's landing is over (merged or closed).
func (s LandingState) Ended() bool { return s == LandingMerged || s == LandingClosed }

// CompanionRetention is how long an ended companion stays in
// status.companions.
const CompanionRetention = 7 * 24 * time.Hour

// CompanionStatus is a companion merge request after its home merge
// (docs/specs/cross-repo-changes.spec.md, decision 8): the operator checks
// it once per poll until it is ready to land.
type CompanionStatus struct {
	// HomeIssueIID is the home issue the companion belongs to.
	HomeIssueIID int64 `json:"homeIssueIID"`
	// MilestoneIID and MilestoneTitle are the home issue's milestone;
	// MilestoneID is its global ID, by which its description is read again
	// before autopilot merges the companion.
	// +optional
	MilestoneIID int64 `json:"milestoneIID,omitempty"`
	// +optional
	MilestoneID int64 `json:"milestoneID,omitempty"`
	// +optional
	MilestoneTitle string `json:"milestoneTitle,omitempty"`
	// HomeMRIID is the home merge request that was merged.
	HomeMRIID int64 `json:"homeMRIID"`
	// HomeMergeSHA is the commit the home merge left on the default branch
	// (the merge commit, else the squash commit, else the head).
	// +optional
	HomeMergeSHA string `json:"homeMergeSHA,omitempty"`
	// DocsOnly: the home merge touches only docs/** and *.md, so it is live
	// at merge.
	// +optional
	DocsOnly bool `json:"docsOnly,omitempty"`

	// Project is the companion's full path; MRIID its merge request, MRURL
	// the merge request's web URL.
	Project string `json:"project"`
	MRIID   int64  `json:"mrIID"`
	// +optional
	MRURL string `json:"mrURL,omitempty"`
	// HeadSHA is the companion head the landing checks: the agent's pushed
	// head at the home merge, then a rebased head whose change hashes as
	// Diff. A head with another change blocks the landing.
	// +optional
	HeadSHA string `json:"headSHA,omitempty"`
	// HeadSince is when HeadSHA was taken: a head without a pipeline after
	// spec.ci.noPipelineTimeout counts as one without CI.
	// +optional
	HeadSince *metav1.Time `json:"headSince,omitempty"`
	// Diff is the hash of the companion's change at HeadSHA when the home
	// merge was recorded; empty when it could not be hashed.
	// +optional
	Diff string `json:"diff,omitempty"`

	// State is where the landing stands; Reason says why it waits or is
	// blocked.
	State LandingState `json:"state"`
	// +optional
	Reason string `json:"reason,omitempty"`
	// Release is the release (tag) that made the home change live; empty
	// for a docs-only change or a project that does not tag.
	// +optional
	Release string `json:"release,omitempty"`
	// AutoMerge is the home task's spec.companion.autoMerge at the home
	// merge: autopilot may merge the companion, if the milestone line's
	// "merge", the autopilot marker and the target's autoMerge still allow
	// it when it is ready. It is cleared once the owners are asked instead.
	// +optional
	AutoMerge bool `json:"autoMerge,omitempty"`
	// Owners are the home task's owners, mentioned when the companion needs
	// a human outside autopilot.
	// +optional
	Owners []string `json:"owners,omitempty"`

	// RebasedSHA is the companion head the operator asked GitLab to rebase,
	// once per entry (an owner's resume allows one more); RebasedAt when.
	// +optional
	RebasedSHA string `json:"rebasedSHA,omitempty"`
	// +optional
	RebasedAt *metav1.Time `json:"rebasedAt,omitempty"`
	// BlockedNotice is the block reason the companion merge request was
	// told about (outside autopilot), so each block is commented once.
	// +optional
	BlockedNotice string `json:"blockedNotice,omitempty"`

	// ReadyAt is when the companion became ready; NotifiedAt when the owners
	// were told, RemindedAt when they were reminded.
	// +optional
	ReadyAt *metav1.Time `json:"readyAt,omitempty"`
	// +optional
	NotifiedAt *metav1.Time `json:"notifiedAt,omitempty"`
	// +optional
	RemindedAt *metav1.Time `json:"remindedAt,omitempty"`
	// EndedAt is when it was seen merged or closed; the entry is removed
	// CompanionRetention later.
	// +optional
	EndedAt *metav1.Time `json:"endedAt,omitempty"`
	// MergeSHA is the commit the companion's merge left.
	// +optional
	MergeSHA string `json:"mergeSHA,omitempty"`
	// MergedLines are the lines the companion merge request merged, by
	// category, counted once when the entry became merged; they count to
	// the home issue. Unset: not measured (the count failed, or the entry
	// ended before the operator counted lines).
	// +optional
	MergedLines *MergedLines `json:"mergedLines,omitempty"`

	// PipelineStartedAt is when autopilot started a merge request pipeline
	// for the head it is about to merge, because the head had none.
	// +optional
	PipelineStartedAt *metav1.Time `json:"pipelineStartedAt,omitempty"`
	// MergeStartedAt is when GitLab accepted autopilot's merge: from then on
	// the default branch's pipeline of MergeSHA decides between merged and
	// blocked.
	// +optional
	MergeStartedAt *metav1.Time `json:"mergeStartedAt,omitempty"`
	// MergeRefusals counts the merges of autopilot GitLab refused: the first
	// sends the entry back to the ready checks, the second blocks it until a
	// resume (which resets it).
	// +optional
	MergeRefusals int32 `json:"mergeRefusals,omitempty"`
}

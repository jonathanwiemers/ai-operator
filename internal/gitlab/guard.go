package gitlab

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/go-logr/logr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// The merge/push guard (docs/specs/cross-repo-changes.spec.md, decision 11).
// The bot's token can reach every project of its group, so the operator and
// the runner refuse, by themselves, merge request, pipeline and release
// writes and merges outside the home project and the companion projects the
// cluster allows (aiv1.ResolveCompanion), and the deletion of anything but
// an agent/ branch. A runner's policy is narrowed to its task's companion,
// where it merges only with the task's autoMerge. Reads, issue and note
// writes stay unguarded: links and comments in other projects are wanted.

// AgentBranchPrefix is the prefix of every branch the operator and the
// runner may push or delete.
const AgentBranchPrefix = "agent/"

// Policy is what the guard allows: the home project and, by normalized path
// (aiv1.NormalizeProject), the companion projects. Its fields are
// unexported on purpose: NewPolicy and ForCompanions are the only ways to
// build one with targets.
type Policy struct {
	home string
	// allowed and never are the cluster's lists: an unnarrowed policy
	// grants every project aiv1.ResolveCompanion grants under them.
	allowed, never []string
	// narrowed: built by ForCompanions, targets are the only targets.
	narrowed bool
	targets  map[string]TargetPolicy
}

// TargetPolicy is what the guard allows in a companion project.
type TargetPolicy struct {
	// AutoMerge: the guard lets its merge requests be merged.
	AutoMerge bool
}

// NewPolicy builds the policy of a home project under the cluster's
// allow-list and never-list: merge request writes, pipelines, merges and
// agent-branch deletes at home and in every project aiv1.ResolveCompanion
// grants, so a project the cluster does not allow, or one on the
// never-list, is refused. Merging there is the operator's own decision
// (mergeSwitches); ForCompanions narrows the policy for a task's runs.
func NewPolicy(home string, allowed, never []string) Policy {
	return Policy{home: aiv1.NormalizeProject(home), allowed: slices.Clone(allowed), never: slices.Clone(never)}
}

// ForCompanions narrows p to a task's companions: every one p grants is a
// target, and the only ones; merges in one are allowed only when its entry's
// autoMerge is set (and p allows them). Without companions, or none p
// grants, no target is left. A project listed twice is merged only when
// every entry for it allows it.
func (p Policy) ForCompanions(cs []aiv1.CompanionSpec) Policy {
	out := Policy{home: p.home, narrowed: true, targets: map[string]TargetPolicy{}}
	for _, c := range cs {
		t, ok := p.Target(c.Project)
		if !ok {
			continue
		}
		n := aiv1.NormalizeProject(c.Project)
		merge := t.AutoMerge && c.AutoMerge
		if prev, seen := out.targets[n]; seen {
			merge = merge && prev.AutoMerge
		}
		out.targets[n] = TargetPolicy{AutoMerge: merge}
	}
	return out
}

// Home is the normalized home project.
func (p Policy) Home() string { return p.home }

// Target returns the policy of a companion project, and whether p allows
// writes there at all.
func (p Policy) Target(project string) (TargetPolicy, bool) {
	n := aiv1.NormalizeProject(project)
	if p.narrowed {
		t, ok := p.targets[n]
		return t, ok
	}
	if _, reason := aiv1.ResolveCompanion(p.home, n, p.allowed, p.never, nil); reason != "" {
		return TargetPolicy{}, false
	}
	return TargetPolicy{AutoMerge: true}, true
}

// Targets returns the normalized target projects of a narrowed policy,
// sorted, for logs; nil for an unnarrowed one, which grants by the
// cluster's lists.
func (p Policy) Targets() []string {
	if !p.narrowed {
		return nil
	}
	out := make([]string, 0, len(p.targets))
	for t := range p.targets {
		out = append(out, t)
	}
	slices.Sort(out)
	return out
}

// known reports whether project is the home project or a target.
func (p Policy) known(project string) bool {
	n := aiv1.NormalizeProject(project)
	if n == "" {
		return false
	}
	_, ok := p.Target(n)
	return n == p.home || ok
}

// unknown is the reason a project that is neither home nor a target is
// refused.
func (p Policy) unknown() string {
	if p.narrowed {
		return "neither the home project nor the task's companion"
	}
	return "neither the home project nor a companion project the cluster allows"
}

// GuardError is a call or push the guard refused. It is not transient
// (IsTransient): trying again gets the same answer.
type GuardError struct {
	// Project is the project the call or push was for.
	Project string
	// Op names the refused operation, e.g. "merge !12" or "push agent/x".
	Op string
	// Reason says why it was refused.
	Reason string
}

func (e *GuardError) Error() string {
	return fmt.Sprintf("refused by the merge/push guard: %s in %s: %s", e.Op, e.Project, e.Reason)
}

// Refuse logs a refusal at info level and returns it as a *GuardError.
func Refuse(log logr.Logger, project, op, reason string) error {
	log.Info("guard refused", "project", project, "op", op, "reason", reason)
	return &GuardError{Project: project, Op: op, Reason: reason}
}

// Guard returns api with the writes the policy does not allow refused (a
// *GuardError, logged); everything else passes through unchanged.
func Guard(api API, p Policy, log logr.Logger) API {
	g := &guarded{API: api, p: p, log: log}
	if s, ok := api.(interface{ Stats() Stats }); ok {
		return &guardedStats{guarded: g, stats: s}
	}
	return g
}

type guarded struct {
	API
	p   Policy
	log logr.Logger
}

// guardedStats keeps the inner client's request counts visible.
type guardedStats struct {
	*guarded
	stats interface{ Stats() Stats }
}

func (g *guardedStats) Stats() Stats { return g.stats.Stats() }

// mrWrite refuses a merge request, pipeline or release write outside the home
// project and its targets.
func (g *guarded) mrWrite(project, op string) error {
	if g.p.known(project) {
		return nil
	}
	return Refuse(g.log, project, op, g.p.unknown())
}

func (g *guarded) MergeMergeRequest(ctx context.Context, project string, iid int64, opts MergeOptions) (*MergeRequest, error) {
	op := fmt.Sprintf("merge !%d", iid)
	n := aiv1.NormalizeProject(project)
	switch t, ok := g.p.Target(n); {
	case n != "" && n == g.p.home:
	case ok && t.AutoMerge:
	case ok:
		return nil, Refuse(g.log, project, op, "the task's companion without autoMerge")
	default:
		return nil, Refuse(g.log, project, op, g.p.unknown())
	}
	return g.API.MergeMergeRequest(ctx, project, iid, opts)
}

func (g *guarded) CreateMergeRequest(ctx context.Context, project string, opts CreateMergeRequestOptions) (*MergeRequest, error) {
	if err := g.mrWrite(project, "create merge request from "+opts.SourceBranch); err != nil {
		return nil, err
	}
	return g.API.CreateMergeRequest(ctx, project, opts)
}

func (g *guarded) UpdateMergeRequest(ctx context.Context, project string, iid int64, opts UpdateMergeRequestOptions) (*MergeRequest, error) {
	if err := g.mrWrite(project, fmt.Sprintf("update !%d", iid)); err != nil {
		return nil, err
	}
	return g.API.UpdateMergeRequest(ctx, project, iid, opts)
}

func (g *guarded) RebaseMergeRequest(ctx context.Context, project string, iid int64) error {
	if err := g.mrWrite(project, fmt.Sprintf("rebase !%d", iid)); err != nil {
		return err
	}
	return g.API.RebaseMergeRequest(ctx, project, iid)
}

func (g *guarded) CreatePipeline(ctx context.Context, project, ref string, vars ...PipelineVariable) (*Pipeline, error) {
	if err := g.mrWrite(project, "create pipeline for "+ref); err != nil {
		return nil, err
	}
	return g.API.CreatePipeline(ctx, project, ref, vars...)
}

func (g *guarded) RetryPipeline(ctx context.Context, project string, id int64) (*Pipeline, error) {
	if err := g.mrWrite(project, fmt.Sprintf("retry pipeline %d", id)); err != nil {
		return nil, err
	}
	return g.API.RetryPipeline(ctx, project, id)
}

// CreateRelease creates a tag, a write like a pipeline: refused outside the
// home project and its targets.
func (g *guarded) CreateRelease(ctx context.Context, project, tag, ref, description string) error {
	if err := g.mrWrite(project, "create release "+tag); err != nil {
		return err
	}
	return g.API.CreateRelease(ctx, project, tag, ref, description)
}

func (g *guarded) CreateMergeRequestPipeline(ctx context.Context, project string, iid int64) error {
	if err := g.mrWrite(project, fmt.Sprintf("create pipeline for !%d", iid)); err != nil {
		return err
	}
	return g.API.CreateMergeRequestPipeline(ctx, project, iid)
}

// DeleteBranch deletes only agent/ branches of the home project and its
// targets, and never the project's default branch (read from GitLab; when
// that read fails, nothing is deleted).
func (g *guarded) DeleteBranch(ctx context.Context, project, branch string) error {
	op := "delete branch " + branch
	if err := g.mrWrite(project, op); err != nil {
		return err
	}
	if !IsAgentBranch(branch) {
		return Refuse(g.log, project, op, "not an "+AgentBranchPrefix+" branch")
	}
	proj, err := g.API.GetProject(ctx, project)
	if err != nil {
		return fmt.Errorf("reading the default branch before deleting %s: %w", branch, err)
	}
	if proj.DefaultBranch == "" || proj.DefaultBranch == branch {
		return Refuse(g.log, project, op, "the project's default branch")
	}
	return g.API.DeleteBranch(ctx, project, branch)
}

// IsAgentBranch reports whether branch is a well-formed agent/ branch: the
// prefix, a non-empty rest and nothing that would make it a pattern, a
// refspec or a path out of refs/heads/.
func IsAgentBranch(branch string) bool {
	rest, ok := strings.CutPrefix(branch, AgentBranchPrefix)
	if !ok || rest == "" || strings.HasSuffix(rest, "/") || strings.HasSuffix(rest, ".lock") {
		return false
	}
	if strings.ContainsAny(branch, " :*?[\\^~\t\n") || strings.Contains(branch, "..") ||
		strings.Contains(branch, "//") || strings.Contains(branch, "@{") {
		return false
	}
	for _, seg := range strings.Split(rest, "/") {
		if seg == "" || strings.HasPrefix(seg, ".") {
			return false
		}
	}
	return true
}

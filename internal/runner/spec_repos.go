package runner

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/go-logr/logr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/pathspec"
	"github.com/jonathanwiemers/ai-operator/internal/rules"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// The planner's side of companion repositories (docs/specs/
// any-allowed-project.spec.md, decisions 3 and 8): it sees the projects the
// cluster allows, the milestone's pinned ones with their tree, and sets
// "repo" on the plan items that change one; applyPlan gives those issues the
// label agent-repo::<project>.

// maxTreeEntries caps the entries the planner is shown of all companion
// trees together.
const maxTreeEntries = 200

// planTarget is a companion repository the planner may set on plan items.
type planTarget struct {
	// Project is the companion's full path, normalized.
	Project string
	// Paths is the cluster's path limit for it, nil for the whole tree
	// (minus the runner's fixed guard).
	Paths []string
	// Pinned: a milestone repo line names it, so the planner gets its tree.
	Pinned bool
}

// planTargets returns the projects the planner is offered: first the
// milestone's repo lines that count (no problem), then the project's
// status.companionProjects, each once and only when the cluster's gate
// grants it. None when the cluster allows no cross-repo changes.
func planTargets(task *aiv1.AgentTask, project *aiv1.AgentProject, gate CrossRepo) []planTarget {
	if !gate.on() {
		return nil
	}
	var lines []string
	for _, rp := range task.Spec.Repos {
		if rp.Problem == "" && rp.Project != "" {
			lines = append(lines, rp.Project)
		}
	}
	home := project.Spec.GitLab.Project
	out := gate.listed(home, lines)
	for i := range out {
		out[i].Pinned = true
	}
	for _, t := range gate.listed(home, project.Status.CompanionProjects) {
		if !slices.ContainsFunc(out, func(o planTarget) bool { return o.Project == t.Project }) {
			out = append(out, t)
		}
	}
	return out
}

// targetTree is what the planner is shown of a pinned target's default
// branch.
type targetTree struct {
	planTarget
	Branch string
	// Files are the files under the path limit, or without one the entries
	// of the top two levels (directories end in "/"), sorted, at most what
	// is left of maxTreeEntries; More counts the ones left out.
	Files []string
	More  int
	// Cut: the listing stopped at the cap, so More is not the full count.
	Cut bool
	// Problem says why there is no tree.
	Problem string
}

// readTargetTrees lists the tree of each pinned target, maxTreeEntries in
// total: the files under its path limit, or the top two levels without
// one. The tree is best effort: a target whose tree cannot be read is shown
// with its paths and the problem. Targets that are not pinned get none.
//
// gl carries the home project's token, which reads the tree: the bot is a
// Maintainer of the group both projects are in, and it only reads.
func readTargetTrees(ctx context.Context, log logr.Logger, gl gitlab.API, targets []planTarget) []targetTree {
	var out []targetTree
	left := maxTreeEntries
	for _, t := range targets {
		if !t.Pinned {
			continue
		}
		tt := targetTree{planTarget: t}
		var files []string
		var branch string
		var err error
		if len(t.Paths) == 0 {
			files, branch, tt.Cut, err = topLevels(ctx, gl, t, left)
		} else {
			files, branch, err = allowedFiles(ctx, gl, t)
		}
		tt.Branch = branch
		if err != nil {
			log.Info("could not read a companion's tree", "project", t.Project, "error", err.Error())
			tt.Problem = textutil.Truncate(err.Error(), 300)
		}
		n := min(len(files), left)
		tt.Files, tt.More = files[:n], len(files)-n
		left -= n
		out = append(out, tt)
	}
	return out
}

// allowedFiles lists the files of the target's default branch that its
// paths allow, sorted, and names the branch.
func allowedFiles(ctx context.Context, gl gitlab.API, t planTarget) ([]string, string, error) {
	m, err := pathspec.Compile(t.Paths)
	if err != nil {
		return nil, "", err
	}
	proj, err := gl.GetProject(ctx, t.Project)
	if err != nil {
		return nil, "", fmt.Errorf("reading the project: %w", err)
	}
	seen := map[string]bool{}
	var files []string
	for _, dir := range treeDirs(t.Paths) {
		entries, err := gl.ListRepositoryTree(ctx, t.Project, dir, proj.DefaultBranch, true)
		if gitlab.IsNotFound(err) {
			continue // nothing there yet
		}
		if err != nil {
			return files, proj.DefaultBranch, fmt.Errorf("listing %q: %w", "/"+dir, err)
		}
		for _, e := range entries {
			if e.Type == "blob" && !seen[e.Path] && m.Match(e.Path) {
				seen[e.Path] = true
				files = append(files, e.Path)
			}
		}
	}
	slices.Sort(files)
	return files, proj.DefaultBranch, nil
}

// topLevels lists the top two levels of the target's default branch, sorted,
// directories with a trailing "/", and names the branch: the root's entries
// and those of each top-level directory, without recursion. Once budget
// entries are listed it lists no further directory, and cut says so.
func topLevels(ctx context.Context, gl gitlab.API, t planTarget, budget int) (out []string, branch string, cut bool, err error) {
	proj, err := gl.GetProject(ctx, t.Project)
	if err != nil {
		return nil, "", false, fmt.Errorf("reading the project: %w", err)
	}
	var dirs []string
	add := func(entries []gitlab.TreeEntry) {
		for _, e := range entries {
			if e.Type == "tree" {
				out = append(out, e.Path+"/")
			} else {
				out = append(out, e.Path)
			}
		}
	}
	root, err := gl.ListRepositoryTree(ctx, t.Project, "", proj.DefaultBranch, false)
	if err != nil && !gitlab.IsNotFound(err) {
		return nil, proj.DefaultBranch, false, fmt.Errorf("listing %q: %w", "/", err)
	}
	add(root)
	for _, e := range root {
		if e.Type == "tree" {
			dirs = append(dirs, e.Path)
		}
	}
	for _, dir := range dirs {
		if len(out) >= budget {
			cut = true
			break
		}
		entries, err := gl.ListRepositoryTree(ctx, t.Project, dir, proj.DefaultBranch, false)
		if gitlab.IsNotFound(err) {
			continue
		}
		if err != nil {
			slices.Sort(out)
			return out, proj.DefaultBranch, false, fmt.Errorf("listing %q: %w", "/"+dir, err)
		}
		add(entries)
	}
	slices.Sort(out)
	return out, proj.DefaultBranch, cut, nil
}

// treeDirs returns the directories to list for the patterns: each
// pattern's literal prefix, without those inside another one. "" is the
// root.
func treeDirs(patterns []string) []string {
	var dirs []string
	for _, p := range patterns {
		dirs = append(dirs, literalDir(p))
	}
	slices.Sort(dirs)
	var out []string
	for _, d := range slices.Compact(dirs) {
		if !slices.ContainsFunc(out, func(o string) bool { return o == "" || strings.HasPrefix(d, o+"/") }) {
			out = append(out, d)
		}
	}
	return out
}

// literalDir is the directory a pattern's matches are all under: its
// segments up to the first one with a wildcard. The last segment of a
// pattern without one may be a file, so its parent is listed. An
// unanchored pattern matches at any depth: the root.
func literalDir(p string) string {
	body := strings.TrimSuffix(strings.TrimPrefix(p, "/"), "/")
	if !strings.HasPrefix(p, "/") && !strings.Contains(body, "/") {
		return ""
	}
	segs := strings.Split(body, "/")
	n := 0
	for n < len(segs) && !strings.ContainsAny(segs[n], "*?") {
		n++
	}
	if n == len(segs) && !strings.HasSuffix(p, "/") {
		n--
	}
	return strings.Join(segs[:n], "/")
}

// companionSection is the "Companion repositories" section of the spec
// prompt.
// prompt: the pinned targets with their trees, then the other allowed
// projects as a list.
func companionSection(trees []targetTree, others []planTarget) string {
	var b strings.Builder
	b.WriteString("## Companion repositories\n\n")
	b.WriteString("Besides this project, an issue of this milestone may change any number of companion repositories, in the same run. " +
		"Put one entry in `repos` on an item for each companion's project, only when that issue really needs to change it; leave `repos` empty otherwise. " +
		"An entry may be any project named below, or another project you are sure the cluster allows; " +
		"a project the cluster refuses leaves the issue held for an owner. The companion change lands after the home change is released.\n")
	for _, t := range trees {
		fmt.Fprintf(&b, "\n### %s\n\nAllowed paths: %s\n", t.Project, companionPathsText(t.Paths))
		what := "Files under the allowed paths"
		if len(t.Paths) == 0 {
			what = "The top two levels (directories end in `/`)"
		}
		switch {
		case t.Problem != "" && len(t.Files) == 0:
			fmt.Fprintf(&b, "\nIts files could not be listed (%s).\n", inertText(t.Problem))
			continue
		case len(t.Files) == 0 && t.More == 0:
			fmt.Fprintf(&b, "\nNo files on `%s` yet.\n", t.Branch)
			continue
		}
		fmt.Fprintf(&b, "\n%s on `%s`:\n\n```\n", what, t.Branch)
		for _, f := range t.Files {
			b.WriteString(inertText(f) + "\n") // a name cannot close the fence
		}
		switch {
		case t.Cut:
			b.WriteString("… more, not listed\n")
		case t.More > 0:
			fmt.Fprintf(&b, "… %d more\n", t.More)
		}
		b.WriteString("```\n")
		if t.Problem != "" {
			fmt.Fprintf(&b, "\nThe list is incomplete (%s).\n", inertText(t.Problem))
		}
	}
	if len(others) > 0 {
		b.WriteString("\n### Other allowed projects\n\nNo files are shown of these.\n\n")
		b.WriteString(companionList(others))
	}
	return b.String()
}

// companionList renders targets as a markdown list: the project, and its
// path limit when it has one.
func companionList(targets []planTarget) string {
	var b strings.Builder
	for _, t := range targets {
		fmt.Fprintf(&b, "- `%s`", t.Project)
		if len(t.Paths) > 0 {
			fmt.Fprintf(&b, " (allowed paths: %s)", companionPathsText(t.Paths))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func inlineCodeList(items []string) string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = "`" + strings.ReplaceAll(it, "`", "") + "`"
	}
	return strings.Join(out, ", ")
}

// inertText makes text safe for one line of markdown.
func inertText(s string) string {
	return oneLine(strings.ReplaceAll(s, "`", ""))
}

// planRepoMarker records in a planned issue's description the companions
// the plan gave it, comma-separated, so a re-plan tells its own labels from
// an owner's. An old marker holds one project.
var planRepoMarker = regexp.MustCompile(`<!-- ai-operator:plan-repo=(\S+) -->`)

// planRepoProjects returns the normalized projects of description's
// plan-repo marker, nil without one.
func planRepoProjects(description string) []string {
	m := planRepoMarker.FindStringSubmatch(description)
	if m == nil {
		return nil
	}
	var out []string
	for p := range strings.SplitSeq(m[1], ",") {
		if p = aiv1.NormalizeProject(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// companionGap is a companion the plan gave an issue that the cluster
// refuses (aiv1.PlannedIssue.MissingCompanions).
type companionGap struct {
	// Project is the project, normalized, or as the plan wrote it when it is
	// no project path.
	Project string
}

// planRepos decides the companions of a plan's items: the home project and
// the cluster's gate, and what GitLab said of each project asked so far.
type planRepos struct {
	home string
	gate CrossRepo
	// refused holds each project looked up, by normalized path: "" when
	// GitLab found it, else why not.
	refused map[string]string
}

// resolveRepos resolves each of the item's repos, and the deprecated repo
// when it is set, on its own, and keeps the granted ones in item.Repos,
// normalized and without duplicates; item.Repo is cleared. Each refused
// project gives a line for the plan comment, naming it and the reason, and a
// gap. A transient GitLab error that outlasts the retries is the error.
func (r *planRepos) resolveRepos(ctx context.Context, gl gitlab.API, item *PlannedItem) (notes []string, gaps []companionGap, err error) {
	raw := slices.Clone(item.Repos)
	if item.Repo != "" {
		raw = append(raw, item.Repo)
	}
	item.Repo, item.Repos = "", nil
	seen := map[string]bool{}
	for _, repo := range raw {
		granted, note, gap, err := r.resolveRepo(ctx, gl, repo)
		if err != nil {
			return notes, gaps, err
		}
		key := granted
		if gap != nil {
			key = gap.Project
		}
		if key = strings.ToLower(key); key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if gap != nil {
			notes, gaps = append(notes, note), append(gaps, *gap)
		} else {
			item.Repos = append(item.Repos, granted)
		}
	}
	return notes, gaps, nil
}

// resolveRepo grants repo when the gate allows it and GitLab finds it, and
// returns its normalized path. Otherwise the returned line for the plan
// comment names the project and the reason, and the gap the project.
func (r *planRepos) resolveRepo(ctx context.Context, gl gitlab.API, repo string) (string, string, *companionGap, error) {
	if r == nil {
		r = &planRepos{} // no gate: every repo is refused
	}
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return "", "", nil, nil
	}
	named, reason := textutil.Truncate(inertText(repo), 100), "is no project path"
	if p, ok := rules.ProjectPath(repo); ok {
		named = aiv1.NormalizeProject(p)
		var comp aiv1.CompanionSpec
		if comp, reason = r.gate.resolve(r.home, p); reason == "" {
			named = comp.Project
			var err error
			if reason, err = r.lookup(ctx, gl, comp.Project); err != nil {
				return "", "", nil, err
			}
		}
	}
	if reason == "" {
		return named, "", nil, nil
	}
	return "", fmt.Sprintf("⚠️ The plan gives this issue the companion `%s`, but the cluster refuses it. Reason: %s. The issue does not get this companion. "+
		"Do the change by hand (then close the issue with the done label) or drop the issue; autopilot holds it until then.",
		named, reason), &companionGap{Project: named}, nil
}

// lookup asks GitLab for project once per plan: "" when it finds it, else
// why not. Only a transient error that outlasts the retries is an error.
func (r *planRepos) lookup(ctx context.Context, gl gitlab.API, project string) (string, error) {
	if reason, ok := r.refused[project]; ok {
		return reason, nil
	}
	err := gitlab.RetryTransient(ctx, func() error {
		_, err := gl.GetProject(ctx, project)
		return err
	})
	reason := ""
	switch {
	case gitlab.IsTransient(err):
		return "", fmt.Errorf("looking up the companion %s: %w", project, err)
	case gitlab.IsNotFound(err):
		reason = "does not exist: GitLab does not find it"
	case err != nil:
		reason = "cannot be read: " + textutil.Truncate(inertText(err.Error()), 200)
	}
	if r.refused == nil {
		r.refused = map[string]string{}
	}
	r.refused[project] = reason
	return reason, nil
}

// markCompanionGaps records applyPlan's gaps on the plan entries, by key, so
// autopilot holds those issues (companionMissing).
func markCompanionGaps(plan []aiv1.PlannedIssue, gaps map[string][]companionGap) {
	for i := range plan {
		for _, g := range gaps[plan[i].Key] {
			plan[i].MissingCompanions = append(plan[i].MissingCompanions, aiv1.MissingCompanion{Project: g.Project})
		}
	}
}

// repoLabels are the labels of the plan item's companions, for a new issue.
func repoLabels(item PlannedItem) []string {
	out := make([]string, 0, len(item.Repos))
	for _, p := range item.Repos {
		out = append(out, aiv1.RepoLabel(p))
	}
	return out
}

// labelAdders tells who last added each label of an issue, loading its
// label events once, when first asked.
type labelAdders struct {
	gl        gitlab.API
	glProject string
	iid       int64
	events    []gitlab.LabelEvent
	loaded    bool
}

// byBot reports whether botID added label last: no human added it again
// since the bot did. Without a botID (0) it is true.
func (a *labelAdders) byBot(ctx context.Context, label string, botID int64) (bool, error) {
	if botID == 0 {
		return true, nil // the marker is all there is to go by
	}
	if !a.loaded {
		if err := gitlab.RetryTransient(ctx, func() (err error) {
			a.events, err = a.gl.ListIssueLabelEvents(ctx, a.glProject, a.iid)
			return err
		}); err != nil {
			return false, fmt.Errorf("listing the label events of #%d: %w", a.iid, err)
		}
		a.loaded = true
	}
	var by int64
	for _, ev := range a.events {
		if ev.Action == "add" && strings.EqualFold(ev.LabelName(), label) {
			by = ev.User.ID
		}
	}
	return by == 0 || by == botID, nil
}

// repoLabelChange returns the labels to add and remove on a planned draft
// so its agent-repo labels follow the plan's repos (normalized). A label the
// plan set (its project is in the description's plan-repo marker and the
// bot added it last) is removed when its project left the list; a label an
// owner set stays. planOwned are the repos whose label afterwards is the
// plan's, for the marker; ownerSet the projects of the other labels that
// stay.
func repoLabelChange(ctx context.Context, gl gitlab.API, glProject string, is *gitlab.Issue, repos []string, botID int64) (add, remove, planOwned, ownerSet []string, err error) {
	marked := planRepoProjects(is.Description)
	adders := &labelAdders{gl: gl, glProject: glProject, iid: is.IID}
	labelled, owned := map[string]bool{}, map[string]bool{}
	for _, l := range is.Labels {
		p, ok := aiv1.RepoLabelProject(l)
		if !ok {
			continue
		}
		p = aiv1.NormalizeProject(p)
		planSet := false
		if slices.Contains(marked, p) {
			if planSet, err = adders.byBot(ctx, l, botID); err != nil {
				return nil, nil, nil, nil, err
			}
		}
		switch {
		case slices.Contains(repos, p):
			labelled[p] = true
			owned[p] = owned[p] || planSet
		case planSet:
			remove = append(remove, l)
		default:
			ownerSet = append(ownerSet, p) // an owner's label stays
		}
	}
	for _, p := range repos {
		if !labelled[p] {
			add = append(add, aiv1.RepoLabel(p))
			owned[p] = true
		}
		if owned[p] {
			planOwned = append(planOwned, p)
		}
	}
	return add, remove, planOwned, ownerSet, nil
}

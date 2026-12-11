package ui

import (
	"fmt"
	"slices"
	"sort"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// CompanionChip is what the Desk shows of a companion merge request
// (docs/specs/cross-repo-changes.spec.md, decision 12). Closed and blocked
// companions keep the closest chip and say why in the view's reason.
type CompanionChip string

const (
	// CompanionChipDraft: the home merge request is not merged yet.
	CompanionChipDraft CompanionChip = "draft"
	// CompanionChipWaitingRelease: the home change is merged; the companion
	// waits for its release, a rebase or its pipeline.
	CompanionChipWaitingRelease CompanionChip = "waiting for release" // #nosec G101 -- a status label shown in the Desk, not a credential
	// CompanionChipReady: it can be merged (by autopilot or the owners).
	CompanionChipReady CompanionChip = "ready"
	// CompanionChipMerging: autopilot merges it and follows the pipeline.
	CompanionChipMerging CompanionChip = "merging"
	// CompanionChipMerged: it was merged.
	CompanionChipMerged CompanionChip = "merged"
)

// CompanionView is the companion merge request of an issue: its state
// before the home merge (from the task's run, State empty) or while it
// lands after it (the project's status.companions entry).
type CompanionView struct {
	// HomeIssueIID is the issue the companion belongs to.
	HomeIssueIID int64  `json:"homeIssueIID"`
	Project      string `json:"project"`
	MRIID        int64  `json:"mrIID,omitempty"`
	MRURL        string `json:"mrURL,omitempty"`
	// State is the landing state, empty before the home merge.
	State aiv1.LandingState `json:"state,omitempty"`
	Chip  CompanionChip     `json:"chip"`
	// Reason says why it waits, is blocked or was closed (operator text).
	Reason string `json:"reason,omitempty"`
	// Release is the release that made the home change live.
	Release string       `json:"release,omitempty"`
	ReadyAt *metav1.Time `json:"readyAt,omitempty"`
	// AutoMerge: autopilot may merge it once it is ready.
	AutoMerge bool `json:"autoMerge,omitempty"`
}

// companionChip maps a landing entry to its chip, nil (before the home
// merge) to draft. Blocked and closed take the chip of the step they
// stopped at: merging once autopilot's merge started, ready once the
// companion was ready, else waiting for release.
func companionChip(c *aiv1.CompanionStatus) CompanionChip {
	if c == nil {
		return CompanionChipDraft
	}
	switch c.State {
	case aiv1.LandingReady:
		return CompanionChipReady
	case aiv1.LandingMerging:
		return CompanionChipMerging
	case aiv1.LandingMerged:
		return CompanionChipMerged
	case aiv1.LandingClosed, aiv1.LandingBlocked:
		switch {
		case c.MergeStartedAt != nil:
			return CompanionChipMerging
		case c.ReadyAt != nil:
			return CompanionChipReady
		}
	}
	return CompanionChipWaitingRelease
}

// companionEntryView is the view of a landing entry.
func companionEntryView(c *aiv1.CompanionStatus) CompanionView {
	v := CompanionView{HomeIssueIID: c.HomeIssueIID, Project: c.Project, MRIID: c.MRIID, MRURL: c.MRURL, State: c.State,
		Chip: companionChip(c), Reason: c.Reason, Release: c.Release, ReadyAt: c.ReadyAt, AutoMerge: c.AutoMerge}
	if v.Reason == "" {
		switch c.State {
		case aiv1.LandingClosed:
			v.Reason = "closed without a merge"
		case aiv1.LandingBlocked:
			v.Reason = "blocked: a human must act"
		}
	}
	return v
}

// sameCompanion reports whether the landing entry is the merge request of
// run (same project and merge request).
func sameCompanion(c *aiv1.CompanionStatus, run *aiv1.CompanionRun) bool {
	return aiv1.NormalizeProject(c.Project) == aiv1.NormalizeProject(run.Project) && c.MRIID == run.MRIID
}

// taskCompanions are the companions of t in label order (spec.companions),
// each with its landing chip: per companion of the run, the project's
// landing entry for its merge request, else the run's draft. Before a push
// (no companion in the run) they are the issue's newest landing entry per
// project, then the spec's companions without a merge request yet. nil
// without a companion.
func taskCompanions(t *aiv1.AgentTask, p *aiv1.AgentProject) []CompanionView {
	if t.Spec.Type != aiv1.TaskTypeImplement || t.Spec.Issue == nil {
		return nil
	}
	var entries []*aiv1.CompanionStatus
	if p != nil {
		for i := range p.Status.Companions {
			if c := &p.Status.Companions[i]; c.HomeIssueIID == t.Spec.Issue.IID {
				entries = append(entries, c)
			}
		}
	}
	var out []CompanionView
	runs := t.Status.Run.CompanionList()
	for i := range runs {
		run := &runs[i]
		if j := slices.IndexFunc(entries, func(c *aiv1.CompanionStatus) bool { return sameCompanion(c, run) }); j >= 0 {
			v := companionEntryView(entries[j])
			if v.MRURL == "" {
				v.MRURL = run.MRURL
			}
			out = append(out, v)
			continue
		}
		out = append(out, draftCompanion(t, run.Project, run.MRIID, run.MRURL))
	}
	if len(runs) == 0 {
		at := map[string]int{}
		for _, c := range entries { // the newest entry of a project wins
			k := aiv1.NormalizeProject(c.Project)
			if i, ok := at[k]; ok {
				out[i] = companionEntryView(c)
				continue
			}
			at[k] = len(out)
			out = append(out, companionEntryView(c))
		}
		for _, s := range t.Spec.CompanionList() {
			if _, ok := at[aiv1.NormalizeProject(s.Project)]; !ok && s.Project != "" {
				at[aiv1.NormalizeProject(s.Project)] = len(out)
				out = append(out, draftCompanion(t, s.Project, 0, ""))
			}
		}
	}
	order := t.Spec.CompanionList()
	rank := func(project string) int {
		i := slices.IndexFunc(order, func(s aiv1.CompanionSpec) bool {
			return aiv1.NormalizeProject(s.Project) == aiv1.NormalizeProject(project)
		})
		if i < 0 {
			return len(order)
		}
		return i
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i].Project) < rank(out[j].Project) })
	return out
}

// draftCompanion is the view of a companion of t before the home merge.
func draftCompanion(t *aiv1.AgentTask, project string, mrIID int64, mrURL string) CompanionView {
	spec := t.Spec.CompanionSpecFor(project)
	return CompanionView{HomeIssueIID: t.Spec.Issue.IID, Project: project, MRIID: mrIID, MRURL: mrURL,
		Chip: CompanionChipDraft, AutoMerge: spec != nil && spec.AutoMerge}
}

// milestoneCompanions lists the companions of the milestone with the IID:
// those of its implement tasks and the landing entries of the milestone
// whose task is gone, by home issue.
func milestoneCompanions(p *aiv1.AgentProject, tasks []aiv1.AgentTask, iid int64) []CompanionView {
	out := []CompanionView{}
	seen := map[string]bool{}
	key := func(v CompanionView) string {
		return fmt.Sprintf("%d/%s!%d", v.HomeIssueIID, aiv1.NormalizeProject(v.Project), v.MRIID)
	}
	issues := map[int64]bool{}
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Milestone == nil || t.Spec.Milestone.IID != iid || t.Spec.Type != aiv1.TaskTypeImplement || t.Spec.Issue == nil {
			continue
		}
		issues[t.Spec.Issue.IID] = true
		for _, v := range taskCompanions(t, p) {
			// A companion without a merge request yet has no row.
			if !seen[key(v)] && (v.MRIID != 0 || v.State != "") {
				seen[key(v)] = true
				out = append(out, v)
			}
		}
	}
	for i := range p.Status.Companions {
		c := &p.Status.Companions[i]
		if c.MilestoneIID != iid || issues[c.HomeIssueIID] {
			continue
		}
		if v := companionEntryView(c); !seen[key(v)] {
			seen[key(v)] = true
			out = append(out, v)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].HomeIssueIID < out[j].HomeIssueIID })
	return out
}

// companionRef names a companion merge request: "group/infra!12".
func companionRef(project string, mrIID int64) string {
	if mrIID == 0 {
		return project
	}
	return fmt.Sprintf("%s!%d", project, mrIID)
}

// issueCompanions maps the issues of p that have companion repositories to
// their projects: the task's spec.companions in label order (the issue
// opted in, its calls edit every tree), then the run's and the landing
// entries' projects not among them, each project once.
func issueCompanions(p *aiv1.AgentProject, tasks []aiv1.AgentTask) map[int64][]string {
	out := map[int64][]string{}
	add := func(iid int64, project string) {
		if project != "" && !slices.ContainsFunc(out[iid], func(q string) bool {
			return aiv1.NormalizeProject(q) == aiv1.NormalizeProject(project)
		}) {
			out[iid] = append(out[iid], project)
		}
	}
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Type != aiv1.TaskTypeImplement || t.Spec.Issue == nil {
			continue
		}
		for _, s := range t.Spec.CompanionList() {
			add(t.Spec.Issue.IID, s.Project)
		}
		for _, run := range t.Status.Run.CompanionList() {
			add(t.Spec.Issue.IID, run.Project)
		}
	}
	if p != nil {
		for _, c := range p.Status.Companions {
			add(c.HomeIssueIID, c.Project)
		}
	}
	return out
}

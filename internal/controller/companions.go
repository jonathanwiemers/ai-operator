package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/difflines"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// The landing of a companion merge request after its home merge
// (docs/specs/cross-repo-changes.spec.md, decision 8). The AgentProject's
// status.companions tracks each one from the home merge on, since the home
// issue's AgentTask is deleted once the issue closes:
//
//	waitingRelease -> the home change is live (docs-only, the operator's own
//	                  release, a tag, or merged is enough)
//	rebasing       -> GitLab rebases it, once per entry
//	waitingCI      -> a green pipeline on its head, and mergeable
//	ready          -> who merges (decision 9): with all of autopilot's
//	                  switches (mergeSwitches) it goes on to merging; else
//	                  the owners are asked once and reminded once, and it
//	                  stays ready until they merge or close it
//	merging        -> autopilot marks it ready, has a green pipeline on the
//	                  head, merges the checked head, then follows the
//	                  default branch's pipeline of the merge commit
//	blocked        -> a human must act; autopilot pauses with kind companion
//	merged, closed -> by hand at any point, or after autopilot's merge once
//	                  the default branch is green; removed CompanionRetention
//	                  later
//
// No model decides any of it.

// tagWindow is how recent a tagged commit must be for a project to count as
// one that tags its default branch.
const tagWindow = 30 * 24 * time.Hour

// syncCompanions records the companions whose home merge request was merged
// and checks each one that has not ended, once per poll. tasks are all the
// project's tasks of this poll, also those of closed issues that are deleted
// after it; homeMRs are the home merge requests the issue sync read, by task
// name; specTasks the milestones' spec tasks by milestone IID, whose owners
// the companion's comments mention. A task whose home merge could not be
// checked is kept (keep), so it is not deleted before its companion is
// recorded.
func (r *AgentProjectReconciler) syncCompanions(ctx context.Context, gl gitlab.API, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec,
	tasks []aiv1.AgentTask, homeMRs map[string]*gitlab.MergeRequest, autopilots, specTasks map[int64]*aiv1.AgentTask, keep map[string]bool) error {
	logger := log.FromContext(ctx)
	st := &project.Status
	var errs []error
	queued := queueIssues(tasks)
	for i := range tasks {
		t := &tasks[i]
		run := t.Status.Run
		if t.Spec.Type != aiv1.TaskTypeImplement || t.Spec.Issue == nil || run.MergeRequestIID == 0 || queued[t.Spec.Issue.IID] {
			continue
		}
		var todo []aiv1.CompanionRun // the companions with a merge request and no entry yet
		for _, c := range run.Companions {
			if c.MRIID != 0 && findCompanion(st.Companions, c.Project, c.MRIID) == nil {
				todo = append(todo, c)
			}
		}
		if len(todo) == 0 {
			continue
		}
		mr, ok := homeMRs[t.Name]
		if !ok || mr == nil {
			var err error
			if mr, err = gl.GetMergeRequest(ctx, spec.GitLab.Project, run.MergeRequestIID); err != nil {
				if gitlab.IsNotFound(err) {
					continue
				}
				keep[t.Name] = true
				errs = append(errs, fmt.Errorf("issue #%d: getting merge request !%d: %w", t.Spec.Issue.IID, run.MergeRequestIID, err))
				continue
			}
		}
		if mr.State != "merged" {
			continue
		}
		diffs, err := gl.ListMergeRequestDiffs(ctx, spec.GitLab.Project, mr.IID)
		if err != nil {
			keep[t.Name] = true
			errs = append(errs, fmt.Errorf("issue #%d: listing the diffs of !%d: %w", t.Spec.Issue.IID, mr.IID, err))
			continue
		}
		// Each companion gets its own entry and lands on its own; one that
		// cannot be recorded now is on a later poll.
		for _, c := range todo {
			e, err := r.newCompanion(ctx, gl, t, mr, &c, docsOnly(diffs))
			if err != nil {
				keep[t.Name] = true
				errs = append(errs, fmt.Errorf("issue #%d: recording its companion %s: %w", t.Spec.Issue.IID, companionRef(&c), err))
				continue
			}
			logger.Info("home merge request merged, the companion waits to land", "issue", e.HomeIssueIID, "mr", e.HomeMRIID,
				"companion", companionRef(&c), "sha", e.HomeMergeSHA, "docsOnly", e.DocsOnly)
			st.Companions = append(st.Companions, e)
		}
	}
	now := r.now()
	kept := st.Companions[:0]
	for _, e := range st.Companions {
		if e.State.Ended() && e.EndedAt != nil && now.Sub(e.EndedAt.Time) >= aiv1.CompanionRetention {
			logger.Info("companion entry removed", "companion", landingRef(&e), "state", e.State)
			continue
		}
		kept = append(kept, e)
	}
	st.Companions = kept
	building := buildingReleases(st.Releases, autopilots)
	for i := range st.Companions {
		e := &st.Companions[i]
		if e.State.Ended() {
			continue
		}
		was := e.State
		owners := r.companionOwners(spec, e, specTasks)
		err := r.landCompanion(ctx, gl, spec, e, owners, building)
		if e.State == aiv1.LandingMerged {
			// merged by hand, or autopilot's merge with a green default branch
			r.companionMerged(ctx, gl, project, e)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("companion %s: %w", landingRef(e), err))
			continue
		}
		if e.State != was {
			logger.Info("companion landing", "companion", landingRef(e), "issue", e.HomeIssueIID, "from", was, "to", e.State, "reason", e.Reason)
		}
		if err := r.noticeBlocked(ctx, gl, spec, e, autopilots, owners); err != nil {
			errs = append(errs, fmt.Errorf("companion %s: %w", landingRef(e), err))
		}
	}
	return errors.Join(errs...)
}

// newCompanion is the entry of task's companion c after its home merge
// request mr was merged; docs says whether mr changed docs only.
func (r *AgentProjectReconciler) newCompanion(ctx context.Context, gl gitlab.API, t *aiv1.AgentTask, mr *gitlab.MergeRequest, c *aiv1.CompanionRun, docs bool) (aiv1.CompanionStatus, error) {
	now := metav1.NewTime(r.now())
	e := aiv1.CompanionStatus{
		HomeIssueIID: t.Spec.Issue.IID, HomeMRIID: mr.IID,
		HomeMergeSHA: cmp.Or(mr.MergeCommitSHA, mr.SquashCommitSHA, mr.SHA),
		Project:      c.Project, MRIID: c.MRIID, MRURL: c.MRURL,
		HeadSHA: c.PushedSHA, HeadSince: &now,
		State: aiv1.LandingWaitingRelease, Owners: slices.Clone(t.Spec.Owners), DocsOnly: docs,
	}
	if m := t.Spec.Milestone; m != nil {
		e.MilestoneIID, e.MilestoneID, e.MilestoneTitle = m.IID, m.ID, m.Title
	}
	if sc := t.Spec.CompanionSpecFor(c.Project); sc != nil {
		e.AutoMerge = sc.AutoMerge
	}
	cmr, err := gl.GetMergeRequest(ctx, c.Project, c.MRIID)
	switch {
	case gitlab.IsNotFound(err):
		return e, nil // landCompanion records it as gone
	case err != nil:
		return e, fmt.Errorf("getting the companion merge request: %w", err)
	}
	e.MRURL = cmp.Or(e.MRURL, cmr.WebURL)
	if e.HeadSHA == "" {
		e.HeadSHA = cmr.SHA
	}
	// The change the landing holds the companion to: the agent's pushed
	// head's. A head someone else pushed meanwhile has none, so it blocks.
	if cmr.State == "opened" && cmr.SHA == e.HeadSHA {
		if e.Diff, err = diffHash(ctx, gl, c.Project, c.MRIID); err != nil {
			return e, err
		}
	}
	return e, nil
}

// landCompanion checks one entry that has not ended and moves it on;
// owners are the ones its comments mention.
func (r *AgentProjectReconciler) landCompanion(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, e *aiv1.CompanionStatus, owners []string,
	building map[string]bool) error {
	now := metav1.NewTime(r.now())
	ref := landingRef(e)
	mr, err := gl.GetMergeRequest(ctx, e.Project, e.MRIID)
	switch {
	case gitlab.IsNotFound(err):
		e.State, e.Reason, e.EndedAt = aiv1.LandingClosed, fmt.Sprintf("the companion merge request %s is gone", ref), &now
		return nil
	case err != nil:
		return fmt.Errorf("getting the companion merge request: %w", err)
	}
	switch mr.State {
	case "merged":
		e.MergeSHA = cmp.Or(e.MergeSHA, cmp.Or(mr.MergeCommitSHA, mr.SquashCommitSHA, mr.SHA))
		if e.MergeStartedAt != nil {
			return r.followMerge(ctx, gl, spec, e) // autopilot's merge
		}
		e.State, e.Reason, e.EndedAt = aiv1.LandingMerged, "", &now
		return nil
	case "closed":
		e.State, e.Reason, e.EndedAt = aiv1.LandingClosed, "closed without a merge", &now
		return nil
	}
	e.MRURL = cmp.Or(e.MRURL, mr.WebURL)
	switch {
	case e.State == aiv1.LandingReady || e.State == aiv1.LandingMerging:
		return r.landReady(ctx, gl, spec, e, mr, owners)
	case e.State == aiv1.LandingBlocked && e.MergeRefusals >= maxMergeRefusals:
		// GitLab refused autopilot's merge twice: that is not seen in the
		// checks below, so it stays blocked until a resume or a merge or
		// close by hand.
		return nil
	}
	set := func(s aiv1.LandingState, format string, args ...any) error {
		e.State, e.Reason = s, fmt.Sprintf(format, args...)
		return nil
	}
	blocked := func(format string, args ...any) error { return set(aiv1.LandingBlocked, format, args...) }

	if e.State == aiv1.LandingWaitingRelease {
		live, release, why, err := r.homeLive(ctx, gl, spec, e, building)
		if err != nil {
			return err
		}
		if !live {
			e.Reason = why
			return nil
		}
		e.Release = release
		log.FromContext(ctx).Info("the home change is live", "companion", ref, "issue", e.HomeIssueIID, "release", release, "docsOnly", e.DocsOnly)
		e.State, e.Reason = aiv1.LandingWaitingCI, ""
	}

	if mr.RebaseInProgress {
		return set(aiv1.LandingRebasing, "GitLab rebases %s", ref)
	}
	if mr.SHA != e.HeadSHA {
		// A new head (the rebase, or someone's) is taken over only if its
		// change is the one recorded at the home merge.
		diff, err := diffHash(ctx, gl, e.Project, e.MRIID)
		if err != nil {
			return err
		}
		if e.Diff == "" || diff != e.Diff {
			return blocked("the head of the companion merge request %s (%s) does not carry the change it had at the home merge (someone pushed to its branch, "+
				"or a rebase changed lines); check it and merge it by hand, or close it", ref, short(mr.SHA))
		}
		log.FromContext(ctx).Info("companion head taken over, its change is the same", "companion", ref, "from", e.HeadSHA, "to", mr.SHA)
		e.HeadSHA, e.HeadSince, e.PipelineStartedAt = mr.SHA, &now, nil
	}

	status := mr.DetailedMergeStatus
	if status == "draft_status" && mr.HasConflicts {
		status = "conflict" // a draft shows no other status
	}
	switch status {
	case "need_rebase", "conflict":
		switch {
		case e.RebasedSHA == "":
			e.RebasedSHA, e.RebasedAt = mr.SHA, &now
			if err := gl.RebaseMergeRequest(ctx, e.Project, e.MRIID); err != nil {
				if gitlab.IsTransient(err) {
					e.RebasedSHA, e.RebasedAt = "", nil // tried again on the next poll
					return fmt.Errorf("rebasing: %w", err)
				}
				return blocked("GitLab could not rebase the companion merge request %s (%v); rebase it by hand", ref, err)
			}
			log.FromContext(ctx).Info("companion rebased", "companion", ref, "from", mr.SHA, "status", status)
			return set(aiv1.LandingRebasing, "GitLab rebases %s onto its default branch", ref)
		case mr.SHA == e.RebasedSHA && mr.MergeError != "":
			return blocked("the rebase of the companion merge request %s failed: %s", ref, mr.MergeError)
		case mr.SHA == e.RebasedSHA && status == "need_rebase" && e.RebasedAt != nil && now.Sub(e.RebasedAt.Time) < problem.RebaseGrace:
			return set(aiv1.LandingRebasing, "GitLab rebases %s onto its default branch", ref) // GitLab refreshes the MR after the rebase
		case status == "conflict":
			return blocked("the companion merge request %s has merge conflicts with its default branch, and the one rebase did not resolve them; resolve them on its branch", ref)
		default:
			return blocked("the companion merge request %s still needs a rebase after one; rebase it by hand", ref)
		}
	case "not_approved":
		return blocked("the companion merge request %s needs an approval", ref)
	case "discussions_not_resolved":
		return blocked("the companion merge request %s has unresolved discussions", ref)
	case "mergeable", "draft_status", "checking", "unchecked", "preparing", "approvals_syncing", "ci_still_running", "ci_must_pass":
	default:
		return blocked("GitLab reports the companion merge request %s as %q", ref, mr.DetailedMergeStatus)
	}

	// A green pipeline on the head; none within ci.noPipelineTimeout is a
	// companion without CI, like in the CI loop.
	pipelines, err := headPipelines(ctx, gl, e.Project, mr)
	if err != nil {
		return err
	}
	switch {
	case len(pipelines) == 0 && e.HeadSince != nil && now.Sub(e.HeadSince.Time) >= spec.CI.NoPipelineTimeout.Duration:
		// no CI for it
	case len(pipelines) == 0:
		return set(aiv1.LandingWaitingCI, "waiting for a pipeline on the head %s of %s", short(mr.SHA), ref)
	case pipelines[0].Status == "success" || pipelines[0].Status == "manual":
	case pipelines[0].Status == "failed" || pipelines[0].Status == "canceled":
		p := pipelines[0]
		return blocked("the pipeline %s of the companion merge request %s is %s on its head %s; retry or fix it", p.WebURL, ref, p.Status, short(mr.SHA))
	default:
		return set(aiv1.LandingWaitingCI, "the pipeline of %s on its head %s is %s", ref, short(mr.SHA), pipelines[0].Status)
	}
	if status != "mergeable" && status != "draft_status" {
		return set(aiv1.LandingWaitingCI, "GitLab reports %s as %q", ref, mr.DetailedMergeStatus)
	}
	e.State, e.Reason, e.ReadyAt = aiv1.LandingReady, "", &now
	return r.landReady(ctx, gl, spec, e, mr, owners)
}

// homeLive reports whether the home change of e is live, the release that
// made it so, and else why not:
//   - a home merge that touches only docs/** and *.md is live at merge;
//   - the operator's own project (--self-project): the running operator is
//     at least the first release that contains the merge;
//   - a project that tags its default branch: a tag contains the merge,
//     other than a tag in building (a release the operator created whose
//     tag pipeline has not succeeded);
//   - any other project: merged is enough.
func (r *AgentProjectReconciler) homeLive(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, e *aiv1.CompanionStatus,
	building map[string]bool) (live bool, release, why string, err error) {
	if e.DocsOnly {
		return true, "", "", nil
	}
	home := spec.GitLab.Project
	sha := e.HomeMergeSHA
	if r.SelfProject != "" && aiv1.NormalizeProject(home) == r.SelfProject {
		running, ok := parseRelease(r.Version)
		if !ok {
			return false, "", fmt.Sprintf("the running operator's version %q is no release (YEAR.MONTH.N), so it never runs the merge %s", r.Version, short(sha)), nil
		}
		refs, err := gl.ListCommitRefs(ctx, home, sha, "tag")
		if err != nil {
			return false, "", "", fmt.Errorf("listing the tags that contain %s: %w", short(sha), err)
		}
		first, ok := firstRelease(refs)
		switch {
		case !ok:
			return false, "", fmt.Sprintf("no release contains the merge %s yet", short(sha)), nil
		case compareReleases(running, first) < 0:
			return false, "", fmt.Sprintf("the operator runs %s; the merge %s is first in %s", r.Version, short(sha), releaseName(first)), nil
		}
		return true, releaseName(first), "", nil
	}
	tagging, err := r.tagsDefaultBranch(ctx, gl, home)
	switch {
	case err != nil:
		return false, "", "", err
	case !tagging:
		return true, "", "", nil // merged is enough
	}
	refs, err := gl.ListCommitRefs(ctx, home, sha, "tag")
	if err != nil {
		return false, "", "", fmt.Errorf("listing the tags that contain %s: %w", short(sha), err)
	}
	if len(refs) == 0 {
		return false, "", fmt.Sprintf("%s tags its default branch, and no tag contains the merge %s yet", home, short(sha)), nil
	}
	built := slices.DeleteFunc(slices.Clone(refs), func(ref gitlab.CommitRef) bool { return ref.Type == "tag" && building[ref.Name] })
	if len(built) == 0 {
		return false, "", fmt.Sprintf("the release %s that contains the merge %s still builds", refs[0].Name, short(sha)), nil
	}
	refs = built
	if first, ok := firstRelease(refs); ok {
		return true, releaseName(first), "", nil
	}
	return true, refs[0].Name, "", nil
}

// buildingReleases are the versions of the releases the operator created
// whose tag pipeline has not succeeded (running or failed), in the project's
// and the milestones' records: their tag is no release that is live yet.
func buildingReleases(project []aiv1.ReleaseRecord, autopilots map[int64]*aiv1.AgentTask) map[string]bool {
	out := map[string]bool{}
	add := func(recs []aiv1.ReleaseRecord) {
		for _, rec := range recs {
			if rec.Version != "" && (rec.State == aiv1.ReleaseRunning || rec.State == aiv1.ReleaseFailed) {
				out[rec.Version] = true
			}
		}
	}
	add(project)
	for _, t := range autopilots {
		if t != nil && t.Status.Autopilot != nil {
			add(t.Status.Autopilot.Releases)
		}
	}
	return out
}

// tagsDefaultBranch reports whether project tags its default branch: one
// of its newest tags points to a commit created within tagWindow. The commit
// may have one parent: a fast-forward or squash merge creates no merge commit.
func (r *AgentProjectReconciler) tagsDefaultBranch(ctx context.Context, gl gitlab.API, project string) (bool, error) {
	tags, err := gl.ListTags(ctx, project, gitlab.ListTagsOptions{Limit: 20})
	if err != nil {
		return false, fmt.Errorf("listing the tags of %s: %w", project, err)
	}
	now := r.now()
	return slices.ContainsFunc(tags, func(t gitlab.Tag) bool {
		c := t.Commit
		return c.CreatedAt != nil && now.Sub(*c.CreatedAt) <= tagWindow
	}), nil
}

// docsOnly reports whether a change touches only docs/** and *.md files
// (both sides of a rename). No change is not docs-only.
func docsOnly(diffs []gitlab.Diff) bool {
	doc := func(p string) bool { return strings.HasPrefix(p, "docs/") || strings.HasSuffix(p, ".md") }
	return len(diffs) > 0 && !slices.ContainsFunc(diffs, func(d gitlab.Diff) bool { return !doc(d.OldPath) || !doc(d.NewPath) })
}

// release is a calendar version, YEAR.MONTH.N.
type release [3]int

// parseRelease parses a calendar version: three dot-separated numbers.
func parseRelease(s string) (release, bool) {
	var out release
	parts := strings.Split(s, ".")
	if len(parts) != len(out) {
		return out, false
	}
	for i, p := range parts {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return out, false
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// compareReleases orders releases segment by segment, numerically.
func compareReleases(a, b release) int {
	return slices.Compare(a[:], b[:])
}

func releaseName(v release) string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// firstRelease is the smallest calendar version among the tags of refs;
// other tags are ignored.
func firstRelease(refs []gitlab.CommitRef) (release, bool) {
	var first release
	found := false
	for _, ref := range refs {
		v, ok := parseRelease(ref.Name)
		if ref.Type == "tag" && ok && (!found || compareReleases(v, first) < 0) {
			first, found = v, true
		}
	}
	return first, found
}

// noticeBlocked tells the companion merge request, once per block, why it
// cannot land and mentions the owners, unless the home milestone is on
// autopilot (its pause says so on the tracking issue).
func (r *AgentProjectReconciler) noticeBlocked(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, e *aiv1.CompanionStatus,
	autopilots map[int64]*aiv1.AgentTask, owners []string) error {
	if e.State != aiv1.LandingBlocked {
		e.BlockedNotice = ""
		return nil
	}
	if e.BlockedNotice == e.Reason {
		return nil
	}
	if st := autopilots[e.MilestoneIID]; e.MilestoneIID != 0 && st != nil && st.Spec.Autopilot {
		return nil
	}
	body := fmt.Sprintf("🤖 This companion of %s#%d (merged in !%d) cannot land: %s.", spec.GitLab.Project, e.HomeIssueIID, e.HomeMRIID, notify.Defuse(e.Reason)) +
		notify.Mention(owners)
	if _, err := gl.CreateMergeRequestNote(ctx, e.Project, e.MRIID, body); err != nil {
		return fmt.Errorf("commenting on the blocked companion: %w", err)
	}
	e.BlockedNotice = e.Reason
	return nil
}

// findCompanion returns the entry of a companion merge request, or nil.
func findCompanion(entries []aiv1.CompanionStatus, project string, mrIID int64) *aiv1.CompanionStatus {
	p := aiv1.NormalizeProject(project)
	for i := range entries {
		if entries[i].MRIID == mrIID && aiv1.NormalizeProject(entries[i].Project) == p {
			return &entries[i]
		}
	}
	return nil
}

// landingRef names an entry's merge request, "group/infra!3".
func landingRef(e *aiv1.CompanionStatus) string {
	return fmt.Sprintf("%s!%d", e.Project, e.MRIID)
}

// blockedLanding is the first blocked companion of the milestone, or nil.
func (a *autopilot) blockedLanding() *aiv1.CompanionStatus {
	for i := range a.project.Status.Companions {
		if e := &a.project.Status.Companions[i]; e.MilestoneIID == a.st.Spec.Milestone.IID && e.State == aiv1.LandingBlocked {
			return e
		}
	}
	return nil
}

// landingPause reports whether the autopilot is paused over a companion's
// landing (kind companion, about no active issue).
func (a *autopilot) landingPause() bool {
	return a.ap.Phase == aiv1.AutopilotPaused && a.ap.PauseKind == aiv1.PauseCompanion && a.ap.PausedFor == 0
}

// companionLanding pauses the milestone with kind companion while one of
// its companions is blocked (once per reason), and lifts that pause once
// none is: rebased, fixed, merged or closed by hand.
func (a *autopilot) companionLanding(ctx context.Context) error {
	e := a.blockedLanding()
	switch {
	case e == nil && a.landingPause():
		a.log.Info("autopilot continues: no companion of the milestone is blocked any more")
		return a.resumed(ctx, byOperator, "the companions of the milestone can land again (or were merged or closed by hand)")
	case e != nil && (a.ap.Phase == aiv1.AutopilotRunning || a.landingPause()):
		return a.pause(ctx, aiv1.PauseCompanion, 0, fmt.Sprintf("the companion %s of #%d cannot land: %s", landingRef(e), e.HomeIssueIID, e.Reason))
	}
	return nil
}

// companionMerged follows an entry that just became merged: it counts the
// lines the companion merge request merged, once (an entry that has them
// makes no call), and records the companion.merged event of the home issue.
// The count is a measurement: a failed call only logs, and the event comes
// without lines.
func (r *AgentProjectReconciler) companionMerged(ctx context.Context, gl gitlab.API, project *aiv1.AgentProject, e *aiv1.CompanionStatus) {
	if e.MergedLines == nil {
		diffs, err := gl.ListMergeRequestDiffs(ctx, e.Project, e.MRIID)
		if err != nil {
			log.FromContext(ctx).Info("could not count the companion's merged lines", "companion", landingRef(e), "issue", e.HomeIssueIID, "error", err.Error())
		} else {
			lines := difflines.Count(diffs)
			e.MergedLines = &lines
		}
	}
	ev := store.Event{
		Key:       fmt.Sprintf("companion/%s/%d/merged", e.Project, e.MRIID),
		Namespace: project.Namespace, Project: project.Name,
		MilestoneIID: e.MilestoneIID, IssueIID: e.HomeIssueIID, MergeRequestIID: e.MRIID,
		Kind:    history.KindCompanionMerged,
		Summary: fmt.Sprintf("Companion %s merged (#%d)", landingRef(e), e.HomeIssueIID),
		Data:    map[string]any{"companion": e.Project},
	}
	if e.EndedAt != nil {
		ev.At = e.EndedAt.Time
	}
	if e.MRURL != "" {
		ev.Data["mergeRequestURL"] = e.MRURL
	}
	if e.MergeSHA != "" {
		ev.Data["sha"] = e.MergeSHA
	}
	if e.MergedLines != nil {
		ev.Data["lines"] = e.MergedLines
	}
	if record := r.eventRecorder(); record != nil {
		record(ev)
	}
}

// eventRecorder is where history events of the reconciler go: the test's
// hook, else History; nil without a database.
func (r *AgentProjectReconciler) eventRecorder() func(store.Event) {
	if r.recordEvent != nil {
		return r.recordEvent
	}
	if r.History == nil {
		return nil
	}
	return r.History.Record
}

// retryLandings lets the milestone's blocked companions be checked again,
// with one more rebase and merge: an owner resumed the landing pause. A
// companion autopilot merged whose default branch is red is recorded as
// merged instead: the owner goes on with it.
func (a *autopilot) retryLandings(ctx context.Context, by string) {
	now := metav1.NewTime(a.r.now())
	for i := range a.project.Status.Companions {
		e := &a.project.Status.Companions[i]
		if e.MilestoneIID != a.st.Spec.Milestone.IID || e.State != aiv1.LandingBlocked {
			continue
		}
		if e.MergeStartedAt != nil && e.MergeSHA != "" {
			a.log.Info("companion recorded as merged after a resume, its default branch was red", "companion", landingRef(e), "by", by)
			e.State, e.Reason, e.EndedAt = aiv1.LandingMerged, "recorded as merged after a resume by "+by+" (its default branch's pipeline was red)", &now
			a.r.companionMerged(ctx, a.gl, a.project, e)
			continue
		}
		a.log.Info("companion checked again after a resume", "companion", landingRef(e), "by", by)
		e.State, e.Reason = aiv1.LandingWaitingCI, "checked again after a resume by "+by
		e.RebasedSHA, e.RebasedAt = "", nil
		e.MergeRefusals, e.PipelineStartedAt = 0, nil
	}
}

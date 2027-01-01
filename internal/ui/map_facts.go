package ui

import (
	"cmp"
	"slices"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// mapTextRunes is how long a text of an issue's facts is at most, and
// mapAcceptance how many acceptance points there are: the stream has them for
// every issue at work (docs/specs/desk-live-map.spec.md, "L2. The large card").
const (
	mapTextRunes  = 200
	mapAcceptance = 3
)

// facts are those of an issue whose implement task is t (nil without one), with
// the merge request of its autopilot item, the brief of its plan and its release:
// nil before it has begun. Once it is no longer open they have no texts.
func (b *mapBuilder) facts(ap *aiv1.AgentProject, t *aiv1.AgentTask, open bool, mrIID int64, mrURL string, brief *aiv1.IssueBrief, release *ReleaseView) *MapIssueFacts {
	f := &MapIssueFacts{}
	mrIID, mrURL = mergeRequestOf(t, mrIID, mrURL)
	begun := mrIID != 0
	if begun {
		f.MergeRequest = &MapIssueMergeRequest{IID: mrIID, URL: mrURL}
	}
	if t != nil {
		run := &t.Status.Run
		// The runner counts a run only when it has ended, so a first one that a limit,
		// the budget or a lost pod paused has nothing but its last activity.
		begun = begun || run.RunCount > 0 || run.LastActivityTime != nil || t.Status.CI != nil || runInProgress(ap, t, b.now)
		f.Runs, f.Rounds, f.Review, f.Blocking = run.RunCount, len(run.ReviewRounds), lastRound(run.ReviewRounds), run.BlockingFindings
		if ci := currentCI(t); ci != nil {
			f.CI = ci.State
		}
		if run.Brief != nil {
			brief = run.Brief
		}
		if open && run.Change != nil {
			f.Change = truncateRunes(run.Change.What, mapTextRunes)
		}
	}
	if !begun {
		return nil
	}
	if release != nil {
		f.Release = &MapIssueRelease{ID: release.ID, State: release.State, Version: release.Version, AfterIssue: release.AfterIssue}
		if open {
			f.Release.Reason = truncateRunes(release.Reason, mapTextRunes)
		}
	}
	if open && brief != nil {
		f.Goal = truncateRunes(brief.Goal, mapTextRunes)
		n := min(len(brief.Acceptance), mapAcceptance)
		for _, point := range brief.Acceptance[:n] {
			f.Acceptance = append(f.Acceptance, truncateRunes(point, mapTextRunes))
		}
		f.AcceptanceLeftOut = len(brief.Acceptance) - n + int(brief.AcceptanceLeftOut)
	}
	return f
}

// mergeRequestOf is the merge request an autopilot item names. Outside autopilot
// only the implement task t knows it.
func mergeRequestOf(t *aiv1.AgentTask, iid int64, url string) (int64, string) {
	if t != nil && iid == 0 {
		return t.Status.Run.MergeRequestIID, t.Status.Run.MergeRequestURL
	}
	return iid, url
}

// currentCI is the CI of what t pushed last, nil while only an older one is known.
func currentCI(t *aiv1.AgentTask) *aiv1.CIStatus {
	if t == nil || t.Status.CI == nil || t.Status.CI.SHA != t.Status.Run.PushedSHA {
		return nil
	}
	return t.Status.CI
}

// lastRound is the newest review round, nil without one.
func lastRound(rounds []aiv1.ReviewRound) *aiv1.ReviewRound {
	if len(rounds) == 0 {
		return nil
	}
	last := slices.MaxFunc(rounds, func(a, b aiv1.ReviewRound) int {
		return cmp.Or(cmp.Compare(a.Run, b.Run), cmp.Compare(a.Round, b.Round))
	})
	return &last
}

func releaseOut(r *ReleaseView) bool {
	return r.State == aiv1.ReleaseReleased || r.State == aiv1.ReleaseAlreadyReleased
}

func releaseOpen(r *ReleaseView) bool {
	return !releaseOut(r) && r.State != aiv1.ReleaseNotNeeded && r.State != aiv1.ReleaseNotApplicable && r.State != aiv1.ReleaseDropped
}

// releaseOf is the release the issue iid goes out with, nil without one; rows are
// the issues of its milestone in the order of the build. The rule is that of
// releaseOf in web/src/map/pages.ts, tested with the same cases: the release that
// names it, one that is out before one that failed or is to come, else one that was
// out before its turn with what was merged until then, else the first still to come
// after it or one behind it.
func releaseOf(iid int64, releases []ReleaseView, rows []MilestoneIssueRow) *ReleaseView {
	place := func(iid int64) int {
		return slices.IndexFunc(rows, func(r MilestoneIssueRow) bool { return r.IID == iid })
	}
	mergedAt := func(iid int64) *time.Time {
		if i := place(iid); i >= 0 {
			return rows[i].MergedAt
		}
		return nil
	}
	first := func(match func(*ReleaseView) bool) *ReleaseView {
		var found *ReleaseView
		for i := range releases {
			if r := &releases[i]; match(r) && (found == nil || place(r.AfterIssue) < place(found.AfterIssue)) {
				found = r
			}
		}
		return found
	}
	for _, counts := range []func(*ReleaseView) bool{releaseOut, releaseOpen} {
		for i := range releases {
			if r := &releases[i]; slices.Contains(r.Issues, iid) && counts(r) {
				return r
			}
		}
	}
	mine := mergedAt(iid)
	if had := first(func(r *ReleaseView) bool {
		if r.State != aiv1.ReleaseAlreadyReleased || len(r.Issues) > 0 || r.AfterIssue == 0 || mine == nil {
			return false
		}
		after := mergedAt(r.AfterIssue)
		return after != nil && !mine.After(*after)
	}); had != nil {
		return had
	}
	at := place(iid)
	return first(func(r *ReleaseView) bool { return releaseOpen(r) && r.AfterIssue != 0 && place(r.AfterIssue) >= at })
}

package controller

import (
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

const (
	headA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	headB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// newHandoverEnv is a project with the loose issues queue on (unless off)
// and dependency updates on, with Renovate's open !45 listed.
func newHandoverEnv(t *testing.T, off bool) (*projectEnv, *gitlab.MergeRequest) {
	t.Helper()
	e := newLooseEnv(t, nil)
	e.patchProject(func(p *aiv1.AgentProject) {
		p.Spec.DependencyUpdates = aiv1.DependencyUpdatesSpec{Enabled: true}
		p.Spec.LooseIssues.Enabled = !off
	})
	mr := e.addMR(45, "renovate/zod-4.x", "renovate-bot", headA, false)
	mr.Title = "Update dependency zod to v4"
	e.reconcile()
	return e, mr
}

// assess45 records verdict for !45's current head.
func (e *projectEnv) assess45(verdict aiv1.DependencyVerdict, reason string) {
	e.t.Helper()
	e.patchStatus(depsTaskName, func(s *aiv1.AgentTaskStatus) {
		for i := range s.Dependencies.Entries {
			if en := &s.Dependencies.Entries[i]; en.MR == 45 {
				en.State, en.AssessedSHA, en.Verdict, en.Reason, en.EstimatedLines = aiv1.DependencyAssessed, en.HeadSHA, verdict, reason, 12
				en.ExtraBumps = []aiv1.ExtraBump{{Name: "a", From: "1", To: "2"}, {Name: "b", From: "1", To: "2"}, {Name: "c", From: "1", To: "2"}, {Name: "d", From: "1", To: "2"}}
			}
		}
	})
}

func (e *projectEnv) entry45() aiv1.DependencyEntry {
	e.t.Helper()
	for _, en := range e.deps().Entries {
		if en.MR == 45 {
			return en
		}
	}
	e.t.Fatal("no entry for !45")
	return aiv1.DependencyEntry{}
}

// handoverIssues are the open issues carrying !45's hand-over marker.
func (e *projectEnv) handoverIssues() []*gitlab.Issue {
	var out []*gitlab.Issue
	for _, is := range e.gl.Issues {
		if is.State == "opened" && strings.Contains(is.Description, marker.DependencyHandover(45)) {
			out = append(out, is)
		}
	}
	return out
}

func TestHandoverHarmlessOpensAndTakesOneIssue(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	e.assess45(aiv1.VerdictHarmless, "")
	e.reconcile()

	issues := e.handoverIssues()
	if len(issues) != 1 {
		t.Fatalf("one hand-over issue, got %d", len(issues))
	}
	is := issues[0]
	if is.Title != "Update Update dependency zod to v4 (Renovate !45)" || is.Milestone != nil ||
		!strings.Contains(is.Description, "!45") || !strings.Contains(is.Description, "✅ Harmless") || !strings.Contains(is.Description, "Estimated lines of a fix: 12") {
		t.Fatalf("issue: %q %q", is.Title, is.Description)
	}
	if got := botComments(e, is.IID); len(got) != 1 || got[0] != "🛠️ Taken into the loose issues queue by the dependency updates (Renovate !45) (position 1)." &&
		got[0] != "🛠️ Taken into the loose issues queue by the dependency updates (Renovate !45) (active)." {
		t.Fatalf("take comment: %q", got)
	}
	if it := e.looseItem(is.IID); it.TakenBy != "the dependency updates (Renovate !45)" || finished(it) || it.Title != is.Title {
		t.Fatalf("queue item: %+v", it)
	}
	en := e.entry45()
	if en.Issue != is.IID || en.Handover != aiv1.HandoverQueued || en.HandedOver == nil || en.HandedOver.BaseSHA != headA || en.WaitingReason != "" {
		t.Fatalf("entry: %+v", en)
	}

	// A second head: no second issue, the entry keeps its issue and base.
	mr.SHA = headB
	e.gl.Clock = e.gl.Clock.Add(time.Hour)
	if _, err := e.depsPoll().checkDependencies(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.assess45(aiv1.VerdictSameBehaviour, "")
	e.reconcile()
	if n := len(e.handoverIssues()); n != 1 {
		t.Fatalf("a new head opens no issue, got %d", n)
	}
	if en := e.entry45(); en.Issue != is.IID || en.Handover != aiv1.HandoverQueued || en.HandedOver == nil || en.HandedOver.BaseSHA != headA || en.HeadSHA != headB {
		t.Fatalf("entry after a new head: %+v", en)
	}
}

func TestHandoverAdoptsTheIssueACrashLeft(t *testing.T) {
	e, _ := newHandoverEnv(t, false)
	is, err := e.gl.CreateIssue(e.ctx, "", gitlab.CreateIssueOptions{Title: "Update (Renovate !45)", Labels: "ai-generated",
		Description: "left by a crash\n\n" + marker.DependencyHandover(45)})
	if err != nil {
		t.Fatal(err)
	}
	e.assess45(aiv1.VerdictHarmless, "")
	e.reconcile()
	if n := len(e.handoverIssues()); n != 1 {
		t.Fatalf("adopted, not created again: %d issues", n)
	}
	if en := e.entry45(); en.Issue != is.IID || en.Handover != aiv1.HandoverQueued {
		t.Fatalf("entry: %+v", en)
	}
	// Taken but not recorded (a crash before the save): no second take.
	e.patchStatus(depsTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Dependencies.Entries[0].Issue, s.Dependencies.Entries[0].Handover = 0, ""
	})
	e.reconcile()
	if en := e.entry45(); en.Issue != is.IID || en.Handover != aiv1.HandoverQueued {
		t.Fatalf("entry after the retry: %+v", en)
	}
	if got := botComments(e, is.IID); len(got) != 1 {
		t.Fatalf("taken once: %q", got)
	}
}

func TestHandoverRiskyWaits(t *testing.T) {
	for verdict, want := range map[aiv1.DependencyVerdict]string{
		aiv1.VerdictRisky:       "Assessed Risky: the API changed",
		aiv1.VerdictNotSensible: "Assessed Doesn't make sense: the API changed",
	} {
		e, mr := newHandoverEnv(t, false)
		e.assess45(verdict, "the API changed")
		e.reconcile()
		en := e.entry45()
		if len(e.handoverIssues()) != 0 || en.Issue != 0 || en.Handover != aiv1.HandoverWaiting || en.WaitingReason != want || en.WaitingSince == nil {
			t.Fatalf("%s: entry %+v", verdict, en)
		}
		// A new head is assessed again: the reason goes, a Harmless verdict hands it over.
		mr.SHA = headB
		if _, err := e.depsPoll().checkDependencies(e.ctx); err != nil {
			t.Fatal(err)
		}
		if en := e.entry45(); en.Handover != "" || en.WaitingReason != "" {
			t.Fatalf("%s: new head keeps waiting: %+v", verdict, en)
		}
		e.assess45(aiv1.VerdictHarmless, "")
		e.reconcile()
		if en := e.entry45(); en.Handover != aiv1.HandoverQueued || len(e.handoverIssues()) != 1 {
			t.Fatalf("%s: harmless new head not handed over: %+v", verdict, en)
		}
	}
}

func TestHandoverNeedsTheQueue(t *testing.T) {
	e, _ := newHandoverEnv(t, true)
	e.assess45(aiv1.VerdictHarmless, "")
	e.reconcile()
	en := e.entry45()
	if len(e.handoverIssues()) != 0 || en.Handover != "" || en.WaitingReason != "Fixing and merging needs the loose issues queue" || en.Issue != 0 {
		t.Fatalf("queue off: %+v", en)
	}
}

func TestHandoverRefusedTakeWaits(t *testing.T) {
	e, _ := newHandoverEnv(t, false)
	is, err := e.gl.CreateIssue(e.ctx, "", gitlab.CreateIssueOptions{Title: "x", Labels: "ai-generated", Description: marker.DependencyHandover(45)})
	if err != nil {
		t.Fatal(err)
	}
	e.gl.Issues[is.IID].Milestone = &gitlab.Milestone{ID: 9, IID: 9, Title: "Next"}
	e.assess45(aiv1.VerdictHarmless, "")
	e.reconcile()
	en := e.entry45()
	if en.Handover != aiv1.HandoverWaiting || en.Issue != is.IID || !strings.Contains(en.WaitingReason, `is in milestone "Next"`) || en.WaitingSince == nil {
		t.Fatalf("refused take: %+v", en)
	}
	// Not tried again.
	e.reconcile()
	if got := e.entry45(); !got.WaitingSince.Equal(en.WaitingSince) {
		t.Fatalf("tried again: %+v", got)
	}
}

func TestHandoverSetsTheImplementTasksDependencyUpdate(t *testing.T) {
	e, mr := newHandoverEnv(t, false)
	e.assess45(aiv1.VerdictSameBehaviour, "")
	e.reconcile()
	iid := e.entry45().Issue
	// A new head arrives before the queue starts the issue.
	mr.SHA = headB
	if _, err := e.depsPoll().checkDependencies(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.gl.SetLabels(iid, "agent::ready")
	e.reconcile()
	e.reconcile()
	task := e.task(e.taskOf(iid))
	du := task.Spec.DependencyUpdate
	if du == nil || du.MR != 45 || du.SourceBranch != "renovate/zod-4.x" || du.BaseSHA != headA || du.Verdict != aiv1.VerdictSameBehaviour || len(du.ExtraBumps) != 3 {
		t.Fatalf("dependencyUpdate: %+v", du)
	}
	// It stays on the base, also once the entry names another one.
	e.patchStatus(depsTaskName, func(s *aiv1.AgentTaskStatus) { s.Dependencies.Entries[0].HandedOver.BaseSHA = headB })
	e.reconcile()
	if du := e.task(e.taskOf(iid)).Spec.DependencyUpdate; du == nil || du.BaseSHA != headA {
		t.Fatalf("the base moved: %+v", du)
	}
}

// A fix that grew holds its issue in the queue: each hold cause on the
// implement task makes the entry wait with the run's reason, and a lifted
// hold queues it again.
func TestHandoverMirrorsTheFixHold(t *testing.T) {
	for _, reason := range []string{
		"the fix is bigger than 300 lines",
		"the fix would change behaviour",
		"the fix needs more extra bumps than allowed (4), d was not in the assessment",
	} {
		t.Run(reason, func(t *testing.T) {
			e, _ := newHandoverEnv(t, false)
			e.assess45(aiv1.VerdictSameBehaviour, "")
			e.reconcile()
			iid := e.entry45().Issue
			e.gl.SetLabels(iid, "agent::ready")
			e.reconcile()
			e.reconcile()
			name := e.taskOf(iid)
			e.patchStatus(name, func(s *aiv1.AgentTaskStatus) {
				s.Run.NeedsInputCause = aiv1.NeedsInputDependencyHold
				s.Run.Dependency = &aiv1.DependencyRunReport{OwnLines: 400, HoldReason: reason}
			})
			e.gl.SetLabels(iid, "agent::needs-input")
			e.reconcile()
			en := e.entry45()
			if en.Handover != aiv1.HandoverWaiting || en.WaitingReason != reason || en.WaitingSince == nil || en.Issue != iid {
				t.Fatalf("held fix: %+v", en)
			}
			if it := e.looseItem(iid); finished(it) {
				t.Fatalf("the issue stays in the queue: %+v", it)
			}
			e.reconcile()
			if got := e.entry45(); !got.WaitingSince.Equal(en.WaitingSince) {
				t.Fatalf("waiting since moved: %+v", got)
			}
			// The owner lets it go on: the next run has no hold.
			e.patchStatus(name, func(s *aiv1.AgentTaskStatus) { s.Run.NeedsInputCause = "" })
			e.gl.SetLabels(iid, "agent::working")
			e.reconcile()
			if en := e.entry45(); en.Handover != aiv1.HandoverQueued || en.WaitingReason != "" || en.WaitingSince != nil {
				t.Fatalf("lifted hold: %+v", en)
			}
		})
	}
}

package controller

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

// renovateUsage answers an "/agent renovate" comment with words it does not
// know.
func renovateUsage(prefix string) string {
	return fmt.Sprintf("🤖 `%[1]s renovate` checks the Renovate merge requests, `%[1]s renovate go !N` hands !N to the "+
		"loose issues queue, `%[1]s renovate close !N` closes it.", prefix)
}

// renovateNoteAction reads the words after "renovate" in a comment: none is
// the check (action empty), "go !N" or "close !N" an action on !N. ok is
// false for anything else.
func renovateNoteAction(words []string) (action string, mr int64, ok bool) {
	if len(words) == 0 {
		return "", 0, true
	}
	if len(words) != 2 || !strings.HasPrefix(words[1], "!") {
		return "", 0, false
	}
	action = strings.ToLower(words[0])
	mr, err := strconv.ParseInt(words[1][1:], 10, 64)
	if err != nil || mr <= 0 || action != "go" && action != "close" {
		return "", 0, false
	}
	return action, mr, true
}

// renovateAction applies an owner's action ("go", "close" or "dismiss") to
// the entry of !mr and returns the reply. who names the owner (@name, or
// the Desk name), from where it came ("GitLab" or "the Desk"). An error
// leaves the command to the next poll.
func (ph dependenciesPhase) renovateAction(ctx context.Context, action string, mr int64, who, from string) (string, error) {
	task := ph.depsTask
	i := -1
	if st := task.Status.Dependencies; st != nil {
		i = slices.IndexFunc(st.Entries, func(e aiv1.DependencyEntry) bool { return e.MR == mr })
	}
	if i < 0 || task.Status.Dependencies.Entries[i].State == aiv1.DependencyLeft {
		return fmt.Sprintf("!%d is not an open Renovate merge request of the Dependencies task.", mr), nil
	}
	orig := task.DeepCopy()
	e := &task.Status.Dependencies.Entries[i]
	var reply string
	var err error
	switch action {
	case "go":
		reply, err = ph.goAhead(ctx, e, who)
	case "close":
		reply, err = ph.closeDependency(ctx, e, who, from)
	case "dismiss":
		now := metav1.NewTime(ph.r.now())
		e.DismissedAt = &now
		reply = fmt.Sprintf("!%d is dismissed from the Inbox.", mr)
	}
	if err != nil {
		return "", err
	}
	if !equality.Semantic.DeepEqual(orig.Status.Dependencies.Entries[i], *e) {
		err = ph.saveDeps(ctx, orig, "dependencies."+action)
	}
	return reply, err
}

// goAhead hands e to the loose issues queue for owner who, whatever its
// verdict (Decision 6). A merge request already handed over is pointed to
// its issue (D968-P2).
func (ph dependenciesPhase) goAhead(ctx context.Context, e *aiv1.DependencyEntry, who string) (string, error) {
	switch {
	case !ph.spec.LooseIssues.Enabled:
		return needsQueue + ".", nil
	case e.Issue != 0 && e.HandedOver != nil && (e.Handover == aiv1.HandoverQueued || e.Handover == aiv1.HandoverWaiting):
		return fmt.Sprintf("!%d is handed over as #%d already; use `%s resume #%d` to go on.", e.MR, e.Issue, ph.prefix, e.Issue), nil
	case e.Handover != "" && e.Handover != aiv1.HandoverWaiting:
		return fmt.Sprintf("!%d is %s already.", e.MR, e.Handover), nil
	case e.State != aiv1.DependencyAssessed || e.AssessedSHA == "" || e.AssessedSHA != e.HeadSHA:
		return fmt.Sprintf("!%d's head is not assessed yet: try again once its assessment is posted.", e.MR), nil
	}
	refusal, err := ph.handOver(ctx, e, who)
	if err != nil {
		return "", err
	}
	if refusal != "" {
		ph.waitDependency(e, inertLine(refusal, 299))
		return fmt.Sprintf("!%d could not be taken into the loose issues queue as #%d: %s", e.MR, e.Issue, refusal), nil
	}
	return fmt.Sprintf("!%d is handed to the loose issues queue as #%d, accepted by %s.", e.MR, e.Issue, who), nil
}

// closeDependency closes Renovate's merge request of e for owner who with a
// note naming them, and records it as closed. It refuses one whose fix is in
// the queue (D968-P3) and one the matching rule does not accept.
func (ph dependenciesPhase) closeDependency(ctx context.Context, e *aiv1.DependencyEntry, who, from string) (string, error) {
	if e.Issue != 0 {
		if _, it := ph.queueItem(e.Issue); it != nil {
			return fmt.Sprintf("!%d's fix is in the loose issues queue as #%d: drop it from the queue first.", e.MR, e.Issue), nil
		}
	}
	glProject := ph.spec.GitLab.Project
	mr, err := ph.gl.GetMergeRequest(ctx, glProject, e.MR)
	if err != nil {
		return "", fmt.Errorf("reading !%d: %w", e.MR, err)
	}
	if mr.State != "opened" || !dependencyMR(ph.spec.DependencyUpdates, *mr) {
		return fmt.Sprintf("!%d is not an open Renovate merge request.", e.MR), nil
	}
	notes, err := ph.gl.ListMergeRequestNotes(ctx, glProject, e.MR)
	if err != nil {
		return "", fmt.Errorf("listing the notes of !%d: %w", e.MR, err)
	}
	// A retry after a failed close adopts the note it posted.
	mark, bot := marker.DependencyClosed(mr.SHA), ph.project.Status.BotUserID
	if !slices.ContainsFunc(notes, func(nt gitlab.Note) bool {
		return bot != 0 && nt.Author.ID == bot && !nt.System && strings.Contains(nt.Body, mark)
	}) {
		text := fmt.Sprintf("Closed by %s from %s: Renovate will ignore this version.\n\n%s", who, from, mark)
		if _, err := ph.gl.CreateMergeRequestNote(ctx, glProject, e.MR, text); err != nil {
			return "", fmt.Errorf("posting the close note on !%d: %w", e.MR, err)
		}
	}
	if _, err := ph.gl.UpdateMergeRequest(ctx, glProject, e.MR, gitlab.UpdateMergeRequestOptions{StateEvent: "close"}); err != nil {
		return "", fmt.Errorf("closing !%d: %w", e.MR, err)
	}
	e.Handover, e.ClosedBy, e.WaitingReason, e.WaitingSince = aiv1.HandoverClosed, who, "", nil
	log.FromContext(ctx).Info("dependency update closed by an owner", "mr", e.MR, "by", who)
	return fmt.Sprintf("!%d is closed: Renovate will ignore this version.", e.MR), nil
}

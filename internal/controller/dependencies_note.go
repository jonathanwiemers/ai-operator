package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
)

// verdictHeadings are the note headings of the verdicts.
var verdictHeadings = map[aiv1.DependencyVerdict]string{
	aiv1.VerdictHarmless:      "✅ Harmless",
	aiv1.VerdictSameBehaviour: "🛠️ Same behaviour",
	aiv1.VerdictRisky:         "⚠️ Risky",
	aiv1.VerdictNotSensible:   "🚫 Doesn't make sense",
}

// postAssessmentNotes posts one note per assessed head on its merge
// request. A marker note of the bot for the head is adopted instead, so a
// crash between posting and saving does not post twice. Old notes are
// never edited: a new head gets a note of its own.
func (p *projectPoll) postAssessmentNotes(ctx context.Context) error {
	task := p.depsTask
	if task.Status.Dependencies == nil {
		return nil
	}
	orig := task.DeepCopy()
	var errs []error
	for i := range task.Status.Dependencies.Entries {
		e := &task.Status.Dependencies.Entries[i]
		if e.State != aiv1.DependencyAssessed || e.NoteID != 0 || e.AssessedSHA != e.HeadSHA || e.HeadSHA == "" {
			continue
		}
		id, err := p.assessmentNote(ctx, *e)
		if err != nil {
			errs = append(errs, fmt.Errorf("!%d: %w", e.MR, err))
			continue
		}
		e.NoteID = id
	}
	if !slices.EqualFunc(orig.Status.Dependencies.Entries, task.Status.Dependencies.Entries,
		func(a, b aiv1.DependencyEntry) bool { return a.NoteID == b.NoteID }) {
		if err := p.saveDeps(ctx, orig, "dependencies.notes"); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// assessmentNote finds the bot's note for e's head or posts it, and returns
// its ID.
func (p *projectPoll) assessmentNote(ctx context.Context, e aiv1.DependencyEntry) (int64, error) {
	notes, err := p.gl.ListMergeRequestNotes(ctx, p.spec.GitLab.Project, e.MR)
	if err != nil {
		return 0, fmt.Errorf("listing notes: %w", err)
	}
	mark := marker.DependencyAssessment(e.HeadSHA)
	bot := p.project.Status.BotUserID
	if i := slices.IndexFunc(notes, func(n gitlab.Note) bool {
		return bot != 0 && n.Author.ID == bot && !n.System && strings.Contains(n.Body, mark)
	}); i >= 0 {
		return notes[i].ID, nil
	}
	n, err := p.gl.CreateMergeRequestNote(ctx, p.spec.GitLab.Project, e.MR, renderDependencyNote(e))
	if err != nil {
		return 0, fmt.Errorf("posting the assessment: %w", err)
	}
	log.FromContext(ctx).Info("assessment posted", "mr", e.MR, "verdict", e.Verdict, "note", n.ID)
	return n.ID, nil
}

// renderDependencyNote is the assessment note of e: the verdict, the three
// answers, the extra bumps, the estimate and the cost, and the marker.
// Agent text is made inert.
func renderDependencyNote(e aiv1.DependencyEntry) string {
	var b strings.Builder
	writeAssessment(&b, e)
	cost := "unknown"
	if e.CostUSD != "" {
		cost = "$" + e.CostUSD
	}
	fmt.Fprintf(&b, "Estimated lines of a fix: %d · Cost: %s\n\n%s\n", e.EstimatedLines, cost, marker.DependencyAssessment(e.HeadSHA))
	return b.String()
}

// writeAssessment writes e's verdict heading, the three answers and the
// extra bumps to b. Agent text is made inert.
func writeAssessment(b *strings.Builder, e aiv1.DependencyEntry) {
	heading := verdictHeadings[e.Verdict]
	if heading == "" {
		heading = string(e.Verdict)
	}
	fmt.Fprintf(b, "### %s\n\nAssessment of `%s`.\n\n", heading, short(e.HeadSHA))
	for _, qa := range [][2]string{
		{"Does the update make sense?", e.Answers.Sense},
		{"Is it harmless, or does it need a code change that keeps the behaviour the same?", e.Answers.Behaviour},
		{"If other dependencies must move too, is that feasible?", e.Answers.Feasibility},
	} {
		answer := notify.Inert(qa[1])
		if answer == "" {
			answer = "_No answer._"
		}
		fmt.Fprintf(b, "**%s**\n\n%s\n\n", qa[0], answer)
	}
	if len(e.ExtraBumps) > 0 {
		b.WriteString("**Extra bumps**\n\n")
		for _, x := range e.ExtraBumps {
			fmt.Fprintf(b, "- %s %s → %s", notify.Inert(x.Name), notify.Inert(x.From), notify.Inert(x.To))
			if x.MR != 0 {
				fmt.Fprintf(b, " (!%d)", x.MR)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
}

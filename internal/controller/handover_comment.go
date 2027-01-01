package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/desklink"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// The hand-over comment is the one message to the owners about a problem: once
// per hand-over, on the tracking issue, with what is wrong, why, what was tried
// and the ways to fix it. While the hand-over lasts, a newer text replaces it.

// recentNotes is how many comments are searched for one that was posted but
// not recorded.
const recentNotes = 100

// tellOwners posts the comment of every problem of rec that is due
// (problem.Due), and edits one whose text has changed. The comment goes first,
// its URL is recorded after: a failed one is tried again on the next poll.
func (r *AgentProjectReconciler) tellOwners(ctx context.Context, gl gitlab.API, project *aiv1.AgentProject, rec problemRecord) error {
	ap := rec.st.Status.Autopilot
	if ap == nil || ap.TrackingIssueIID == 0 {
		return nil
	}
	n := promptNote{gl: gl, project: rec.spec.GitLab.Project, iid: ap.TrackingIssueIID}
	var errs []error
	for _, e := range slices.Clone(rec.st.Status.Problems) {
		if !problem.Due(e, rec.now.Time) || e.HandedOverFor == aiv1.HandOverToDo { // they chose to do it
			continue
		}
		if err := r.tellOwnersOf(ctx, n, project.Status.BotUserID, rec, e); err != nil {
			errs = append(errs, fmt.Errorf("telling the owners of the problem of #%d of %s: %w", e.IssueIID, rec.st.Name, err))
		}
	}
	return errors.Join(errs...)
}

// tellOwnersOf is tellOwners for problem e, with its comments at n.
func (r *AgentProjectReconciler) tellOwnersOf(ctx context.Context, n promptNote, bot int64, rec problemRecord, e aiv1.ProblemStatus) error {
	body := rec.handOverBody(r.DeskURL, e)
	url, hash := e.NoteURL, hashString(body)
	switch {
	case url == "":
		notes, err := n.gl.ListIssueNotesNewest(ctx, n.project, n.iid, recentNotes)
		if err != nil {
			return err
		}
		id := botNote(notes, bot, handOverMarker(e))
		if id != 0 {
			hash = "" // it may show an older text: the next poll edits it
		} else {
			note, err := n.create(ctx, rec.handOverMention(e)+body)
			if err != nil {
				return err
			}
			id = note.ID
		}
		url = n.url(rec.spec, id)
	case e.NoteHash != hash:
		// An edit carries no mention: GitLab would notify again. A comment that
		// is gone, or on an earlier tracking issue, stays as it is.
		if id := n.noteID(rec.spec, url); id != 0 {
			if err := n.update(ctx, id, body); err != nil && !gitlab.IsNotFound(err) {
				return err
			}
		}
	default:
		return nil
	}
	return r.patchTaskStatus(ctx, rec.st, func(s *aiv1.AgentTaskStatus) error {
		for i := range s.Problems {
			if q := &s.Problems[i]; q.IssueIID == e.IssueIID && q.HandedOverAt.Equal(e.HandedOverAt) {
				q.NoteURL, q.NoteHash = url, hash
			}
		}
		return nil
	})
}

var noteAnchor = regexp.MustCompile(`#note_(\d+)$`)

// noteID is the id of the comment at url, 0 when it is not one of n's.
func (n promptNote) noteID(spec aiv1.AgentProjectSpec, url string) int64 {
	m := noteAnchor.FindStringSubmatch(url)
	if m == nil {
		return 0
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || n.url(spec, id) != url {
		return 0
	}
	return id
}

// handOverMarker finds the comment of e's hand-over again.
func handOverMarker(e aiv1.ProblemStatus) string {
	return fmt.Sprintf("<!-- ai-operator:handover=%d/%d -->", e.IssueIID, e.HandedOverAt.Unix())
}

// handOverMention mentions the owners at the start of the comment of e's
// hand-over, where no text of the model can hide it, if notify.events wants it
// and no question of its agent did.
func (p problemRecord) handOverMention(e aiv1.ProblemStatus) string {
	if !p.spec.Notify.Wants(aiv1.NotifyAutopilotPaused) || p.questionMentioned(e) {
		return ""
	}
	if m := strings.TrimSpace(notify.Mention(p.st.Spec.Owners)); m != "" {
		return m + "\n\n"
	}
	return ""
}

// openTag matches a "<" that can start an HTML tag.
var openTag = regexp.MustCompile("<([A-Za-z/!?])")

// noTags keeps s, which is inert, from opening HTML that swallows the rest of
// the comment. A zero-width space also reads well in a code span.
func noTags(s string) string { return openTag.ReplaceAllString(s, "<\u200b$1") }

// plainLine is untrusted s on one line of the comment.
func plainLine(s string, n int) string { return noTags(inertLine(s, n)) }

// questionMentioned reports whether the comment of an open question of e's agent
// mentioned the owners for this hand-over: not before they last acted.
func (p problemRecord) questionMentioned(e aiv1.ProblemStatus) bool {
	t := p.tasks[e.IssueIID]
	return t != nil && slices.ContainsFunc(openQuestions(t), func(q aiv1.Prompt) bool {
		return !q.Quiet && q.PostedNoteID != 0 && q.AnswerAt == nil && (e.OwnerActedAt == nil || !q.PostedAt.Before(e.OwnerActedAt))
	})
}

// handOverBody is the comment of e's hand-over without the mention. Its texts
// are the model's, or quote errors: inert.
func (p problemRecord) handOverBody(deskURL string, e aiv1.ProblemStatus) string {
	s := cmp.Or(e.Summary, &aiv1.ProblemSummary{})
	var b strings.Builder
	about := "The milestone"
	switch {
	case e.IssueIID != 0:
		about = fmt.Sprintf("#%d", e.IssueIID)
	case p.st.Spec.Type == aiv1.TaskTypeQueue:
		about = "The loose issues queue"
	}
	fmt.Fprintf(&b, "🤖 🙋 **%s needs an owner.** %s", about, plainLine(s.What, 4*aiv1.MaxProblemWhat))
	if why := notify.Inert(s.Why); why != "" {
		// Quoted: a code block it leaves open ends with the quote.
		b.WriteString("\n\n**Why:**\n\n" + quote(noTags(why)))
	}
	switch s.Confidence {
	case aiv1.ProblemLikely:
		b.WriteString("\n\n_This is the likely cause. It is not certain._")
	case aiv1.ProblemUnknown:
		b.WriteString("\n\n_The cause is not certain._")
	}
	for i, ev := range s.Evidence {
		if i == 0 {
			b.WriteString("\n\n**Evidence:**\n")
		}
		b.WriteString("\n- " + plainLine(ev.Text, 4*aiv1.MaxProblemEvidenceText))
		if ev.URL != "" {
			b.WriteString(" (" + plainLine(ev.URL, 500) + ")")
		}
	}
	b.WriteString("\n\n**Why you are asked:** " + p.whyAsked(e))
	if l := plainLine(s.Limits, 4*aiv1.MaxProblemLimits); l != "" {
		b.WriteString(" " + l)
	}
	t := p.triesOf(e)
	for i, line := range triedLines(t, tryOver(p.spec, p.st, p.tasks[e.IssueIID], t, e.IssueIID, e.Kind, p.now.Time)) {
		if i == 0 {
			b.WriteString("\n\n**Already tried** by the pilot:\n")
		}
		b.WriteString("\n- " + plainLine(line, maxTriedText))
	}
	for i, f := range s.Fixes {
		if i == 0 {
			b.WriteString("\n\n**Ways to fix it** (comment a command here, unless its line names another place):\n")
		}
		b.WriteString("\n- " + p.fixLine(f))
	}
	b.WriteString("\n\n" + p.handOverLinks(deskURL, e) + "\n\n" + handOverMarker(e))
	return b.String()
}

// whyAsked says why e was handed over.
func (p problemRecord) whyAsked(e aiv1.ProblemStatus) string {
	switch after := p.spec.Pilot.EscalateAfterOf(); e.HandedOverFor {
	case aiv1.HandOverTriesUsed:
		return "The pilot has no tries left."
	case aiv1.HandOverOwnersChoice:
		return "Only an owner may choose how it goes on."
	case aiv1.HandOverPilotUnavailable:
		return "The pilot cannot work on it."
	case aiv1.HandOverNoProgress:
		if after > 0 {
			return "Nothing moved for " + aiv1.ShowDuration(after) + "."
		}
	}
	return "Nothing moves any more."
}

// fixLine is fix f with its command, or the answer that chooses it and the
// steps of one that is done by hand.
func (p problemRecord) fixLine(f aiv1.ProblemFix) string {
	line := plainLine(f.Text, 4*aiv1.MaxProblemFixText)
	if f.Command != "" {
		// As it is, to be copied: in a code span nothing of it is a mention.
		line += ": `" + strings.NewReplacer("`", "", "\n", " ").Replace(f.Command) + "`"
	}
	if f.PromptID == "" {
		return line
	}
	line += fmt.Sprintf(": answer **%s** with **%s**", f.PromptID, f.OptionID)
	for _, q := range p.st.Status.Prompts {
		if o := q.Option(f.OptionID); q.ID == f.PromptID && o != nil {
			line += noTags(byHand(*o))
		}
	}
	return line
}

// handOverLinks point to e in the Desk and to the open prompts about it.
func (p problemRecord) handOverLinks(deskURL string, e aiv1.ProblemStatus) string {
	links := []string{"See it in the Desk"}
	if u := desklink.Problem(deskURL, p.st, e.IssueIID); u != "" {
		links[0] = "[See it in the Desk](" + u + ")"
	}
	for _, q := range p.openPrompts(e) {
		holder := p.st
		if q.Source.Kind == aiv1.PromptNeedsInput {
			holder = p.tasks[e.IssueIID]
		}
		if u := cmp.Or(q.PostedNoteURL, desklink.Prompt(deskURL, holder, q.ID)); u != "" {
			links = append(links, fmt.Sprintf("[Answer %s](%s)", q.ID, u))
		} else {
			links = append(links, "Answer "+q.ID)
		}
	}
	return strings.Join(links, " · ")
}

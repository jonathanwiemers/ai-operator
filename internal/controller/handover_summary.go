package controller

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// The owners read the pilot's explanation of a problem that is handed over to
// them. One is there when an assessment wrote it since the last progress; else
// the pilot is woken once per hand-over to write it. That answer is for the
// owners: nothing of it runs without one.

// explainPrefix starts the key of the event that asks for the explanation,
// followed by the issue, the time of the hand-over (explainKey) and, like the
// key of a stuck event, the head.
const explainPrefix = "explain/"

// explainKey is the part of the key that names e's hand-over: one event for it.
func explainKey(e aiv1.ProblemStatus) string {
	return fmt.Sprintf("%s%d/%d/", explainPrefix, e.IssueIID, e.HandedOverAt.Unix())
}

// explainSource reports whether source is the answer to such an event.
func explainSource(source string) bool { return strings.HasPrefix(source, "event/"+explainPrefix) }

// explainEvents are the events that ask pilot coord to explain the problems of
// st that are handed over without a summary of it. None while another event
// about the problem (of events, those of this poll, or handed over before)
// is not assessed or its summary not taken: that is the explanation. red is the
// issue of the red default branch if st drives it, else 0.
func explainEvents(spec aiv1.AgentProjectSpec, st, coord *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, events []aiv1.PilotEvent, red int64, now metav1.Time) []aiv1.PilotEvent {
	rec := problemRecord{spec: spec, st: st, pilot: coord, tasks: tasks, tries: pilotTries(coord), redIssue: red, lane: red != 0, now: now}
	ps := cmp.Or(coord.Status.Pilot, &aiv1.PilotStatus{})
	open := rec.open()
	var out []aiv1.PilotEvent
	for _, e := range st.Status.Problems {
		if e.HandedOverAt == nil || rec.handOver(e) == "" { // this poll takes it back
			continue
		}
		had := slices.Clone(ps.Events)
		for _, ev := range coord.Spec.Source.PilotEvents {
			had = append(had, ev.Key)
		}
		if i := slices.IndexFunc(had, func(k string) bool { return strings.HasPrefix(k, explainKey(e)) }); i >= 0 {
			// It holds as long as the hand-over, so its key is not forgotten.
			out = append(out, aiv1.PilotEvent{Key: had[i], IssueIID: e.IssueIID, LastLook: true})
			continue
		}
		looksAt := func(ev aiv1.PilotEvent) bool { return rec.eventAbout(e, ev.IssueIID, ev.Key) }
		if !problem.NeedsPilot(e) || !slices.Contains(open, e.IssueIID) || rec.noProblem(e.IssueIID, true) || rec.noPilot(e) ||
			slices.ContainsFunc(events, func(ev aiv1.PilotEvent) bool { return !slices.Contains(had, ev.Key) && looksAt(ev) }) ||
			slices.ContainsFunc(coord.Spec.Source.PilotEvents, func(ev aiv1.PilotEvent) bool {
				return ev.Request > coord.Status.Run.ObservedRunRequest && looksAt(ev)
			}) ||
			slices.ContainsFunc(ps.Summaries, func(s aiv1.PilotSummary) bool { return rec.eventAbout(e, s.IssueIID, s.EventKey) }) {
			continue
		}
		out = append(out, rec.explainEvent(e))
	}
	return out
}

// handOverTexts say why a problem is handed over, for the pilot.
var handOverTexts = map[aiv1.HandOverReason]string{
	aiv1.HandOverTriesUsed:    "no try is left",
	aiv1.HandOverOwnersChoice: "only an owner may choose the way out",
	aiv1.HandOverNoProgress:   "nothing has moved for a while",
}

// explainEvent is the event that asks for the explanation of e, with what the
// operator knows about it.
func (p problemRecord) explainEvent(e aiv1.ProblemStatus) aiv1.PilotEvent {
	ev := aiv1.PilotEvent{Key: explainKey(e), IssueIID: e.IssueIID, LastLook: true}
	what := "the milestone"
	switch {
	case p.isRed(e.IssueIID) && e.Kind == string(aiv1.PauseMainRed):
		what = fmt.Sprintf("the red default branch (#%d)", e.IssueIID)
	case e.IssueIID != 0:
		what = fmt.Sprintf("#%d", e.IssueIID)
	case p.st.Spec.Type == aiv1.TaskTypeQueue:
		what = "the loose issues queue"
	}
	if t := p.tasks[e.IssueIID]; t != nil {
		ev.Key += t.Status.Run.PushedSHA
		if ci := t.Status.CI; ci != nil && (ci.State == aiv1.CIStateFailed || ci.State == aiv1.CIStateBaseFailing) {
			ev.PipelineID = ci.PipelineID
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The problem of %s (%s) is handed over to the owners: %s. Explain it to them; nothing you recommend runs without an owner.",
		what, e.Kind, handOverTexts[e.HandedOverFor])
	if s := e.Summary; s != nil {
		fmt.Fprintf(&b, "\n\nWhat the operator knows: %s %s", s.What, s.Why)
		for i, f := range s.Fixes {
			if i == 0 {
				b.WriteString("\n\nWays out it knows:\n")
			}
			b.WriteString("\n- " + f.Text)
			if f.Command != "" {
				fmt.Fprintf(&b, " (`%s`)", f.Command)
			}
		}
	}
	ev.Text = b.String()
	t := p.triesOf(e)
	ev.Tried = triedLines(t, tryOver(p.spec, p.st, p.tasks[e.IssueIID], t, e.IssueIID, e.Kind, p.now.Time))
	return ev
}

// eventAbout reports whether the event of key on issue iid is about problem e.
// A spend heads-up or a re-review is only when nothing else is wrong with it.
func (p problemRecord) eventAbout(e aiv1.ProblemStatus, iid int64, key string) bool {
	if (strings.HasPrefix(key, rereviewPrefix) || strings.HasPrefix(key, budgetAlertPrefix)) && p.troubled(e.IssueIID) {
		return false
	}
	q := aiv1.Prompt{Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: iid, Key: "event/" + key}}
	if aiv1.MainHealthEvent(aiv1.PilotEvent{Key: key}) {
		q.Source.Kind = aiv1.PromptMainHealth
	}
	return problem.About(e, q)
}

// troubled reports whether something is wrong with iid besides an open prompt:
// a hold, a pause, a block or a stall.
func (p problemRecord) troubled(iid int64) bool {
	ap, t := p.st.Status.Autopilot, p.tasks[iid]
	return heldItem(ap, iid) != nil || ap.Phase == aiv1.AutopilotPaused && aiv1.ProblemIssue(ap) == iid ||
		t != nil && (t.Status.Blocked != nil || isStalled(t))
}

// pilotSummary is the pilot's newest explanation of e, nil without one that
// still holds: the one of the last poll's entry was, or one the pilot wrote
// since. news: something changed on e in this poll; answered is the newest
// answer about it. Work that only goes on does not make a summary old.
func (p problemRecord) pilotSummary(e, was aiv1.ProblemStatus, news bool, answered metav1.Time) *aiv1.ProblemSummary {
	if news {
		return nil
	}
	var newest *aiv1.ProblemSummary
	take := func(s *aiv1.ProblemSummary) {
		if s != nil && s.By == aiv1.SummaryByPilot && !s.At.Before(&answered) && (e.OwnerActedAt == nil || !s.At.Before(e.OwnerActedAt)) &&
			(newest == nil || !s.At.Before(&newest.At)) {
			newest = s.DeepCopy()
		}
	}
	take(was.Summary)
	if p.pilot != nil && p.pilot.Status.Pilot != nil {
		for _, s := range p.pilot.Status.Pilot.Summaries {
			if p.eventAbout(e, s.IssueIID, s.EventKey) && !s.Summary.At.Before(&was.LastProgressAt) {
				take(&s.Summary)
			}
		}
	}
	return newest
}

// promptFixes are the ways out of e that the newest open prompt about it
// offers, the recommended one first; none without a prompt.
func (p problemRecord) promptFixes(e aiv1.ProblemStatus) []aiv1.ProblemFix {
	var out []aiv1.ProblemFix
	for _, q := range slices.Backward(p.st.Status.Prompts) {
		if q.State.Closed() || !problem.About(e, q) {
			continue
		}
		for _, o := range q.Options {
			if o.DoesNothing() {
				continue
			}
			f := aiv1.ProblemFix{Text: notify.Inert(o.Label), PromptID: q.ID, OptionID: o.ID}
			if o.Recommended {
				out = slices.Insert(out, 0, f)
			} else {
				out = append(out, f)
			}
		}
		break
	}
	return out
}

// explainFailed reports whether the run that was to explain e's hand-over
// failed.
func (p problemRecord) explainFailed(e aiv1.ProblemStatus) bool {
	if p.pilot == nil || p.pilot.RunPending() || p.pilot.Status.Run.LastResult != aiv1.RunResultFailed {
		return false
	}
	return slices.ContainsFunc(p.pilot.Spec.Source.PilotEvents, func(ev aiv1.PilotEvent) bool {
		return ev.Request == p.pilot.Status.Run.ObservedRunRequest && strings.HasPrefix(ev.Key, explainKey(e))
	})
}

// dropSummaries removes the summaries taken from the status of pilot: the
// entries have them, or their problem is gone. One written since stays.
func (r *AgentProjectReconciler) dropSummaries(ctx context.Context, pilot *aiv1.AgentTask, taken []aiv1.PilotSummary) error {
	if len(taken) == 0 {
		return nil
	}
	return client.IgnoreNotFound(r.patchTaskStatus(ctx, pilot, func(s *aiv1.AgentTaskStatus) error {
		if s.Pilot != nil {
			s.Pilot.Summaries = slices.DeleteFunc(s.Pilot.Summaries, func(q aiv1.PilotSummary) bool {
				return slices.ContainsFunc(taken, func(t aiv1.PilotSummary) bool {
					return t.IssueIID == q.IssueIID && t.EventKey == q.EventKey && t.At.Equal(&q.At)
				})
			})
		}
		return nil
	}))
}

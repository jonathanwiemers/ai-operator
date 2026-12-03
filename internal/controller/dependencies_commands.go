package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

const (
	dependenciesOff = "Dependency updates are off for this project: set `spec.dependencyUpdates.enabled` " +
		"to check its Renovate merge requests."
	notOwnerDependenciesDesk = "Only the owner subjects of the loose issues queue (`looseIssues.ownerSubjects`) " +
		"can check and act on the Renovate merge requests."
)

// renovateCommand reports whether n is an "/agent renovate" comment. Only
// the Dependencies task answers it, so the other command handlers skip it.
func renovateCommand(n gitlab.Note, botID int64, prefix string) bool {
	if !IsCommand(n, botID, prefix) {
		return false
	}
	f := commandFields(n.Body, prefix)
	return len(f) > 0 && strings.EqualFold(strings.TrimSuffix(f[0], ":"), "renovate")
}

// commandFields are the words of a command comment after its prefix.
func commandFields(body, prefix string) []string {
	return strings.Fields(strings.TrimLeft(strings.TrimSpace(body)[len(prefix):], ": \t"))
}

// renovateWords are the words after "renovate" of a renovate comment.
func renovateWords(body, prefix string) []string {
	return commandFields(body, prefix)[1:]
}

// renovateReply is the answer to a Renovate check that found c.
func renovateReply(c dependencyCheck) string {
	if c.Open == 0 {
		return "Renovate check: no open Renovate merge requests."
	}
	heads := fmt.Sprintf("%d with new heads", c.NewHead)
	if c.NewHead == 1 {
		heads = "1 with a new head"
	}
	return fmt.Sprintf("Renovate check: %d open, %d new, %s.", c.Open, c.New, heads)
}

// notOwnerDependencies answers an "/agent renovate" by someone who is not
// one of owners.
func notOwnerDependencies(prefix string, owners []string) string {
	text := fmt.Sprintf("🤖 Only the owners of the loose issues queue (`looseIssues.owners`, else `notify.users`) can run `%s renovate`", prefix)
	if len(owners) == 0 {
		return text + ", and it has none."
	}
	return text + ": @" + strings.Join(owners, ", @") + "."
}

// renovateCommands answers the "/agent renovate" comments newer than the
// Dependencies task's watermark, on the issues note deliveries named and on
// the loose issues queue's tracking issue, and the task's Desk commands. A
// project with dependencyUpdates off only says so, on the delivered issues.
// It reports whether it listed the merge requests.
func (ph dependenciesPhase) renovateCommands(ctx context.Context) (bool, error) {
	listed := false
	var found dependencyCheck
	check := func() (dependencyCheck, error) {
		if listed {
			return found, nil
		}
		c, err := ph.checkDependencies(ctx)
		if err == nil {
			listed, found = true, c
		}
		return c, err
	}
	notes, iids, failed, errs := ph.renovateNotes(ctx)
	task := ph.depsTask
	var mark int64
	if task != nil && task.Status.Dependencies != nil {
		mark = task.Status.Dependencies.LastCommandNoteID
	}
	start, listErrs := mark, len(errs)
	if len(failed) > 0 && task != nil {
		// Its comments may be older than the others: none moves the mark.
		notes, failed = nil, iids
	}
	for i, n := range notes {
		if n.ID <= mark {
			continue
		}
		switch {
		case ph.gate.desk:
			ph.gate.deny(ctx, n, nil, ph.r.deskLink(ph.spec, n.issue, 0, task, nil))
		case task == nil:
			ph.r.rejectNote(ctx, ph.gl, ph.project, ph.spec, n, "🤖 "+dependenciesOff)
		default:
			ok, err := ph.gate.isOwner(ctx, n.Author.ID, task.Spec.Owners)
			if err != nil {
				errs = append(errs, err)
				break
			}
			if !ok {
				ph.r.rejectNote(ctx, ph.gl, ph.project, ph.spec, n, notOwnerDependencies(ph.prefix, task.Spec.Owners))
				break
			}
			action, mr, valid := renovateNoteAction(renovateWords(n.Body, ph.prefix))
			reply := renovateUsage(ph.prefix)
			switch {
			case !valid:
			case action != "":
				reply, err = ph.renovateAction(ctx, action, mr, "@"+n.Author.Username, "GitLab")
				reply = "🤖 " + reply
			default:
				var c dependencyCheck
				c, err = check()
				reply = "🤖 " + renovateReply(c)
			}
			if err == nil {
				err = ph.r.replyPerNote(ctx, ph.gl, ph.project, ph.spec, n, reply)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("answering /agent renovate on #%d: %w", n.issue, err))
			}
		}
		if len(errs) > listErrs && task != nil {
			for _, rest := range notes[i:] {
				failed = append(failed, rest.issue)
			}
			break // Tried again on the next poll, from this comment on.
		}
		mark = n.ID
	}
	defer func() { ph.renovateAgain(failed) }()
	if task == nil {
		return listed, errors.Join(errs...)
	}
	if mark != start {
		orig := task.DeepCopy()
		if task.Status.Dependencies == nil {
			task.Status.Dependencies = &aiv1.DependenciesStatus{}
		}
		task.Status.Dependencies.LastCommandNoteID = mark
		if err := ph.r.writeFailed(ctx, task, "dependencies.commands", ph.r.Status().Patch(ctx, task, client.MergeFrom(orig))); err != nil {
			errs, failed = append(errs, err), iids
		}
	}
	errs = append(errs, ph.renovateChatCommands(ctx, check))
	return listed, errors.Join(errs...)
}

// renovateNotes reads the "/agent renovate" comments of the issues note
// deliveries named since the last poll (taken, so read once) and of the
// queue's tracking issue the poll read, in ID order.
func (ph dependenciesPhase) renovateNotes(ctx context.Context) (notes []pilotNote, iids, failed []int64, errs []error) {
	if ph.r.Deliveries != nil {
		iids = ph.r.Deliveries.TakeRenovateNotes(types.NamespacedName{Namespace: ph.project.Namespace, Name: ph.project.Name})
	}
	var all []pilotNote
	var tracking int64
	if qt := ph.queueTask; ph.depsTask != nil && qt != nil && qt.Status.Autopilot != nil {
		tracking = qt.Status.Autopilot.TrackingIssueIID
		for _, n := range ph.queueNotes {
			all = append(all, pilotNote{Note: n, issue: tracking})
		}
	}
	for _, iid := range iids {
		if iid == tracking {
			continue
		}
		notes, err := ph.gl.ListIssueNotes(ctx, ph.spec.GitLab.Project, iid)
		if err != nil {
			errs = append(errs, fmt.Errorf("listing notes of issue #%d: %w", iid, err))
			failed = append(failed, iid)
			continue
		}
		for _, n := range notes {
			all = append(all, pilotNote{Note: n, issue: iid})
		}
	}
	all = slices.DeleteFunc(all, func(n pilotNote) bool { return !renovateCommand(n.Note, ph.project.Status.BotUserID, ph.prefix) })
	slices.SortFunc(all, func(a, b pilotNote) int { return cmp.Compare(a.ID, b.ID) })
	return all, iids, failed, errs
}

// renovateAgain records the delivered issues iids again, so the next poll
// reads the commands this one could not answer. The tracking issue is read
// on every poll anyway.
func (ph dependenciesPhase) renovateAgain(iids []int64) {
	if ph.r.Deliveries == nil {
		return
	}
	for _, iid := range iids {
		ph.r.Deliveries.RecordRenovateNote(types.NamespacedName{Namespace: ph.project.Namespace, Name: ph.project.Name}, iid)
	}
}

// renovateChatCommands answers the Desk commands on the Dependencies task
// newer than its LastChatCommandID, from its owner subjects only, like the
// queue's (looseChatCommands).
func (ph dependenciesPhase) renovateChatCommands(ctx context.Context, check func() (dependencyCheck, error)) error {
	task := ph.depsTask
	src := &task.Spec.Source
	var pending []aiv1.ChatMessage
	for _, m := range src.ChatMessages {
		if m.Kind == "command" && m.ID > src.LastChatCommandID {
			pending = append(pending, m)
		}
	}
	slices.SortFunc(pending, func(x, y aiv1.ChatMessage) int { return cmp.Compare(x.ID, y.ID) })
	var answers []aiv1.ChatReply
	var mark int64
	var err error
	for _, m := range pending {
		cmd, perr := chatcmd.Parse(m.Text)
		var reply string
		switch {
		case perr != nil:
			reply = perr.Error()
		case !slices.Contains(task.Spec.OwnerSubjects, m.Author):
			reply = notOwnerDependenciesDesk
		case !cmd.DependenciesCmd():
			reply = fmt.Sprintf("%s is not a command of the Dependencies task.", cmd.Cmd)
		case cmd.Action != "":
			who := m.Author
			if m.AuthorName != "" {
				who = m.AuthorName
			}
			// A Desk name is free text: it goes into notes and prompts inert.
			reply, err = ph.renovateAction(ctx, cmd.Action, cmd.MR, inertLine(who, 100), "the Desk")
		default:
			var c dependencyCheck
			if c, err = check(); err != nil {
				break
			}
			reply = renovateReply(c)
		}
		if err != nil {
			break
		}
		answers = append(answers, aiv1.ChatReply{MessageID: m.ID, Text: reply, At: metav1.Now()})
		mark = m.ID
	}
	return errors.Join(err, ph.r.writeChatAnswers(ctx, task, mark, answers))
}

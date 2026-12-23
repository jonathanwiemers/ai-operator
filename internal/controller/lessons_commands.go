package controller

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/lessons"
)

const (
	notOwnerLessons = "Only the owner subjects of the loose issues queue (`looseIssues.ownerSubjects`), or without any " +
		"those of the project's milestones, can start a lessons run."
	lessonsRequested = "Lessons run requested."
	lessonsRunning   = "A lessons run is already requested or running."
)

// lessonsNotEnough answers a Run now without the evidence for a run.
func lessonsNotEnough() string {
	return fmt.Sprintf("Not enough evidence: a lessons run needs some from at least %d milestones of the last %d days. No run was started.",
		lessons.MinMilestones, int(lessons.Window.Hours()/24))
}

// lessonsHeld answers a Run now while the usage cap c holds.
func lessonsHeld(c aiv1.UsageCap) string {
	return fmt.Sprintf("The usage cap holds new runs until %s (%s %s at %d %%, usage cap %d %%). The lessons run starts after that.",
		c.Until.UTC().Format(time.RFC3339), c.Engine, c.Window, c.Percent, c.CapPercent)
}

// lessonsCommands are the Desk commands on the Lessons task that wait for an
// answer. An answer without a text belongs to a Run now, which the schedule
// decides.
type lessonsCommands struct {
	answers []aiv1.ChatReply
	runNow  bool
}

// readLessonsCommands reads the commands newer than the task's
// LastChatCommandID, in ID order. Only its owner subjects may start a run.
func readLessonsCommands(task *aiv1.AgentTask, now metav1.Time) lessonsCommands {
	var out lessonsCommands
	for _, m := range task.Spec.Source.ChatMessages {
		if m.Kind != "command" || m.ID <= task.Spec.Source.LastChatCommandID {
			continue
		}
		answer := aiv1.ChatReply{MessageID: m.ID, At: now}
		cmd, err := chatcmd.Parse(m.Text)
		switch {
		case err != nil:
			answer.Text = err.Error()
		case !slices.Contains(task.Spec.OwnerSubjects, m.Author):
			answer.Text = notOwnerLessons
		case !cmd.LessonsCmd():
			answer.Text = fmt.Sprintf("%s is not a command of the Lessons task.", cmd.Cmd)
		default:
			out.runNow = true
		}
		out.answers = append(out.answers, answer)
	}
	slices.SortFunc(out.answers, func(a, b aiv1.ChatReply) int { return cmp.Compare(a.MessageID, b.MessageID) })
	return out
}

// answer writes the answers into s, with reply for each Run now.
func (c lessonsCommands) answer(s *aiv1.AgentTaskSpec, reply string) {
	src := &s.Source
	for _, a := range c.answers {
		if a.Text == "" {
			a.Text = reply
		}
		src.ChatAnswers = append(src.ChatAnswers, a)
		src.LastChatCommandID = a.MessageID
	}
	if n := len(src.ChatAnswers); n > maxChatAnswers {
		src.ChatAnswers = slices.Clone(src.ChatAnswers[n-maxChatAnswers:])
	}
}

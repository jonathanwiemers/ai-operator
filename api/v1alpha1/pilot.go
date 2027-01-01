package v1alpha1

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// The keys of the events of a red (MainRedEventPrefix + issue) or flaky
// (FlakyEventPrefix + pipeline, then "/" + flaky issue) default branch:
// their assessment is a mainHealth prompt.
const (
	MainRedEventPrefix = "main-red/"
	FlakyEventPrefix   = "flaky/"
)

// StalledEventPrefix starts the key of the event of an autopilot pause
// that nothing changed in for pilot.stuckAfter, followed by the pause's
// start (Unix seconds): one per pause.
const StalledEventPrefix = "stalled/"

// RunStalledEventPrefix starts the key of the event of an Implement task
// whose run is stalled (condition Stalled), followed by the issue and the
// stall's start (Unix seconds): one per stall, and one that ends with "/2" for
// the second look at an overdue tool call. It must not start with
// StalledEventPrefix: StalledEvent would take it for a pause.
const RunStalledEventPrefix = "run-stalled/"

// SecondLookAfter is how long an overdue stall lasts before the pilot looks at
// it once more: a command that uses CPU gets this time to end.
const SecondLookAfter = 15 * time.Minute

// RunStalledKey is the key of the event of issue iid's stall since start, or of
// the second look at it. A number of tries ("~<n>") can follow it.
func RunStalledKey(iid int64, start time.Time, second bool) string {
	key := fmt.Sprintf("%s%d/%d", RunStalledEventPrefix, iid, start.Unix())
	if second {
		key += "/2"
	}
	return key
}

// StalledEvent reports whether e is a stalled pause.
func StalledEvent(e PilotEvent) bool { return strings.HasPrefix(e.Key, StalledEventPrefix) }

// StalledRunText starts the text of the event of issue iid's run stalled for
// reason.
func StalledRunText(iid int64, reason string) string {
	return fmt.Sprintf("#%d's run is stalled (%s): ", iid, reason)
}

// OverdueEvent reports whether e is a run stalled on an overdue tool call. The
// start of its text is the operator's own.
func OverdueEvent(e PilotEvent) bool {
	return strings.HasPrefix(e.Key, RunStalledEventPrefix) && strings.HasPrefix(e.Text, StalledRunText(e.IssueIID, StallReasonOverdue))
}

// MinFlakyOccurrences is how often a job must have been flaky before the
// operator hands its issue to the agent on its own or the pilot recommends
// it; an owner may choose it after one.
const MinFlakyOccurrences = 2

// MainHealthEvent reports whether e is about the default branch's health.
func MainHealthEvent(e PilotEvent) bool {
	return strings.HasPrefix(e.Key, MainRedEventPrefix) || strings.HasPrefix(e.Key, FlakyEventPrefix)
}

// PilotState hashes what a proposal of the pilot is made on: the milestone
// description (with its rules) and the autopilot's queue, holds and pause (spec task st) and the
// heads of the issues its actions are about (tasks by issue IID). The
// proposal no longer applies once it changes.
func PilotState(st *AgentTask, tasks map[int64]*AgentTask, actions []PilotAction) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n", st.Spec.Source.DescriptionHash)
	for _, r := range st.Spec.Rules {
		fmt.Fprintf(h, "rule %s\n", r)
	}
	if ap := st.Status.Autopilot; ap != nil {
		fmt.Fprintf(h, "%s %d %q\n", ap.Phase, ap.PausedFor, ap.PausedReason)
		for _, it := range ap.Items {
			// The hold only when set: the states without one hash as before.
			if it.Hold != nil {
				fmt.Fprintf(h, "%d %s hold %s %q\n", it.IID, it.State, it.Hold.Kind, it.Hold.Reason)
				continue
			}
			fmt.Fprintf(h, "%d %s\n", it.IID, it.State)
		}
	}
	for _, a := range actions {
		if t := tasks[a.IssueIID]; t != nil && a.IssueIID != 0 {
			fmt.Fprintf(h, "#%d %s\n", a.IssueIID, t.Status.Run.PushedSHA)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// DescriptionVersion names a description as it stands: the pilot is told it
// with the text and repeats it in an editIssue.
func DescriptionVersion(description string) string {
	sum := sha256.Sum256([]byte(description))
	return hex.EncodeToString(sum[:6])
}

// PilotIssueState hashes what st says about issue iid's own trouble: the
// milestone description with its rules, the issue's state and hold, and a pause
// over it. It stays
// the same while only other issues of the queue change.
func PilotIssueState(st *AgentTask, iid int64) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%q\n", st.Spec.Source.DescriptionHash, st.Spec.Rules)
	if ap := st.Status.Autopilot; ap != nil {
		if ap.Phase == AutopilotPaused && ap.PausedFor == iid {
			fmt.Fprintf(h, "paused %s %q\n", ap.PauseKind, ap.PausedReason)
		}
		for _, it := range ap.Items {
			if it.IID != iid {
				continue
			}
			fmt.Fprintf(h, "%s\n", it.State)
			if it.Hold != nil {
				fmt.Fprintf(h, "%s %q\n", it.Hold.Kind, it.Hold.Reason)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// AutonomyOf is the autonomy of a milestone's pilot (its Coordinate task):
// the project's pilot.autonomy, else managed on autopilot milestones. An
// owner's "/pilot stop" lowers it to propose; nothing raises it.
func (s PilotSpec) AutonomyOf(coord *AgentTask) PilotAutonomy {
	a := s.Autonomy
	if a == "" && coord.Spec.Autopilot {
		a = PilotManaged
	}
	if ps := coord.Status.Pilot; a != PilotManaged || ps != nil && ps.AutonomyOverride != nil && ps.AutonomyOverride.Autonomy != PilotManaged {
		return PilotPropose
	}
	return PilotManaged
}

package problem

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/meta"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// KindBlocked is the kind of an issue that waits for an outside reason
// (status.blocked). The other kinds are those of aiv1.PauseKind.
const KindBlocked = "blocked"

// Kind is the kind of iid's problem (0: the milestone's) in st: that of its
// hold or of the pause that belongs to it, else what task, the issue's task
// (nil without one), shows: blocked, stalled or needsInput; else stuck.
func Kind(st, task *aiv1.AgentTask, iid int64) string {
	if st != nil && st.Status.Autopilot != nil {
		ap := st.Status.Autopilot
		for _, it := range ap.Items {
			if iid != 0 && it.IID == iid && it.State == aiv1.AutopilotItemActive && it.Hold != nil {
				return string(it.Hold.Kind)
			}
		}
		if ap.Phase == aiv1.AutopilotPaused && ap.PauseKind != "" && aiv1.ProblemIssue(ap) == iid {
			return string(ap.PauseKind)
		}
	}
	if iid != 0 && task != nil {
		run := task.Status.Run
		switch {
		case task.Status.Blocked != nil:
			return KindBlocked
		case meta.IsStatusConditionTrue(task.Status.Conditions, aiv1.ConditionStalled):
			return string(aiv1.PauseStalled)
		case run.NeedsInputCause != "" || run.LastResult == aiv1.RunResultNeedsInput:
			return string(aiv1.PauseNeedsInput)
		}
	}
	return string(aiv1.PauseStuck)
}

// volatile matches what differs between two occurrences of one cause, in
// lower case: quoted text, URLs, SHAs and numbers (also 1.5 and 16:00).
var volatile = regexp.MustCompile("\"[^\"]*\"|`[^`]*`" +
	`|[a-z][a-z0-9+.-]*://[^\s"` + "`" + `<>()]+` +
	`|\b[0-9a-f]{7,64}\b` +
	`|[0-9]+(?:[.,:][0-9]+)*`)

// Fingerprint is a short hash that is the same for problems alike: of the
// kind, the failed jobs in any order, and the cause without its case,
// spacing, quoted text, URLs, SHAs and numbers.
func Fingerprint(kind string, failedJobs []string, cause string) string {
	text := strings.Join(strings.Fields(volatile.ReplaceAllString(strings.ToLower(cause), " ")), " ")
	jobs := slices.Sorted(slices.Values(failedJobs))
	sum := sha256.Sum256(fmt.Appendf(nil, "%q %q %q", kind, jobs, text)) // quoted: no part runs into the next
	return hex.EncodeToString(sum[:6])
}

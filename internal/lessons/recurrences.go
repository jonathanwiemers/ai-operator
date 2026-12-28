package lessons

import (
	"fmt"
	"slices"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// markReason starts the reason of each dropped mark, so that Summary can tell
// it from a proposal's, which starts with the quoted title.
const markReason = "mark"

// CheckRecurrences returns the agent's marks that may be stored, one per
// lesson, and the reasons of what it left out. The answer is untrusted: live,
// the lessons the run was asked for, and d come from the operator.
func CheckRecurrences(answer []aiv1.LessonRecurrence, d *Digest, live []aiv1.LiveLesson) (valid []aiv1.LessonRecurrence, dropped []string) {
	items := make(map[string]bool, len(d.Items))
	for _, it := range d.Items {
		items[it.Ref] = true
	}
	var ids []int64
	refs := map[int64][]string{}
	for _, r := range answer {
		if _, ok := refs[r.Lesson]; !ok {
			ids = append(ids, r.Lesson)
		}
		refs[r.Lesson] = append(refs[r.Lesson], r.Refs...)
	}
	for _, id := range ids {
		drop := func(why string) { dropped = append(dropped, fmt.Sprintf("%s for lesson %d: %s", markReason, id, why)) }
		if !slices.ContainsFunc(live, func(l aiv1.LiveLesson) bool { return l.ID == id }) {
			drop("the run was not asked for it")
			continue
		}
		if len(refs[id]) == 0 {
			drop("it has no evidence")
			continue
		}
		mark := aiv1.LessonRecurrence{Lesson: id}
		for _, ref := range unique(refs[id]) {
			if !items[ref] {
				drop("its evidence " + quote(ref) + " is not in the digest")
				continue
			}
			mark.Refs = append(mark.Refs, ref)
		}
		if len(mark.Refs) > 0 {
			valid = append(valid, mark)
		}
	}
	return valid, dropped
}

// JoinDropped is the reasons of the proposals, then those of the marks, at
// most limit together. What is over it becomes one line per kind.
func JoinDropped(proposals, marks []string, limit int) []string {
	keep := min(len(proposals), limit)
	out := slices.Clone(proposals[:keep])
	if more := len(proposals) - keep; more > 0 {
		out = append(out, fmt.Sprintf("%d more", more))
	}
	keep = min(len(marks), limit-keep)
	out = append(out, marks[:keep]...)
	if more := len(marks) - keep; more > 0 {
		out = append(out, fmt.Sprintf("%s: %d more", markReason, more))
	}
	return out
}

// countReasons is how many reasons there were before JoinDropped cut them.
func countReasons(reasons []string) int {
	n := len(reasons)
	if n == 0 {
		return 0
	}
	var more int
	if _, err := fmt.Sscanf(strings.TrimPrefix(reasons[n-1], markReason+": "), "%d more", &more); err == nil {
		return n - 1 + more
	}
	return n
}

// isMarkReason reports whether a reason in status.lessons.dropped is a mark's.
func isMarkReason(s string) bool { return strings.HasPrefix(s, markReason) }

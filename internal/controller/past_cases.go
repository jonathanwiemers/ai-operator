package controller

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const (
	// maxPastCases is how many past cases an event has, of the last
	// pastCasesSince.
	maxPastCases   = 5
	pastCasesSince = 90 * 24 * time.Hour
	// pastCasesTimeout bounds the reads for all events of a wake-up together.
	pastCasesTimeout = 5 * time.Second
	// maxPastCase bounds one case in characters, maxPastCasesText those of an
	// event together in bytes.
	maxPastCase      = 600
	maxPastCasesText = 3 << 10
)

// addPastCases gives each of events that is about a problem the similar cases
// of the project that ended, so the pilot sees what helped before. Only this
// project's cases are read. Without a database, or once a read fails, events
// go without them: they never hold up a wake-up. st and tasks are as for
// pilotEvents.
func (r *AgentProjectReconciler) addPastCases(ctx context.Context, st *aiv1.AgentTask, tasks map[int64]*aiv1.AgentTask, events []aiv1.PilotEvent) {
	s := r.lessonStore()
	if s == nil {
		log.FromContext(ctx).V(1).Info("no research database: the pilot sees no past cases")
		return
	}
	dbctx, cancel := context.WithTimeout(ctx, pastCasesTimeout)
	defer cancel()
	project := store.ProjectKey{Namespace: st.Namespace, Name: st.Spec.ProjectRef}
	for i := range events {
		ev := &events[i]
		task := tasks[ev.IssueIID]
		kind := eventKind(st, task, *ev)
		if kind == "" {
			continue
		}
		// As syncCases records it.
		fingerprint := problem.Fingerprint(kind, failedJobs(task), problem.Why(st, ev.IssueIID))
		cases, err := s.PastCases(dbctx, project, kind, fingerprint, r.now().Add(-pastCasesSince), maxPastCases)
		if err != nil {
			log.FromContext(ctx).Info("the pilot sees no past cases: they could not be read", "event", ev.Key, "error", err.Error())
			return
		}
		scope := caseScope(st)
		scope.IssueIID = ev.IssueIID
		failReopening(cases, scope, r.now())
		ev.PastCases = pastCaseLines(cases)
	}
}

// failReopening marks what was done on the case of scope as failed when it
// closed less than store.ReopenWithin before now: the problem is back, and the
// case reopens with that result only at the end of the poll (syncCases). cases
// are of the problem's kind.
func failReopening(cases []store.PastCase, scope store.CaseScope, now time.Time) {
	for _, c := range cases {
		if c.CaseScope != scope || !c.ClosedAt.After(now.Add(-store.ReopenWithin)) {
			continue
		}
		for i := range c.Actions {
			c.Actions[i].Result = store.CaseFailed
		}
	}
}

// pastCaseLines are cases as PilotEvent.PastCases has them. What one case
// leaves of its share of the bytes is the next ones'.
func pastCaseLines(cases []store.PastCase) []string {
	var out []string
	left := maxPastCasesText
	for i, c := range cases {
		line := pastCaseLine(c, maxPastCase, left/(len(cases)-i))
		out, left = append(out, line), left-len(line)
	}
	return out
}

// pastCaseLine is c on one line of at most chars characters and bytes bytes.
// What does not fit goes in this order: the cause, the actions that did not
// work, those that worked without a hint, then those with one; of each the
// oldest first, and an action's hint before the action. One action always
// stays.
func pastCaseLine(c store.PastCase, chars, bytes int) string {
	oneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	cause, actions := oneLine(c.Cause), slices.Clone(c.Actions)
	gone := make([]bool, len(actions))
	render := func() string {
		var parts []string
		cut := false
		for i, a := range actions {
			if gone[i] {
				cut = true
				continue
			}
			part := a.Action + " by " + string(a.By)
			if a.Hint != "" {
				part += " (hint: " + a.Hint + ")"
			}
			result := string(a.Result)
			if a.Result == store.CasePending {
				result = "result not known yet"
			}
			parts = append(parts, part+": "+result)
		}
		if cut {
			parts = append(parts, "…")
		}
		line := c.Kind
		if cause != "" {
			line += ": " + cause
		}
		return line + " | " + cmp.Or(strings.Join(parts, "; "), "nothing was done about it")
	}
	// over is by how many characters and bytes the line is too long.
	over := func() (int, int) {
		line := render()
		return utf8.RuneCountInString(line) - chars, len(line) - bytes
	}
	fits := func() bool { n, b := over(); return n <= 0 && b <= 0 }
	// shorten cuts *s as far as the line needs, to nothing when that is not
	// enough.
	shorten := func(s *string) {
		if *s == "" || fits() {
			return
		}
		full := *s
		*s = "…"
		n, b := over()
		if n > 0 || b > 0 {
			*s = ""
			return
		}
		*s = cutBoth(full, -n, -b) + "…"
	}
	order := make([]int, len(actions))
	for i := range actions {
		actions[i].Hint, order[i] = oneLine(actions[i].Hint), i
	}
	rank := func(i int) int {
		switch a := actions[i]; {
		case a.Result != store.CaseWorked:
			return 0
		case a.Hint == "":
			return 1
		}
		return 2
	}
	slices.SortStableFunc(order, func(a, b int) int { return rank(a) - rank(b) })
	shorten(&cause)
	for n, i := range order {
		shorten(&actions[i].Hint)
		if !fits() && n < len(order)-1 {
			gone[i] = true
		}
	}
	return cutBoth(render(), chars, bytes) // a safeguard: names are short
}

// cutBoth is s cut to at most chars characters and bytes bytes.
func cutBoth(s string, chars, bytes int) string {
	for i, c := range s {
		if chars == 0 || i+utf8.RuneLen(c) > bytes {
			return s[:i]
		}
		chars--
	}
	return s
}

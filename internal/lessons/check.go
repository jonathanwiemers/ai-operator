package lessons

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// Limits of an answer and of a proposal's texts, in characters as the CRD
// counts them.
const (
	MaxProposals = 5
	MaxTitle     = 120
	MaxChange    = 2000
	MaxWhy       = 1000
	MaxProblem   = 200

	// MaxOutcome bounds an outcome in bytes: status.lessons.lastOutcome holds
	// 1000 characters.
	MaxOutcome = 990

	maxFiles, maxPlace = 10, 255
)

// PromptRoles are the roles with a built-in prompt, which an operator
// proposal names as "prompt:<role>".
var PromptRoles = []string{"spec", "implement", "review", "describe", "pilot", "retrospective", "plan", "research", "lessons"}

// GuidanceDirs are the folders whose Markdown files are guidance for agents.
// Their other files (settings, hooks, scripts) can run code.
var GuidanceDirs = []string{".claude/", ".agents/", ".cursor/rules/", "skills/", "docs/"}

// instructionsField matches the AgentProject fields a repo proposal may name.
var instructionsField = regexp.MustCompile(`^spec\.agents\.(?:(?:spec|implement|review|describe|pilot)|profiles\[[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\])\.instructions$`)

// Check returns the agent's proposals that may be stored, and one reason for
// each of the others. The proposals are untrusted: d, past (the titles that
// must not come again) and operatorTarget (whether operator proposals are
// allowed) come from the operator. Titles and problems come back on one line,
// evidence and jobs without repeats.
func Check(proposals []aiv1.LessonProposal, d *Digest, past []string, operatorTarget bool) (valid []aiv1.LessonProposal, dropped []string) {
	items := make(map[string]Item, len(d.Items))
	for _, it := range d.Items {
		items[it.Ref] = it
	}
	titles := map[string]bool{}
	for _, t := range past {
		titles[titleKey(t)] = true
	}
	for i, p := range proposals {
		p.Title = strings.Join(strings.Fields(p.Title), " ")
		p.Problem = strings.Join(strings.Fields(p.Problem), " ")
		p.Evidence, p.Jobs = unique(p.Evidence), unique(p.Jobs)
		why := ""
		if i >= MaxProposals {
			why = fmt.Sprintf("only the first %d proposals count", MaxProposals)
		} else {
			why = invalid(p, items, titles, operatorTarget)
		}
		titles[titleKey(p.Title)] = true
		if why != "" {
			dropped = append(dropped, fmt.Sprintf("%q: %s", line(p.Title, 60), why))
			continue
		}
		valid = append(valid, p)
	}
	return valid, dropped
}

// invalid is why p may not be stored, "" if it may.
func invalid(p aiv1.LessonProposal, items map[string]Item, titles map[string]bool, operatorTarget bool) string {
	for _, f := range []struct {
		name, text string
		limit      int
	}{{"title", p.Title, MaxTitle}, {"change", p.Change, MaxChange}, {"why", p.Why, MaxWhy}, {"problem", p.Problem, MaxProblem}} {
		switch n := utf8.RuneCountInString(f.text); {
		case strings.TrimSpace(f.text) == "":
			return "it has no " + f.name
		case n > f.limit:
			return fmt.Sprintf("its %s has %d characters, at most %d are allowed", f.name, n, f.limit)
		case strings.ContainsRune(f.text, 0): // PostgreSQL stores none
			return "its " + f.name + " has a NUL character"
		}
	}
	key := titleKey(p.Title)
	switch {
	case key == "":
		return "its title has no letters or digits"
	case titles[key]:
		return "its title repeats another proposal"
	}
	if why := placeProblem(p.Target, p.Files, operatorTarget); why != "" {
		return why
	}
	if len(p.Evidence) == 0 {
		return "it has no evidence"
	}
	seen := map[int64]bool{}
	for _, ref := range p.Evidence {
		it, ok := items[ref]
		if !ok {
			return "its evidence " + quote(ref) + " is not in the digest"
		}
		for _, m := range it.Milestones {
			seen[m] = true
		}
	}
	if len(seen) < MinMilestones {
		return fmt.Sprintf("its evidence spans %d milestones, at least %d are needed", len(seen), MinMilestones)
	}
	for _, ref := range p.Jobs {
		switch {
		case !slices.Contains(p.Evidence, ref):
			return "its job " + quote(ref) + " is not in its evidence"
		case items[ref].Kind != store.LessonCIJob:
			return "its job " + quote(ref) + " is not a CI job"
		}
	}
	return ""
}

// placeProblem is why a proposal with this target may not change files.
func placeProblem(target aiv1.LessonTarget, files []string, operatorTarget bool) string {
	allowed := repoPlace
	switch {
	case target == "":
		return "it has no target"
	case target == aiv1.LessonTargetOperator && !operatorTarget:
		return "operator proposals are off"
	case target == aiv1.LessonTargetOperator:
		allowed = operatorPlace
	case target != aiv1.LessonTargetRepo:
		return "unknown target " + quote(string(target))
	}
	if len(files) == 0 {
		return "it names no files"
	}
	if len(files) > maxFiles {
		return fmt.Sprintf("it names %d files, at most %d are allowed", len(files), maxFiles)
	}
	for _, f := range files {
		if !allowed(f) {
			return quote(f) + " is not a place a proposal with target " + string(target) + " may change"
		}
		if len(files) > 1 && instructionsField.MatchString(f) {
			return "it names an AgentProject field next to other places"
		}
	}
	return ""
}

// repoPlace reports whether a repo proposal may change f: Markdown guidance
// for agents at a clean relative path, or a role's instructions.
func repoPlace(f string) bool {
	if instructionsField.MatchString(f) {
		return true
	}
	// fs.ValidPath refuses absolute paths, "..", "." and empty elements.
	if len(f) > maxPlace || !fs.ValidPath(f) || strings.ContainsAny(f, "\\`*?") ||
		strings.ContainsFunc(f, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return false
	}
	if ext := path.Ext(f); ext != ".md" && ext != ".mdc" {
		return false
	}
	if base := path.Base(f); base == "CLAUDE.md" || base == "AGENTS.md" {
		return true
	}
	return slices.ContainsFunc(GuidanceDirs, func(dir string) bool { return strings.HasPrefix(f, dir) })
}

// IsField reports whether the place a proposal names is an AgentProject field,
// not a file.
func IsField(place string) bool { return instructionsField.MatchString(place) }

// operatorPlace reports whether f names a built-in prompt.
func operatorPlace(f string) bool {
	role, ok := strings.CutPrefix(f, "prompt:")
	return ok && slices.Contains(PromptRoles, role)
}

// Prompts are the roles whose built-in prompts the places of an operator
// proposal name.
func Prompts(places []string) []string {
	var roles []string
	for _, p := range places {
		if operatorPlace(p) {
			roles = append(roles, strings.TrimPrefix(p, "prompt:"))
		}
	}
	return roles
}

// titleKey is a title without case, spaces and punctuation.
func titleKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// unique is refs without repeats, in their order.
func unique(refs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range refs {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

// quote shows a short piece of the agent's text in a reason.
func quote(s string) string { return fmt.Sprintf("%q", textutil.Truncate(s, 80)) }

// Summary is the outcome of a lessons run, e.g. "3 proposals, 1 dropped: …",
// with the dropped marks on their own: "…; 2 marks dropped: …".
func Summary(res *aiv1.LessonsResult) string {
	out := fmt.Sprintf("%d proposals", len(res.Proposals))
	if len(res.Proposals) == 1 {
		out = "1 proposal"
	}
	var proposals, marks []string
	for _, why := range res.Dropped {
		if isMarkReason(why) {
			marks = append(marks, why)
		} else {
			proposals = append(proposals, why)
		}
	}
	if len(proposals) > 0 {
		out += fmt.Sprintf(", %d dropped: %s", countReasons(proposals), strings.Join(proposals, "; "))
	}
	if len(marks) > 0 {
		n, noun := countReasons(marks), "marks"
		if n == 1 {
			noun = "mark"
		}
		out += fmt.Sprintf("; %d %s dropped: %s", n, noun, strings.Join(marks, "; "))
	}
	return textutil.Truncate(out, MaxOutcome)
}

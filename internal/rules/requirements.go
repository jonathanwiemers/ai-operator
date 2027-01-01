package rules

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// requirementLine matches a requirement ID R<n> at the start of a line,
// list item or table row ("- **R1** …", "1. R2 …", "R3: …", "| R4 … |"),
// optionally bold.
var requirementLine = regexp.MustCompile(`^[ \t]*(?:(?:[-*+]|\d+[.)])[ \t]+|\|[ \t]*)?(?:\*\*|__)?R(\d+)\b`)

// headingLine matches an ATX heading, which ends a requirement.
var headingLine = regexp.MustCompile(`^ {0,3}#{1,6}(?:[ \t]|$)`)

// maxRequirementTitle is the most characters of a requirement's title.
const maxRequirementTitle = 120

// Requirement is one numbered requirement of a milestone description.
type Requirement struct {
	// Number is the digits of its ID without leading zeros: "12" for R12.
	Number string
	// Title is its first sentence as plain text, at most 120 characters.
	Title string
	// Text is its markdown after the ID, up to the next requirement or heading.
	Text string
}

// CountRequirements counts the distinct requirement IDs of a milestone
// description (Requirements).
func CountRequirements(description string) int { return len(Requirements(description)) }

// Requirements returns the requirements of a milestone description in text
// order: R<n> starting a line, list item or table row. Mentions in prose
// ("see R3") and lines inside code fences do not count. The first line with an
// ID wins; a later one only ends the text before it.
func Requirements(description string) []Requirement {
	var out []Requirement
	var texts []strings.Builder
	seen, open, fence := map[string]bool{}, false, ""
	for line := range strings.Lines(description) {
		t := strings.TrimSpace(line)
		switch {
		case fence != "":
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			fence = t[:3]
		case headingLine.MatchString(line):
			open = false
		default:
			m := requirementLine.FindStringSubmatchIndex(line)
			if m == nil {
				break
			}
			n := strings.TrimLeft(line[m[2]:m[3]], "0")
			if open = !seen[n]; open {
				seen[n] = true
				if n == "" {
					n = "0"
				}
				out, texts = append(out, Requirement{Number: n}), append(texts, strings.Builder{})
			}
			line = afterID(line, m[1])
		}
		if open {
			texts[len(texts)-1].WriteString(line)
		}
	}
	for i := range out {
		out[i].Text = strings.TrimSpace(texts[i].String())
		out[i].Title = requirementTitle(out[i].Text)
	}
	return out
}

// afterID is a requirement's line after its ID, which ends at end: without the
// closing bold marks and the punctuation between ID and text. Each cell of a
// table row becomes a paragraph, so the first one gives the title.
func afterID(line string, end int) string {
	rest := line[end:]
	if strings.HasPrefix(strings.TrimSpace(line), "|") {
		rest = strings.ReplaceAll(rest, "|", "\n\n")
	}
	for _, mark := range []string{"**", "__"} {
		rest = strings.TrimPrefix(rest, mark)
	}
	return strings.TrimLeft(rest, " \t\n:.)–—-")
}

var (
	markdownLink = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	emphasis     = regexp.MustCompile(`(^|[^\pL\pN*_])[*_]([^*_\s](?:[^*_]*[^*_\s])?)[*_]($|[^\pL\pN*_])`)
	boldMarks    = strings.NewReplacer("**", "", "__", "")
)

// requirementTitle is the first sentence of a requirement's markdown as plain
// text. A full stop in a code span ends none, nor does one before a lower-case
// word ("e.g. this").
func requirementTitle(text string) string {
	paragraph := markdownLink.ReplaceAllString(firstParagraph(text), "$1")
	var plain []rune
	var code []bool // of each rune of plain
	for i, part := range strings.Split(paragraph, "`") {
		if i%2 == 0 {
			part = emphasis.ReplaceAllString(boldMarks.Replace(part), "$1$2$3")
		}
		for _, r := range part {
			plain, code = append(plain, r), append(code, i%2 == 1)
		}
	}
	for i := range len(plain) - 2 {
		if !code[i] && strings.ContainsRune(".!?", plain[i]) && plain[i+1] == ' ' && !unicode.IsLower(plain[i+2]) {
			plain = plain[:i+1]
			break
		}
	}
	title := []rune(strings.TrimSpace(string(plain)))
	if len(title) > maxRequirementTitle {
		title = append([]rune(strings.TrimSpace(string(title[:maxRequirementTitle-1]))), '…')
	}
	return string(title)
}

// blockLine matches a line that starts a block of its own inside a paragraph:
// a list item, a table row or a code fence.
var blockLine = regexp.MustCompile("^[ \t]*(?:[-*+][ \t]|[0-9]+[.)][ \t]|[|]|```|~~~)")

// firstParagraph is text up to its first blank line or nested block, on one
// line.
func firstParagraph(text string) string {
	var words []string
	for line := range strings.Lines(text) {
		f := strings.Fields(line)
		if len(words) > 0 && (len(f) == 0 || blockLine.MatchString(line)) {
			break
		}
		words = append(words, f...)
	}
	return strings.Join(words, " ")
}

// Changes of a requirement between two versions of a description.
const (
	RequirementNew     = "new"
	RequirementChanged = "changed"
)

// CompareRequirements says for each requirement of now how it differs from
// before: RequirementNew, RequirementChanged or "" for unchanged. removed are
// those of before that are gone. It pairs equal texts first, whatever their
// number or place, then equal titles, then equal numbers. Whitespace does not
// count. Its time grows with the size of the texts and not with its square: a
// draft can have thousands of requirements, and each read of a plan compares them.
func CompareRequirements(before, now []Requirement) (changes []string, removed []Requirement) {
	changes = make([]string, len(now))
	paired, gone := make([]bool, len(now)), make([]bool, len(before))
	was, is := plainTexts(before), plainTexts(now)
	// pair takes for each requirement of now the first one left of before with
	// the same key; an empty key pairs with none.
	pair := func(change string, key func(r Requirement, text string) string) {
		left := map[string][]int{}
		for j, r := range before {
			if k := key(r, was[j]); !gone[j] && k != "" {
				left[k] = append(left[k], j)
			}
		}
		for i, r := range now {
			if paired[i] {
				continue
			}
			if k := key(r, is[i]); len(left[k]) > 0 {
				paired[i], changes[i], gone[left[k][0]] = true, change, true
				left[k] = left[k][1:]
			}
		}
	}
	pair("", func(r Requirement, text string) string { return r.Number + " " + text })
	pair("", func(_ Requirement, text string) string { return "=" + text }) // two empty texts are equal
	pair(RequirementChanged, func(r Requirement, _ string) string { return r.Title })
	pair(RequirementChanged, func(r Requirement, _ string) string { return r.Number })
	for i := range now {
		if !paired[i] {
			changes[i] = RequirementNew
		}
	}
	for j, r := range before {
		if !gone[j] {
			removed = append(removed, r)
		}
	}
	return changes, removed
}

// plainTexts are the texts of list with one space for each run of whitespace.
func plainTexts(list []Requirement) []string {
	out := make([]string, len(list))
	for i, r := range list {
		out[i] = strings.Join(strings.Fields(r.Text), " ")
	}
	return out
}

// SameText reports whether two texts differ in nothing but whitespace.
func SameText(a, b string) bool { return a == b || slices.Equal(strings.Fields(a), strings.Fields(b)) }

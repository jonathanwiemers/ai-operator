package runner

import (
	"regexp"
	"slices"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

var (
	// briefHidden matches HTML comments (unclosed: to the end). Fenced blocks
	// and code spans match first, so a comment they show stays.
	briefHidden = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`|<!--.*?(?:-->|$)")

	// briefFence opens a code fence; "```x```" in one line is a code span.
	briefFence   = regexp.MustCompile("^(?:(`{3,})[^`]*|(~{3,}).*)$")
	briefHeading = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?[ \t]*#*$`)
	// briefBold is a bold line that serves as a heading.
	briefBold = regexp.MustCompile(`^(?:\*\*([^*]+)\*\*|__([^_]+)__):?$`)
	briefItem = regexp.MustCompile(`^([ \t]*)(?:[-*+]|\d{1,9}[.)])(?:[ \t]+(.*))?$`)
	briefTask = regexp.MustCompile(`^\[[ xX~]\][ \t]+`)
	briefRule = regexp.MustCompile(`^(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,}|=+)$`)
	// briefAcceptance is the text of a heading that names acceptance, e.g.
	// "Acceptance criteria:" or "3. Acceptance".
	briefAcceptance = regexp.MustCompile(`(?i)^(?:\d+[.)][ \t]*)?acceptance\b`)

	// briefNoProse matches lines that are no prose of the issue: a table, a
	// quote, an HTML tag, a quick action, and what renderIssue adds.
	briefNoProse = regexp.MustCompile(`^(?:\||>|</?[A-Za-z][A-Za-z0-9-]*[\s/>]|/[a-z_]+(?:\s|$)|` +
		`\*\*(?:Release|Split|Tier):\*\*|Tier:\s|_The planning agent's decisions |_Answer in a comment;)`)
	// briefLink matches a link, an image, a URL and a GitLab reference;
	// briefLabel what may stand in front of them ("Depends on", "Spec:").
	briefLink  = regexp.MustCompile(`!?\[[^\]]*\]\([^)]*\)|<?https?://[^\s>]+>?|[\w./-]*[#!%]\d+`)
	briefLabel = regexp.MustCompile(`^(?i:closes|fixes|relates to|depends on|part of|follow-up of|[\w -]{1,30}:)$`)
)

// issueBrief reads the goal and the acceptance points out of an issue's
// description, nil when it has neither. The goal is the first paragraph that
// is prose. The points are the list items under each heading (or bold line)
// that names acceptance, up to the next heading of its level or above. A
// nested item is joined to its parent: "Export works for: csv; json".
// Markdown inside a line stays as it is.
func issueBrief(description string) *aiv1.IssueBrief {
	s := briefScan{}
	text := briefHidden.ReplaceAllStringFunc(strings.ReplaceAll(description, "\r\n", "\n"), func(m string) string {
		if strings.HasPrefix(m, "<!--") {
			return ""
		}
		return m
	})
	for line := range strings.SplitSeq(text, "\n") {
		s.line(line)
	}
	s.endBlock()
	// Truncate adds an ellipsis to what it cuts: one character.
	b := &aiv1.IssueBrief{Goal: textutil.Truncate(s.goal, aiv1.MaxBriefGoal-1)}
	for _, p := range s.points {
		if p != "" && len(b.Acceptance) < aiv1.MaxBriefAcceptance {
			b.Acceptance = append(b.Acceptance, textutil.Truncate(p, aiv1.MaxBriefPoint-1))
		}
	}
	if b.Goal == "" && len(b.Acceptance) == 0 {
		return nil
	}
	return b
}

// boldLevel is the level of a bold line used as a heading: below all others.
const boldLevel = 7

// briefScan is what issueBrief has read so far, line by line.
type briefScan struct {
	goal   string
	points []string

	para   []string // the paragraph being read
	fence  string   // the open code fence's marker, "" outside one
	blank  bool     // the last line was blank
	inList bool
	indent int // of the list's top items
	// level is the level of the acceptance heading in force, 0 without one.
	level int
	// item is set while lines may still belong to points' last one.
	item bool
}

func (s *briefScan) line(raw string) {
	raw = strings.TrimRight(raw, " \t")
	text := strings.TrimSpace(raw)
	indent := len(strings.ReplaceAll(raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))], "\t", "    "))
	wasBlank := s.blank
	s.blank = text == ""

	if s.fence != "" {
		if strings.HasPrefix(text, s.fence) && strings.Trim(text, s.fence[:1]) == "" {
			s.fence = ""
		}
		return
	}
	if m := briefFence.FindStringSubmatch(text); m != nil {
		s.endParagraph()
		s.fence = m[1] + m[2]
		return
	}
	if text == "" {
		s.endParagraph()
		return
	}
	if m := briefHeading.FindStringSubmatch(raw); m != nil {
		s.heading(len(m[1]), m[2])
		return
	}
	if m := briefBold.FindStringSubmatch(text); m != nil && (!s.inList || indent == 0) {
		s.heading(boldLevel, m[1]+m[2])
		return
	}
	if briefRule.MatchString(text) {
		// Under a paragraph it makes a heading of it, else it is a line.
		if len(s.para) > 0 && !strings.ContainsAny(text, "*_ ") {
			title, level := strings.Join(s.para, " "), 2
			if text[0] == '=' {
				level = 1
			}
			s.para = nil
			s.heading(level, title)
			return
		}
		s.endBlock()
		return
	}
	if m := briefItem.FindStringSubmatch(raw); m != nil {
		s.listItem(indent, m[2])
		return
	}
	if s.inList && (!wasBlank || indent >= s.indent+2) {
		// The item goes on: a wrapped line or an indented paragraph.
		if s.item && !briefNoProse.MatchString(text) {
			s.join(text, " ")
		}
		return
	}
	s.inList, s.item = false, false
	if briefNoProse.MatchString(text) || onlyLinks(text) || len(s.para) == 0 && indent >= 4 {
		s.endParagraph()
		return
	}
	s.para = append(s.para, text)
}

// heading ends what was read and starts or ends an acceptance section. The
// two lists renderIssue adds end one as well, whatever its level.
func (s *briefScan) heading(level int, title string) {
	s.endBlock()
	title = strings.Trim(title, " \t*_:")
	switch {
	case briefAcceptance.MatchString(title):
		s.level = level
	case level <= s.level, slices.Contains([]string{"Depends on", "Open questions"}, title):
		s.level = 0
	}
}

func (s *briefScan) listItem(indent int, text string) {
	s.endParagraph()
	text = briefTask.ReplaceAllString(text, "")
	if !s.inList {
		s.inList, s.indent = true, indent
	}
	nested := indent >= s.indent+2
	if !nested {
		s.indent = indent
	}
	switch {
	case s.level == 0:
		s.item = false
	case nested && s.item:
		s.join(text, "; ")
	default:
		s.points, s.item = append(s.points, strings.TrimSpace(text)), true
	}
}

// join adds text to the last point, after sep or, behind a punctuation mark,
// a space.
func (s *briefScan) join(text, sep string) {
	p := &s.points[len(s.points)-1]
	switch {
	case *p == "":
	case strings.ContainsRune(".:;,!?", rune((*p)[len(*p)-1])):
		*p += " "
	default:
		*p += sep
	}
	*p += strings.TrimSpace(text)
}

func (s *briefScan) endParagraph() {
	if s.goal == "" {
		s.goal = strings.Join(s.para, " ")
	}
	s.para = nil
}

func (s *briefScan) endBlock() {
	s.endParagraph()
	s.inList, s.item = false, false
}

// onlyLinks reports whether a line holds links and references and no words
// of its own except a label.
func onlyLinks(line string) bool {
	rest := briefLink.ReplaceAllString(line, "")
	if rest == line {
		return false
	}
	rest = strings.Trim(rest, " \t,;.*_()")
	return rest == "" || briefLabel.MatchString(rest)
}

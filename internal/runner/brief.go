package runner

import (
	"cmp"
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
	// briefGoal is the text of the heading "Goal", briefGoalLine a line that
	// has it as a label: "**Goal:** Pay with PayPal."
	briefGoal     = regexp.MustCompile(`(?i)^(?:\d+[.)][ \t]*)?goals?$`)
	briefGoalLine = regexp.MustCompile(`(?i)^(?:goals?:|\*\*goals?(?::\*\*|\*\*:)|__goals?(?::__|__:))[ \t]+(.+)$`)
	// briefPlace matches a paragraph that only says which part of the plan
	// the issue is, briefNote one with a label, such as "**Hard rule:**".
	briefPlace = regexp.MustCompile(`(?i)^(?:(?:this(?: issue)? )?(?:implements|completes)\b|(?:this is )?release \d|` +
		`(?:this is )?(?:the )?(?:first|second|third|fourth|fifth|next|last|final|\d+(?:st|nd|rd|th)) (?:and (?:last|final) )?part\b|(?:this is )?part \d+ of\b)`)
	briefNote = regexp.MustCompile(`^(?:\*\*[^*]+(?::\*\*|\*\*:)|__[^_]+(?::__|__:))`)

	// briefNoProse matches lines that are no prose of the issue: a table, a
	// quote, an HTML tag, a quick action, and what renderIssue adds.
	briefNoProse = regexp.MustCompile(`^(?:\||>|</?[A-Za-z][A-Za-z0-9-]*[\s/>]|/[a-z_]+(?:\s|$)|` +
		`\*\*(?:Release|Split|Tier):\*\*|Tier:\s|_The planning agent's decisions |_Answer in a comment;)`)
	// briefLink matches a link, an image, a URL and a GitLab reference;
	// briefLabel what may stand in front of them ("Depends on", "Spec:"). A
	// link's text and address end at the next opening bracket: searching on
	// to the end of the line from each one takes quadratic time.
	briefLink  = regexp.MustCompile(`!?\[[^\[\]]*\]\([^()]*\)|<?https?://[^\s>]+>?|[\w./-]*[#!%]\d+`)
	briefLabel = regexp.MustCompile(`^(?i:closes|fixes|relates to|depends on|part of|follow-up of|[\w -]{1,30}:)$`)
)

// issueBrief reads the goal and the acceptance points out of an issue's
// description, nil when it has neither. The goal is what the section "Goal"
// says: its first paragraph of prose, or its list when that comes first.
// Without one it is the first paragraph before the first heading that says
// more than the issue's place in the plan. When nothing stands before that
// heading, as people write, its section counts instead. The points are the
// list items under each heading (or bold line) that names acceptance, up to
// the next heading of its level or above. A nested item is joined to its
// parent: "Export works for: csv; json".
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
	b := &aiv1.IssueBrief{Goal: textutil.Truncate(cmp.Or(s.goal, s.intro), aiv1.MaxBriefGoal-1)}
	for _, p := range s.points {
		switch {
		case p == "":
		case len(b.Acceptance) < aiv1.MaxBriefAcceptance:
			b.Acceptance = append(b.Acceptance, textutil.Truncate(p, aiv1.MaxBriefPoint-1))
		default:
			b.AcceptanceLeftOut++
		}
	}
	if b.Goal == "" && len(b.Acceptance) == 0 {
		return nil
	}
	return b
}

// boldLevel is the level of a bold line used as a heading: below all others.
const boldLevel = 7

type briefSection int

const (
	otherSection briefSection = iota
	goalSection
	acceptanceSection
)

// briefScan is what issueBrief has read so far, line by line.
type briefScan struct {
	goal   string // of the section "Goal"
	intro  string // what stands in for it
	points []string

	para   string // the paragraph being read
	fence  string // the open code fence's marker, "" outside one
	blank  bool   // the last line was blank
	inList bool
	indent int // of the list's top items
	// first is the level of the first heading, 0 before it. opened is set
	// when something stands before it, passed behind its section.
	first          int
	opened, passed bool
	// section is what the headings above name, level the level of the one
	// that names it.
	section briefSection
	level   int
	// item is the text a list item's further lines belong to: the goal or
	// points' last one. nil when they belong to none.
	item *string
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
		s.open()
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
	if m := briefGoalLine.FindStringSubmatch(text); m != nil && !s.inList {
		s.heading(boldLevel, "Goal")
		text = m[1]
	}
	if briefRule.MatchString(text) {
		// Under a paragraph it makes a heading of it, else it is a line.
		if s.para != "" && !strings.ContainsAny(text, "*_ ") {
			title, level := s.para, 2
			if text[0] == '=' {
				level = 1
			}
			s.para = ""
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
		if s.item != nil && !briefNoProse.MatchString(text) {
			s.join(text, " ")
		}
		return
	}
	s.inList, s.item = false, nil
	if links := onlyLinks(text); links || briefNoProse.MatchString(text) || s.para == "" && indent >= 4 {
		s.endParagraph()
		if !links && text[0] != '/' {
			s.open()
		}
		return
	}
	extend(&s.para, " ", text)
}

// heading ends what was read and starts or ends a section. The two lists
// renderIssue adds end one as well, whatever its level.
func (s *briefScan) heading(level int, title string) {
	s.endBlock()
	s.passed = s.passed || s.first > 0 && level <= s.first
	s.first = cmp.Or(s.first, level)
	title = strings.Trim(title, " \t*_:")
	switch {
	case briefAcceptance.MatchString(title):
		s.section, s.level = acceptanceSection, level
	case briefGoal.MatchString(title):
		s.section, s.level = goalSection, level
	case level <= s.level, slices.Contains([]string{"Depends on", "Open questions"}, title):
		s.section, s.level = otherSection, 0
	}
}

func (s *briefScan) listItem(indent int, text string) {
	s.endParagraph()
	s.open()
	text = briefTask.ReplaceAllString(text, "")
	if !s.inList {
		s.inList, s.indent = true, indent
	}
	nested := indent >= s.indent+2
	if !nested {
		s.indent = indent
	}
	switch {
	case s.section == goalSection && s.goal == "":
		s.item = &s.goal
		s.join(text, "; ")
	case s.item != nil && (nested || s.section == goalSection):
		s.join(text, "; ")
	case s.section == acceptanceSection:
		s.points = append(s.points, strings.TrimSpace(text))
		s.item = &s.points[len(s.points)-1]
	default:
		s.item = nil
	}
}

// join adds text to the item, after sep or, behind a punctuation mark, a
// space.
func (s *briefScan) join(text, sep string) {
	if p := *s.item; p != "" && strings.ContainsRune(".:;,!?", rune(p[len(p)-1])) {
		sep = " "
	}
	extend(s.item, sep, strings.TrimSpace(text))
}

// extend adds text to p, after sep unless p is empty. What is longer than a
// goal, the longest text of a brief, stays as it is: it is cut anyway, and
// adding to it line by line takes quadratic time.
func extend(p *string, sep, text string) {
	switch {
	case *p == "":
		*p = text
	case len(*p) <= aiv1.MaxBriefGoal:
		*p += sep + text
	}
}

func (s *briefScan) endParagraph() {
	text := s.para
	s.para = ""
	if text == "" {
		return
	}
	switch {
	case s.section == goalSection:
		s.goal = cmp.Or(s.goal, text)
	case s.section == otherSection && (s.first == 0 || !s.opened && !s.passed) && !briefPlace.MatchString(text) && !briefNote.MatchString(text):
		s.intro = cmp.Or(s.intro, text)
	}
	s.open()
}

// open notes that something stands before the first heading.
func (s *briefScan) open() { s.opened = s.opened || s.first == 0 }

func (s *briefScan) endBlock() {
	s.endParagraph()
	s.inList, s.item = false, nil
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

package runner

import (
	"cmp"
	"context"
	"errors"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// AssessSummary is what an assessment says is wrong and why. Untrusted.
type AssessSummary struct {
	What       string           `json:"what"`
	Why        string           `json:"why"`
	Confidence string           `json:"confidence"`
	Evidence   []AssessEvidence `json:"evidence"`
}

// AssessEvidence is one fact an AssessSummary rests on.
type AssessEvidence struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

const assessSummarySchema = `{
      "type": "object",
      "additionalProperties": false,
      "required": ["what", "why", "confidence", "evidence"],
      "description": "The explanation the owners read first.",
      "properties": {
        "what": {"type": "string", "minLength": 1, "maxLength": 300, "description": "What is wrong, in one sentence that names the issue or job, e.g. \"#14 cannot start because it waits for #12, which was skipped.\""},
        "why": {"type": "string", "maxLength": 1500, "description": "The root cause and how it led here, in markdown; also what you do not know."},
        "confidence": {"type": "string", "enum": ["known", "likely", "unknown"], "description": "How sure the cause is: known only when the data shows it."},
        "evidence": {
          "type": "array",
          "maxItems": 5,
          "description": "What shows the cause, the most telling first.",
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["text"],
            "properties": {
              "text": {"type": "string", "maxLength": 200, "description": "One line: the fact."},
              "url": {"type": "string", "maxLength": 500, "description": "Where to see it: a page of this project's GitLab or of the Desk. Other links are dropped."}
            }
          }
        }
      }
    }`

// cleanAssessment makes the texts of a fit to be published, in place, and
// returns its summary within the limits of the CRD. limits is why the pilot
// could not look further, "" if it could. An answer without a summary is an
// error.
func (r *Runner) cleanAssessment(spec aiv1.AgentProjectSpec, a *PilotAssessment, limits string) (aiv1.ProblemSummary, error) {
	t := modelText{secrets: append(processSecrets(), r.GitLabToken, r.CompanionToken)}
	for _, base := range []string{spec.GitLab.URL, r.DeskURL} {
		if o := origin(base); o != "" {
			t.origins = append(t.origins, o)
		}
	}
	for _, s := range []*string{&a.Evidence, &a.WouldDo, &a.Question} {
		*s = t.clean(*s)
	}
	for i := range a.Options {
		o := &a.Options[i]
		for _, s := range []*string{&o.Label, &o.Detail, &o.Consequence} {
			*s = t.clean(*s)
		}
		o.Steps = notify.Inert(t.clean(o.Steps))
		for j := range o.Actions {
			act := &o.Actions[j]
			// Published too: an openIssue makes an issue of them, an editIssue
			// of Spec, whose links stay as an owner reads them in the diff. An
			// assessment's editSpec is refused (rejectActions).
			act.Note, act.Title = t.clean(act.Note), t.clean(act.Title)
			act.Spec = textutil.Redact(act.Spec, t.secrets...)
		}
	}
	if a.Release != nil {
		a.Release.Why = t.clean(a.Release.Why)
	}
	if a.Summary == nil {
		return aiv1.ProblemSummary{}, errors.New("the assessment has no summary")
	}
	s := aiv1.ProblemSummary{What: notify.Inert(oneLine(t.clean(a.Summary.What))), Why: notify.Inert(t.clean(a.Summary.Why)),
		Confidence: aiv1.ProblemConfidence(a.Summary.Confidence), By: aiv1.SummaryByPilot, At: metav1.NewTime(r.now()), Limits: limits}
	if s.What == "" {
		return aiv1.ProblemSummary{}, errors.New("the assessment's summary does not say what is wrong")
	}
	if s.Confidence != aiv1.ProblemKnown && s.Confidence != aiv1.ProblemLikely {
		s.Confidence = aiv1.ProblemUnknown
	}
	for _, e := range a.Summary.Evidence {
		ev := aiv1.ProblemEvidence{Text: notify.Inert(oneLine(t.clean(e.Text))), URL: t.link(e.URL)}
		if ev.Text = cmp.Or(ev.Text, ev.URL); ev.Text != "" && len(s.Evidence) < maxSummaryEvidence {
			s.Evidence = append(s.Evidence, ev)
		}
	}
	(&aiv1.ProblemStatus{Summary: &s}).FitSummary()
	return s, nil
}

// maxSummaryEvidence bounds a summary's evidence (the CRD's).
const maxSummaryEvidence = 5

// recordSummary puts the summary of event e into status.pilot.summaries, in
// place of an older one of the same issue; the operator takes it from there.
func (r *Runner) recordSummary(ctx context.Context, task *aiv1.AgentTask, e aiv1.PilotEvent, s aiv1.ProblemSummary) error {
	return r.patchPilot(ctx, task, "recordSummary", func(ps *aiv1.PilotStatus) {
		list := slices.DeleteFunc(ps.Summaries, func(q aiv1.PilotSummary) bool { return q.IssueIID == e.IssueIID })
		list = append(list, aiv1.PilotSummary{IssueIID: e.IssueIID, EventKey: e.Key, At: s.At, Summary: s})
		ps.Summaries = list[max(0, len(list)-aiv1.MaxPilotSummaries):]
	})
}

// modelText cleans text of the model that is published: only links to origins
// stay, and no secrets.
type modelText struct {
	origins []string // see origin
	secrets []string
}

// linkRemoved stands for a link that was dropped from a text.
const linkRemoved = "(link removed)"

var (
	// entity is a character reference, which could hide a mention or a link.
	entity = regexp.MustCompile(`&#?[0-9A-Za-z]+;`)
	// htmlLink opens a tag that links or loads: a browser drops line breaks
	// in its address, so it is shown as text instead of being checked.
	htmlLink = regexp.MustCompile(`(?i)<(/?(?:a|area|img|video|audio|source)(?:[\s/>]|$))`)
	// markdownLink is an inline link or image: its text and its target, with
	// parentheses balanced up to two deep.
	markdownLink = regexp.MustCompile(`!?\[([^\]\n]*)\]\(\s*<?((?:[^\s()<>]|\((?:[^\s()<>]|\([^\s()<>]*\))*\))*)>?[^()\n]*\)`)
	// markdownEscape is a backslash that markdown removes from a target.
	markdownEscape = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
	// absolute is a link target that leads to a host or a scheme of its own.
	// Any other is relative to the page, and code such as m[k](x) looks like
	// one.
	absolute = regexp.MustCompile(`(?i)^(?:[a-z][a-z0-9+.-]*:|[\\/]{2})`)
	// bareLink is whatever GitLab or a browser could read as an absolute
	// link, also "//host" (a backslash may stand for a slash) and "www.". A
	// "|" ends it, as it ends a table's cell. It may end before the link does:
	// see bareLinks.
	bareLink = regexp.MustCompile("(?i)(?:https?:|[a-z][a-z0-9+.-]*://|" + slashes + "|www\\.)[^\\s<>()\\[\\]`|]+")
	// leadingSlashes is the start of a bareLink without a scheme.
	leadingSlashes = regexp.MustCompile("^(?:" + slashes + ")")
)

// slashes matches the "//" of a link without a scheme.
const slashes = `\\*/[\\/]+|\\{3,}`

// linkEnd are the characters after a link that are not part of it.
const linkEnd = `.,;:!?"'*_~|`

// clean is s without character references, foreign links and secrets. A
// markdown link that is dropped leaves its text.
//
// What is taken out can join what was around it to a new reference, link or
// tag. So the steps that take out repeat until nothing changes, and tags are
// escaped last.
func (t modelText) clean(s string) string {
	for was := ""; s != was; {
		was = s
		s = entity.ReplaceAllStringFunc(s, html.UnescapeString) // "&amp;#64;" is a reference again
		s = markdownLink.ReplaceAllStringFunc(s, func(m string) string {
			sub := markdownLink.FindStringSubmatch(m)
			if t.allowed(sub[2]) || !absolute.MatchString(markdownEscape.ReplaceAllString(sub[2], "$1")) {
				return m
			}
			return sub[1]
		})
	}
	s = textutil.Redact(t.bareLinks(s), t.secrets...)
	return htmlLink.ReplaceAllString(s, "&lt;$1")
}

// bareLinks is s without its foreign bare links. A renderer may take a link
// further than bareLink does, up to the next ASCII space (a no-break space is
// part of the link): harmless in the path, but
// "https://host(x@evil.test" leads to evil.test. So a link that ends in its
// host must be followed by nothing but closing characters, else all of it up
// to the space goes.
func (t modelText) bareLinks(s string) string {
	var b strings.Builder
	for {
		at := bareLink.FindStringIndex(s)
		if at == nil {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:at[0]])
		m, rest := s[at[0]:at[1]], s[at[1]:]
		if sl := leadingSlashes.FindString(m); sl != "" && !linkTarget(b.String()) {
			// Text, such as "//nolint" or "a//b"; a link may follow in it.
			b.WriteString(sl)
			s = s[at[0]+len(sl):]
			continue
		}
		link := strings.TrimRight(m, linkEnd)
		_, host, _ := strings.Cut(link, "://")
		run := rest
		if i := strings.IndexAny(rest, " \t\r\n"); i >= 0 {
			run = rest[:i]
		}
		switch {
		case !t.allowed(link):
			b.WriteString(linkRemoved + m[len(link):])
		case !strings.ContainsAny(host, "/?#") && strings.Trim(run, linkEnd+")]}>`") != "":
			b.WriteString(linkRemoved)
			rest = rest[len(run):]
		default:
			b.WriteString(m)
		}
		s = rest
	}
}

// linkTarget reports whether "//host" after before is an address: nothing
// links it by itself, only as the target of a link or of a reference, or
// after a scheme whose colon is escaped.
func linkTarget(before string) bool {
	if strings.HasSuffix(before, ":") {
		return true
	}
	before = strings.TrimRightFunc(before, func(c rune) bool { return c <= ' ' || c == '<' || c == '>' })
	return strings.HasSuffix(before, "](") || strings.HasSuffix(before, "]:")
}

// link is the evidence link raw, "" when it is dropped.
func (t modelText) link(raw string) string {
	raw = strings.TrimSpace(raw)
	if bareLink.FindString(raw) != raw || !t.allowed(raw) {
		return ""
	}
	return strings.ReplaceAll(textutil.Redact(raw, t.secrets...), "@", "%40")
}

func (t modelText) allowed(raw string) bool {
	o := origin(raw)
	return o != "" && slices.Contains(t.origins, o)
}

// origin is the scheme, host and port of the web address raw, "" when it is
// none or carries a user.
func origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" {
		return ""
	}
	port := map[string]string{"http": "80", "https": "443"}[u.Scheme]
	if port == "" {
		return ""
	}
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + cmp.Or(u.Port(), port)
}

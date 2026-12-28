package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

func TestAssessTextKeepsOnlyOwnLinks(t *testing.T) {
	text := modelText{origins: []string{origin("https://gitlab.example.com"), origin("https://desk.example/base")}, secrets: []string{"hunter2-hunter2"}}
	const own = "https://gitlab.example.com/g/p/-/jobs/1"
	for in, want := range map[string]string{
		"see " + own + ".": "see " + own + ".",
		"see [the job](" + own + "#L4), \"" + own + "\"":               "see [the job](" + own + "#L4), \"" + own + "\"",
		"HTTPS://GitLab.Example.com:443/x":                             "HTTPS://GitLab.Example.com:443/x",
		"**https://desk.example/projects**":                            "**https://desk.example/projects**",
		"https://gitlab.example.com.evil.test/x!":                      linkRemoved + "!",
		"http://gitlab.example.com/x":                                  linkRemoved,
		"https://gitlab.example.com:8443/x":                            linkRemoved,
		"https://gitlab.example.com@evil.test/x":                       linkRemoved,
		"https://gitlab.example.com'.evil.test/x":                      linkRemoved,
		"[the job](https://gitlab.example.com.evil.test/x \"t\")":      "the job",
		"![pixel](//evil.test/p.png) [a](javascript:alert)":            "pixel a",
		"[a [b]](https://evil.test)":                                   "[a [b]](" + linkRemoved + ")",
		"[x]: //evil.test/a":                                           "[x]: " + linkRemoved,
		"go to www.evil.test or ftp://evil.test":                       "go to " + linkRemoved + " or " + linkRemoved,
		`<a href="&#104;ttps:&#47;&#47;evil.test">x</a>`:               `&lt;a href="` + linkRemoved + `">x&lt;/a>`,
		"<a href=\"https://gitlab.example.com\n(x@evil.test/p\">x</a>": "&lt;a href=\"https://gitlab.example.com\n(x@evil.test/p\">x&lt;/a>",
		// A renderer goes on after a bracket: the host is another one.
		"https://gitlab.example.com(x@evil.test/p now":              linkRemoved + " now",
		"[the job](https://gitlab.example.com(x)y@evil.test/p)":     "the job",
		"[the job](https://gitlab.example.com(((x)))y@evil.test/p)": "[the job](" + linkRemoved,
		"[the job](https://gitlab.example.com<x@evil.test/p)":       "[the job](" + linkRemoved,
		"https://gitlab.example.com[x]@evil.test":                   linkRemoved,
		"https://gitlab.example.com`x@evil.test":                    linkRemoved,
		"https://gitlab.example.com!(x@evil.test":                   linkRemoved,
		"https://gitlab.example.com(.evil.test/p":                   linkRemoved,
		`https://gitlab.example.com\@evil.test`:                     linkRemoved,
		`[x](\/\/evil.test) [y]: /\evil.test`:                       "x [y]: " + linkRemoved,
		"_www.evil.test_ and *www.evil.test*":                       "_" + linkRemoved + "_ and *" + linkRemoved + "*",
		"| a | b |\n|---|---|\n| " + own + "|https://evil.test |":   "| a | b |\n|---|---|\n| " + own + "|" + linkRemoved + " |",
		"https://gitlab.example.com|x@evil.test":                    linkRemoved,
		// Without a scheme only a target is a link, however it is written.
		"[x]:\n> <//evil.test>":                           "[x]:\n> <" + linkRemoved + ">",
		"[x](//evil.test/(((a))))":                        "[x](" + linkRemoved + "(((a))))",
		`[x](https\://evil.test) [y]: https\://evil.test`: `x [y]: https\:` + linkRemoved,
		`[y]: https\:\/\/evil.test`:                       `[y]: https\:` + linkRemoved,
		"//,https://evil.test":                            "//," + linkRemoved,
		// Code is no link.
		"add `//nolint:gosec`, //go:build linux, bazel //pkg:target": "add `//nolint:gosec`, //go:build linux, bazel //pkg:target",
		"a//b \\\\\\\\server // see (//x)":                           "a//b \\\\\\\\server // see (//x)",
		"`handlers[\"a\"](w, r)` m[k](x) f[0](v[1:])":                "`handlers[\"a\"](w, r)` m[k](x) f[0](v[1:])",
		"[docs](../docs/a.md)":                                       "[docs](../docs/a.md)",
		// What is dropped joins its surroundings to nothing new.
		"<[a](x:) href=//evil.test/p>click</a>":  "&lt;a href=//evil.test/p>click&lt;/a>",
		"<[img](x:) src=\"//evil.test/p.png\">":  "&lt;img src=\"//evil.test/p.png\">",
		"<[[a](x:)](y:) href=//evil.test>":       "&lt;a href=//evil.test>",
		"&#[6](x:)4;bob &#[6](x:)0;a href=x>":    "@bob &lt;a href=x>",
		"[[the job](x:)](//evil.test/p)":         "the job",
		"[[the job](x:)](https\\://evil.test/p)": "the job",
		// Only ASCII spaces end a link.
		"https://gitlab.example.com)\u00a0x@evil.test/p now": linkRemoved + " now",
		"https://gitlab.example.com)\u3000x@evil.test/p":     linkRemoved,
		"https://gitlab.example.com)\u2028x@evil.test/p":     linkRemoved,
		"https://gitlab.example.com)\u200bx@evil.test/p":     linkRemoved,
		"https://gitlab.example.com)\u0085x@evil.test/p":     linkRemoved,
		"https://gitlab.example.com)\fx@evil.test/p":         linkRemoved,
		"https://gitlab.example.com)\vx@evil.test/p":         linkRemoved,
		"https://gitlab.example.com\u00a0x@evil.test/p":      linkRemoved,
		"[a](https://gitlab.example.com\u00a0x@evil.test/p)": "a",
		"[a](https://gitlab.example.com\fx@evil.test/p)":     "[a](" + linkRemoved,
		"(https://gitlab.example.com)\nx@evil.test":          "(https://gitlab.example.com)\nx@evil.test",
		// Nothing follows the host, or the link has a path.
		"(https://gitlab.example.com), `https://gitlab.example.com`":   "(https://gitlab.example.com), `https://gitlab.example.com`",
		"<https://gitlab.example.com> [a](https://gitlab.example.com)": "<https://gitlab.example.com> [a](https://gitlab.example.com)",
		"[f](" + own + "/a_(b)) " + own + "(x@evil.test":               "[f](" + own + "/a_(b)) " + own + "(x@evil.test",
		own + ")[b](https://evil.test/(((x))))":                        own + ")[b](" + linkRemoved + "(((x))))",
		"&amp;#64;bob":                                                 "@bob",
		"token glpat-abcdefgh12345678 and hunter2-hunter2":             "token [redacted] and [redacted]",
		"#14 waits for !3 and `a/b`: 50% & more":                       "#14 waits for !3 and `a/b`: 50% & more",
	} {
		if got := text.clean(in); got != want {
			t.Errorf("clean(%q)\n got %q\nwant %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		" " + own + " ": own, "https://desk.example/x?a=@bob": "https://desk.example/x?a=%40bob",
		"https://gitlab.example.com.evil.test": "", "https://evil.test/" + own: "", own + ") [x](https://evil.test": "", "/g/p": "", "": "",
	} {
		if got := text.link(in); got != want {
			t.Errorf("link(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAssessSchemaRequiresASummaryAndAllowsSteps(t *testing.T) {
	var schema struct {
		Required   []string `json:"required"`
		Properties struct {
			Summary struct {
				Required   []string `json:"required"`
				Properties map[string]struct {
					MaxLength int `json:"maxLength"`
					MaxItems  int `json:"maxItems"`
				} `json:"properties"`
			} `json:"summary"`
			Options struct {
				Items struct {
					Required   []string `json:"required"`
					Properties map[string]struct {
						MaxLength int `json:"maxLength"`
					} `json:"properties"`
				} `json:"items"`
			} `json:"options"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(assessSchema), &schema); err != nil {
		t.Fatal(err)
	}
	sum, opt := schema.Properties.Summary, schema.Properties.Options.Items
	if !slices.Contains(schema.Required, "summary") || !slices.Equal(sum.Required, []string{"what", "why", "confidence", "evidence"}) ||
		sum.Properties["what"].MaxLength != aiv1.MaxProblemWhat || sum.Properties["why"].MaxLength != aiv1.MaxProblemWhy || sum.Properties["evidence"].MaxItems != maxSummaryEvidence {
		t.Fatalf("the summary: %+v", sum)
	}
	if opt.Properties["steps"].MaxLength != aiv1.MaxPromptOptionSteps || slices.Contains(opt.Required, "steps") {
		t.Fatalf("steps are optional: %+v", opt)
	}
}

// The summary is recorded, inert and without foreign links, one per issue, and
// the prompt shows it.
func TestAssessmentRecordsItsSummary(t *testing.T) {
	e := newAssessEnv(t, "")
	host := e.r.DeskURL
	if host == "" {
		e.r.DeskURL = "https://desk.example"
		host = e.r.DeskURL
	}
	e.patchStatus(t, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{}
		for i := range int64(aiv1.MaxPilotSummaries) {
			s.Pilot.Summaries = append(s.Pilot.Summaries, aiv1.PilotSummary{IssueIID: i + 1, EventKey: "old"})
		}
	})
	e.engine.assessment.Summary = &AssessSummary{What: "/close: #1 waits\nfor @bob", Why: strings.Repeat("ü", 2000), Confidence: "sure",
		Evidence: []AssessEvidence{{Text: "the job", URL: host + "/x"}, {Text: "@bob said", URL: host + ".evil.test/x"}, {URL: "https://evil.test"}}}
	e.engine.assessment.Options[1] = AssessOption{Label: "Install it by hand", Steps: "Add `rust` to the image.\n/merge https://evil.test"}
	e.step(t)
	list := e.task(t).Status.Pilot.Summaries
	if len(list) != aiv1.MaxPilotSummaries || list[0].IssueIID != 2 {
		t.Fatalf("one per issue: %+v", list)
	}
	got := list[len(list)-1]
	s := got.Summary
	if got.IssueIID != 1 || got.EventKey != "stuck/1/sha3" || got.At.IsZero() || s.By != aiv1.SummaryByPilot || s.Confidence != aiv1.ProblemUnknown {
		t.Fatalf("the newest is last: %+v", got)
	}
	if s.What != "\u200b/close: #1 waits for @\u200bbob" || utf8.RuneCountInString(s.Why) > aiv1.MaxProblemWhy {
		t.Fatalf("one inert line, within the limits: %q, %d", s.What, utf8.RuneCountInString(s.Why))
	}
	if want := []aiv1.ProblemEvidence{{Text: "the job", URL: host + "/x"}, {Text: "@\u200bbob said"}}; !slices.Equal(s.Evidence, want) {
		t.Fatalf("evidence %+v, want %+v", s.Evidence, want)
	}
	p := e.proposed(t)
	if !strings.Contains(p.Context, "**What is wrong:** "+s.What) || !strings.Contains(p.Context, "- the job: "+host+"/x") || strings.Contains(p.Context, "evil") {
		t.Fatalf("the prompt shows it:\n%s", p.Context)
	}
	if labels(p.Options) != "Run #1 again with the toolchain+* | Install it by hand | Do nothing" ||
		p.Options[1].Steps != "Add `rust` to the image.\n\u200b/merge "+linkRemoved {
		t.Fatalf("the fix by hand: %+v", p.Options)
	}
}

// The operator publishes an action's note and title, e.g. as a new issue.
func TestAssessmentCleansTheTextsOfItsActions(t *testing.T) {
	e := newAssessEnv(t, "")
	e.engine.assessment.Options[0].Actions = []ProposalAction{{Tool: "openIssue", Title: "Pin it, see www.evil.test",
		Note: "![](https://evil.test/p) glpat-abcdefgh12345678 https://gitlab.example.com.evil.test/x\nadd `//nolint:gosec`"}}
	e.step(t)
	a := e.proposed(t).Options[0].Actions[0]
	if a.Title != "Pin it, see "+linkRemoved || a.Note != " "+textutil.RedactedText+" "+linkRemoved+"\nadd `//nolint:gosec`" {
		t.Fatalf("title %q, note %q", a.Title, a.Note)
	}
}

func TestAssessOptionsCutTheSteps(t *testing.T) {
	got, _ := assessOptions([]AssessOption{{Label: "By hand", Steps: strings.Repeat("ü", 1200)}})
	if n := utf8.RuneCountInString(got[0].Steps); n != aiv1.MaxPromptOptionSteps || !strings.HasSuffix(got[0].Steps, "…") {
		t.Fatalf("steps of %d characters", n)
	}
}

func TestAssessmentWithoutASummaryIsRefused(t *testing.T) {
	for name, s := range map[string]*AssessSummary{"none": nil, "empty": {What: " ", Why: "x"}} {
		t.Run(name, func(t *testing.T) {
			e := newAssessEnv(t, "")
			e.engine.assessment.Summary = s
			if _, err := e.r.Step(context.Background()); err != nil {
				t.Fatal(err)
			}
			if notes := botNotes(e.gl, 5); len(notes) != 1 || !strings.Contains(notes[0], "could not assess it") {
				t.Fatalf("the run failed: %q", notes)
			}
			if ps := e.task(t).Status.Pilot; ps != nil && len(ps.Proposed)+len(ps.Summaries) != 0 {
				t.Fatalf("nothing is recorded: %+v", ps)
			}
		})
	}
}

func TestAssessmentWithoutOwnersRecordsItsSummary(t *testing.T) {
	e := newAssessEnv(t, "")
	task := e.task(t)
	task.Spec.Owners = nil
	if err := e.k8s.Update(context.Background(), &task); err != nil {
		t.Fatal(err)
	}
	e.step(t)
	if ps := e.task(t).Status.Pilot; ps == nil || len(ps.Proposed) != 0 || len(ps.Summaries) != 1 {
		t.Fatalf("a summary without a prompt: %+v", ps)
	}
}

// The pilot's budget of the env is $20.
func TestAssessmentSpendsAtMostTwoDollars(t *testing.T) {
	for spent, want := range map[string]float64{"10.0000": 2, "19.0000": 1} {
		e := newAssessEnv(t, spent)
		e.step(t)
		if len(e.engine.calls) != 1 || fmt.Sprint(e.engine.calls[0].MaxBudgetUSD) != fmt.Sprint(aiv1.ShowCost(want)) {
			t.Errorf("$%s of $20 spent: the call gets %v, want %v", spent, e.engine.calls[0].MaxBudgetUSD, want)
		}
	}
}

func TestAssessPromptAsksForTheRootCauseAndAFix(t *testing.T) {
	ask, _, _ := strings.Cut(buildAssessPrompt(aiv1.PilotEvent{Key: "stuck/1/sha3", Text: "x"}, "", "{}", ""), "<untrusted-data>")
	for _, want := range []string{"Follow the cause to its root", "decisions of people concretely", "say what you do not know", "at least one other that fixes the problem", "`steps`"} {
		if !strings.Contains(ask, want) {
			t.Errorf("the task lacks %q:\n%s", want, ask)
		}
	}
}

// A mainHealth prompt keeps the operator's options, with the summary beside
// them; its texts carry no secret.
func TestAssessmentOfMainKeepsTheOperatorsOptions(t *testing.T) {
	e := newAssessEnv(t, "")
	ev := aiv1.PilotEvent{Key: "main-red/1", IssueIID: 1, PipelineID: 1, Request: 1, Text: "main is red"}
	if !aiv1.MainHealthEvent(ev) {
		t.Fatal("no main health event")
	}
	e.setEvent(t, ev)
	e.engine.assessment.Evidence = "leaked glpat-abcdefgh12345678"
	e.step(t)
	p := e.proposed(t)
	if p.Kind != aiv1.PromptMainHealth || strings.Contains(labels(p.Options), "toolchain") || !strings.Contains(p.Context, "**What is wrong:** `rust:lint` of #1 fails") ||
		!strings.Contains(p.Context, "leaked "+textutil.RedactedText) {
		t.Fatalf("the operator's options and the summary: %+v", p)
	}
}

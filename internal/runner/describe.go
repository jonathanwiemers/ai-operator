package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/conventional"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// The runner owns the part of the merge request description between these
// markers; text around it (the closing pattern, a human's notes) stays.
const (
	descriptionBegin = "<!-- ai-operator:description -->"
	descriptionEnd   = "<!-- /ai-operator:description -->"
)

// descriptionPlaceholder fills the block until the first push is described.
const descriptionPlaceholder = "_The agent is working on this. The description follows with the first push; progress, reports and decisions are in the comments._"

// legacyDescription is what merge requests were opened with before the
// runner wrote descriptions.
const legacyDescription = "Closes #%d\n\nThe agent works on this; its progress, reports and decisions are in the comments."

const describeSystemPrompt = `You write the description of a merge request in an automated GitLab
workflow. Another agent implemented the change; reviewers and a human read
your description to understand it before they read the diff.

Describe the whole change of the branch against the default branch as it is
now, not the history of how it got there. You get the issue, the diff and the
previous description, if there is one: keep what is still right, fix what
changed.

- why: the problem or goal, in one to three sentences, from the issue.
- what: what changes for users or callers, as a short list.
- how: the approach and the main code changes (files, types, functions) a
  reviewer should know, as a short list; trade-offs and anything to look at
  closely.
- verification: the tests added or changed and how the change was checked.
  Claim no checks you cannot see in the diff or the implementer's summary.
- diagram: a mermaid diagram of the change (flowchart, sequenceDiagram,
  stateDiagram-v2, classDiagram or erDiagram), only when it makes the change
  easier to grasp: a new or changed flow between components, a state machine,
  a data model. At most about 15 nodes, no styling. Empty for small, local,
  docs-only or config-only changes. Only the diagram source, no code fence.

Markdown without headings, terse. Do not mention people with "@". You cannot
change files or talk to GitLab; a separate program updates the merge request
from your structured answer.`

const describeSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["why", "what", "how", "verification", "diagram"],
  "properties": {
    "why": {"type": "string"},
    "what": {"type": "string"},
    "how": {"type": "string"},
    "verification": {"type": "string"},
    "diagram": {"type": "string", "description": "Mermaid source without a code fence, or empty."}
  }
}`

// DescribeAnswer is the describer's answer.
type DescribeAnswer struct {
	Why          string `json:"why"`
	What         string `json:"what"`
	How          string `json:"how"`
	Verification string `json:"verification"`
	Diagram      string `json:"diagram"`
	// Title is the merge request's Conventional Commits title, asked for
	// while workflow.conventionalCommits is on.
	Title string `json:"title,omitempty"`
}

// describeSchemaFor is describeSchema; with types it also requires a
// Conventional Commits title.
func describeSchemaFor(types []string) string {
	if types == nil {
		return describeSchema
	}
	pattern, _ := json.Marshal(conventional.Pattern(types))
	desc, _ := json.Marshal(`The merge request title in Conventional Commits format: type(scope): subject. One line, at most 72 characters, ` +
		`no "Draft:" prefix. Type and scope summarise the whole change of the branch. Types: ` + strings.Join(types, ", ") + ".")
	s := strings.Replace(describeSchema, `"required": ["why", "what", "how", "verification", "diagram"]`,
		`"required": ["why", "what", "how", "verification", "diagram", "title"]`, 1)
	return strings.Replace(s, `"diagram": {"type": "string", "description": "Mermaid source without a code fence, or empty."}`,
		`"diagram": {"type": "string", "description": "Mermaid source without a code fence, or empty."},
    "title": {"type": "string", "pattern": `+string(pattern)+`, "description": `+string(desc)+`}`, 1)
}

// describeTitleNote ends the describer's prompt while
// workflow.conventionalCommits is on.
const describeTitleNote = "\nAlso write the merge request's `title` in the Conventional Commits format of the schema " +
	"(`type(scope): subject`), one line for the whole change: the merge squashes the branch into a commit with this title.\n"

// mrTitle is the title the merge request should get for the describer's
// title, "" to keep cur. why says why cur is kept: "invalid" for a title
// that does not follow Conventional Commits, "renamed" for a title a human
// set (neither the issue's title nor last, the title the runner last set),
// "" when cur is right already or is replaced.
func mrTitle(cur string, draft bool, title string, types []string, issueTitle, last string) (want, why string) {
	title = strings.TrimSpace(title)
	if strings.Contains(title, "\n") || !conventional.Valid(title, types) {
		return "", "invalid"
	}
	bare := strings.TrimSpace(gitlab.ReadyTitle(cur))
	if bare != title && bare != strings.TrimSpace(issueTitle) && (last == "" || bare != last) {
		return "", "renamed"
	}
	want = title
	if draft {
		want = gitlab.DraftTitle(title)
	}
	if want == cur {
		return "", ""
	}
	return want, ""
}

// newDescription is the description a merge request is opened with.
func newDescription(iid int64) string {
	return descriptionBlock(descriptionPlaceholder) + fmt.Sprintf("\n\nCloses #%d", iid)
}

func descriptionBlock(body string) string {
	return descriptionBegin + "\n" + body + "\n" + descriptionEnd
}

// managedDescription returns the text of the runner's block in a
// description, and whether there is one.
func managedDescription(desc string) (string, bool) {
	_, after, ok := strings.Cut(desc, descriptionBegin)
	if !ok {
		return "", false
	}
	rest := after
	before0, _, ok0 := strings.Cut(rest, descriptionEnd)
	if !ok0 {
		return "", false
	}
	return strings.TrimSpace(before0), true
}

// withDescription puts body into the runner's block of desc. Without a
// block, the legacy placeholder is replaced; a description a human wrote
// follows the block.
func withDescription(desc, body string, iid int64) string {
	block := descriptionBlock(body)
	if d, ok := replaceBlock(desc, block); ok {
		return d
	}
	if d := strings.TrimSpace(desc); d == "" || d == fmt.Sprintf(legacyDescription, iid) {
		return block + fmt.Sprintf("\n\nCloses #%d", iid)
	}
	return block + "\n\n" + desc
}

// withCompanionDescription is withDescription for a companion's merge
// request: never a closing pattern, "#<iid>" there is another project's
// issue.
func withCompanionDescription(desc, body string) string {
	block := descriptionBlock(body)
	if d, ok := replaceBlock(desc, block); ok {
		return d
	}
	if d := strings.TrimSpace(desc); d != "" {
		return block + "\n\n" + desc
	}
	return block
}

// replaceBlock puts block in place of the runner's block of desc, if it
// has one.
func replaceBlock(desc, block string) (string, bool) {
	if i := strings.Index(desc, descriptionBegin); i >= 0 {
		if j := strings.Index(desc[i:], descriptionEnd); j >= 0 {
			return desc[:i] + block + desc[i+j+len(descriptionEnd):], true
		}
	}
	return "", false
}

// mermaidTypes are the diagram types a description may carry.
var mermaidTypes = []string{"flowchart", "graph", "sequenceDiagram", "stateDiagram", "stateDiagram-v2", "classDiagram", "erDiagram"}

// maxDiagram bounds the diagram source; bigger ones do not help a reviewer.
const maxDiagram = 5000

// cleanDiagram returns the diagram source without a code fence, or "" if it
// is not a diagram the description should carry.
func cleanDiagram(d string) string {
	d = strings.TrimSpace(d)
	if rest, ok := strings.CutPrefix(d, "```"); ok {
		rest = strings.TrimPrefix(rest, "mermaid")
		d = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "```"))
	}
	if d == "" || len(d) > maxDiagram || strings.Contains(d, "```") || strings.Contains(d, "<!--") {
		return ""
	}
	first := strings.Fields(d)[0]
	if slices.Contains(mermaidTypes, first) {
		return d
	}
	return ""
}

// renderDescription renders the describer's answer; the diagram comes last.
func renderDescription(a DescribeAnswer) (string, error) {
	if strings.TrimSpace(a.What) == "" {
		return "", fmt.Errorf("the describer returned no description")
	}
	var b strings.Builder
	for _, sec := range []struct{ title, text string }{
		{"Why", a.Why}, {"What", a.What}, {"How", a.How}, {"Verification", a.Verification},
	} {
		if strings.TrimSpace(sec.text) != "" {
			fmt.Fprintf(&b, "### %s\n\n%s\n\n", sec.title, notify.Inert(sec.text))
		}
	}
	if d := cleanDiagram(a.Diagram); d != "" {
		fmt.Fprintf(&b, "### Diagram\n\n```mermaid\n%s\n```\n\n", d)
	}
	b.WriteString("<sub>Written by the agent from the branch's diff and rewritten after each push that changes it; text outside this part stays.</sub>")
	return b.String(), nil
}

// buildDescribePrompt is the describer's prompt. companionOf is set for a
// companion's merge request: it names the home merge request, and the diff
// is the companion repository's, which the describer's checkout lacks.
func buildDescribePrompt(issue *gitlab.Issue, summary, previous, base, stat, diff, companionOf string) string {
	var b strings.Builder
	if companionOf != "" {
		fmt.Fprintf(&b, "Describe the companion merge request of issue #%d: %s\n\n", issue.IID, issue.Title)
		fmt.Fprintf(&b, "The issue changes two repositories. This merge request is the change in the companion repository; "+
			"the home merge request %s has the rest and lands first. Describe only the companion's diff below; "+
			"the issue and the summary cover both.\n\n", companionOf)
	} else {
		fmt.Fprintf(&b, "Describe the merge request of issue #%d: %s\n\n", issue.IID, issue.Title)
	}
	fmt.Fprintf(&b, "## Issue description\n\n%s\n\n", untrustedData(issue.Description))
	if s := strings.TrimSpace(summary); s != "" {
		fmt.Fprintf(&b, "## Summary of the implementer's last run\n\n%s\n\n", s)
	}
	if previous != "" && previous != descriptionPlaceholder {
		fmt.Fprintf(&b, "## Previous description\n\n%s\n\n", previous)
	}
	fmt.Fprintf(&b, "## Changed files\n\n```\n%s\n```\n\n", stat)
	switch {
	case len(diff) <= defaultInlineDiff:
		fmt.Fprintf(&b, "## Diff\n\n```diff\n%s\n```\n", diff)
	case companionOf != "":
		b.WriteString("The diff is too large to include, and the companion repository is not in your checkout: describe it from the changed files above.\n")
	default:
		fmt.Fprintf(&b, "The diff is too large to include. Inspect it with `git diff origin/%s...HEAD -- <file>`.\n", base)
	}
	return b.String()
}

// mergeRequestChange is the describer's why and what within the bounds of
// the task's status.
func mergeRequestChange(why, what string) *aiv1.MergeRequestChange {
	// Truncate adds an ellipsis to what it cuts: one character.
	return &aiv1.MergeRequestChange{Why: textutil.Truncate(strings.TrimSpace(why), aiv1.MaxChangeWhy-1),
		What: textutil.Truncate(strings.TrimSpace(what), aiv1.MaxChangeWhat-1)}
}

// describeTarget is the merge request a describer call writes.
type describeTarget struct {
	gl      gitlab.API
	project string
	mrIID   int64
	// repo is the tree whose diff against base is described: homeTree or a
	// companion's slug.
	repo, base string
	// described is the state's hash of the diff last described there.
	described *string
	// change is the state's text of that description for the task status;
	// nil for a companion's merge request, which stores none.
	change **aiv1.MergeRequestChange
	// links are the runner's link lines at the head of the block.
	links []string
	// companionOf is the home merge request ("<project>!<iid>") of a
	// companion's merge request; "" for the home merge request.
	companionOf string
	// types are the Conventional Commits types while
	// workflow.conventionalCommits is on, for the home merge request: the
	// describer then writes its title too. title is the state's title the
	// runner last set.
	types []string
	title *string
}

// describe rewrites the runner's part of a merge request description when
// the tree's diff changed since it was last described. A problem comes back
// as a notice for the report; only a failed state save after the update
// fails the run, since the state keeps the agent from describing the same
// diff again. first is set when the description was written for the first
// time.
func (r *Runner) describe(ctx context.Context, role aiv1.DescribeSpec, issue *gitlab.Issue, summary string, t describeTarget,
	st *state, out *Outcome) (first bool, notice string, err error) {
	name, what := "describe merge request", "The merge request description"
	if t.companionOf != "" {
		name, what = "describe companion merge request", "The companion merge request's description"
	}
	s := r.step(ctx, name)
	skip := func(why string, err error) (bool, string, error) {
		s.done("not updated: "+why, "error", err.Error())
		return false, what + " was not updated: " + why, nil
	}
	diff, stat, err := r.Agent.Diff(ctx, t.repo, t.base)
	if err != nil {
		return skip(textutil.Truncate(err.Error(), 300), err)
	}
	if strings.TrimSpace(diff) == "" {
		s.done("no changes to describe")
		return false, "", nil
	}
	sum := sha256.Sum256([]byte(diff))
	hash := hex.EncodeToString(sum[:])
	if hash == *t.described {
		s.done("the diff is described already")
		return false, "", nil
	}
	mr, err := t.gl.GetMergeRequest(ctx, t.project, t.mrIID)
	if err != nil {
		return skip("reading the merge request failed", err)
	}
	previous, ok := managedDescription(mr.Description)
	previous = stripLinks(previous)
	first = !ok || previous == descriptionPlaceholder
	titled := t.types != nil && t.title != nil
	schema, prompt := describeSchema, buildDescribePrompt(issue, summary, previous, t.base, stat, diff, t.companionOf)
	if titled {
		schema, prompt = describeSchemaFor(t.types), prompt+describeTitleNote
	}
	inv := roleInvocation(role.RoleSpec, describeSystemPrompt, readOnlyTools, schema, true)
	inv.Role, inv.Kind = "describe", aiv1.CallKindDescribe
	inv = withNoPersistence(inv, role.Engine)
	answer, res, err := invokeAs[DescribeAnswer](ctx, r, role.RoleSpec, inv, prompt, &out.CostUSD)
	if err != nil {
		return skip("the describer failed: "+textutil.Truncate(err.Error(), 300), err)
	}
	// Describers are read-only, and run in the home checkout; discard
	// anything they touched anyway.
	if err := r.Agent.Reset(ctx, homeTree); err != nil {
		r.log().Info("could not reset the checkout after the describer", "error", err.Error())
	}
	body, err := renderDescription(answer)
	if err != nil {
		return skip(err.Error(), err)
	}
	body = withLinks(body, t.links...)
	// Read again: a human may have edited the description meanwhile.
	if mr, err = t.gl.GetMergeRequest(ctx, t.project, t.mrIID); err != nil {
		return skip("reading the merge request failed", err)
	}
	desc := withDescription(mr.Description, body, issue.IID)
	if t.companionOf != "" {
		desc = withCompanionDescription(mr.Description, body)
	}
	opts := gitlab.UpdateMergeRequestOptions{Description: desc}
	var kept string
	if titled {
		// The title as read just now: a rename during the run stays.
		opts.Title, kept = mrTitle(mr.Title, mr.Draft, answer.Title, t.types, issue.Title, *t.title)
		switch kept {
		case "invalid":
			r.log().Info("the describer's title does not follow Conventional Commits, the merge request title stays",
				"title", textutil.Truncate(answer.Title, 200))
		case "renamed":
			r.log().Info("the merge request was renamed by hand, its title stays", "title", mr.Title)
		}
	}
	if _, err := t.gl.UpdateMergeRequest(ctx, t.project, t.mrIID, opts); err != nil {
		return skip("GitLab refused it", err)
	}
	if opts.Title != "" {
		*t.title = strings.TrimSpace(gitlab.ReadyTitle(opts.Title))
	}
	*t.described = hash
	if t.change != nil {
		*t.change = mergeRequestChange(answer.Why, answer.What)
	}
	if err := r.saveState(*st); err != nil {
		r.log().Error(err, "saving the described diff")
		return false, "", s.fail(err)
	}
	s.done(agentResult(role.RoleSpec, res, ""), "costUSD", res.CostUSD, "diagram", cleanDiagram(answer.Diagram) != "", "first", first,
		"title", opts.Title, "titleKept", kept)
	return first, "", nil
}

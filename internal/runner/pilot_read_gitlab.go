package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/timefmt"
)

const (
	pilotListMax    = 30  // comments, threads, pipelines, commits, issues
	pilotEntriesMax = 200 // jobs, linked issues, files of a folder
	pilotLogLines   = 300 // of a job log's end
	// pilotEditableBytes is the longest description an editIssue may replace:
	// the read shows it whole.
	pilotEditableBytes = 30_000
	pilotLogBytes      = 30_000  // below maxPilotReadChars, which would cut the end off
	pilotLogMatches    = 5       // of a text in a job log, the last ones
	pilotLogAround     = 15      // lines before and after each
	pilotFileBytes     = 1 << 20 // of a repository file
	pilotHiddenMax     = 2000    // confidential issues ListIssues can return
	pilotHideMin       = 3       // characters of a title worth hiding
	pilotHideAnywhere  = 12      // characters from which a title is hidden inside words too
	pilotNotReadable   = "is not readable"
)

// pilotGitLab is what the pilot's operations can call: reads only, so none
// of them can write.
type pilotGitLab interface {
	GetProject(ctx context.Context, project string) (*gitlab.Project, error)
	ListIssues(ctx context.Context, project string, opts gitlab.ListIssuesOptions) ([]gitlab.Issue, error)
	GetIssue(ctx context.Context, project string, iid int64) (*gitlab.Issue, error)
	ListIssueNotesNewest(ctx context.Context, project string, iid int64, n int) ([]gitlab.Note, error)
	ListIssueLinks(ctx context.Context, project string, iid int64) ([]gitlab.LinkedIssue, error)
	GetMergeRequest(ctx context.Context, project string, iid int64) (*gitlab.MergeRequest, error)
	GetMergeRequestApprovals(ctx context.Context, project string, iid int64) (*gitlab.Approvals, error)
	ListMergeRequestDiscussions(ctx context.Context, project string, iid int64) ([]gitlab.Discussion, error)
	ListMergeRequestDiffs(ctx context.Context, project string, iid int64) ([]gitlab.Diff, error)
	ListPipelines(ctx context.Context, project string, opts gitlab.ListPipelinesOptions) ([]gitlab.Pipeline, error)
	ListPipelineJobs(ctx context.Context, project string, pipelineID int64, scope string) ([]gitlab.Job, error)
	JobTrace(ctx context.Context, project string, jobID int64) (string, error)
	ListCommits(ctx context.Context, project, ref string, n int) ([]gitlab.Commit, error)
	ListRepositoryTree(ctx context.Context, project, path, ref string, recursive bool) ([]gitlab.TreeEntry, error)
	GetRawFile(ctx context.Context, project, path, ref string, max int64) ([]byte, error)
}

// pilotGitLabReads are the GitLab operations of one agent call. secrets are
// the runner's tokens besides processSecrets, as in pilotReadServer.
func pilotGitLabReads(gl pilotGitLab, home string, gate CrossRepo, secrets []string) []pilotRead {
	g := &pilotGitLabReader{gl: gl, home: home, gate: gate, secrets: slices.Concat(processSecrets(), secrets), confidential: map[string][]gitlab.Issue{}}
	number := func(what string) pilotReadParam {
		return pilotReadParam{Type: "integer", Description: what, Required: true}
	}
	return []pilotRead{
		g.op("gitlab_issue", "Read an issue with its links and newest comments.",
			map[string]pilotReadParam{"issue": number("The issue's number (#).")}, g.issue),
		g.op("gitlab_search_issues", "Search the titles and descriptions of issues, newest first.",
			map[string]pilotReadParam{
				"text":  {Type: "string", Description: "The words to search for.", Required: true},
				"state": {Type: "string", Description: "Default all.", Enum: []string{"opened", "closed", "all"}},
			}, g.searchIssues),
		g.op("gitlab_merge_request", "Read a merge request: its state, approvals and discussions, or its diff.",
			map[string]pilotReadParam{
				"merge_request": number("The merge request's number (!)."),
				"part":          {Type: "string", Description: "Default discussions.", Enum: []string{"discussions", "diff"}},
			}, g.mergeRequest),
		g.op("gitlab_pipelines", "Give one of branch, merge_request, pipeline and job: the newest pipelines of a branch or merge request, the jobs of a pipeline, or the log of a job.",
			map[string]pilotReadParam{
				"branch":        {Type: "string"},
				"merge_request": {Type: "integer", Description: "The merge request's number (!)."},
				"pipeline":      {Type: "integer", Description: "The pipeline's ID."},
				"job":           {Type: "integer", Description: "The job's ID."},
				"text":          {Type: "string", Description: "With job: show the lines around this text instead of the log's end."},
			}, g.pipelines),
		g.op("gitlab_repository", "Read the newest commits of a branch, or a file or folder.",
			map[string]pilotReadParam{
				"show": {Type: "string", Enum: []string{"commits", "path"}, Required: true},
				"ref":  {Type: "string", Description: "A branch, tag or commit. Default: the default branch."},
				"path": {Type: "string", Description: "With show=path: the file or folder. Default: the top folder."},
			}, g.repository),
	}
}

type pilotGitLabReader struct {
	gl   pilotGitLab
	home string
	gate CrossRepo
	// secrets are redacted before titles are hidden, see clean.
	secrets []string

	mu sync.Mutex
	// confidential issues of the projects read so far, longest title first.
	confidential map[string][]gitlab.Issue
}

// pilotArgs are checked parameters; one that was left out is "" or 0.
type pilotArgs map[string]any

func (a pilotArgs) str(name string) string { s, _ := a[name].(string); return s }
func (a pilotArgs) num(name string) int64  { n, _ := a[name].(int); return int64(n) }

// op makes an operation of read. It holds what all of them share: the
// parameter checks, the project, the priority and hiding confidential titles.
func (g *pilotGitLabReader) op(name, description string, params map[string]pilotReadParam, read func(ctx context.Context, project string, a pilotArgs) (string, error)) pilotRead {
	params["project"] = pilotReadParam{Type: "string", Description: "The full path of a companion repository. Default: this project."}
	return pilotRead{Name: name, Description: description, Params: params, Read: func(ctx context.Context, args map[string]any) (string, error) {
		for name, v := range args {
			if err := checkPilotArg(name, v); err != nil {
				return "", err
			}
		}
		project, err := g.project(pilotArgs(args).str("project"))
		if err != nil {
			return "", err
		}
		ctx = gitlab.WithPriority(ctx, gitlab.Background)
		var text string
		hidden, err := g.hidden(ctx, project)
		if err == nil {
			text, err = read(ctx, project, args)
		}
		if _, paced := errors.AsType[*gitlab.PacedError](err); paced || gitlab.StatusCode(err) == http.StatusTooManyRequests {
			return "", errors.New("not read: GitLab's rate limit is reached, and the rest is kept for the operator's work. Try again in a minute, or answer with what you know and say what you could not check")
		}
		if err != nil {
			return "", errors.New(g.clean(err.Error(), hidden))
		}
		return g.clean(text, hidden), nil
	}}
}

// checkPilotArg refuses numbers that are not positive and, in all strings
// but a searched text, what could lead out of a path or ref.
func checkPilotArg(name string, v any) error {
	switch v := v.(type) {
	case int:
		if v <= 0 {
			return fmt.Errorf("%s must be positive", name)
		}
	case string:
		if name == "text" {
			if strings.TrimSpace(v) == "" {
				return errors.New("text is empty")
			}
			return nil
		}
		if strings.Contains(v, "..") || strings.ContainsFunc(v, unicode.IsControl) {
			return fmt.Errorf("%s must not contain .. or control characters", name)
		}
		for seg := range strings.SplitSeq(v, "/") {
			if v != "" && (seg == "" || seg == ".") {
				return fmt.Errorf("%s must not have empty or . segments, nor a / at its start or end", name)
			}
		}
	}
	return nil
}

// project is the home project for "", or the companion the cluster grants.
func (g *pilotGitLabReader) project(name string) (string, error) {
	p := aiv1.NormalizeProject(name)
	if p == "" || p == aiv1.NormalizeProject(g.home) {
		return g.home, nil
	}
	// GitLab takes a number for a project's ID, which the lists do not know.
	if !strings.Contains(p, "/") {
		return "", fmt.Errorf("%q %s: a project is given by its full path, like group/app", p, pilotNotReadable)
	}
	if _, reason := g.gate.resolve(g.home, p); reason != "" {
		return "", fmt.Errorf("%s %s: %s", p, pilotNotReadable, reason)
	}
	return p, nil
}

// hidden returns the confidential issues whose titles a result about project
// must not show: its own and the home project's. It reads each project once,
// and nothing of a project is read when that fails.
func (g *pilotGitLabReader) hidden(ctx context.Context, project string) ([]gitlab.Issue, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []gitlab.Issue
	for _, p := range slices.Compact([]string{g.home, project}) {
		issues, ok := g.confidential[p]
		if !ok {
			if p != g.home {
				// The old path of a moved project leads to the new one, which
				// can be on the never list.
				proj, err := g.gl.GetProject(ctx, p)
				if err != nil {
					return nil, err
				}
				if aiv1.NormalizeProject(proj.PathWithNamespace) != p {
					return nil, fmt.Errorf("%s %s: it moved, use its current path", p, pilotNotReadable)
				}
			}
			var err error
			issues, err = g.gl.ListIssues(ctx, p, gitlab.ListIssuesOptions{State: "all", NewestFirst: true, ConfidentialOnly: true})
			if err != nil {
				return nil, err
			}
			if len(issues) >= pilotHiddenMax {
				return nil, fmt.Errorf("%s %s: it has too many confidential issues to hide them all", p, pilotNotReadable)
			}
			g.confidential[p] = issues
		}
		out = append(out, issues...)
	}
	slices.SortStableFunc(out, func(a, b gitlab.Issue) int { return cmp.Compare(len(b.Title), len(a.Title)) })
	return out, nil
}

// clean redacts text and hides the confidential issues in it. In this order:
// anyone may be able to choose a confidential title, and one like "glpat-"
// would take the start off a token, which Redact then does not find.
func (g *pilotGitLabReader) clean(text string, issues []gitlab.Issue) string {
	text = redactRead(text, g.secrets)
	flat := strings.ToLower(strings.Join(strings.Fields(text), " "))
	for _, is := range issues {
		title := strings.Join(strings.Fields(redactRead(is.Title, g.secrets)), " ") // as it is in text now
		if utf8.RuneCountInString(title) >= pilotHideMin && strings.Contains(flat, strings.ToLower(title)) {
			text = hideTitle(text, title)
		}
		if branch := fmt.Sprintf("%s%d-", gitlab.AgentBranchPrefix, is.IID); strings.Contains(flat, branch) {
			text = regexp.MustCompile(`(?i)`+branch+`[\w-]+`).ReplaceAllLiteralString(text, branch+"[confidential]")
		}
	}
	return text
}

// anySpace matches what strings.Fields splits at; \s is ASCII only.
const anySpace = `[\s\v\x{85}\p{Z}]+`

// hideTitle replaces title in text, however it is spaced and cased. A short
// one is left alone inside a longer word, or it would garble the text.
func hideTitle(text, title string) string {
	re := regexp.MustCompile(`(?i)` + strings.ReplaceAll(regexp.QuoteMeta(title), " ", anySpace))
	short := utf8.RuneCountInString(title) < pilotHideAnywhere
	// ASCII only: other scripts, like Chinese, put no space between words.
	letter := func(i int) bool {
		return i >= 0 && i < len(text) && (text[i] >= '0' && text[i] <= '9' || text[i]|0x20 >= 'a' && text[i]|0x20 <= 'z')
	}
	var b strings.Builder
	done := 0
	for from := 0; ; {
		m := re.FindStringIndex(text[from:])
		if m == nil {
			return b.String() + text[done:]
		}
		start, end := from+m[0], from+m[1]
		if short && (letter(start-1) && letter(start) || letter(end-1) && letter(end)) {
			_, size := utf8.DecodeRuneInString(text[start:])
			from = start + size
			continue
		}
		b.WriteString(text[done:start] + "[title of a confidential issue]")
		done, from = end, end
	}
}

func (g *pilotGitLabReader) issue(ctx context.Context, project string, a pilotArgs) (string, error) {
	iid := a.num("issue")
	is, err := g.gl.GetIssue(ctx, project, iid)
	if err != nil {
		return "", err
	}
	if is.Confidential {
		return fmt.Sprintf("Issue #%d is confidential.", iid), nil
	}
	links, err := g.gl.ListIssueLinks(ctx, project, iid)
	if err != nil {
		return "", err
	}
	notes, err := g.gl.ListIssueNotesNewest(ctx, project, iid, pilotListMax)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Issue %s#%d: %s\nstate %s, labels %s, author %s, created %s, updated %s, closed %s\n",
		project, iid, is.Title, is.State, strings.Join(is.Labels, ", "), is.Author.Username, pilotTime(is.CreatedAt), pilotTime(is.UpdatedAt), pilotTime(is.ClosedAt))
	if is.Milestone != nil {
		fmt.Fprintf(&b, "milestone %%%d %s\n", is.Milestone.IID, is.Milestone.Title)
	}
	// Only of a text the pilot sees whole and unmasked: an edit made from
	// another would lose the rest.
	hidden, err := g.hidden(ctx, project)
	if err != nil {
		return "", err
	}
	if len(is.Description) <= pilotEditableBytes && g.clean(is.Description, hidden) == is.Description {
		fmt.Fprintf(&b, "description version %s\n", aiv1.DescriptionVersion(is.Description))
	}
	fmt.Fprintf(&b, "%s\n\n%s\n\nLinks:\n", is.WebURL, is.Description)
	pilotList(&b, links, pilotEntriesMax, g.link)
	fmt.Fprintf(&b, "\nThe newest comments, at most %d, newest first:\n", pilotListMax)
	pilotList(&b, notes, pilotListMax, pilotNote)
	return b.String(), nil
}

// link shows a linked issue's title only if GitLab says that it is not
// confidential and its project is readable.
func (g *pilotGitLabReader) link(l gitlab.LinkedIssue) string {
	path, _, _ := strings.Cut(l.References.Full, "#")
	name := fmt.Sprintf("%s %s#%d", l.LinkType, cmp.Or(path, fmt.Sprintf("project %d ", l.ProjectID)), l.IID)
	if l.Confidential != nil && *l.Confidential {
		return name + " (confidential)"
	}
	if _, err := g.project(path); path == "" || err != nil || l.Confidential == nil {
		return name
	}
	return fmt.Sprintf("%s (%s): %s", name, l.State, l.Title)
}

func (g *pilotGitLabReader) searchIssues(ctx context.Context, project string, a pilotArgs) (string, error) {
	issues, err := g.gl.ListIssues(ctx, project, gitlab.ListIssuesOptions{
		Search: a.str("text"), State: cmp.Or(a.str("state"), "all"), NewestFirst: true, MaxPages: 1})
	if err != nil {
		return "", err
	}
	// Not even their number: a hit says that the text is in the issue.
	issues = slices.DeleteFunc(issues, func(is gitlab.Issue) bool { return is.Confidential })
	var b strings.Builder
	b.WriteString("Issues found, newest first. Confidential issues are never listed.\n")
	pilotList(&b, issues, pilotListMax, func(is gitlab.Issue) string {
		return fmt.Sprintf("#%d (%s, updated %s, labels %s): %s", is.IID, is.State, pilotTime(is.UpdatedAt), strings.Join(is.Labels, ", "), is.Title)
	})
	return b.String(), nil
}

func (g *pilotGitLabReader) mergeRequest(ctx context.Context, project string, a pilotArgs) (string, error) {
	iid := a.num("merge_request")
	var b strings.Builder
	if a.str("part") == "diff" {
		diffs, err := g.gl.ListMergeRequestDiffs(ctx, project, iid)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "Merge request %s!%d changes %d files:\n", project, iid, len(diffs))
		pilotList(&b, diffs, pilotEntriesMax, func(d gitlab.Diff) string { return d.NewPath })
		for _, d := range diffs {
			fmt.Fprintf(&b, "\n--- %s\n+++ %s (new %t, deleted %t)\n%s\n", d.OldPath, d.NewPath, d.NewFile, d.DeletedFile, d.Diff)
			if d.Collapsed || d.TooLarge {
				b.WriteString("GitLab does not show this diff, it is too large.\n")
			}
		}
		return b.String(), nil
	}
	mr, err := g.gl.GetMergeRequest(ctx, project, iid)
	if err != nil {
		return "", err
	}
	threads, err := g.gl.ListMergeRequestDiscussions(ctx, project, iid)
	if err != nil {
		return "", err
	}
	approval := "not readable"
	switch ap, err := g.gl.GetMergeRequestApprovals(ctx, project, iid); {
	case err == nil:
		by := make([]string, len(ap.ApprovedBy))
		for i, u := range ap.ApprovedBy {
			by[i] = u.User.Username
		}
		approval = fmt.Sprintf("approved %t, %d of %d required approvals missing, approved by %s",
			ap.Approved, ap.ApprovalsLeft, ap.ApprovalsRequired, cmp.Or(strings.Join(by, ", "), "nobody"))
	case gitlab.StatusCode(err) != http.StatusForbidden && !gitlab.IsNotFound(err):
		return "", err
	}
	fmt.Fprintf(&b, "Merge request %s!%d: %s\nstate %s, draft %t, author %s, %s into %s, head %s, updated %s\nmerge status %s, conflicts %t, merge error %q\napprovals: %s\n",
		project, iid, mr.Title, mr.State, mr.Draft, mr.Author.Username, mr.SourceBranch, mr.TargetBranch, mr.SHA, pilotTime(mr.UpdatedAt),
		mr.DetailedMergeStatus, mr.HasConflicts, mr.MergeError, approval)
	if mr.HeadPipeline != nil {
		fmt.Fprintf(&b, "pipeline %s\n", pilotPipeline(*mr.HeadPipeline))
	}
	fmt.Fprintf(&b, "%s\n\n%s\n\nDiscussions, the one with the newest comment first:\n", mr.WebURL, mr.Description)
	threads = slices.DeleteFunc(threads, func(d gitlab.Discussion) bool {
		return !slices.ContainsFunc(d.Notes, func(n gitlab.Note) bool { return !n.System })
	})
	last := func(d gitlab.Discussion) time.Time {
		if at := d.Notes[len(d.Notes)-1].CreatedAt; at != nil {
			return *at
		}
		return time.Time{}
	}
	slices.SortStableFunc(threads, func(a, b gitlab.Discussion) int { return last(b).Compare(last(a)) })
	pilotList(&b, threads, pilotListMax, func(d gitlab.Discussion) string {
		notes := make([]string, len(d.Notes))
		for i, n := range d.Notes {
			notes[i] = pilotNote(n)
		}
		return strings.Join(notes, "\n  reply: ")
	})
	return b.String(), nil
}

func (g *pilotGitLabReader) pipelines(ctx context.Context, project string, a pilotArgs) (string, error) {
	branch, mrIID, pipeline, job := a.str("branch"), a.num("merge_request"), a.num("pipeline"), a.num("job")
	given := 0
	for _, set := range []bool{branch != "", mrIID != 0, pipeline != 0, job != 0} {
		if set {
			given++
		}
	}
	if given != 1 || a.str("text") != "" && job == 0 {
		return "", errors.New("give exactly one of branch, merge_request, pipeline and job, and text only with job")
	}
	var b strings.Builder
	switch {
	case job != 0:
		trace, err := g.gl.JobTrace(ctx, project, job)
		if err != nil {
			return "", err
		}
		return pilotLog(redactRead(trace, g.secrets), a.str("text")), nil
	case pipeline != 0:
		jobs, err := g.gl.ListPipelineJobs(ctx, project, pipeline, "")
		if err != nil {
			return "", err
		}
		slices.SortStableFunc(jobs, func(a, b gitlab.Job) int { return cmp.Compare(b.ID, a.ID) })
		fmt.Fprintf(&b, "Jobs of pipeline %d, newest first:\n", pipeline)
		pilotList(&b, jobs, pilotEntriesMax, func(j gitlab.Job) string {
			return fmt.Sprintf("job %d %s (stage %s): %s %s, may fail %t, %s", j.ID, j.Name, j.Stage, j.Status, j.FailureReason, j.AllowFailure, j.WebURL)
		})
		return b.String(), nil
	}
	refs := []string{branch}
	if mrIID != 0 {
		mr, err := g.gl.GetMergeRequest(ctx, project, mrIID)
		if err != nil {
			return "", err
		}
		refs = []string{fmt.Sprintf("refs/merge-requests/%d/head", mrIID), fmt.Sprintf("refs/merge-requests/%d/merge", mrIID)}
		if mr.SourceProjectID == mr.ProjectID { // a fork's branch can have the name of one here
			refs = append(refs, mr.SourceBranch)
		}
	}
	var all []gitlab.Pipeline
	for _, ref := range refs {
		ps, err := g.gl.ListPipelines(ctx, project, gitlab.ListPipelinesOptions{Ref: ref, Limit: pilotListMax})
		if err != nil {
			return "", err
		}
		all = append(all, ps...)
	}
	slices.SortFunc(all, func(a, b gitlab.Pipeline) int { return cmp.Compare(b.ID, a.ID) })
	b.WriteString("Pipelines, newest first:\n")
	pilotList(&b, all, pilotListMax, pilotPipeline)
	return b.String(), nil
}

// pilotLog is the end of a job log, or the lines around the last places of
// text in it. The trace is redacted: a cut inside a line could leave a part
// of a token.
func pilotLog(trace, text string) string {
	if text == "" {
		return cmp.Or(ciTail(trace, pilotLogLines, pilotLogBytes), "The log is empty.")
	}
	lines := strings.Split(ciTail(trace, math.MaxInt, math.MaxInt), "\n")
	show, found := map[int]bool{}, 0
	for i, line := range slices.Backward(lines) {
		if found < pilotLogMatches && strings.Contains(strings.ToLower(line), strings.ToLower(text)) {
			found++
			for n := i - pilotLogAround; n <= i+pilotLogAround; n++ {
				show[n] = true
			}
		}
	}
	if found == 0 {
		return "The text is not in the log."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Lines around the last %d lines with the text:\n", found)
	for i, line := range lines {
		if show[i] {
			fmt.Fprintf(&b, "%d: %s\n", i+1, line)
		}
	}
	return b.String()
}

func (g *pilotGitLabReader) repository(ctx context.Context, project string, a pilotArgs) (string, error) {
	path, ref := a.str("path"), a.str("ref")
	var b strings.Builder
	if a.str("show") == "commits" {
		if path != "" {
			return "", errors.New("give path only with show=path")
		}
		commits, err := g.gl.ListCommits(ctx, project, ref, pilotListMax)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "The newest commits, at most %d, newest first:\n", pilotListMax)
		pilotList(&b, commits, pilotListMax, func(c gitlab.Commit) string {
			return fmt.Sprintf("%s %s %s: %s", c.ID, pilotTime(c.CommittedDate), c.AuthorName, c.Title)
		})
		return b.String(), nil
	}
	if path != "" {
		data, err := g.gl.GetRawFile(ctx, project, path, ref, pilotFileBytes)
		switch {
		case errors.Is(err, gitlab.ErrFileTooLarge):
			return "", fmt.Errorf("the file is larger than %d bytes", pilotFileBytes)
		case err == nil && !utf8.Valid(data):
			return "The file is not text.", nil
		case err == nil:
			return string(data), nil
		case !gitlab.IsNotFound(err):
			return "", err
		}
	}
	entries, err := g.gl.ListRepositoryTree(ctx, project, path, ref, false) // no file: a folder?
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&b, "Folder /%s:\n", path)
	pilotList(&b, entries, pilotEntriesMax, func(e gitlab.TreeEntry) string { return e.Type + " " + e.Path })
	return b.String(), nil
}

// pilotList writes at most limit items, one entry each, and says when there
// are more.
func pilotList[T any](b *strings.Builder, items []T, limit int, show func(T) string) {
	for _, it := range items[:min(limit, len(items))] {
		b.WriteString("- " + show(it) + "\n")
	}
	switch {
	case len(items) == 0:
		b.WriteString("none\n")
	case len(items) > limit:
		fmt.Fprintf(b, "%d more are not shown.\n", len(items)-limit)
	}
}

func pilotNote(n gitlab.Note) string {
	if n.Internal {
		return "an internal comment, not shown"
	}
	return fmt.Sprintf("%s, %s: %s", n.Author.Username, pilotTime(n.CreatedAt), n.Body)
}

func pilotPipeline(p gitlab.Pipeline) string {
	return fmt.Sprintf("%d %s, %s at %s, %s", p.ID, p.Status, p.Ref, p.SHA, p.WebURL)
}

func pilotTime(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return timefmt.UTCMinute(*t)
}

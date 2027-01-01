package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

const (
	hiddenTitle      = "Customer Acme was breached"
	pilotRunnerToken = "own-runner-token-PLANTED"
)

var pilotTestGate = CrossRepo{Allowed: []string{"group/**"}, Never: []string{"group/secret"}}

// pilotFakes is group/app with an open and a confidential issue, and the
// companion group/lib.
func pilotFakes() (*gitlabfake.Projects, *gitlabfake.Fake, *gitlabfake.Fake) {
	p := gitlabfake.NewProjects(gitlabfake.New())
	app, lib := p.Default, p.Add("group/lib")
	app.AddIssue(1, "Login fails", "bug").Description = "It says 500."
	app.AddIssue(2, hiddenTitle).Confidential = true
	app.Issues[2].Description = "hidden text"
	app.AddNote(2, gitlab.User{Username: "eve"}, "hidden comment")
	return p, app, lib
}

func readGitLab(t *testing.T, gl pilotGitLab, name string, args map[string]any) (string, error) {
	t.Helper()
	reads := pilotGitLabReads(gl, "group/app", pilotTestGate, []string{pilotRunnerToken})
	i := slices.IndexFunc(reads, func(op pilotRead) bool { return op.Name == name })
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	checked, err := reads[i].check(raw)
	if err != nil {
		t.Fatal(err)
	}
	return reads[i].Read(t.Context(), checked)
}

func mustRead(t *testing.T, gl pilotGitLab, name string, args map[string]any, want ...string) string {
	t.Helper()
	got, err := readGitLab(t, gl, name, args)
	if err != nil {
		t.Fatalf("%s %v: %v", name, args, err)
	}
	at := 0
	for _, w := range want { // in this order
		i := strings.Index(got[at:], w)
		if i < 0 {
			t.Fatalf("%s %v: %q is missing or out of order in\n%s", name, args, w, got)
		}
		at += i
	}
	for _, leak := range []string{"acme", "hidden"} {
		if strings.Contains(strings.ToLower(got), leak) {
			t.Errorf("%s %v leaks %q:\n%s", name, args, leak, got)
		}
	}
	return got
}

func TestPilotReadIssue(t *testing.T) {
	p, app, lib := pilotFakes()
	app.AddNote(1, gitlab.User{Username: "ann"}, "first")
	app.AddNote(1, gitlab.User{Username: "bob"}, "Same as #2 customer ACME\nwas breached, see agent/2-customer-acme-was")
	app.IssueNotes[1] = append(app.IssueNotes[1], gitlab.Note{Body: "hidden", Internal: true})
	app.AddIssue(3, "Open neighbour")
	app.Links = []gitlabfake.Link{{From: 1, To: 2, Type: gitlab.LinkRelatesTo}, {From: 1, To: 3, Type: gitlab.LinkIsBlockedBy}}
	foreign := func(full, title string, confidential *bool) gitlab.LinkedIssue {
		l := gitlab.LinkedIssue{IID: 9, LinkType: "relates_to", State: "opened", Title: title, Confidential: confidential}
		l.References.Full = full
		return l
	}
	app.ForeignLinks = map[int64][]gitlab.LinkedIssue{1: {
		foreign("group/lib#9", "Companion title", new(false)),
		foreign("group/lib#9", "hidden: GitLab did not say", nil),
		foreign("group/secret#9", "hidden: never list", new(false)),
		foreign("", "hidden: no project", new(false)),
	}}
	mustRead(t, p, "gitlab_issue", map[string]any{"issue": 1},
		"group/app#1: Login fails", "labels bug", "It says 500.",
		"relates_to group/app#2 (confidential)", "is_blocked_by group/app#3 (opened): Open neighbour",
		"group/lib#9 (opened): Companion title", "group/lib#9\n", "group/secret#9\n", "project 0 #9\n",
		"an internal comment", "bob", "Same as #2 [title of a confidential issue]", "agent/2-[confidential]", "ann", "first")
	if got := mustRead(t, p, "gitlab_issue", map[string]any{"issue": 2}); got != "Issue #2 is confidential." {
		t.Errorf("confidential issue: %q", got)
	}
	// An editIssue needs the version of the description, shown only with the
	// whole of it.
	mustRead(t, p, "gitlab_issue", map[string]any{"issue": 1}, "description version "+aiv1.DescriptionVersion(app.Issues[1].Description))
	for _, d := range []string{"from " + hiddenTitle, strings.Repeat("A long line.\n", 3000)} {
		app.Issues[3].Description = d
		if got := mustRead(t, p, "gitlab_issue", map[string]any{"issue": 3}); strings.Contains(got, "description version") {
			t.Errorf("a version of a text that is not shown whole:\n%.200s", got)
		}
	}
	lib.AddIssue(4, "Of the companion").Description = "from " + hiddenTitle
	mustRead(t, p, "gitlab_issue", map[string]any{"issue": 4, "project": "Group/Lib"}, "group/lib#4: Of the companion", "from [title")
	if _, err := readGitLab(t, p, "gitlab_issue", map[string]any{"issue": 77}); !strings.Contains(fmt.Sprint(err), "404") {
		t.Errorf("missing issue: %v", err)
	}
}

func TestPilotReadSearchIssues(t *testing.T) {
	p, app, _ := pilotFakes()
	app.Issues[1].State = "closed"
	for i := range int64(40) {
		app.AddIssue(10+i, fmt.Sprintf("Login number %d", i))
	}
	mustRead(t, p, "gitlab_search_issues", map[string]any{"text": "login"}, "#49 (opened", "#20 (opened", "11 more are not shown")
	mustRead(t, p, "gitlab_search_issues", map[string]any{"text": "login", "state": "closed"}, "#1 (closed")
	if got := mustRead(t, p, "gitlab_search_issues", map[string]any{"text": "acme"}, "none"); strings.Contains(got, "#2") {
		t.Errorf("a search reveals that a confidential issue matches:\n%s", got)
	}
}

func TestPilotReadMergeRequest(t *testing.T) {
	p, app, _ := pilotFakes()
	app.MRs[5] = &gitlab.MergeRequest{IID: 5, Title: "Draft: Resolve \"" + hiddenTitle + "\"", Description: "Closes #2", State: "opened",
		SourceBranch: "agent/2-customer-acme", TargetBranch: "main", DetailedMergeStatus: "not_approved", HeadPipeline: &gitlab.Pipeline{ID: 70, Status: "failed"}}
	old := app.AddMRNote(5, gitlab.User{Username: "ann"}, "old thread")
	app.AddMRNote(5, gitlab.User{Username: "bob"}, "middle thread")
	app.AddMRReply(5, old.ID, gitlab.User{Username: "cy"}, "new reply")
	app.MRNotes[5] = append(app.MRNotes[5], gitlab.Note{ID: 1, Body: "pushed", System: true})
	app.Approvals = map[int64]*gitlab.Approvals{5: {ApprovalsRequired: 2, ApprovalsLeft: 1}}
	args := map[string]any{"merge_request": 5}
	got := mustRead(t, p, "gitlab_merge_request", args, "group/app!5: Draft: Resolve \"[title of", "not_approved",
		"1 of 2 required approvals missing, approved by nobody", "pipeline 70 failed", "Closes #2", "old thread", "reply: cy", "new reply", "middle thread")
	if strings.Contains(got, "pushed") {
		t.Errorf("a system note is a discussion:\n%s", got)
	}
	app.MRDiffs = map[int64][]gitlab.Diff{5: {{OldPath: "a.go", NewPath: "b.go", Diff: "+// " + hiddenTitle}, {NewPath: "big.go", TooLarge: true}}}
	args["part"] = "diff"
	mustRead(t, p, "gitlab_merge_request", args, "changes 2 files", "- b.go", "- big.go", "--- a.go", "+// [title", "too large")
}

func TestPilotReadPipelines(t *testing.T) {
	p, app, _ := pilotFakes()
	first := app.AddPipeline("s1", "topic", "failed", gitlab.Job{ID: 8, Name: "lint", Status: "success"}, gitlab.Job{ID: 9, Name: "test", Status: "failed", FailureReason: "script_failure"})
	second := app.AddPipeline("s2", "refs/merge-requests/5/head", "running")
	app.AddPipeline("s3", "main", "canceled")
	app.MRs[5] = &gitlab.MergeRequest{IID: 5, SourceBranch: "topic", ProjectID: 1, SourceProjectID: 1}
	mustRead(t, p, "gitlab_pipelines", map[string]any{"branch": "topic"}, fmt.Sprintf("- %d failed, topic at s1", first))
	got := mustRead(t, p, "gitlab_pipelines", map[string]any{"merge_request": 5}, fmt.Sprintf("- %d running", second), fmt.Sprintf("- %d failed", first))
	if strings.Contains(got, "canceled") {
		t.Errorf("a pipeline of another branch:\n%s", got)
	}
	app.MRs[5].SourceProjectID = 99
	if got := mustRead(t, p, "gitlab_pipelines", map[string]any{"merge_request": 5}, "running"); strings.Contains(got, "topic") {
		t.Errorf("a fork's branch is taken for one here:\n%s", got)
	}
	mustRead(t, p, "gitlab_pipelines", map[string]any{"pipeline": first}, "job 9 test", "failed script_failure", "job 8 lint")

	var log strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&log, "line %d.\n", i+1)
	}
	app.Traces[9] = log.String()
	if got := mustRead(t, p, "gitlab_pipelines", map[string]any{"job": 9}, "line 701.", "line 1000."); strings.Contains(got, "line 700.") {
		t.Error("the log's end is too long")
	}
	if got := mustRead(t, p, "gitlab_pipelines", map[string]any{"job": 9, "text": "LINE 500."}, "485: line 485.", "515: line 515."); strings.Contains(got, "line 484.") || strings.Contains(got, "line 516.") {
		t.Errorf("too much around the text:\n%s", got)
	}
	mustRead(t, p, "gitlab_pipelines", map[string]any{"job": 9, "text": "absent"}, "not in the log")
	mustRead(t, p, "gitlab_pipelines", map[string]any{"job": 8}, "empty")
	// A cut inside a line leaves no part of a token.
	app.Traces[9] = plantedToken + strings.Repeat("x", pilotLogBytes-10)
	if got := mustRead(t, p, "gitlab_pipelines", map[string]any{"job": 9}); strings.Contains(got, "planted") {
		t.Errorf("a part of a token is left: %.60s", got)
	}
}

func TestPilotReadRepository(t *testing.T) {
	p, app, lib := pilotFakes()
	app.Commits = map[string][]gitlab.Commit{"main": {{ID: "bbb", Title: "Fix: " + hiddenTitle, AuthorName: "Ann"}, {ID: "aaa", Title: "Start"}}}
	mustRead(t, p, "gitlab_repository", map[string]any{"show": "commits", "ref": "main"}, "bbb - Ann: Fix: [title", "aaa")
	lib.Files = []string{"docs/a.md", "docs/b.md", "logo.png", "big"}
	lib.FileContents = map[string][]byte{"docs/a.md": []byte("# A page"), "logo.png": {0xff, 0xfe}, "big": make([]byte, pilotFileBytes+1)}
	path := func(p string) map[string]any {
		return map[string]any{"project": "group/lib", "show": "path", "path": p}
	}
	mustRead(t, p, "gitlab_repository", path("docs/a.md"), "# A page")
	mustRead(t, p, "gitlab_repository", path("docs"), "blob docs/a.md", "blob docs/b.md")
	mustRead(t, p, "gitlab_repository", path(""), "tree docs")
	mustRead(t, p, "gitlab_repository", path("logo.png"), "not text")
	for path, want := range map[string]string{"big": "larger than", "gone": "404"} {
		if _, err := readGitLab(t, p, "gitlab_repository", map[string]any{"project": "group/lib", "show": "path", "path": path}); !strings.Contains(fmt.Sprint(err), want) {
			t.Errorf("%s: %v, want %q", path, err, want)
		}
	}
}

// movedProject answers like GitLab for the old path of a moved project.
type movedProject struct{ *gitlabfake.Projects }

func (movedProject) GetProject(context.Context, string) (*gitlab.Project, error) {
	return &gitlab.Project{PathWithNamespace: "group/secret"}, nil
}

func TestPilotReadRefusals(t *testing.T) {
	p, _, _ := pilotFakes()
	for _, tc := range []struct {
		name, op string
		gl       pilotGitLab // nil panics on any request
		args     map[string]any
		want     string
	}{
		{"never list", "gitlab_issue", nil, map[string]any{"issue": 1, "project": "group/secret"}, "is never a valid target"},
		{"never list, other case", "gitlab_issue", nil, map[string]any{"issue": 1, "project": "Group/SECRET"}, "is never a valid target"},
		{"not granted", "gitlab_issue", nil, map[string]any{"issue": 1, "project": "other/app"}, "not in the cluster's allow-list"},
		{"project ID", "gitlab_issue", nil, map[string]any{"issue": 1, "project": "42"}, "full path"},
		{"moved project", "gitlab_issue", movedProject{p}, map[string]any{"issue": 1, "project": "group/old"}, "moved"},
		{"project with ..", "gitlab_issue", nil, map[string]any{"issue": 1, "project": "group/../x"}, "must not contain .."},
		{"zero", "gitlab_issue", nil, map[string]any{"issue": 0}, "must be positive"},
		{"negative", "gitlab_pipelines", nil, map[string]any{"job": -1}, "must be positive"},
		{"ref with ..", "gitlab_repository", nil, map[string]any{"show": "commits", "ref": "a..b"}, "must not contain .."},
		{"branch with ..", "gitlab_pipelines", nil, map[string]any{"branch": "../x"}, "must not contain .."},
		{"path with ..", "gitlab_repository", nil, map[string]any{"show": "path", "path": "../../variables"}, "must not contain .."},
		{"path with a dot", "gitlab_repository", nil, map[string]any{"show": "path", "path": "./x"}, "segments"},
		{"control character", "gitlab_repository", nil, map[string]any{"show": "path", "path": "a\nb"}, "control characters"},
		{"blank search", "gitlab_search_issues", nil, map[string]any{"text": " "}, "empty"},
		{"nothing asked", "gitlab_pipelines", p, map[string]any{}, "exactly one"},
		{"two asked", "gitlab_pipelines", p, map[string]any{"job": 1, "pipeline": 2}, "exactly one"},
		{"text without job", "gitlab_pipelines", p, map[string]any{"pipeline": 2, "text": "x"}, "only with job"},
		{"path of commits", "gitlab_repository", p, map[string]any{"show": "commits", "path": "x"}, "only with"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := readGitLab(t, tc.gl, tc.op, tc.args); !strings.Contains(fmt.Sprint(err), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// noIssueList cannot list the confidential issues.
type noIssueList struct{ *gitlabfake.Projects }

func (noIssueList) ListIssues(context.Context, string, gitlab.ListIssuesOptions) ([]gitlab.Issue, error) {
	return nil, &gitlab.Error{StatusCode: 500}
}

func TestPilotReadNothingWithoutTheConfidentialIssues(t *testing.T) {
	p, app, _ := pilotFakes()
	app.MRs[5] = &gitlab.MergeRequest{IID: 5, Title: hiddenTitle}
	if got, err := readGitLab(t, noIssueList{p}, "gitlab_merge_request", map[string]any{"merge_request": 5}); err == nil {
		t.Errorf("read without knowing what to hide:\n%s", got)
	}
}

func TestPilotReadLeavesTheReserve(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("RateLimit-Limit", "100")
		w.Header().Set("RateLimit-Observed", "95")
		w.Header().Set("RateLimit-Remaining", "5")
		w.Header().Set("RateLimit-Reset", strconv.FormatInt(time.Now().Add(50*time.Second).Unix(), 10))
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	s := &pilotReadServer{Reads: pilotGitLabReads(gitlab.New(srv.URL, "pilot-reserve-tok"), "group/app", CrossRepo{}, nil)}
	startPilotRead(t, s)
	// The first request reads the limit; the job's log is not asked for.
	got, isErr := callTool(t, s, "gitlab_pipelines", `{"job":9}`)
	if !isErr || !strings.Contains(got, "GitLab's rate limit is reached") {
		t.Errorf("answer %q", got)
	}
	if hits.Load() != 1 {
		t.Errorf("GitLab got %d requests, want 1", hits.Load())
	}
}

func TestPilotReadGitLabThroughTheServer(t *testing.T) {
	p, app, _ := pilotFakes()
	app.Issues[1].Description = "token " + plantedToken
	s := &pilotReadServer{Reads: pilotGitLabReads(p, "group/app", pilotTestGate, nil)}
	startPilotRead(t, s)
	if got, isErr := callTool(t, s, "gitlab_issue", `{"issue":1}`); isErr || !strings.Contains(got, "Login fails") || strings.Contains(got, plantedToken) || !strings.Contains(got, "<untrusted-data>") {
		t.Errorf("issue: %v %q", isErr, got)
	}
	if got, isErr := callTool(t, s, "gitlab_issue", `{"issue":2}`); isErr || strings.Contains(got, "Acme") {
		t.Errorf("confidential issue: %v %q", isErr, got)
	}
	if got, isErr := callTool(t, s, "gitlab_issue", `{"issue":1,"project":"group/secret"}`); !isErr || !strings.Contains(got, "never") {
		t.Errorf("never list: %v %q", isErr, got)
	}
}

func TestPilotReadTitlesDoNotStopRedaction(t *testing.T) {
	p, app, _ := pilotFakes()
	for i, title := range []string{"glpat-", "own-runner-token", "e", "-", "Leak " + plantedToken} {
		app.AddIssue(int64(20+i), title).Confidential = true
	}
	content := "a " + plantedToken + "\nb " + pilotRunnerToken + "\nLeak " + plantedToken + "\nsee e-mail"
	app.FileContents = map[string][]byte{"f": []byte(content)}
	app.Traces[9] = content
	app.Issues[1].Description = content
	for name, args := range map[string]map[string]any{
		"gitlab_repository": {"show": "path", "path": "f"},
		"gitlab_pipelines":  {"job": 9},
		"gitlab_issue":      {"issue": 1},
	} {
		got := mustRead(t, p, name, args, "a [redacted]", "b [redacted]", "[title of a confidential issue]", "see e-mail")
		if strings.Contains(strings.ToLower(got), "planted") || strings.Contains(got, "Leak") {
			t.Errorf("%s leaks:\n%s", name, got)
		}
	}
	app.RawFileError = &gitlab.Error{StatusCode: 500, Body: content}
	if _, err := readGitLab(t, p, "gitlab_repository", map[string]any{"show": "path", "path": "f"}); err == nil || strings.Contains(strings.ToLower(err.Error()), "planted") {
		t.Errorf("error: %v", err)
	}
}

func TestPilotReadHidesTitlesWithAnySpace(t *testing.T) {
	var spaces []rune
	for r := range rune(unicode.MaxRune) {
		if unicode.IsSpace(r) {
			spaces = append(spaces, r)
		}
	}
	g := &pilotGitLabReader{}
	for _, r := range spaces {
		plain, special := "Customer Acme breach", "Customer Acme"+string(r)+"breach"
		for _, tc := range [][2]string{{special, special}, {plain, special}, {special, plain}} {
			if got := g.clean("see "+tc[1]+".", []gitlab.Issue{{IID: 2, Title: tc[0]}}); got != "see [title of a confidential issue]." {
				t.Errorf("title %q, text %q: %q", tc[0], tc[1], got)
			}
		}
	}
}

func TestPilotReadHideTitle(t *testing.T) {
	const hidden = "[title of a confidential issue]"
	for _, tc := range []struct{ title, text, want string }{
		{"test", "Test latest tests (test) test test", hidden + " latest tests (" + hidden + ") " + hidden + " " + hidden},
		{"a b a", "xa b a b a", "xa b " + hidden},
		{"登录失败", "修复登录失败的问题", "修复" + hidden + "的问题"},
		{"Customer Acme", `"\nCustomer  acme"`, `"\n` + hidden + `"`},
	} {
		if got := hideTitle(tc.text, tc.title); got != tc.want {
			t.Errorf("%q in %q = %q, want %q", tc.title, tc.text, got, tc.want)
		}
	}
}

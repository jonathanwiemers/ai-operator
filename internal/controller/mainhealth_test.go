package controller

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// newMainEnv returns a project env whose clock moves only with advance.
func newMainEnv(t *testing.T) (*projectEnv, func(time.Duration)) {
	e := newProjectEnv(t)
	now := time.Date(2026, 10, 24, 8, 0, 0, 0, time.UTC)
	e.r.Now = func() time.Time { return now }
	return e, func(d time.Duration) { now = now.Add(d) }
}

func (e *projectEnv) mainHealth() aiv1.MainHealthStatus {
	e.t.Helper()
	var p aiv1.AgentProject
	if err := e.c.Get(e.ctx, types.NamespacedName{Namespace: ns, Name: "shop"}, &p); err != nil {
		e.t.Fatal(err)
	}
	if p.Status.MainHealth == nil {
		e.t.Fatal("no main health status")
	}
	return *p.Status.MainHealth
}

// issuesWith returns the open issues with label, by IID.
func (e *projectEnv) issuesWith(label string) []*gitlab.Issue {
	var out []*gitlab.Issue
	for _, is := range e.gl.Issues {
		if is.State == "opened" && is.HasLabel(label) {
			out = append(out, is)
		}
	}
	slices.SortFunc(out, func(a, b *gitlab.Issue) int { return int(a.IID - b.IID) })
	return out
}

// check advances the clock by one interval and polls.
func (e *projectEnv) check(advance func(time.Duration)) {
	e.t.Helper()
	advance(aiv1.DefaultMainHealthInterval)
	e.reconcile()
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

func coverageJob() gitlab.Job {
	return gitlab.Job{Name: "test:coverage", Stage: "test", Status: "failed"}
}

func TestMainHealthGreenStaysQuiet(t *testing.T) {
	e, advance := newMainEnv(t)
	e.gl.AddPipeline("sha1", "main", "success")
	e.gl.AddPipeline("other", "feature", "failed", coverageJob())
	e.reconcile()
	e.check(advance)
	if st := e.mainHealth(); st.State != aiv1.MainHealthGreen {
		t.Fatalf("state %s", st.State)
	}
	if len(e.gl.Retried) != 0 || len(e.gl.Issues) != 0 {
		t.Fatalf("a green default branch needs nothing, retried %v, issues %d", e.gl.Retried, len(e.gl.Issues))
	}
}

func TestMainHealthFlakyJob(t *testing.T) {
	e, advance := newMainEnv(t)
	lint := gitlab.Job{Name: "lint", Status: "failed", AllowFailure: true}
	pid := e.gl.AddPipeline("sha1", "main", "failed", coverageJob(), lint)
	e.reconcile()
	if st := e.mainHealth(); st.State != aiv1.MainHealthRetrying || !slices.Equal(st.FailedJobs, []string{"test:coverage"}) {
		t.Fatalf("a red pipeline is retried first, status %+v", st)
	}
	if !slices.Equal(e.gl.Retried, []int64{pid}) {
		t.Fatalf("retried %v", e.gl.Retried)
	}
	e.gl.SetPipelineStatus(pid, "success")
	e.check(advance)
	if st := e.mainHealth(); st.State != aiv1.MainHealthFlaky {
		t.Fatalf("green after the retry is flaky, state %s", st.State)
	}
	flaky := e.issuesWith("ci::flaky")
	if len(flaky) != 1 || flaky[0].Title != "🔁 Flaky CI job: `test:coverage`" || !flaky[0].HasLabel("ai-generated") {
		t.Fatalf("expected one flaky issue for the job, got %+v", flaky)
	}
	if len(e.issuesWith("ci::main-red")) != 0 {
		t.Fatal("a flaky job is no red default branch")
	}

	// The next occurrence is a comment on the same issue.
	pid2 := e.gl.AddPipeline("sha2", "main", "failed", coverageJob())
	e.check(advance)
	e.gl.SetPipelineStatus(pid2, "success")
	e.check(advance)
	if got := e.issuesWith("ci::flaky"); len(got) != 1 {
		t.Fatalf("the flaky issue is found by its marker, got %d issues", len(got))
	}
	notes := e.gl.IssueNotes[flaky[0].IID]
	if len(notes) != 2 || !strings.HasPrefix(notes[0].Body, flakyOccurrenceMarker+itoa(pid)+" -->") || !strings.Contains(notes[1].Body, "/pipelines/"+itoa(pid2)) {
		t.Fatalf("expected one occurrence comment per pipeline, got %+v", notes)
	}
}

func TestMainHealthRedIssue(t *testing.T) {
	e, advance := newMainEnv(t)
	e.setNotify(aiv1.NotifySpec{Users: []string{"alice"}})
	var log strings.Builder
	log.WriteString("early line\n")
	for range 40 {
		log.WriteString("\x1b[31mFAIL\x1b[0m replays logged shots\n")
	}
	log.WriteString("```\n@bob see\n/close\nprogress 10%\r/label ~x\n")
	job := coverageJob()
	job.ID = 7
	e.gl.Traces[7] = log.String()
	pid := e.gl.AddPipeline("sha1", "main", "failed", job)
	e.reconcile()
	e.gl.SetPipelineStatus(pid, "failed")
	e.check(advance)

	st := e.mainHealth()
	red := e.issuesWith("ci::main-red")
	if st.State != aiv1.MainHealthRed || len(red) != 1 || st.IssueIID != red[0].IID {
		t.Fatalf("still red after the retry opens the main-red issue, status %+v, issues %+v", st, red)
	}
	is := red[0]
	if is.Title != "🚑 `main` is red: `test:coverage`" || !is.HasLabel("ai-generated") {
		t.Fatalf("issue %q %v", is.Title, is.Labels)
	}
	for _, want := range []string{"/pipelines/" + itoa(pid), "`sha1`", "FAIL replays logged shots", "cc @alice"} {
		if !strings.Contains(is.Description, want) {
			t.Errorf("description lacks %q:\n%s", want, is.Description)
		}
	}
	for _, bad := range []string{"early line", "\x1b", "```\n@bob", "@bob", "\n/close", "\r", "\n/label", "progress"} {
		if strings.Contains(is.Description, bad) {
			t.Errorf("description contains %q:\n%s", bad, is.Description)
		}
	}
	if len(e.gl.IssueNotes[is.IID]) != 0 {
		t.Fatal("a new issue needs no comment")
	}

	// Another red pipeline with the same jobs: nothing new to say.
	pid2 := e.gl.AddPipeline("sha2", "main", "failed", coverageJob())
	e.check(advance)
	e.gl.SetPipelineStatus(pid2, "failed")
	e.check(advance)
	if st := e.mainHealth(); st.State != aiv1.MainHealthRed || st.PipelineID != pid2 {
		t.Fatalf("status %+v", st)
	}
	if n := len(e.gl.IssueNotes[is.IID]); n != 0 {
		t.Fatalf("same failing jobs must not comment, got %d comments", n)
	}

	// Other jobs fail: a comment, without a new ping.
	e.gl.AddPipeline("sha3", "main", "failed", gitlab.Job{Name: "build", Status: "failed"})
	e.setMainHealth(aiv1.MainHealthSpec{RetryFailedJobs: new(false)})
	e.check(advance)
	notes := e.gl.IssueNotes[is.IID]
	if len(notes) != 1 || !strings.Contains(notes[0].Body, "`build`") || strings.Contains(notes[0].Body, "@alice") {
		t.Fatalf("expected one comment on the new failing job, got %+v", notes)
	}
	if is.Title != "🚑 `main` is red: `build`" {
		t.Fatalf("title %q", is.Title)
	}

	// Green again closes the issue.
	e.gl.AddPipeline("sha4", "main", "success")
	e.check(advance)
	if st := e.mainHealth(); st.State != aiv1.MainHealthGreen || st.IssueIID != 0 {
		t.Fatalf("status %+v", st)
	}
	notes = e.gl.IssueNotes[is.IID]
	if is.State != "closed" || !strings.Contains(notes[len(notes)-1].Body, "✅ green again at `sha4`") {
		t.Fatalf("issue %s, last comment %q", is.State, notes[len(notes)-1].Body)
	}
}

func (e *projectEnv) setMainHealth(m aiv1.MainHealthSpec) {
	e.t.Helper()
	mustUpdate(e.t, e.c, types.NamespacedName{Namespace: ns, Name: "shop"}, func(p *aiv1.AgentProject) {
		p.Spec.MainHealth = m
	})
}

func TestMainHealthInterval(t *testing.T) {
	e, advance := newMainEnv(t)
	e.gl.AddPipeline("sha1", "main", "success")
	e.reconcile()
	e.gl.AddPipeline("sha2", "main", "failed", coverageJob())
	advance(4 * time.Minute)
	e.reconcile()
	if len(e.gl.Retried) != 0 {
		t.Fatal("checked again before the interval passed")
	}
	advance(time.Minute)
	e.reconcile()
	if len(e.gl.Retried) != 1 {
		t.Fatal("not checked after the interval")
	}
}

func TestMainHealthFindsItsIssue(t *testing.T) {
	e, advance := newMainEnv(t)
	e.reconcile() // resolves the bot user
	human := e.gl.AddIssue(5, "main is broken", "ci::main-red")
	human.Description = mainRedMarker + " copied by a human"
	own := e.gl.AddIssue(6, "🚑 `main` is red: `test:coverage`", "ci::main-red")
	own.Description, own.Author = mainRedMarker+"\nolder report", e.gl.Bot
	pid := e.gl.AddPipeline("sha1", "main", "failed", coverageJob())
	e.check(advance)
	e.gl.SetPipelineStatus(pid, "failed")
	e.check(advance)
	if st := e.mainHealth(); st.IssueIID != 6 {
		t.Fatalf("expected the bot's issue #6, status %+v", st)
	}
	if len(e.gl.Issues) != 2 || len(e.gl.IssueNotes[6]) != 1 || len(e.gl.IssueNotes[5]) != 0 {
		t.Fatalf("expected a comment on #6 only, issues %d, notes %v", len(e.gl.Issues), e.gl.IssueNotes)
	}
}

func TestMainHealthRetriesAFailedReport(t *testing.T) {
	e, advance := newMainEnv(t)
	e.gl.CreateIssueError = &gitlab.Error{StatusCode: 500, Method: "POST", Path: "issues"}
	e.setMainHealth(aiv1.MainHealthSpec{RetryFailedJobs: new(false)})
	e.gl.AddPipeline("sha1", "main", "failed", coverageJob())
	advance(time.Minute)
	if _, err := e.r.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "shop"}); err != nil {
		t.Fatal(err)
	}
	if len(e.gl.Issues) != 0 {
		t.Fatal("the issue was created")
	}
	e.gl.CreateIssueError = nil
	e.check(advance)
	if st := e.mainHealth(); st.State != aiv1.MainHealthRed || len(e.issuesWith("ci::main-red")) != 1 {
		t.Fatalf("the report is tried again on the next check, status %+v", st)
	}
}

func TestJobName(t *testing.T) {
	for in, want := range map[string]string{
		"test:coverage":              "test:coverage",
		"a`@b <!-- x --> /close":     "ab -- x -- /close",
		strings.Repeat("ab", 40):     strings.Repeat("ab", 30),
		"build [linux, 1/2] ünicode": "build linux 1/2 nicode",
	} {
		if got := jobName(in); got != want {
			t.Errorf("jobName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMainHealthRetryRefusedIsRed(t *testing.T) {
	e, _ := newMainEnv(t)
	e.gl.RetryError = &gitlab.Error{StatusCode: 403, Method: "POST", Path: "retry"}
	e.gl.AddPipeline("sha1", "main", "failed", coverageJob())
	e.reconcile()
	if st := e.mainHealth(); st.State != aiv1.MainHealthRed || len(e.issuesWith("ci::main-red")) != 1 {
		t.Fatalf("a pipeline that cannot be retried is red right away, status %+v", st)
	}
}

func TestMainHealthIssueSize(t *testing.T) {
	e, _ := newMainEnv(t)
	e.setMainHealth(aiv1.MainHealthSpec{RetryFailedJobs: new(false)})
	var jobs []gitlab.Job
	for i := range 5 {
		j := gitlab.Job{ID: int64(100 + i), Name: strings.Repeat("x", 59) + strconv.Itoa(i), Status: "failed"}
		e.gl.Traces[j.ID] = "log of " + strconv.Itoa(i) + "\n" + strings.Repeat("é", 1<<20)
		jobs = append(jobs, j)
	}
	e.gl.AddPipeline("sha1", "main", "failed", jobs...)
	e.reconcile()
	red := e.issuesWith("ci::main-red")
	if len(red) != 1 {
		t.Fatal("no main-red issue")
	}
	if d := red[0].Description; strings.Contains(d, "x3`") || !strings.Contains(d, "x2` and 2 more") {
		t.Fatalf("the description lists 3 of the 5 jobs: %q", red[0].Description[:300])
	}
	if n := len([]rune(red[0].Title)); n > 255 || !strings.HasSuffix(red[0].Title, " and 2 more") {
		t.Fatalf("title of %d characters: %q", n, red[0].Title)
	}
	if d := red[0].Description; len(d) > 20000 || strings.Count(d, "```text") != 3 || !utf8.ValidString(d) {
		t.Fatalf("description of %d bytes with %d logs", len(d), strings.Count(d, "```text"))
	}
}

func TestMainHealthSkipsCanceledPipelines(t *testing.T) {
	e, _ := newMainEnv(t)
	pid := e.gl.AddPipeline("sha1", "main", "failed", coverageJob())
	e.gl.AddPipeline("sha2", "main", "canceled")
	e.gl.AddPipeline("sha3", "main", "skipped")
	e.reconcile()
	if st := e.mainHealth(); st.State != aiv1.MainHealthRetrying || !slices.Equal(e.gl.Retried, []int64{pid}) {
		t.Fatalf("the newest pipeline that ran counts, status %+v, retried %v", st, e.gl.Retried)
	}
}

func TestMainHealthFlakyMatrixIsCapped(t *testing.T) {
	e, advance := newMainEnv(t)
	var jobs []gitlab.Job
	for i := range 5 {
		jobs = append(jobs, gitlab.Job{Name: "test " + strconv.Itoa(i), Status: "failed"})
	}
	pid := e.gl.AddPipeline("sha1", "main", "failed", jobs...)
	e.reconcile()
	e.gl.SetPipelineStatus(pid, "success")
	e.check(advance)
	if n := len(e.issuesWith("ci::flaky")); n != 3 {
		t.Fatalf("a flaky matrix opens issues for its first 3 jobs, got %d", n)
	}
}

// setMainHealthStatus records st as the watcher's last check, by default
// checked now.
func (e *projectEnv) setMainHealthStatus(st aiv1.MainHealthStatus) {
	e.t.Helper()
	var p aiv1.AgentProject
	if err := e.c.Get(e.ctx, types.NamespacedName{Namespace: ns, Name: "shop"}, &p); err != nil {
		e.t.Fatal(err)
	}
	if st.CheckedAt == nil {
		now := metav1.NewTime(e.r.Now())
		st.CheckedAt = &now
	}
	orig := p.DeepCopy()
	p.Status.MainHealth = &st
	if err := e.c.Status().Patch(e.ctx, &p, client.MergeFrom(orig)); err != nil {
		e.t.Fatal(err)
	}
}

func TestFreshMainHealth(t *testing.T) {
	now := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	r := &AgentProjectReconciler{Now: func() time.Time { return now }}
	spec := aiv1.AgentProjectSpec{MainHealth: aiv1.MainHealthSpec{}.WithDefaults()}
	checked := func(ago time.Duration) *aiv1.MainHealthStatus {
		at := metav1.NewTime(now.Add(-ago))
		return &aiv1.MainHealthStatus{State: aiv1.MainHealthRed, CheckedAt: &at}
	}
	for _, tc := range []struct {
		name      string
		st        *aiv1.MainHealthStatus
		intervals time.Duration
		fresh     bool
	}{
		{"within three intervals", checked(15 * time.Minute), 3, true},
		{"stale after three intervals", checked(16 * time.Minute), 3, false},
		{"within one interval", checked(5 * time.Minute), 1, true},
		{"older than one interval", checked(6 * time.Minute), 1, false},
		{"never checked", &aiv1.MainHealthStatus{State: aiv1.MainHealthRed}, 3, false},
		{"no status", nil, 3, false},
	} {
		if got := r.freshMainHealth(spec, tc.st, tc.intervals) != nil; got != tc.fresh {
			t.Errorf("%s: fresh %v, want %v", tc.name, got, tc.fresh)
		}
	}
	spec.MainHealth.Disabled = true
	if r.freshMainHealth(spec, checked(0), 3) != nil {
		t.Error("disabled main health must not count")
	}
}

// canceledEnv records the baseline on a green pipeline, so canceled
// pipelines added later are handled.
func canceledEnv(t *testing.T) (*projectEnv, func(time.Duration)) {
	e, advance := newMainEnv(t)
	base := e.gl.AddPipeline("sha0", "main", "success")
	e.reconcile()
	if st := e.mainHealth(); st.CanceledSince != base {
		t.Fatalf("the first check records the baseline, status %+v", st)
	}
	return e, advance
}

func TestMainHealthRetriesACanceledPipelineOnce(t *testing.T) {
	e, advance := canceledEnv(t)
	e.setNotify(aiv1.NotifySpec{Users: []string{"alice"}})
	// The newest pipeline, canceled by hand or a timeout.
	pid := e.gl.AddPipeline("sha1", "main", "canceled")
	e.check(advance)
	if !slices.Equal(e.gl.Retried, []int64{pid}) {
		t.Fatalf("a canceled pipeline without a green one of its commit is retried, retried %v", e.gl.Retried)
	}
	if st := e.mainHealth(); len(st.Canceled) != 1 || !st.Canceled[0].Retried || st.Canceled[0].Reported || st.Canceled[0].SHA != "sha1" {
		t.Fatalf("status %+v", st.Canceled)
	}
	e.check(advance) // still running
	if len(e.gl.Retried) != 1 || len(e.gl.Issues) != 0 {
		t.Fatalf("a running retry is left alone, retried %v, issues %d", e.gl.Retried, len(e.gl.Issues))
	}

	e.gl.SetPipelineStatus(pid, "canceled")
	e.check(advance)
	e.check(advance)
	if len(e.gl.Retried) != 1 {
		t.Fatalf("canceled again is not retried a second time, retried %v", e.gl.Retried)
	}
	canceled := e.issuesWith(mainCanceledLabel)
	if len(canceled) != 1 || canceled[0].Title != "⏹️ `main`: pipeline canceled twice" || !canceled[0].HasLabel("ai-generated") {
		t.Fatalf("expected one main-canceled issue, got %+v", canceled)
	}
	d := canceled[0].Description
	for _, want := range []string{mainCanceledMarker, "/pipelines/" + itoa(pid), "`sha1`", "canceled again after its retry", "cc @alice"} {
		if !strings.Contains(d, want) {
			t.Errorf("description lacks %q:\n%s", want, d)
		}
	}
	if n := len(e.gl.IssueNotes[canceled[0].IID]); n != 0 {
		t.Fatalf("reported once, got %d comments", n)
	}
	// The issue freezes nothing and is not the main-red issue.
	if st := e.mainHealth(); st.State != aiv1.MainHealthGreen || st.IssueIID != 0 || !st.Canceled[0].Reported {
		t.Fatalf("status %+v", st)
	}

	// The next twice-canceled pipeline is a comment on the same issue,
	// without a ping.
	pid3 := e.gl.AddPipeline("sha3", "main", "canceled")
	e.check(advance)
	e.gl.SetPipelineStatus(pid3, "canceled")
	e.check(advance)
	notes := e.gl.IssueNotes[canceled[0].IID]
	if len(notes) != 1 || !strings.Contains(notes[0].Body, "/pipelines/"+itoa(pid3)) || strings.Contains(notes[0].Body, "@alice") {
		t.Fatalf("expected one comment on the issue, got %+v", notes)
	}
}

func TestMainHealthCanceledCoveredByGreen(t *testing.T) {
	e, advance := canceledEnv(t)
	// A second, canceled run of a green commit.
	e.gl.AddPipeline("sha1", "main", "success")
	e.gl.AddPipeline("sha1", "main", "canceled")
	e.check(advance)
	if len(e.gl.Retried) != 0 || len(e.mainHealth().Canceled) != 0 {
		t.Fatalf("a commit with a green pipeline is fine, retried %v", e.gl.Retried)
	}
}

func TestMainHealthCanceledSuperseded(t *testing.T) {
	for _, tc := range []struct {
		name, newer string
		superseded  bool
	}{
		{"by a running pipeline", "running", true},
		{"by a green pipeline", "success", true},
		{"not by a skipped pipeline", "skipped", false},
		{"not by a canceled pipeline", "canceled", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, advance := canceledEnv(t)
			e.setMainHealth(aiv1.MainHealthSpec{RetryFailedJobs: new(false)})
			// GitLab's auto-cancel of redundant pipelines.
			pid := e.gl.AddPipeline("sha1", "main", "canceled")
			e.gl.AddPipeline("sha2", "main", tc.newer)
			e.check(advance)
			e.check(advance)
			retried := slices.Contains(e.gl.Retried, pid)
			if retried == tc.superseded {
				t.Fatalf("superseded %v, retried %v", tc.superseded, e.gl.Retried)
			}
			if n := len(e.issuesWith(mainCanceledLabel)); n != 0 {
				t.Fatalf("nothing is reported, got %d main-canceled issues", n)
			}
			c := e.mainHealth().Canceled
			i := slices.IndexFunc(c, func(c aiv1.CanceledPipeline) bool { return c.PipelineID == pid })
			if i < 0 || c[i].Superseded != tc.superseded || c[i].Reported {
				t.Fatalf("status %+v", c)
			}
		})
	}
}

func TestMainHealthCanceledRetrySuperseded(t *testing.T) {
	e, advance := canceledEnv(t)
	pid := e.gl.AddPipeline("sha1", "main", "canceled")
	e.check(advance)
	if !slices.Equal(e.gl.Retried, []int64{pid}) {
		t.Fatalf("the newest canceled pipeline is retried, retried %v", e.gl.Retried)
	}
	// A merge meanwhile: GitLab cancels the retry at once.
	e.gl.AddPipeline("sha2", "main", "running")
	e.gl.SetPipelineStatus(pid, "canceled")
	e.check(advance)
	e.check(advance)
	if len(e.gl.Issues) != 0 || len(e.gl.Retried) != 1 {
		t.Fatalf("a superseded retry is not reported, issues %+v, retried %v", e.gl.Issues, e.gl.Retried)
	}
	if st := e.mainHealth(); len(st.Canceled) != 1 || !st.Canceled[0].Superseded || st.Canceled[0].Reported {
		t.Fatalf("status %+v", st.Canceled)
	}
}

func TestMainHealthRetryCanceledOff(t *testing.T) {
	e, advance := canceledEnv(t)
	e.setMainHealth(aiv1.MainHealthSpec{RetryCanceled: new(false)})
	e.gl.AddPipeline("sha1", "main", "canceled")
	e.check(advance)
	if st := e.mainHealth(); len(e.gl.Retried) != 0 || st.CanceledSince != 0 {
		t.Fatalf("switched off, nothing happens, retried %v, status %+v", e.gl.Retried, st)
	}
	// Switched on again: a new baseline, the old cancel stays alone.
	e.setMainHealth(aiv1.MainHealthSpec{})
	e.check(advance)
	e.check(advance)
	if len(e.gl.Retried) != 0 {
		t.Fatalf("retried %v", e.gl.Retried)
	}
}

func TestMainHealthCanceledBaseline(t *testing.T) {
	e, advance := newMainEnv(t)
	old := e.gl.AddPipeline("sha1", "main", "canceled")
	e.gl.AddPipeline("sha2", "main", "canceled")
	e.reconcile()
	e.check(advance)
	if len(e.gl.Retried) != 0 || len(e.gl.Issues) != 0 {
		t.Fatalf("pipelines up to the baseline are not retried, retried %v", e.gl.Retried)
	}
	pid := e.gl.AddPipeline("sha3", "main", "canceled")
	e.check(advance)
	if !slices.Equal(e.gl.Retried, []int64{pid}) || slices.Contains(e.gl.Retried, old) {
		t.Fatalf("only the new cancel is retried, retried %v", e.gl.Retried)
	}
}

func TestMainHealthCanceledOnMainRedIssue(t *testing.T) {
	e, advance := canceledEnv(t)
	e.setMainHealth(aiv1.MainHealthSpec{RetryFailedJobs: new(false)})
	e.gl.AddPipeline("sha1", "main", "failed", coverageJob())
	pid := e.gl.AddPipeline("sha2", "main", "canceled")
	e.check(advance)
	red := e.issuesWith(mainRedLabel)
	if len(red) != 1 || !slices.Equal(e.gl.Retried, []int64{pid}) {
		t.Fatalf("main-red issues %d, retried %v", len(red), e.gl.Retried)
	}
	e.gl.SetPipelineStatus(pid, "canceled")
	e.check(advance)
	notes := e.gl.IssueNotes[red[0].IID]
	if len(notes) != 1 || !strings.Contains(notes[0].Body, "/pipelines/"+itoa(pid)) || !strings.Contains(notes[0].Body, "`sha2`") {
		t.Fatalf("expected the report on the main-red issue, got %+v", notes)
	}
	if n := len(e.issuesWith(mainCanceledLabel)); n != 0 {
		t.Fatalf("no main-canceled issue while main is red, got %d", n)
	}
}

func TestMainHealthCanceledRetryRefused(t *testing.T) {
	e, advance := canceledEnv(t)
	e.gl.RetryError = &gitlab.Error{StatusCode: 403, Method: "POST", Path: "retry"}
	e.gl.AddPipeline("sha1", "main", "canceled")
	e.check(advance)
	e.check(advance)
	canceled := e.issuesWith(mainCanceledLabel)
	if len(canceled) != 1 || !strings.Contains(canceled[0].Description, "could not be retried") || len(e.gl.IssueNotes[canceled[0].IID]) != 0 {
		t.Fatalf("a refused retry is reported once, issues %+v", canceled)
	}
}

func TestMainHealthCanceledReportRepeats(t *testing.T) {
	e, advance := canceledEnv(t)
	pid := e.gl.AddPipeline("sha1", "main", "canceled")
	e.check(advance)
	e.gl.SetPipelineStatus(pid, "canceled")
	e.gl.CreateIssueError = &gitlab.Error{StatusCode: 500, Method: "POST", Path: "issues"}
	advance(aiv1.DefaultMainHealthInterval)
	if _, err := e.r.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "shop"}); err != nil {
		t.Fatal(err)
	}
	if st := e.mainHealth(); len(st.Canceled) != 1 || st.Canceled[0].Reported {
		t.Fatalf("a failed report is not recorded, status %+v", st.Canceled)
	}
	e.gl.CreateIssueError = nil
	e.check(advance)
	if len(e.issuesWith(mainCanceledLabel)) != 1 || len(e.gl.Retried) != 1 {
		t.Fatalf("the report is tried again without a retry, retried %v", e.gl.Retried)
	}
}

func TestMainHealthCanceledKeepsTheNewest(t *testing.T) {
	e, advance := canceledEnv(t)
	for i := range maxCanceled + 2 {
		e.gl.AddPipeline("sha"+strconv.Itoa(i+1), "main", "canceled")
		e.check(advance)
	}
	st := e.mainHealth()
	if len(st.Canceled) != maxCanceled || st.Canceled[0].SHA != "sha12" {
		t.Fatalf("the status keeps the newest %d, got %+v", maxCanceled, st.Canceled)
	}
}

// pilotRed is a milestone whose default branch turned red for good, with its
// main-red issue. setup changes the pilot before.
func pilotRed(t *testing.T, setup func(e *projectEnv)) (*projectEnv, *gitlab.Issue) {
	t.Helper()
	e := newManagedEnv(t)
	e.setNotify(aiv1.NotifySpec{Users: []string{"alice"}})
	e.setMainHealth(aiv1.MainHealthSpec{RetryFailedJobs: new(false)})
	setup(e)
	e.later(time.Minute)
	e.gl.AddPipeline("red1", "main", "failed", coverageJob())
	e.later(aiv1.DefaultMainHealthInterval)
	red := e.issuesWith(mainRedLabel)
	if len(red) != 1 {
		t.Fatalf("%d main-red issues", len(red))
	}
	return e, red[0]
}

func TestMainRedIssueMentionsWithoutAManagingPilot(t *testing.T) {
	for name, tc := range map[string]struct {
		setup    func(e *projectEnv)
		mentions bool
	}{
		"managing": {func(*projectEnv) {}, false},
		"stopped":  {func(e *projectEnv) { e.gl.AddNote(e.tracking(), alice, "/pilot stop") }, true},
		"propose": {func(e *projectEnv) {
			e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.Autonomy = aiv1.PilotPropose })
		}, true},
		"no time limit": {handOverTimeOff, true},
		"no autopilot":  {func(e *projectEnv) { e.gl.Milestones[0].Description = "/agent spec\n/agent owners @alice" }, true},
		"hand-overs mention nobody": {func(e *projectEnv) {
			e.setNotify(aiv1.NotifySpec{Users: []string{"alice"}, Events: []aiv1.NotifyEvent{aiv1.NotifyMainRed}})
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			e, is := pilotRed(t, tc.setup)
			if got := strings.Contains(is.Description, "cc @alice"); got != tc.mentions || e.mainHealth().OwnersUntold == tc.mentions {
				t.Fatalf("mention %t, want %t; %+v", got, tc.mentions, e.mainHealth())
			}
		})
	}
}

// handOverTimeOff turns off the hand-over of what nothing moves.
func handOverTimeOff(e *projectEnv) {
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.EscalateAfter = &metav1.Duration{} })
}

// The time limit goes, or the pilot stops and then the limit goes, while the
// branch is red: no hand-over is sure to come, so the owners hear at once.
func TestRedMainWithoutATimeLimitMentionsLate(t *testing.T) {
	for name, stop := range map[string]bool{"managing": false, "stopped": true} {
		t.Run(name, func(t *testing.T) {
			e, is := pilotRed(t, func(*projectEnv) {})
			if stop {
				e.gl.AddNote(e.tracking(), alice, "/pilot stop")
				e.later(time.Minute)
			}
			handOverTimeOff(e)
			for range 5 {
				e.later(time.Hour)
			}
			if got := botComments(e, is.IID); len(got) != 1 || !strings.HasSuffix(got[0], "cc @alice") || e.mainHealth().OwnersUntold {
				t.Fatalf("one late mention: %q", got)
			}
		})
	}
}

func TestRedMainFixedInTimeMentionsNobody(t *testing.T) {
	e, is := pilotRed(t, func(*projectEnv) {})
	e.later(time.Hour)
	e.gl.AddPipeline("green", "main", "success")
	e.later(aiv1.DefaultMainHealthInterval)
	e.later(3 * time.Hour)
	if is.State != "closed" || strings.Contains(is.Description, "cc @") || e.mainHealth().OwnersUntold {
		t.Fatalf("fixed: %s %+v", is.State, e.mainHealth())
	}
	for _, body := range e.mentions() {
		if strings.Contains(body, "efault branch") {
			t.Fatalf("nobody needs to hear of it:\n%s", body)
		}
	}
}

func TestRedMainIsMentionedOnceAtItsHandOver(t *testing.T) {
	e, is := pilotRed(t, func(*projectEnv) {})
	for range 8 {
		e.ranPilot(pilotTaskName)
		e.later(30 * time.Minute)
	}
	e.wantHandOver("nothing moved", specTaskName, is.IID, aiv1.HandOverNoProgress)
	// Its autopilot goes later: they know already.
	e.gl.Milestones[0].Description = "/agent spec\n/agent owners @alice"
	e.later(time.Minute)
	e.later(time.Minute)
	n := 0
	for _, body := range e.mentions() {
		if strings.Contains(body, "efault branch is") {
			n++
		}
	}
	if n != 1 || strings.Contains(is.Description, "cc @") || e.mainHealth().OwnersUntold {
		t.Fatalf("%d mentions of the red branch, want 1:\n%s", n, strings.Join(e.mentions(), "\n---\n"))
	}
}

// The milestone leaves the autopilot before it handed the red branch over.
func TestRedMainWithoutItsMilestoneMentionsLate(t *testing.T) {
	e, is := pilotRed(t, func(*projectEnv) {})
	e.gl.Milestones[0].Description = "/agent spec\n/agent owners @alice"
	e.gl.NoteErrors = map[int64]error{is.IID: &gitlab.Error{StatusCode: 500, Method: "POST", Path: "notes"}}
	e.gl.Clock = e.gl.Clock.Add(time.Minute)
	_, _ = e.r.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "shop"})
	if !e.mainHealth().OwnersUntold {
		t.Fatal("a failed comment is tried again")
	}
	e.gl.NoteErrors = nil
	for range 3 {
		e.later(time.Minute)
	}
	if got := botComments(e, is.IID); len(got) != 1 || !strings.Contains(got[0], "still red") || !strings.HasSuffix(got[0], "cc @alice") {
		t.Fatalf("one late mention: %q", got)
	}
}

// No problem follows a pipeline that was canceled twice.
func TestCanceledTwiceMentionsWithAManagingPilot(t *testing.T) {
	e := newManagedEnv(t)
	e.setNotify(aiv1.NotifySpec{Users: []string{"alice"}})
	e.gl.AddPipeline("base", "main", "success")
	e.later(aiv1.DefaultMainHealthInterval)
	pid := e.gl.AddPipeline("sha9", "main", "canceled")
	e.later(aiv1.DefaultMainHealthInterval)
	e.gl.SetPipelineStatus(pid, "canceled")
	e.later(aiv1.DefaultMainHealthInterval)
	if got := e.issuesWith(mainCanceledLabel); len(got) != 1 || !strings.Contains(got[0].Description, "cc @alice") {
		t.Fatalf("reported with a mention: %+v", got)
	}
}

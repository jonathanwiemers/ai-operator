package ui

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/jobs"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const (
	jobsPage = 20
	// jobsFailing is how many of an app's last ended jobs must all have failed
	// for its card to say so.
	jobsFailing = 3
	jobsDay     = 24 * time.Hour
	jobsWeek    = 7 * 24 * time.Hour
)

// JobsView is GET /api/v1/jobs: the jobs of other apps in the projects the
// caller may see, newest first.
type JobsView struct {
	// Apps are the registered apps, sorted by name.
	Apps []JobApp `json:"apps"`
	Jobs []JobRow `json:"jobs"`
	// Next is ?before= of the next page, absent on the last one.
	Next string `json:"next,omitempty"`
	// History is on, off (no database: only jobs that still exist are listed)
	// or down (the same, for now).
	History string `json:"history" tstype:"'on' | 'off' | 'down'"`
}

// JobApp is a registered app and what its jobs come to.
type JobApp struct {
	Name string `json:"name"`
	// Namespace and Project name the AgentProject its jobs use.
	Namespace string `json:"namespace"`
	Project   string `json:"project"`
	// Slots is how many of its jobs run at once.
	Slots   int        `json:"slots"`
	Running int        `json:"running"`
	Waiting int        `json:"waiting"`
	Day     JobFigures `json:"day"`
	// Week is absent unless the history is on.
	Week *JobFigures `json:"week,omitempty"`
	// Failing: its last 3 ended jobs all failed.
	Failing bool `json:"failing"`
}

// JobFigures are the jobs created in the last 24 hours or 7 days.
type JobFigures struct {
	Jobs    int64   `json:"jobs"`
	CostUSD float64 `json:"costUSD"`
	// CostUnknown counts ended jobs that ran and are not in CostUSD.
	CostUnknown int64 `json:"costUnknown"`
}

// JobRow is a job. Title, Link and Message are texts of the app or its agent:
// data, and left out unless Owner.
type JobRow struct {
	UID       string `json:"uid"`
	Name      string `json:"name"`
	Client    string `json:"client"`
	Namespace string `json:"namespace"`
	Project   string `json:"project"`
	State     string `json:"state" tstype:"'waiting' | 'running' | 'succeeded' | 'failed' | 'cancelled'"`
	// Owner: the caller is one of the project's looseIssues.ownerSubjects.
	Owner   bool   `json:"owner"`
	Title   string `json:"title,omitempty"`
	Link    string `json:"link,omitempty"`
	Message string `json:"message,omitempty"`
	Model   string `json:"model"`
	// CostUSD is absent while the cost is unknown.
	CostUSD        *float64   `json:"costUSD,omitempty"`
	MaxCostUSD     float64    `json:"maxCostUSD"`
	TimeoutSeconds int32      `json:"timeoutSeconds"`
	CreatedAt      time.Time  `json:"createdAt"`
	StartedAt      *time.Time `json:"startedAt,omitempty"`
	FinishedAt     *time.Time `json:"finishedAt,omitempty"`
}

// JobDetail is GET /api/v1/jobs/{uid}.
type JobDetail struct {
	JobRow `tstype:",extends"`
	Engine string `json:"engine,omitempty"`
	Turns  int32  `json:"turns"`
	// Tools are the tools the agent used, the most used first.
	Tools     []JobTool `json:"tools"`
	WebSearch bool      `json:"webSearch"`
	// MCPHost is the host of the app's MCP server.
	MCPHost string `json:"mcpHost"`
	// Callback is absent for a job without a callback or that has not ended.
	Callback string `json:"callback,omitempty" tstype:"'pending' | 'delivered' | 'failed'"`
	// CallbackError and Prompt are left out unless Owner. A prompt is never
	// stored: it is there while the job exists, 24 hours after its end.
	CallbackError string `json:"callbackError,omitempty"`
	Prompt        string `json:"prompt,omitempty"`
}

// JobTool is how often a job's agent used a tool.
type JobTool struct {
	Name  string `json:"name"`
	Calls int64  `json:"calls"`
}

// jobReader reads the ended jobs (the history store).
type jobReader interface {
	Jobs(ctx context.Context, q store.JobQuery) ([]store.Job, error)
	Job(ctx context.Context, uid string) (store.Job, error)
	JobCalls(ctx context.Context, p store.ProjectKey, task, key string) (store.JobCalls, error)
	JobSums(ctx context.Context, p store.ProjectKey, client string, since time.Time, except []string) (store.JobSums, error)
	LastJobEnds(ctx context.Context, p store.ProjectKey, client string, n int, except []string) ([]store.JobEnd, error)
}

// jobStore is the reader of the ended jobs, nil without the database.
func (s *Server) jobStore() jobReader { return storeOr(s.jobReads, s.research.Load()) }

// jobStates maps ?state= and JobRow.State to the phase of a job.
var jobStates = map[string]aiv1.JobPhase{
	"waiting": aiv1.JobPhasePending, "running": aiv1.JobPhaseRunning, "succeeded": aiv1.JobPhaseSucceeded,
	"failed": aiv1.JobPhaseFailed, "cancelled": aiv1.JobPhaseCancelled,
}

func jobState(phase string) string {
	for state, p := range jobStates {
		if string(p) == phase {
			return state
		}
	}
	return "waiting"
}

// jobRow is j as a caller sees it who is an owner of its project or not.
func jobRow(j store.Job, owner bool) JobRow {
	row := JobRow{UID: j.UID, Name: j.Name, Client: j.Client, Namespace: j.Namespace, Project: j.Project, State: jobState(j.Phase),
		Owner: owner, Model: j.Model, CostUSD: j.CostUSD, MaxCostUSD: j.MaxCostUSD, TimeoutSeconds: j.TimeoutSeconds,
		CreatedAt: j.CreatedAt, StartedAt: j.StartedAt}
	if owner {
		row.Title, row.Link, row.Message = j.Title, j.Link, j.Message
	}
	if !j.FinishedAt.IsZero() {
		row.FinishedAt = &j.FinishedAt
	}
	return row
}

// jobProjects are the projects p may see, and of each whether p is an owner.
func (s *Server) jobProjects(ctx context.Context, p Principal) (map[store.ProjectKey]bool, error) {
	var list aiv1.AgentProjectList
	if err := s.reader.List(ctx, &list); err != nil {
		return nil, err
	}
	out := map[store.ProjectKey]bool{}
	for i := range list.Items {
		if ap := &list.Items[i]; s.authz.CanView(p, ap.Namespace, ap.Name) {
			out[store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name}] = slices.Contains(ap.Spec.LooseIssues.OwnerSubjects, p.Username)
		}
	}
	return out, nil
}

// seesJobs reports whether p may see the project of a registered app.
func (s *Server) seesJobs(p Principal) bool {
	return slices.ContainsFunc(s.cfg.Jobs.Clients, func(c JobClient) bool {
		return s.authz.CanView(p, c.Project.Namespace, c.Project.Name)
	})
}

// liveJobs are the jobs that still exist in projects, in no order.
func (s *Server) liveJobs(ctx context.Context, projects map[store.ProjectKey]bool) ([]*aiv1.AgentJob, error) {
	var list aiv1.AgentJobList
	if err := s.reader.List(ctx, &list); err != nil {
		return nil, err
	}
	var out []*aiv1.AgentJob
	for i := range list.Items {
		j := &list.Items[i]
		if _, ok := projects[store.ProjectKey{Namespace: j.Namespace, Name: j.Spec.ProjectRef}]; ok {
			out = append(out, j)
		}
	}
	return out, nil
}

// newerJob orders jobs like the history: newest first, the UID breaks a tie.
func newerJob(a, b store.Job) int {
	return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), strings.Compare(b.UID, a.UID))
}

// jobCursor is ?before= for the page after j, parseJobCursor reads it.
func jobCursor(j store.Job) string { return j.CreatedAt.UTC().Format(time.RFC3339Nano) + "_" + j.UID }

func parseJobCursor(v string) (at time.Time, uid string, ok bool) {
	if v == "" {
		return time.Time{}, "", true
	}
	t, uid, found := strings.Cut(v, "_")
	at, err := time.Parse(time.RFC3339Nano, t)
	return at, uid, found && err == nil && uid != ""
}

// jobs lists the jobs of other apps, ?state=, ?client= and ?before= narrow
// it. A job that still exists comes from the cluster, the others from the
// history. Without registered apps there is no such page.
func (s *Server) jobs(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	phase, known := jobStates[q.Get("state")]
	at, uid, valid := parseJobCursor(q.Get("before"))
	switch {
	case len(s.cfg.Jobs.Clients) == 0:
		notFound(w)
		return
	case q.Get("state") != "" && !known:
		badRequest(w, "state must be waiting, running, succeeded, failed or cancelled")
		return
	case !valid:
		badRequest(w, "before is not a position in this list")
		return
	}
	projects, err := s.jobProjects(ctx, principalOf(r))
	if err != nil {
		s.internalError(w, err)
		return
	}
	live, err := s.liveJobs(ctx, projects)
	if err != nil {
		s.internalError(w, err)
		return
	}
	query := store.JobQuery{Client: q.Get("client"), Phase: string(phase), Before: at, BeforeUID: uid, Limit: jobsPage + 1}
	for k := range projects {
		query.Projects = append(query.Projects, k)
	}
	var found []store.Job
	for _, j := range live {
		rec := jobs.RecordOf(j)
		query.Except = append(query.Except, rec.UID)
		if (query.Client == "" || rec.Client == query.Client) && (phase == "" || rec.Phase == string(phase)) &&
			(at.IsZero() || newerJob(store.Job{CreatedAt: at, UID: uid}, rec) < 0) {
			found = append(found, rec)
		}
	}
	out := JobsView{Apps: []JobApp{}, Jobs: []JobRow{}, History: "on"}
	st := s.jobStore()
	// down keeps the page alive on the jobs that exist.
	down := func(err error) {
		s.log.Error(err, "cannot read the ended jobs")
		st, out.History = nil, "down"
	}
	switch {
	case !s.cfg.Research.Enabled():
		st, out.History = nil, "off"
	case st == nil:
		out.History = "down"
	case phase == "" || phase == aiv1.JobPhaseSucceeded || phase == aiv1.JobPhaseFailed || phase == aiv1.JobPhaseCancelled:
		older, err := st.Jobs(ctx, query)
		if err != nil {
			down(err)
		}
		found = append(found, older...)
	}
	slices.SortFunc(found, newerJob)
	if len(found) > jobsPage {
		found = found[:jobsPage]
		out.Next = jobCursor(found[jobsPage-1])
	}
	for _, j := range found {
		out.Jobs = append(out.Jobs, jobRow(j, projects[store.ProjectKey{Namespace: j.Namespace, Name: j.Project}]))
	}
	for _, c := range s.cfg.Jobs.Clients {
		key := store.ProjectKey{Namespace: c.Project.Namespace, Name: c.Project.Name}
		if _, ok := projects[key]; !ok {
			continue
		}
		app, err := jobApp(ctx, st, c, live, query.Except, time.Now())
		if err != nil {
			down(err)
			app, _ = jobApp(ctx, nil, c, live, nil, time.Now())
		}
		out.Apps = append(out.Apps, app)
	}
	slices.SortFunc(out.Apps, func(a, b JobApp) int { return strings.Compare(a.Name, b.Name) })
	writeJSON(w, http.StatusOK, out)
}

// jobApp sums the jobs of the app c: live, those that exist, and with st the
// ended ones whose UIDs are not in except.
func jobApp(ctx context.Context, st jobReader, c JobClient, live []*aiv1.AgentJob, except []string, now time.Time) (JobApp, error) {
	app := JobApp{Name: c.Name, Namespace: c.Project.Namespace, Project: c.Project.Name, Slots: c.MaxConcurrent}
	key, week := store.ProjectKey{Namespace: app.Namespace, Name: app.Project}, JobFigures{}
	var ends []store.JobEnd
	for _, job := range live {
		j := jobs.RecordOf(job)
		if j.Client != c.Name || j.Namespace != key.Namespace || j.Project != key.Name {
			continue
		}
		switch aiv1.JobPhase(j.Phase) {
		case aiv1.JobPhasePending:
			app.Waiting++
		case aiv1.JobPhaseRunning:
			app.Running++
		default:
			ends = append(ends, store.JobEnd{Phase: j.Phase, At: j.FinishedAt})
		}
		week.count(j, now.Add(-jobsWeek))
		app.Day.count(j, now.Add(-jobsDay))
	}
	if st != nil {
		for since, f := range map[time.Duration]*JobFigures{jobsDay: &app.Day, jobsWeek: &week} {
			sums, err := st.JobSums(ctx, key, c.Name, now.Add(-since), except)
			if err != nil {
				return app, err
			}
			f.Jobs += sums.Jobs
			f.CostUSD += sums.CostUSD
			f.CostUnknown += sums.CostUnknown
		}
		app.Week = &week
		older, err := st.LastJobEnds(ctx, key, c.Name, jobsFailing, except)
		if err != nil {
			return app, err
		}
		ends = append(ends, older...)
	}
	slices.SortFunc(ends, func(a, b store.JobEnd) int { return b.At.Compare(a.At) })
	app.Failing = len(ends) >= jobsFailing && !slices.ContainsFunc(ends[:jobsFailing], func(e store.JobEnd) bool {
		return e.Phase != string(aiv1.JobPhaseFailed)
	})
	return app, nil
}

// count adds j if it was created at or after since.
func (f *JobFigures) count(j store.Job, since time.Time) {
	if j.CreatedAt.Before(since) {
		return
	}
	f.Jobs++
	if j.CostUSD != nil {
		f.CostUSD += *j.CostUSD
	} else if !j.FinishedAt.IsZero() && j.StartedAt != nil {
		f.CostUnknown++
	}
}

// job answers with the job {uid}: from the cluster while it exists, else from
// the history. 404 also for a job of a project the caller may not see.
func (s *Server) job(w http.ResponseWriter, r *http.Request) {
	ctx, uid := r.Context(), r.PathValue("uid")
	if len(s.cfg.Jobs.Clients) == 0 {
		notFound(w)
		return
	}
	projects, err := s.jobProjects(ctx, principalOf(r))
	if err != nil {
		s.internalError(w, err)
		return
	}
	live, err := s.liveJobs(ctx, projects)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if i := slices.IndexFunc(live, func(j *aiv1.AgentJob) bool { return string(j.UID) == uid }); i >= 0 {
		j := live[i]
		writeJSON(w, http.StatusOK, jobDetail(jobs.RecordOf(j), jobs.Usage(j), j.Spec.Prompt,
			projects[store.ProjectKey{Namespace: j.Namespace, Name: j.Spec.ProjectRef}]))
		return
	}
	st := s.jobStore()
	switch {
	case !s.cfg.Research.Enabled():
		notFound(w)
		return
	case st == nil:
		writeError(w, http.StatusServiceUnavailable, "the history database is not connected yet")
		return
	}
	j, err := st.Job(ctx, uid)
	key := store.ProjectKey{Namespace: j.Namespace, Name: j.Project}
	owner, visible := projects[key]
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !visible {
		notFound(w)
		return
	}
	var used store.JobCalls
	if err == nil {
		used, err = st.JobCalls(ctx, key, jobs.CallTask(j.Client, j.Name), jobs.CallKey(j.UID))
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jobDetail(j, used, "", owner))
}

func jobDetail(j store.Job, used store.JobCalls, prompt string, owner bool) JobDetail {
	d := JobDetail{JobRow: jobRow(j, owner), Engine: j.Engine, Turns: used.Turns, Tools: []JobTool{}, WebSearch: j.WebSearch,
		MCPHost: j.MCPHost, Callback: string(j.Callback)}
	if owner {
		d.CallbackError, d.Prompt = j.CallbackError, prompt
	}
	for name, calls := range used.Tools {
		d.Tools = append(d.Tools, JobTool{Name: name, Calls: calls})
	}
	slices.SortFunc(d.Tools, func(a, b JobTool) int { return cmp.Or(cmp.Compare(b.Calls, a.Calls), strings.Compare(a.Name, b.Name)) })
	return d
}

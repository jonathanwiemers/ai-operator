package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/lessons"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const (
	// lessonPage is how many decided proposals a page has.
	lessonPage = 20
	// lessonMinIssues is how many issues must have merged since an accepted
	// proposal landed before its metric is shown.
	lessonMinIssues = 5
)

// LessonsView is GET /api/v1/lessons: the proposals of the lessons runs of
// the projects the caller may see. Titles, changes, whys and evidence are
// untrusted agent text.
type LessonsView struct {
	// Rows are the open proposals with ?view=decide, newest first, and the
	// others with ?view=results, by verdict and newest first within one.
	// Without a view they are the open ones, then the decided ones, each
	// newest first; a page after the first (?before=) has decided ones only.
	Rows []LessonRow `json:"rows"`
	// Older is the cursor of the next page of the same view, absent at the
	// end.
	Older string `json:"older,omitempty"`
	// Counts are the numbers of both views, whichever was asked for.
	Counts *LessonViewCounts `json:"counts,omitempty"`
	// Projects are the projects listed, sorted by namespace and name.
	Projects []LessonProject `json:"projects"`
}

// LessonViewCounts is how many proposals each view has.
type LessonViewCounts struct {
	Decide  int64 `json:"decide"`
	Results int64 `json:"results"`
}

// LessonRow is one proposal.
type LessonRow struct {
	ID        int64     `json:"id"`
	Namespace string    `json:"namespace"`
	Project   string    `json:"project"`
	CreatedAt time.Time `json:"createdAt"`
	Title     string    `json:"title"`
	Target    string    `json:"target" tstype:"aiv1.LessonTarget"`
	// Files are the files to change, or the AgentProject field.
	Files    []string         `json:"files"`
	Change   string           `json:"change"`
	Why      string           `json:"why"`
	Evidence []LessonEvidence `json:"evidence"`
	// Metric is empty for a proposal that names its problem instead.
	Metric string `json:"metric" tstype:"aiv1.LessonMetric | ''"`
	State  string `json:"state" tstype:"'open' | 'accepted' | 'dismissed' | 'expired'"`
	// DecidedBy is empty for an expired proposal.
	DecidedBy string     `json:"decidedBy,omitempty"`
	DecidedAt *time.Time `json:"decidedAt,omitempty"`
	Reason    string     `json:"reason,omitempty"`
	// Issue is what an accepted proposal became, absent until it is created.
	Issue *LessonIssue `json:"issue,omitempty"`
	// Baseline is the metric over the 30 days before the accept, After the
	// one since the issue landed; accepted proposals with a metric only.
	Baseline *LessonFigure `json:"baseline,omitempty"`
	After    *LessonAfter  `json:"after,omitempty"`
	// Problem is what the change should prevent, absent for an older
	// proposal. Jobs are the CI jobs it should keep green, absent when the
	// weekly runs look for the problem.
	Problem string   `json:"problem,omitempty"`
	Jobs    []string `json:"jobs,omitempty"`
	// LandedAt is when the issue of an accepted proposal merged, LiveAt when
	// its change took effect. The verdict can change until Until, 90 days
	// later; once Final it stays.
	LandedAt *time.Time `json:"landedAt,omitempty"`
	LiveAt   *time.Time `json:"liveAt,omitempty"`
	Until    *time.Time `json:"until,omitempty"`
	Final    bool       `json:"final,omitempty"`
	// Verdict is absent unless the proposal is accepted.
	Verdict string `json:"verdict,omitempty" tstype:"'notLive' | 'tooEarly' | 'helped' | 'gotWorse' | 'noChange'"`
	// Counts are what the verdict rests on, absent before the first count. An
	// open proposal that names CI jobs has its count so far in Before.
	Counts *LessonCounts `json:"counts,omitempty"`
	// Changed is what else started in the project from 7 days before the
	// lesson was live until its end or now; absent until it is live.
	Changed *LessonChanged `json:"changed,omitempty"`
	// Undo is the issue that takes a lesson back that got worse, absent until
	// it is created.
	Undo *LessonIssue `json:"undo,omitempty"`
	// Marked is the evidence the weekly runs marked as the lesson's problem,
	// newest first, at most 20; absent without any.
	Marked []LessonEvidence `json:"marked,omitempty"`
}

// LessonChanged are the oldest changes, at most 10, and how many more there
// are.
type LessonChanged struct {
	Items []LessonChange `json:"items"`
	More  int64          `json:"more"`
}

// LessonChange is one of them: another lesson that was live (LessonID and
// Title, untrusted), another built-in prompt for Role, or the first call of
// Role with Model.
type LessonChange struct {
	Kind     string    `json:"kind" tstype:"'lesson' | 'prompt' | 'model'"`
	At       time.Time `json:"at"`
	LessonID int64     `json:"lessonID,omitempty"`
	Title    string    `json:"title,omitempty"`
	Role     string    `json:"role,omitempty"`
	Model    string    `json:"model,omitempty"`
}

// LessonCounts is how often the problem came up before and after a lesson, as
// the operator stored it. Expected is how many cases there would be after it
// at the share before, Needed how many more issues or milestones a verdict
// takes; both are absent without a case before.
type LessonCounts struct {
	Unit     string       `json:"unit" tstype:"'issues' | 'milestones'"`
	Before   LessonBefore `json:"before"`
	After    LessonTally  `json:"after"`
	Expected *float64     `json:"expected,omitempty"`
	Needed   *int64       `json:"needed,omitempty"`
	Weeks    []LessonWeek `json:"weeks"`
}

// LessonTally is how many issues or milestones there are, and in how many of
// them the problem came up.
type LessonTally struct {
	Cases int64 `json:"cases"`
	Total int64 `json:"total"`
}

// LessonBefore is the tally of the Days before the landing.
type LessonBefore struct {
	LessonTally `tstype:",extends"`
	Days        int `json:"days"`
}

// LessonWeek is the tally of a calendar week in UTC. Week is its Monday, as
// 2006-01-02.
type LessonWeek struct {
	LessonTally `tstype:",extends"`
	Week        string `json:"week"`
}

// LessonEvidence is one item of a digest: one a proposal cites, or one a later
// run marked, with the Ref it had there.
type LessonEvidence struct {
	Ref        string       `json:"ref"`
	Kind       string       `json:"kind"`
	Text       string       `json:"text"`
	Milestones []LessonLink `json:"milestones"`
	Issues     []LessonLink `json:"issues"`
}

// LessonLink is a milestone or an issue of the proposal's project in GitLab.
type LessonLink struct {
	IID    int64  `json:"iid"`
	WebURL string `json:"webURL"`
}

// LessonIssue is the issue of an accepted proposal, or its undo. Namespace and Project
// name its AgentProject, absent when the caller may not see that one.
type LessonIssue struct {
	IID       int64  `json:"iid"`
	WebURL    string `json:"webURL"`
	Namespace string `json:"namespace,omitempty"`
	Project   string `json:"project,omitempty"`
}

// LessonAccepted is POST .../lessons/{id}/accept and .../undo: the issue it opened, and
// whether the loose issues queue of its project takes it.
type LessonAccepted struct {
	Issue LessonIssue `json:"issue"`
	Taken bool        `json:"taken"`
	// NotTaken is why not, for the user.
	NotTaken string `json:"notTaken,omitempty"`
}

// LessonFigure is a proposal's metric over the issues merged in a range.
// Value is absent when there was nothing to divide by.
type LessonFigure struct {
	Value      *float64 `json:"value,omitempty"`
	Issues     int64    `json:"issues"`
	Milestones int64    `json:"milestones"`
}

// LessonAfter is the metric since the proposal's issue landed: waiting until
// it does, tooEarly without a value while fewer than 5 issues have merged
// since, then measured.
type LessonAfter struct {
	LessonFigure `tstype:",extends"`
	State        string     `json:"state" tstype:"'waiting' | 'tooEarly' | 'measured'"`
	LandedAt     *time.Time `json:"landedAt,omitempty"`
}

// LessonProject is a project's lessons runs and what the caller may do.
type LessonProject struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// Enabled is spec.lessons.enabled.
	Enabled bool `json:"enabled"`
	// Running: a run is requested or going.
	Running     bool         `json:"running"`
	LastRun     *metav1.Time `json:"lastRun,omitempty"`
	NextRun     *metav1.Time `json:"nextRun,omitempty"`
	LastOutcome string       `json:"lastOutcome,omitempty"`
	// LastCostUSD is what the calls of the last run cost, absent when it made
	// none or their cost is not known.
	LastCostUSD *float64 `json:"lastCostUSD,omitempty"`
	// CanAct: the caller may accept and dismiss (a lessons owner with the
	// steer grant).
	CanAct bool `json:"canAct"`
	// CanRun: the caller may start a run (CanAct, with chat), whether or not
	// lessons are on or a run is going.
	CanRun bool `json:"canRun"`
}

// lessonReader reads the proposals and their figures (the history store).
type lessonReader interface {
	OpenLessons(ctx context.Context, projects []store.ProjectKey) ([]store.Lesson, error)
	DecidedLessons(ctx context.Context, projects []store.ProjectKey, before int64, limit int) ([]store.Lesson, error)
	LessonResults(ctx context.Context, projects []store.ProjectKey, after store.LessonCursor, wanted int64, limit int) ([]store.Lesson, *store.LessonCursor, error)
	LessonNumbers(ctx context.Context, projects []store.ProjectKey) (store.LessonNumbers, error)
	LessonChanges(ctx context.Context, spans []store.LessonSpan) (map[int64]store.LessonChanges, error)
	LessonMarked(ctx context.Context, lessons []int64) (map[int64][]store.LessonEvidence, error)
	LessonRunCosts(ctx context.Context, since map[store.ProjectKey]time.Time) (map[store.ProjectKey]float64, error)
	LessonLanded(ctx context.Context, p store.ProjectKey, issue int64, now time.Time) (*time.Time, error)
	LessonFigure(ctx context.Context, p store.ProjectKey, metric string, from, to, now time.Time) (store.LessonFigure, error)
}

// lessonStore is the reader of the proposals, nil without the history
// database.
func (s *Server) lessonStore() lessonReader {
	return storeOr(s.lessonReads, s.research.Load())
}

// lessons lists the proposals of the projects the caller may see, or of the
// one ?project=<namespace>/<name> names (404 when it is unknown or
// invisible), those of ?view= when it is set. Without a database there are
// none; 503 until it is connected.
func (s *Server) lessons(w http.ResponseWriter, r *http.Request) {
	page, problem := readLessonPage(r.URL.Query())
	if problem != "" {
		badRequest(w, problem)
		return
	}
	visible, tasks, ok := s.visibleProjects(w, r)
	if !ok {
		return
	}
	listed, ok := projectFilter(w, r, visible)
	if !ok {
		return
	}
	out := LessonsView{Rows: []LessonRow{}, Counts: &LessonViewCounts{}, Projects: s.lessonProjects(principalOf(r), listed, tasks)}
	if s.cfg.Research.Enabled() {
		st := s.lessonStore()
		if st == nil {
			writeError(w, http.StatusServiceUnavailable, "the history database is not connected yet")
			return
		}
		if err := s.readLessons(r.Context(), st, page, listed, visible, &out); err != nil {
			s.internalError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// lessonProjects are the views of the listed projects for p.
func (s *Server) lessonProjects(p Principal, listed map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask) []LessonProject {
	running := map[string]bool{}
	for i := range tasks {
		if t := &tasks[i]; t.Spec.Type == aiv1.TaskTypeLessons && t.RunPending() {
			running[t.Namespace+"/"+t.Spec.ProjectRef] = true
		}
	}
	out := make([]LessonProject, 0, len(listed))
	for key, ap := range listed {
		lp := LessonProject{Namespace: ap.Namespace, Name: ap.Name, Enabled: ap.Spec.Lessons.On(), Running: running[key]}
		if st := ap.Status.Lessons; st != nil {
			lp.LastRun, lp.NextRun, lp.LastOutcome = st.LastRun, st.NextRun, st.LastOutcome
		}
		lp.CanAct = s.authz.CanSteer(p, ap.Namespace, ap.Name) && slices.Contains(aiv1.LessonsOwners(ap, tasks), p.Username)
		lp.CanRun = lp.CanAct && s.projectChat(p, ap)
		out = append(out, lp)
	}
	slices.SortFunc(out, func(a, b LessonProject) int {
		return cmp.Or(strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Name, b.Name))
	})
	return out
}

// readLessons fills out with the page of the listed projects' proposals and
// the numbers of both views, and adds the costs of the projects' last runs.
func (s *Server) readLessons(ctx context.Context, st lessonReader, page lessonPageQuery, listed, visible map[string]*aiv1.AgentProject, out *LessonsView) error {
	keys, now := projectKeys(listed), time.Now()
	numbers, err := st.LessonNumbers(ctx, keys)
	if err != nil {
		return err
	}
	out.Counts = &LessonViewCounts{Decide: numbers.Open, Results: numbers.Decided}
	found, older, err := page.read(ctx, st, keys)
	if err != nil {
		return err
	}
	out.Older = older
	changed, err := st.LessonChanges(ctx, lessonSpans(found, now))
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(found))
	for _, l := range found {
		ids = append(ids, l.ID)
	}
	marked, err := st.LessonMarked(ctx, ids)
	if err != nil {
		return err
	}
	if err := addRunCosts(ctx, st, out.Projects); err != nil {
		return err
	}
	for _, l := range found {
		ap := listed[l.Namespace+"/"+l.Project]
		if ap == nil {
			continue
		}
		web := gitLabRef(ap).WebURL
		row := lessonRow(l, web, visible)
		row.Marked = lessonEvidence(marked[l.ID], web)
		if l.LiveAt != nil {
			row.Changed = lessonChanged(changed[l.ID])
		}
		if row.Counts, err = lessonCounts(l); err != nil {
			s.log.Error(err, "cannot read the counts of a lesson", "id", l.ID)
		}
		if l.State == store.LessonAccepted && l.Metric != "" {
			if row.Baseline, err = lessonBaseline(l); err != nil {
				s.log.Error(err, "cannot read the baseline of a lesson", "id", l.ID)
			}
			if row.After, err = lessonAfter(ctx, st, l, now); err != nil {
				return err
			}
		}
		out.Rows = append(out.Rows, row)
	}
	return nil
}

// projectKeys are the projects' keys in the store.
func projectKeys(projects map[string]*aiv1.AgentProject) []store.ProjectKey {
	keys := make([]store.ProjectKey, 0, len(projects))
	for _, ap := range projects {
		keys = append(keys, store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name})
	}
	return keys
}

// lessonRow is the view of l without its figures. web is its project in
// GitLab.
func lessonRow(l store.Lesson, web string, visible map[string]*aiv1.AgentProject) LessonRow {
	row := LessonRow{ID: l.ID, Namespace: l.Namespace, Project: l.Project, CreatedAt: l.CreatedAt, Title: l.Title, Target: l.Target,
		Files: append([]string{}, l.Files...), Change: l.Change, Why: l.Why, Evidence: lessonEvidence(l.Evidence, web), Metric: l.Metric,
		State: l.State, DecidedBy: l.DecidedBy, DecidedAt: l.DecidedAt, Reason: l.Reason,
		Problem: l.Problem, Jobs: l.Jobs, LandedAt: l.LandedAt, LiveAt: l.LiveAt, Final: l.FinalAt != nil}
	if l.LiveAt != nil {
		row.Until = new(l.LiveAt.Add(lessons.ResultFor))
	}
	if l.State == store.LessonAccepted {
		row.Verdict = cmp.Or(l.Verdict, string(lessons.NotLive)) // "" before the first check
	}
	issue := func(iid int64, url, namespace, project string) *LessonIssue {
		if url == "" {
			return nil
		}
		is := &LessonIssue{IID: iid, WebURL: url}
		if visible[namespace+"/"+project] != nil {
			is.Namespace, is.Project = namespace, project
		}
		return is
	}
	row.Issue = issue(l.IssueIID, l.IssueURL, l.IssueNamespace, l.IssueProject)
	row.Undo = issue(l.UndoIID, l.UndoURL, l.UndoNamespace, l.UndoProject)
	return row
}

// lessonEvidence is the view of evidence from the project web in GitLab.
func lessonEvidence(evidence []store.LessonEvidence, web string) []LessonEvidence {
	links := func(kind string, iids []int64) []LessonLink {
		out := make([]LessonLink, 0, len(iids))
		for _, iid := range iids {
			out = append(out, LessonLink{IID: iid, WebURL: fmt.Sprintf("%s/-/%s/%d", web, kind, iid)})
		}
		return out
	}
	out := make([]LessonEvidence, 0, len(evidence))
	for _, e := range evidence {
		out = append(out, LessonEvidence{Ref: e.Ref, Kind: e.Kind, Text: e.Text,
			Milestones: links("milestones", e.Milestones), Issues: links("issues", e.Issues)})
	}
	return out
}

// lessonCounts are the counts the operator stored with l, nil without any.
func lessonCounts(l store.Lesson) (*LessonCounts, error) {
	if len(l.Counts) == 0 {
		return nil, nil
	}
	var c *LessonCounts
	if err := json.Unmarshal(l.Counts, &c); err != nil {
		return nil, err
	}
	return c, nil
}

// lessonBaseline is the figure the accept stored with l, nil without one.
func lessonBaseline(l store.Lesson) (*LessonFigure, error) {
	if len(l.Baseline) == 0 {
		return nil, nil
	}
	var f *store.LessonFigure
	if err := json.Unmarshal(l.Baseline, &f); err != nil || f == nil {
		return nil, err
	}
	return new(LessonFigure(*f)), nil
}

// lessonAfter is the metric of the accepted proposal l in its own project
// since its issue landed, which may be in another one.
func lessonAfter(ctx context.Context, st lessonReader, l store.Lesson, now time.Time) (*LessonAfter, error) {
	waiting := &LessonAfter{State: "waiting"}
	if l.IssueIID == 0 {
		return waiting, nil
	}
	landed, err := st.LessonLanded(ctx, store.ProjectKey{Namespace: l.IssueNamespace, Name: l.IssueProject}, l.IssueIID, now)
	if err != nil {
		return nil, err
	}
	if landed == nil {
		return waiting, nil
	}
	// Just after the landing: the lesson's own issue was still built without
	// the change. Postgres keeps microseconds.
	f, err := st.LessonFigure(ctx, store.ProjectKey{Namespace: l.Namespace, Name: l.Project}, l.Metric, landed.Add(time.Microsecond), now, now)
	if err != nil {
		return nil, err
	}
	after := &LessonAfter{LessonFigure: LessonFigure(f), State: "measured", LandedAt: landed}
	if f.Issues < lessonMinIssues {
		after.State, after.Value = "tooEarly", nil
	}
	return after, nil
}

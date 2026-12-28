package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const (
	// lessonIssueTimeout bounds the creation of the issue. With
	// lessonStoreTimeout it stays below the minute after which another accept
	// may take the claim over.
	lessonIssueTimeout = 40 * time.Second
	// lessonStoreTimeout bounds each database write after it.
	lessonStoreTimeout = 5 * time.Second
)

// SetLessonsOperatorProject sets the normalised GitLab path of the project
// that gets the issues of accepted operator proposals; empty for none.
func (s *Server) SetLessonsOperatorProject(project string) { s.lessonsOperatorProject = project }

// acceptLesson accepts an open proposal: it claims it, opens its issue with
// the user's GitLab token and stores the issue on it. The accept is the
// owner's approval of the exact text, so where the project the issue lands in
// has the loose issues queue on, it also takes the issue into the queue.
// When GitLab does not create the issue, the claim is given back.
func (s *Server) acceptLesson(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lessonDecision(w, r)
	if !ok {
		return
	}
	l, err := d.st.GetLesson(r.Context(), d.key(), d.id)
	if err == nil && l.State != store.LessonOpen && (l.State != store.LessonAccepted || l.IssueURL != "") {
		err = store.ErrLessonDecided
	}
	if err != nil {
		s.lessonError(w, err)
		return
	}
	landing, ok := s.lessonLanding(w, r, d.ap, l.Target)
	if !ok {
		return
	}
	o, ok := s.lessonOpening(w, r, landing)
	if !ok {
		return
	}
	now := time.Now()
	var baseline json.RawMessage
	if l.Metric != "" { // only a proposal from before #1248 names one
		figure, err := d.st.LessonFigure(r.Context(), d.key(), l.Metric, now.Add(-store.LessonBaselineFor), now, now)
		if err != nil {
			s.internalError(w, err)
			return
		}
		if baseline, err = json.Marshal(figure); err != nil {
			s.internalError(w, err)
			return
		}
	}
	if l, err = d.st.AcceptLesson(r.Context(), d.key(), d.id, principalOf(r).Username, baseline, now); err != nil {
		s.lessonError(w, err)
		return
	}
	title, desc := lessonIssueText(l, gitLabRef(d.ap).WebURL, s.lessonURL(l))
	s.openLessonIssue(w, r, o, lessonIssueRequest{
		action: "accept", lesson: l, title: title, description: desc,
		notStored: "the issue was opened, but not stored on the proposal; do not accept it again: ",
		store: func(ctx context.Context, is store.LessonIssue) error {
			return d.st.SetLessonIssue(ctx, d.key(), l.ID, is)
		},
		giveBack: func(ctx context.Context) error { return d.st.ReopenLesson(ctx, l) },
	})
}

// lessonURL is the lesson on the Desk.
func (s *Server) lessonURL(l store.Lesson) string {
	return fmt.Sprintf("%s/lessons?project=%s#lesson-%d", s.cfg.ExternalURL, url.QueryEscape(l.Namespace+"/"+l.Project), l.ID)
}

// lessonOpening is what opening the issue of a lesson in the project landing
// needs, checked before the lesson is claimed. queue is the Queue task that
// takes the issue, nil for notTaken's reason.
type lessonOpening struct {
	landing  *aiv1.AgentProject
	queue    *aiv1.AgentTask
	notTaken string
	gl       gitlab.API
	tok      *GitLabToken
}

// lessonOpening checks that the caller can open an issue in landing. It
// answers the request itself when not.
func (s *Server) lessonOpening(w http.ResponseWriter, r *http.Request, landing *aiv1.AgentProject) (o lessonOpening, ok bool) {
	tasks, err := s.projectTasks(r.Context(), landing.Namespace, landing.Name)
	if err != nil {
		s.internalError(w, err)
		return o, false
	}
	o.landing = landing
	o.queue, o.notTaken = s.lessonQueue(principalOf(r), landing, tasks)
	o.gl, o.tok, ok = s.writingGitLab(w, r, landing)
	return o, ok
}

// lessonIssueRequest is the issue to open for a claimed lesson. action names
// it in the audit log, notStored begins the answer when store failed.
type lessonIssueRequest struct {
	action             string
	lesson             store.Lesson
	title, description string
	notStored          string
	store              func(context.Context, store.LessonIssue) error
	giveBack           func(context.Context) error
}

// openLessonIssue opens the issue of a claimed lesson and stores it, or gives
// the claim back when GitLab did not create it. Then it hands the issue to the
// queue, and answers the request.
func (s *Server) openLessonIssue(w http.ResponseWriter, r *http.Request, o lessonOpening, q lessonIssueRequest) {
	// A closed browser must not leave a claim without its issue, or an issue
	// its lesson does not know.
	ctx := context.WithoutCancel(r.Context())
	p, l, landing := principalOf(r), q.lesson, o.landing
	wf := landing.Spec.Workflow.WithDefaults()
	labels := wf.GeneratedLabel
	if o.queue == nil {
		labels += "," + wf.ReadyLabel
	}
	is, err := createLessonIssue(ctx, o.gl, landing.Spec.GitLab.Project, gitlab.CreateIssueOptions{Title: q.title, Description: q.description, Labels: labels})
	stctx, cancel := context.WithTimeout(ctx, lessonStoreTimeout)
	defer cancel()
	if err != nil {
		if rerr := q.giveBack(stctx); rerr != nil {
			s.log.Error(rerr, "cannot give back the claim of a lesson", "id", l.ID)
		}
		s.writeCreateError(w, err, o.tok, "an issue", "GitLab refused the issue", "creating the issue of a lesson failed",
			"user", p.Username, "gitlabUser", o.tok.Username, "project", landing.Namespace+"/"+landing.Name, "lesson", l.ID)
		return
	}
	out := LessonAccepted{Issue: LessonIssue{IID: is.IID, WebURL: cmp.Or(is.WebURL, fmt.Sprintf("%sissues/%d", projectWeb(landing), is.IID))}, NotTaken: o.notTaken}
	if s.authz.CanView(p, landing.Namespace, landing.Name) {
		out.Issue.Namespace, out.Issue.Project = landing.Namespace, landing.Name
	}
	err = q.store(stctx, store.LessonIssue{URL: out.Issue.WebURL,
		Project: store.ProjectKey{Namespace: landing.Namespace, Name: landing.Name}, IID: is.IID})
	if err != nil {
		s.log.Error(err, "cannot store the issue of a lesson", "id", l.ID, "issue", out.Issue.WebURL)
		writeError(w, http.StatusInternalServerError, q.notStored+out.Issue.WebURL)
		return
	}
	if o.queue != nil {
		if err := s.takeIssue(ctx, p, landing, o.queue, is.IID); err != nil {
			s.log.Error(err, "cannot take the issue of a lesson into the queue", "id", l.ID, "issue", is.IID)
			out.NotTaken = "The loose issues queue could not be told to take the issue. Take it on the Loose issues tab."
		} else {
			out.Taken = true
		}
	}
	// Who did what, never the texts.
	s.log.Info("audit", "action", "lesson."+q.action, "user", p.Username, "gitlabUser", o.tok.Username, "namespace", l.Namespace,
		"project", l.Project, "lesson", l.ID, "target", l.Target, "landing", landing.Namespace+"/"+landing.Name, "issue", is.IID, "taken", out.Taken)
	writeJSON(w, http.StatusCreated, out)
}

func createLessonIssue(ctx context.Context, gl gitlab.API, project string, opts gitlab.CreateIssueOptions) (*gitlab.Issue, error) {
	ctx, cancel := context.WithTimeout(ctx, lessonIssueTimeout)
	defer cancel()
	return gl.CreateIssue(ctx, project, opts)
}

// lessonLanding is the project the issue of a proposal of ap with this target
// goes to: ap itself, or the AgentProject of the operator project. It answers
// 409 itself when there is none. The caller need not see the operator's
// AgentProject: their GitLab account decides whether they may open an issue.
func (s *Server) lessonLanding(w http.ResponseWriter, r *http.Request, ap *aiv1.AgentProject, target string) (*aiv1.AgentProject, bool) {
	if target != string(aiv1.LessonTargetOperator) {
		return ap, true
	}
	if s.lessonsOperatorProject == "" {
		writeError(w, http.StatusConflict, "no operator project is set: set the Helm value lessons.operatorProject")
		return nil, false
	}
	var list aiv1.AgentProjectList
	if err := s.reader.List(r.Context(), &list); err != nil {
		s.internalError(w, err)
		return nil, false
	}
	var found []*aiv1.AgentProject
	for i := range list.Items {
		if o := &list.Items[i]; o.DeletionTimestamp == nil && aiv1.NormalizeProject(o.Spec.GitLab.Project) == s.lessonsOperatorProject {
			found = append(found, o)
		}
	}
	if len(found) == 0 {
		writeError(w, http.StatusConflict, "this Desk has no AgentProject for the operator project "+s.lessonsOperatorProject)
		return nil, false
	}
	slices.SortFunc(found, func(a, b *aiv1.AgentProject) int {
		return cmp.Or(strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Name, b.Name))
	})
	// The same path on another GitLab is another project.
	if i := slices.IndexFunc(found, func(o *aiv1.AgentProject) bool { return s.gitlab != nil && s.gitlab.serves(o) }); i > 0 {
		return found[i], true
	}
	return found[0], true
}

// lessonQueue is the Queue task that takes the issue p's accept opens in ap,
// or nil and why the issue is not taken.
func (s *Server) lessonQueue(p Principal, ap *aiv1.AgentProject, tasks []aiv1.AgentTask) (*aiv1.AgentTask, string) {
	queue, why := queueTask(tasks), ""
	switch {
	case !ap.Spec.LooseIssues.Enabled:
		why = "The project's loose issues queue is off."
	case queue == nil:
		why = "The project's loose issues queue is not set up yet."
	case !slices.Contains(queue.Spec.OwnerSubjects, p.Username):
		why = "You are not an owner of the project's loose issues queue."
	case !s.projectChat(p, ap):
		why = "You cannot use the Desk chat in that project, which takes issues into its queue."
	default:
		return queue, ""
	}
	return nil, why + " The agent implements the issue, and the merge waits for a person."
}

// takeIssue posts p's Desk command that takes ap's issue iid into the queue.
func (s *Server) takeIssue(ctx context.Context, p Principal, ap *aiv1.AgentProject, queue *aiv1.AgentTask, iid int64) error {
	b, err := json.Marshal(chatcmd.Command{Cmd: "take", Issues: []int64{iid}})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, lessonStoreTimeout)
	defer cancel()
	_, _, err = s.addChat(ctx, p, store.ChatMessage{Namespace: ap.Namespace, Project: ap.Name, Task: queue.Name, Kind: "command", Body: string(b)})
	return err
}

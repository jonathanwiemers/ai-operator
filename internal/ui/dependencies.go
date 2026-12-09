package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// DependenciesView is GET /api/v1/dependencies: the Renovate merge requests
// of the enabled projects the caller may see, open or ended through a
// hand-over. Titles are data, rendered as text.
type DependenciesView struct {
	// Rows are the entries not left, and the left ones that ended merged,
	// closed or superseded (shownLeft), unsorted: the web orders them.
	Rows []DependencyRow `json:"rows"`
	// Projects are the enabled projects listed, sorted by namespace and name.
	Projects []DependencyProject `json:"projects"`
}

// DependencyRow is one Renovate merge request of a project.
type DependencyRow struct {
	aiv1.DependencyEntry `tstype:",extends"`
	Namespace            string `json:"namespace"`
	// Project is the AgentProject's name, ProjectPath its GitLab path.
	Project     string `json:"project"`
	ProjectPath string `json:"projectPath"`
}

// DependencyProject is a project with spec.dependencyUpdates.enabled.
type DependencyProject struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// LastCheck is when the operator last listed the merge requests, absent
	// before the first listing.
	LastCheck *metav1.Time `json:"lastCheck,omitempty"`
	// OwnerSubjects are the Desk logins who may check now
	// (looseIssues.ownerSubjects).
	OwnerSubjects []string `json:"ownerSubjects"`
	// CheckNow: the caller may check now (one of OwnerSubjects, with chat, and
	// the project has its Dependencies task).
	CheckNow bool `json:"checkNow"`
	// CanAct: the caller may Go ahead, Close MR and Dismiss (as CheckNow).
	CanAct bool `json:"canAct"`
	// CanPlan: the caller may start a plan from an entry, the rule of the New
	// plan picker: chat on, a writer client and planOwner.
	CanPlan bool `json:"canPlan"`
	// NeedsQueue: looseIssues.enabled is false, so nothing is handed over and
	// Go ahead is refused.
	NeedsQueue bool `json:"needsQueue"`
	// ChatOff: the caller would chat (Desk chat on, chat grant) but the
	// project has agents.chat: false, so CheckNow and CanAct are off; the page
	// says why.
	ChatOff bool `json:"chatOff"`
}

// shownLeft reports whether the left entry e is still listed: it ended merged,
// closed or superseded, which the page shows.
func shownLeft(e aiv1.DependencyEntry) bool {
	return e.Handover == aiv1.HandoverMerged || e.Handover == aiv1.HandoverClosed || e.Handover == aiv1.HandoverSuperseded
}

// dependenciesTask is the project's Dependencies task, nil without one.
func dependenciesTask(tasks []aiv1.AgentTask) *aiv1.AgentTask {
	for i := range tasks {
		if tasks[i].Spec.Type == aiv1.TaskTypeDependencies {
			return &tasks[i]
		}
	}
	return nil
}

// mayCheckDependencies reports whether p may press Check now on ap: one of
// its looseIssues.ownerSubjects (Decision 10) with the chat grant, Desk chat
// on and the project's agents.chat on.
func (s *Server) mayCheckDependencies(p Principal, ap *aiv1.AgentProject) bool {
	return slices.Contains(ap.Spec.LooseIssues.OwnerSubjects, p.Username) && s.projectChat(p, ap)
}

// dependencyProject builds the project view of ap for p: the flags the list
// and the detail share. t is its Dependencies task (nil without one), tasks
// all of its tasks.
func (s *Server) dependencyProject(p Principal, ap *aiv1.AgentProject, t *aiv1.AgentTask, tasks []aiv1.AgentTask) DependencyProject {
	dp := DependencyProject{Namespace: ap.Namespace, Name: ap.Name,
		OwnerSubjects: append([]string{}, ap.Spec.LooseIssues.OwnerSubjects...)}
	dp.CheckNow = t != nil && s.mayCheckDependencies(p, ap)
	dp.CanAct, dp.NeedsQueue = dp.CheckNow, !ap.Spec.LooseIssues.Enabled
	dp.CanPlan = s.cfg.ChatEnabled() && s.writer != nil && s.planOwner(p, ap, tasks)
	dp.ChatOff = s.chatOff(p, ap)
	if t != nil && t.Status.Dependencies != nil {
		dp.LastCheck = t.Status.Dependencies.LastCheck
	}
	return dp
}

// DependencyDetail is GET /api/v1/projects/{namespace}/{name}/dependencies/{mr}:
// one Renovate merge request and its project's flags, the same values the list
// gives the caller.
type DependencyDetail struct {
	Row     DependencyRow     `json:"row"`
	Project DependencyProject `json:"project"`
}

// dependency answers with the entry of merge request {mr}, also a left one the
// list hides. 404 for an unknown or invisible project, one not enabled or
// without its Dependencies task, an {mr} that is no positive integer, or no
// entry. It makes no GitLab call.
func (s *Server) dependency(w http.ResponseWriter, r *http.Request) {
	ap, tasks, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	task := dependenciesTask(tasks)
	mr, err := strconv.ParseInt(r.PathValue("mr"), 10, 64)
	if !ap.Spec.DependencyUpdates.Enabled || task == nil || err != nil || mr <= 0 || task.Status.Dependencies == nil {
		notFound(w)
		return
	}
	for _, e := range task.Status.Dependencies.Entries {
		if e.MR == mr {
			writeJSON(w, http.StatusOK, DependencyDetail{
				Row: DependencyRow{DependencyEntry: e, Namespace: ap.Namespace, Project: ap.Name,
					ProjectPath: ap.Spec.GitLab.Project},
				Project: s.dependencyProject(principalOf(r), ap, task, tasks),
			})
			return
		}
	}
	notFound(w)
}

// dependencies lists the open and shownLeft entries of every enabled project
// the caller may see, or of the one ?project=<namespace>/<name> names (404 when it is
// unknown, invisible or not enabled).
func (s *Server) dependencies(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r)
	only := r.URL.Query().Get("project")
	var projects aiv1.AgentProjectList
	if err := s.reader.List(r.Context(), &projects); err != nil {
		s.internalError(w, err)
		return
	}
	var tasks aiv1.AgentTaskList
	if err := s.reader.List(r.Context(), &tasks); err != nil {
		s.internalError(w, err)
		return
	}
	deps, byProject := map[string]*aiv1.AgentTask{}, map[string][]aiv1.AgentTask{}
	for i := range tasks.Items {
		t := &tasks.Items[i]
		k := t.Namespace + "/" + t.Spec.ProjectRef
		byProject[k] = append(byProject[k], *t)
		if t.Spec.Type == aiv1.TaskTypeDependencies {
			deps[k] = t
		}
	}
	out := DependenciesView{Rows: []DependencyRow{}, Projects: []DependencyProject{}}
	for i := range projects.Items {
		ap := &projects.Items[i]
		key := ap.Namespace + "/" + ap.Name
		if !ap.Spec.DependencyUpdates.Enabled || !s.authz.CanView(p, ap.Namespace, ap.Name) || (only != "" && only != key) {
			continue
		}
		t := deps[key]
		dp := s.dependencyProject(p, ap, t, byProject[key])
		if t != nil && t.Status.Dependencies != nil {
			for _, e := range t.Status.Dependencies.Entries {
				if e.State != aiv1.DependencyLeft || shownLeft(e) {
					out.Rows = append(out.Rows, DependencyRow{DependencyEntry: e, Namespace: ap.Namespace, Project: ap.Name,
						ProjectPath: ap.Spec.GitLab.Project})
				}
			}
		}
		out.Projects = append(out.Projects, dp)
	}
	if only != "" && len(out.Projects) == 0 {
		notFound(w)
		return
	}
	slices.SortFunc(out.Projects, func(a, b DependencyProject) int {
		return strings.Compare(a.Namespace+"/"+a.Name, b.Namespace+"/"+b.Name)
	})
	writeJSON(w, http.StatusOK, out)
}

// checkDependencies is Check now: a Desk command "renovate" on the project's
// Dependencies task, which the operator answers with a listing.
func (s *Server) checkDependencies(w http.ResponseWriter, r *http.Request) {
	s.renovateCommand(w, r, "")
}

// dependencyAction is Go ahead (go), Close MR (close) or Dismiss (dismiss) on
// the Renovate merge request {mr}: a Desk command "renovate" with the action
// and the MR, which the operator checks and carries out.
func (s *Server) dependencyAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.renovateCommand(w, r, action) }
}

// renovateCommand posts a Desk command "renovate" on the project's
// Dependencies task, with action on the merge request {mr} unless action is
// empty. 404 while chat is off, the project is not enabled, has no
// Dependencies task, or the merge request has no entry; 403 for anyone but its
// looseIssues.ownerSubjects or without the chat grant; 409 for go while the
// loose issues queue is off.
func (s *Server) renovateCommand(w http.ResponseWriter, r *http.Request, action string) {
	if !s.cfg.ChatEnabled() {
		notFound(w)
		return
	}
	ap, tasks, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	task := dependenciesTask(tasks)
	if !ap.Spec.DependencyUpdates.Enabled || task == nil {
		notFound(w)
		return
	}
	cmd := chatcmd.Command{Cmd: "renovate"}
	if action != "" {
		mr, err := strconv.ParseInt(r.PathValue("mr"), 10, 64)
		if err != nil || !hasDependencyEntry(task, mr) {
			notFound(w)
			return
		}
		cmd.Action, cmd.MR = action, mr
	}
	p := principalOf(r)
	if !slices.Contains(ap.Spec.LooseIssues.OwnerSubjects, p.Username) {
		writeError(w, http.StatusForbidden, ownersOnly(ap.Spec.LooseIssues.OwnerSubjects, action))
		return
	}
	if !s.authz.CanChat(p, ap.Namespace, ap.Name) {
		writeError(w, http.StatusForbidden, "no access to chat: "+actionNames[action]+" is a Desk command and needs the chat grant")
		return
	}
	if action == "go" && !ap.Spec.LooseIssues.Enabled {
		writeError(w, http.StatusConflict, "Fixing and merging needs the loose issues queue")
		return
	}
	b, err := json.Marshal(cmd)
	if err != nil {
		s.internalError(w, err)
		return
	}
	id, created, ok := s.insertChat(w, r, store.ChatMessage{Namespace: ap.Namespace, Project: ap.Name, Task: task.Name,
		Kind: "command", Body: string(b)})
	if !ok {
		return
	}
	audit := "dependencies.check"
	if action != "" {
		audit = "dependencies." + action
	}
	s.log.Info("audit", "action", audit, "user", p.Username, "namespace", ap.Namespace, "project", ap.Name,
		"task", task.Name, "mr", cmd.MR, "id", id)
	writeChatPosted(w, id, created)
}

// actionNames are the button labels of the renovate actions, "" Check now.
var actionNames = map[string]string{"": "Check now", "go": "Go ahead", "close": "Close MR", "dismiss": "Dismiss"}

// hasDependencyEntry reports whether t has an entry for the merge request mr.
func hasDependencyEntry(t *aiv1.AgentTask, mr int64) bool {
	return t.Status.Dependencies != nil && slices.ContainsFunc(t.Status.Dependencies.Entries,
		func(e aiv1.DependencyEntry) bool { return e.MR == mr })
}

// ownersOnly is the refusal of Check now or an action, naming who may act.
func ownersOnly(owners []string, action string) string {
	what := "check now"
	if action != "" {
		what = "use " + actionNames[action]
	}
	if len(owners) == 0 {
		return "only owners may " + what + ", and the project has none: set spec.looseIssues.ownerSubjects"
	}
	return "only the project's owners may " + what + ": " + strings.Join(owners, ", ")
}

// anyDependencies reports whether a project p may see has
// spec.dependencyUpdates.enabled: the dependencies feature.
func (s *Server) anyDependencies(ctx context.Context, p Principal) (bool, error) {
	var projects aiv1.AgentProjectList
	if err := s.reader.List(ctx, &projects); err != nil {
		return false, err
	}
	return slices.ContainsFunc(projects.Items, func(ap aiv1.AgentProject) bool {
		return ap.Spec.DependencyUpdates.Enabled && s.authz.CanView(p, ap.Namespace, ap.Name)
	}), nil
}

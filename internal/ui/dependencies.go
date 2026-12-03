package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// DependenciesView is GET /api/v1/dependencies: the open Renovate merge
// requests of the enabled projects the caller may see. Titles are data,
// rendered as text.
type DependenciesView struct {
	// Rows are the entries not left, unsorted: the web orders them.
	Rows []DependencyRow `json:"rows"`
	// Projects are the enabled projects listed, sorted by namespace and name.
	Projects []DependencyProject `json:"projects"`
}

// DependencyRow is one open Renovate merge request of a project.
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
// its looseIssues.ownerSubjects (Decision 10) with the chat grant and chat on.
func (s *Server) mayCheckDependencies(p Principal, ap *aiv1.AgentProject) bool {
	return slices.Contains(ap.Spec.LooseIssues.OwnerSubjects, p.Username) &&
		s.cfg.ChatEnabled() && s.authz.CanChat(p, ap.Namespace, ap.Name)
}

// dependencies lists the open entries of every enabled project the caller
// may see, or of the one ?project=<namespace>/<name> names (404 when it is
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
	deps := map[string]*aiv1.AgentTask{}
	for i := range tasks.Items {
		if t := &tasks.Items[i]; t.Spec.Type == aiv1.TaskTypeDependencies {
			deps[t.Namespace+"/"+t.Spec.ProjectRef] = t
		}
	}
	out := DependenciesView{Rows: []DependencyRow{}, Projects: []DependencyProject{}}
	for i := range projects.Items {
		ap := &projects.Items[i]
		key := ap.Namespace + "/" + ap.Name
		if !ap.Spec.DependencyUpdates.Enabled || !s.authz.CanView(p, ap.Namespace, ap.Name) || (only != "" && only != key) {
			continue
		}
		dp := DependencyProject{Namespace: ap.Namespace, Name: ap.Name,
			OwnerSubjects: append([]string{}, ap.Spec.LooseIssues.OwnerSubjects...)}
		t := deps[key]
		dp.CheckNow = t != nil && s.mayCheckDependencies(p, ap)
		if t != nil && t.Status.Dependencies != nil {
			dp.LastCheck = t.Status.Dependencies.LastCheck
			for _, e := range t.Status.Dependencies.Entries {
				if e.State != aiv1.DependencyLeft {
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
// Dependencies task, which the operator answers with a listing. 404 while
// chat is off, the project is not enabled or has no Dependencies task; 403
// for anyone but its looseIssues.ownerSubjects.
func (s *Server) checkDependencies(w http.ResponseWriter, r *http.Request) {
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
	p := principalOf(r)
	if !slices.Contains(ap.Spec.LooseIssues.OwnerSubjects, p.Username) {
		writeError(w, http.StatusForbidden, checkNowOwners(ap.Spec.LooseIssues.OwnerSubjects))
		return
	}
	if !s.authz.CanChat(p, ap.Namespace, ap.Name) {
		writeError(w, http.StatusForbidden, "no access to chat: Check now is a Desk command and needs the chat grant")
		return
	}
	b, err := json.Marshal(chatcmd.Command{Cmd: "renovate"})
	if err != nil {
		s.internalError(w, err)
		return
	}
	id, created, ok := s.insertChat(w, r, store.ChatMessage{Namespace: ap.Namespace, Project: ap.Name, Task: task.Name,
		Kind: "command", Body: string(b)})
	if !ok {
		return
	}
	s.log.Info("audit", "action", "dependencies.check", "user", p.Username, "namespace", ap.Namespace, "project", ap.Name,
		"task", task.Name, "id", id)
	writeChatPosted(w, id, created)
}

// checkNowOwners is the refusal of Check now, naming who may act.
func checkNowOwners(owners []string) string {
	if len(owners) == 0 {
		return "only owners may check now, and the project has none: set spec.looseIssues.ownerSubjects"
	}
	return "only the project's owners may check now: " + strings.Join(owners, ", ")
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

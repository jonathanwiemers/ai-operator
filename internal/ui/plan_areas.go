package ui

import (
	"errors"
	"net/http"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/planarea"
)

// PlanAreasView is what New plan offers for a project: the areas of its
// areas file on the default branch, in file order.
type PlanAreasView struct {
	// Areas is empty when the file is missing or broken; never null.
	Areas []aiv1.PlanArea `json:"areas"`
	// File is the areas file's path in the repo.
	File string `json:"file"`
	// Found is whether the file exists.
	Found bool `json:"found"`
	// Warning is why a file that exists offers no areas: the first error.
	Warning string `json:"warning,omitempty"`
}

// planAreas reads the project's areas file with the user's own GitLab
// token, once per request. A missing file offers no areas; a file too large
// or broken offers none with a warning, so it never blocks a plan.
func (s *Server) planAreas(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.ownPlans(w, r)
	if !ok {
		return
	}
	gl, tok, ok := s.userGitLab(w, r, sc.Project)
	if !ok {
		return
	}
	view := PlanAreasView{Areas: []aiv1.PlanArea{}, File: planarea.File, Found: true}
	b, err := gl.GetRawFile(r.Context(), sc.Project.Spec.GitLab.Project, planarea.File, "", planarea.MaxBytes)
	if errors.Is(err, gitlab.ErrFileTooLarge) {
		err, b = nil, nil
		view.Warning = planarea.ErrTooLarge.Error()
	}
	switch code := gitlab.StatusCode(err); {
	case err == nil:
	case code == http.StatusNotFound:
		view.Found = false
	case code == http.StatusUnauthorized:
		s.gitlabRejected(w, tok)
		return
	case code == http.StatusForbidden:
		writeError(w, http.StatusForbidden, "GitLab did not let you read the areas file")
		return
	default:
		s.log.Info("reading the areas file failed", "user", principalOf(r).Username, "gitlabUser", tok.Username,
			"project", sc.Project.Namespace+"/"+sc.Project.Name, "status", code)
		writeError(w, http.StatusBadGateway, "GitLab did not return the areas file")
		return
	}
	if view.Found && view.Warning == "" {
		if areas, err := planarea.Parse(b); err != nil {
			view.Warning = err.Error()
		} else {
			view.Areas = areas
		}
	}
	writeJSON(w, http.StatusOK, view)
}

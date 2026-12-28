package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// maxLessonReason bounds the reason of a dismissed proposal, in characters.
const maxLessonReason = 500

// lessonDecision is what a decision on a proposal needs.
type lessonDecision struct {
	ap *aiv1.AgentProject
	st *store.Store
	id int64
}

func (d lessonDecision) key() store.ProjectKey {
	return store.ProjectKey{Namespace: d.ap.Namespace, Name: d.ap.Name}
}

// lessonDecision checks a decision on the proposal {id}: the steer grant and
// one of the project's lessons owners. It answers the request itself when the
// caller may not decide, or the database is not connected.
func (s *Server) lessonDecision(w http.ResponseWriter, r *http.Request) (lessonDecision, bool) {
	var d lessonDecision
	if !s.granted(w, r, s.authz.CanSteer, "steering") {
		return d, false
	}
	ap, tasks, ok := s.loadProject(w, r)
	if !ok || !lessonsOwner(w, r, ap, tasks) {
		return d, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		notFound(w)
		return d, false
	}
	st := s.research.Load()
	if st == nil {
		writeError(w, http.StatusServiceUnavailable, "the history database is not connected yet")
		return d, false
	}
	return lessonDecision{ap: ap, st: st, id: id}, true
}

// lessonsOwner reports whether the caller is one of the project's lessons
// owners, and answers 403 when not.
func lessonsOwner(w http.ResponseWriter, r *http.Request, ap *aiv1.AgentProject, tasks []aiv1.AgentTask) bool {
	owners := aiv1.LessonsOwners(ap, tasks)
	switch {
	case slices.Contains(owners, principalOf(r).Username):
		return true
	case len(owners) == 0:
		writeError(w, http.StatusForbidden, "only owners may act on lessons, and the project has none: set spec.looseIssues.ownerSubjects")
	default:
		writeError(w, http.StatusForbidden, "only the project's owners may act on its lessons: "+strings.Join(owners, ", "))
	}
	return false
}

// lessonError answers a failed read, decision or undo of a proposal.
func (s *Server) lessonError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		notFound(w)
	case errors.Is(err, store.ErrLessonDecided):
		writeError(w, http.StatusConflict, "the proposal is already decided")
	case errors.Is(err, store.ErrLessonNotWorse):
		writeError(w, http.StatusConflict, "only a lesson that got worse can be undone")
	case errors.Is(err, store.ErrLessonUndone):
		writeError(w, http.StatusConflict, "the lesson already has an undo issue, or one is being opened")
	default:
		s.internalError(w, err)
	}
}

// dismissLesson dismisses an open proposal, with an optional reason.
func (s *Server) dismissLesson(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lessonDecision(w, r)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*maxLessonReason))
	dec.DisallowUnknownFields()
	// No body is no reason.
	if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		badRequest(w, "invalid request")
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	// PostgreSQL stores no NUL.
	if utf8.RuneCountInString(req.Reason) > maxLessonReason || strings.ContainsRune(req.Reason, 0) {
		fieldError(w, "reason", fmt.Sprintf("the reason must have at most %d characters", maxLessonReason))
		return
	}
	p := principalOf(r)
	if err := d.st.DismissLesson(r.Context(), d.key(), d.id, p.Username, req.Reason, time.Now()); err != nil {
		s.lessonError(w, err)
		return
	}
	s.log.Info("audit", "action", "lesson.dismiss", "user", p.Username, "namespace", d.ap.Namespace, "project", d.ap.Name, "lesson", d.id)
	w.WriteHeader(http.StatusNoContent)
}

// runLessons is Run now: a Desk command "lessons" on the project's Lessons
// task, which the operator answers. 404 while the Desk chat is off, 403 for
// anyone but a lessons owner with the chat grant, 409 while lessons or the
// project's chat are off or it has no Lessons task yet.
func (s *Server) runLessons(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.ChatEnabled() {
		notFound(w)
		return
	}
	ap, tasks, ok := s.loadProject(w, r)
	if !ok || !lessonsOwner(w, r, ap, tasks) {
		return
	}
	p := principalOf(r)
	i := slices.IndexFunc(tasks, func(t aiv1.AgentTask) bool { return t.Spec.Type == aiv1.TaskTypeLessons })
	switch {
	case !s.authz.CanChat(p, ap.Namespace, ap.Name):
		writeError(w, http.StatusForbidden, "no access to chat: Run now is a Desk command and needs the chat grant")
		return
	case !ap.Spec.Lessons.On():
		writeError(w, http.StatusConflict, "lessons are off for this project (spec.lessons.enabled: false)")
		return
	case !ap.Spec.Agents.ChatOn():
		writeError(w, http.StatusConflict, chatOffError)
		return
	case i < 0:
		writeError(w, http.StatusConflict, "the operator has not set up this project's lessons yet, try again in a few minutes")
		return
	}
	b, err := json.Marshal(chatcmd.Command{Cmd: "lessons"})
	if err != nil {
		s.internalError(w, err)
		return
	}
	id, created, ok := s.insertChat(w, r, store.ChatMessage{Namespace: ap.Namespace, Project: ap.Name, Task: tasks[i].Name,
		Kind: "command", Body: string(b)})
	if !ok {
		return
	}
	s.log.Info("audit", "action", "lessons.run", "user", p.Username, "namespace", ap.Namespace, "project", ap.Name,
		"task", tasks[i].Name, "id", id)
	writeChatPosted(w, id, created)
}

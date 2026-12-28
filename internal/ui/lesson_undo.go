package ui

import (
	"context"
	"net/http"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// undoLesson opens an issue that takes back a lesson that got worse, in the
// project the lesson landed in. It goes the way of an accept: the same owners,
// a claim, the user's GitLab token and the loose issues queue.
func (s *Server) undoLesson(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lessonDecision(w, r)
	if !ok {
		return
	}
	l, err := d.st.GetLesson(r.Context(), d.key(), d.id)
	if err == nil {
		err = l.CanUndo()
	}
	if err != nil {
		s.lessonError(w, err)
		return
	}
	landing, ok := s.lessonLandedIn(w, r, l)
	if !ok {
		return
	}
	o, ok := s.lessonOpening(w, r, landing)
	if !ok {
		return
	}
	if l, err = d.st.ClaimLessonUndo(r.Context(), d.key(), d.id, principalOf(r).Username, time.Now()); err != nil {
		s.lessonError(w, err)
		return
	}
	counts, err := lessonCounts(l)
	if err != nil {
		s.log.Error(err, "cannot read the counts of a lesson", "id", l.ID) // the issue goes without them
	}
	title, desc := lessonUndoText(l, counts, s.lessonURL(l))
	s.openLessonIssue(w, r, o, lessonIssueRequest{
		action: "undo", lesson: l, title: title, description: desc,
		notStored: "the issue was opened, but not stored on the lesson; do not undo it again: ",
		store: func(ctx context.Context, is store.LessonIssue) error {
			return d.st.SetLessonUndo(ctx, d.key(), l.ID, is)
		},
		giveBack: func(ctx context.Context) error { return d.st.ReleaseLessonUndo(ctx, l) },
	})
}

// lessonLandedIn is the AgentProject the issue of the accepted lesson l is in.
// It answers 409 itself when there is none any more, without its name: the
// caller need not see it.
func (s *Server) lessonLandedIn(w http.ResponseWriter, r *http.Request, l store.Lesson) (*aiv1.AgentProject, bool) {
	var ap aiv1.AgentProject
	err := s.reader.Get(r.Context(), client.ObjectKey{Namespace: l.IssueNamespace, Name: l.IssueProject}, &ap)
	switch {
	case apierrors.IsNotFound(err) || err == nil && ap.DeletionTimestamp != nil:
		writeError(w, http.StatusConflict, "this Desk no longer has the AgentProject the lesson landed in")
		return nil, false
	case err != nil:
		s.internalError(w, err)
		return nil, false
	}
	return &ap, true
}

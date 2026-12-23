package ui

import (
	"errors"
	"net/http"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// TestInboxLesson: an open proposal of a visible project is one item without
// a notification category, gone once decided or expired. A failing database
// leaves the other items.
func TestInboxLesson(t *testing.T) {
	hidden := shopLesson(8, store.LessonOpen)
	hidden.Namespace, hidden.Project = "team-b", "billing"
	fake := &fakeLessons{rows: []store.Lesson{hidden, shopLesson(7, store.LessonOpen)}}
	env := lessonsEnv(t, fake)
	paused := specTask("team-a", "shop", 4, 0, &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PausedReason: "CI red"})
	if err := env.reader.Create(t.Context(), paused); err != nil {
		t.Fatal(err)
	}
	inbox := func() (lessons []InboxItem, others int) {
		t.Helper()
		var v InboxResponse
		if code := env.get(t, "/api/v1/inbox", &v); code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		for _, it := range v.Items {
			if it.Kind == "lesson" {
				lessons = append(lessons, it)
			} else {
				others++
			}
		}
		return lessons, others
	}

	lessons, others := inbox()
	if len(lessons) != 1 || others == 0 {
		t.Fatalf("lessons %+v, %d other items", lessons, others)
	}
	sameJSON(t, lessons[0], `{"namespace": "team-a", "project": "shop", "kind": "lesson", "lessonID": 7, "title": "Lesson 7",
		"reason": "", "at": "2026-12-01T00:00:07Z", "key": "team-a/shop/lesson/7"}`)

	for _, state := range []string{store.LessonAccepted, store.LessonDismissed, store.LessonExpired} {
		fake.rows[1].State = state
		if got, _ := inbox(); len(got) != 0 {
			t.Errorf("%s: %+v", state, got)
		}
	}
	fake.rows[1].State, fake.err = store.LessonOpen, errors.New("down")
	if got, n := inbox(); len(got) != 0 || n != others {
		t.Errorf("failing database: lessons %+v, %d other items, want %d", got, n, others)
	}
	// Not connected yet.
	env.server.lessonReads = nil
	if got, n := inbox(); len(got) != 0 || n != others {
		t.Errorf("no database: lessons %+v, %d other items, want %d", got, n, others)
	}
}

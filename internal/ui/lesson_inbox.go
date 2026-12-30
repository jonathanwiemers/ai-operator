package ui

import (
	"context"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// lessonInboxTimeout is how long the Inbox waits for the database.
const lessonInboxTimeout = 3 * time.Second

// lessonItems are the Inbox items of the open lessons proposals of the
// projects (by namespace/name), newest first. They come from the database:
// nil without one, and when it does not answer in time the error is logged,
// so the Inbox still has its other items.
func (s *Server) lessonItems(ctx context.Context, projects map[string]*aiv1.AgentProject) []InboxItem {
	items, err := s.readLessonItems(ctx, projects)
	if err != nil {
		s.log.Error(err, "cannot read the open lessons for the Inbox")
	}
	return items
}

// readLessonItems is lessonItems for a caller that keeps what it had when the
// database fails.
func (s *Server) readLessonItems(ctx context.Context, projects map[string]*aiv1.AgentProject) ([]InboxItem, error) {
	st := s.lessonStore()
	if st == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, lessonInboxTimeout)
	defer cancel()
	lessons, err := st.OpenLessons(ctx, projectKeys(projects))
	if err != nil {
		return nil, err
	}
	var items []InboxItem
	for _, l := range lessons {
		at := l.CreatedAt
		it := InboxItem{Namespace: l.Namespace, Project: l.Project, Kind: "lesson", LessonID: l.ID, Title: l.Title, At: &at}
		it.Key, it.Notify = inboxKey(it), notifyCategory(it)
		items = append(items, it)
	}
	return items, nil
}

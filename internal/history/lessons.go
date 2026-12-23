package history

import "github.com/jonathanwiemers/ai-operator/internal/research/store"

// The kinds of a lesson proposal: made by a run, then accepted or dismissed
// by an owner, or expired. The store writes them with the proposals
// (store.InsertLessons, store.SettleLessons), not the recorder.
const (
	KindLessonProposed  = store.KindLessonProposed
	KindLessonAccepted  = store.KindLessonAccepted
	KindLessonDismissed = store.KindLessonDismissed
	KindLessonExpired   = store.KindLessonExpired
)

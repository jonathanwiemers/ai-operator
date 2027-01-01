package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// mapSettle joins the events of one burst; mapEvery is the least time between
// two builds of one stream.
const (
	mapSettle = 300 * time.Millisecond
	mapEvery  = time.Second
)

// mapEvents streams the live map of the projects the user may see: first the
// whole map (event map, MapSnapshot), then what changed (event change,
// MapChange), until the session expires. Nothing is replayed: a new
// connection starts with the whole map again.
func (s *Server) mapEvents(w http.ResponseWriter, r *http.Request) {
	st, ok := s.openStream(w, r)
	if !ok {
		return
	}
	defer st.close()
	p := principalOf(r)
	// Subscribed before the first build, so no change falls between them.
	events, cancel := s.hub.Subscribe(func(e Event) bool {
		return e.Kind != EventResearch && e.Kind != EventJob && s.authz.CanView(p, e.Namespace, e.Project)
	})
	defer cancel()

	stored := mapStored{done: doneMilestones{}}
	if err := s.readStored(r.Context(), p, &stored); err != nil {
		// The map is worth showing without it; the next tick tries again.
		s.log.Error(err, "cannot read the open lessons and done milestones for the live map")
	}
	first, err := s.mapOf(r.Context(), p, stored)
	if err != nil {
		s.internalError(w, err)
		return
	}
	st.start()
	st.send("map", first)
	sent, last := first, time.Now()

	update := func() {
		m, err := s.mapOf(r.Context(), p, stored)
		last = time.Now()
		if err != nil {
			if r.Context().Err() == nil {
				s.log.Error(err, "cannot build the live map")
			}
			return
		}
		if c, ok := mapDiff(sent, m); ok {
			st.send("change", c)
		}
		sent = m
	}
	var due <-chan time.Time
	for {
		select {
		case <-r.Context().Done():
			return
		case <-st.expired:
			return
		case <-events:
			if due == nil {
				due = time.After(max(mapSettle, mapEvery-time.Since(last)))
			}
		case <-due:
			due = nil
			update()
		case <-st.tick.C:
			// What only time changes, what the hub dropped, and what is only in the
			// database.
			st.ping()
			_ = s.readStored(r.Context(), p, &stored)
			update()
		}
	}
}

// mapStored is what the map takes from the history database: the Inbox items of
// the open lessons proposals and the done milestones.
type mapStored struct {
	lessons []InboxItem
	done    doneMilestones
}

// readStored reads what p may see of it into m. What cannot be read stays as it
// was.
func (s *Server) readStored(ctx context.Context, p Principal, m *mapStored) error {
	lessons, lessonsErr := s.mapLessons(ctx, p)
	if lessonsErr == nil {
		m.lessons = lessons
	}
	done, doneErr := s.storedDone(ctx, p)
	if doneErr == nil {
		m.done = done
	}
	return errors.Join(lessonsErr, doneErr)
}

// mapLessons are the Inbox items of the open lessons proposals p may see.
func (s *Server) mapLessons(ctx context.Context, p Principal) ([]InboxItem, error) {
	if s.lessonStore() == nil {
		return nil, nil
	}
	visible, _, err := s.viewableInbox(ctx, p)
	if err != nil {
		return nil, err
	}
	return s.readLessonItems(ctx, visible)
}

// mapOf is the map of what p may see, now. stored is that of
// readStored: the milestones that are done now are added to it.
func (s *Server) mapOf(ctx context.Context, p Principal, stored mapStored) (MapSnapshot, error) {
	visible, tasks, err := s.viewableInbox(ctx, p)
	if err != nil {
		return MapSnapshot{}, err
	}
	plans, err := s.viewablePlans(ctx)
	if err != nil {
		return MapSnapshot{}, err
	}
	stored.done.seeLive(visible, tasks)
	return buildMap(mapInput{projects: visible, tasks: tasks, plans: plans, done: stored.done, noLogs: s.logs == nil,
		inbox:      append(planInboxOf(visible, plans, p.Username), stored.lessons...),
		transcript: func(namespace, name string) bool { return s.authz.CanSeeTranscript(p, namespace, name) }}, time.Now()), nil
}

// mapDiff is what changed from a to b; false when nothing did.
func mapDiff(a, b MapSnapshot) (MapChange, bool) {
	c := MapChange{}
	was := map[string][]byte{}
	for i := range a.Cards {
		was[a.Cards[i].ID] = mapJSON(a.Cards[i])
	}
	for i := range b.Cards {
		id := b.Cards[i].ID
		if old, ok := was[id]; !ok || !bytes.Equal(old, mapJSON(b.Cards[i])) {
			c.Cards = append(c.Cards, b.Cards[i])
		}
		delete(was, id)
	}
	for id := range was {
		c.Gone = append(c.Gone, id)
	}
	slices.SortFunc(c.Gone, strings.Compare)
	c.Links, c.GoneLinks = without(b.Links, a.Links), without(a.Links, b.Links)
	if !bytes.Equal(mapJSON(a.Problems), mapJSON(b.Problems)) {
		c.Problems = b.Problems
	}
	return c, len(c.Cards)+len(c.Gone)+len(c.Links)+len(c.GoneLinks) > 0 || c.Problems != nil
}

// without are the links of a that b lacks.
func without(a, b []MapLink) []MapLink {
	in := make(map[MapLink]bool, len(b))
	for _, l := range b {
		in[l] = true
	}
	var out []MapLink
	for _, l := range a {
		if !in[l] {
			out = append(out, l)
		}
	}
	return out
}

func mapJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// eventStream is an open stream of server-sent events of one user. It ends at
// the session's expiry: the browser reconnects, and the reconnect renews the
// session or gets a 401 and asks for a login.
type eventStream struct {
	w       http.ResponseWriter
	flusher http.Flusher
	tick    *time.Ticker
	expired <-chan time.Time
	close   func()
}

// openStream takes one of the user's streams (maxStreamsPerUser), or answers
// the error. The caller closes it, and starts it before the first event.
func (s *Server) openStream(w http.ResponseWriter, r *http.Request) (*eventStream, bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		s.internalError(w, fmt.Errorf("streaming not supported"))
		return nil, false
	}
	release := func() {}
	if s.sessions != nil {
		if release, ok = s.acquireStream(principalOf(r).Username); !ok {
			writeError(w, http.StatusTooManyRequests, "too many open event streams")
			return nil, false
		}
	}
	st := &eventStream{w: w, flusher: flusher, tick: time.NewTicker(heartbeat)}
	var expiry *time.Timer
	if exp := sessionExpiry(r); !exp.IsZero() {
		expiry = time.NewTimer(time.Until(exp))
		st.expired = expiry.C
	}
	st.close = func() {
		st.tick.Stop()
		if expiry != nil {
			expiry.Stop()
		}
		release()
	}
	return st, true
}

// start sends the headers.
func (st *eventStream) start() {
	h := st.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	// Ask buffering proxies (nginx) to pass events on at once.
	h.Set("X-Accel-Buffering", "no")
	st.w.WriteHeader(http.StatusOK)
	fmt.Fprint(st.w, "retry: 5000\n: connected\n\n")
	st.flusher.Flush()
}

func (st *eventStream) send(event string, v any) {
	fmt.Fprintf(st.w, "event: %s\ndata: %s\n\n", event, mapJSON(v))
	st.flusher.Flush()
}

func (st *eventStream) ping() {
	fmt.Fprint(st.w, ": ping\n\n")
	st.flusher.Flush()
}

package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// maxChatBody bounds a Desk chat message posted from the UI (16 KiB).
const maxChatBody = 16 << 10

var chatKinds = map[string]bool{"message": true, "interrupt": true, "command": true}

// notPilotChat answers a message or interrupt posted to a task other than a
// pilot: the pilots are the only chat on milestones and the loose issues
// queue.
const notPilotChat = "talk to the pilot in the milestone's Cockpit or on the Loose issues tab"

// takesChat reports whether task takes chat messages and interrupts: only a
// pilot task does, a milestone's or the loose issues queue's. Every task
// takes commands (the restart button, the pause and problem cards).
func takesChat(task *aiv1.AgentTask) bool {
	return task.Spec.Type == aiv1.TaskTypeCoordinate && (task.Spec.Milestone != nil || task.Spec.QueueTask != "")
}

// chatRequest is a message posted from the Desk composer.
type chatRequest struct {
	Body      string `json:"body"`
	Kind      string `json:"kind"`
	ClientKey string `json:"clientKey"`
	// Decisions are answers to a plan's decisions (plan messages only).
	Decisions []store.DecisionAnswer `json:"decisions"`
}

// ChatMessageView is one chat row as the API returns it: the store's
// message, its body left out and Redacted set without the conversation
// grant.
type ChatMessageView struct {
	store.ChatMessage `tstype:",extends"`
	Redacted          bool `json:"redacted,omitempty"`
}

// chatOffError is the 409 of a task message on a project with agents.chat: false.
const chatOffError = "live chat is off for this project (agents.chat: false)"

// projectChat reports whether p may chat with ap's tasks: Desk chat on, the
// chat grant, and the project's agents.chat on.
func (s *Server) projectChat(p Principal, ap *aiv1.AgentProject) bool {
	return s.mayChat(p, ap) && ap.Spec.Agents.ChatOn()
}

// mayChat reports whether p could chat with ap's tasks if its agents.chat
// were on: Desk chat on and the chat grant.
func (s *Server) mayChat(p Principal, ap *aiv1.AgentProject) bool {
	return s.cfg.ChatEnabled() && s.authz.CanChat(p, ap.Namespace, ap.Name)
}

// chatOff reports whether p would chat with ap's tasks but the project has
// agents.chat: false, the views' chatOff flag.
func (s *Server) chatOff(p Principal, ap *aiv1.AgentProject) bool {
	return s.mayChat(p, ap) && !ap.Spec.Agents.ChatOn()
}

// postChat inserts a user chat message for the task. Needs the chat grant
// and the chat writer login. 409 when the project has agents.chat: false.
// Messages and interrupts go to a milestone's
// pilot task only (403 elsewhere), commands to every task; 201 on create, 200 when the client key already
// existed (retry-safe). The audit line never includes the text.
func (s *Server) postChat(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.ChatEnabled() {
		notFound(w)
		return
	}
	if !s.granted(w, r, s.authz.CanChat, "chat") {
		return
	}
	p := principalOf(r)
	ns, name, taskName := r.PathValue("namespace"), r.PathValue("name"), r.PathValue("task")
	ap, task, ok := s.loadTask(w, r)
	if !ok {
		return
	}
	if !ap.Spec.Agents.ChatOn() {
		// The operator fails every task message on such a project; refuse it
		// up front instead of storing one that never runs.
		writeError(w, http.StatusConflict, chatOffError)
		return
	}
	req, ok := readChat(w, r)
	if !ok {
		return
	}
	if len(req.Decisions) > 0 {
		badRequest(w, "decisions are answered on a plan only")
		return
	}
	if req.Kind != "command" && !takesChat(task) {
		writeError(w, http.StatusForbidden, notPilotChat)
		return
	}
	id, created, ok := s.insertChat(w, r, store.ChatMessage{
		Namespace: ns, Project: name, Task: task.Name, Kind: req.Kind, Body: req.Body, ClientKey: req.ClientKey,
	})
	if !ok {
		return
	}
	s.log.Info("audit", "action", "chat.post", "user", p.Username, "namespace", ns, "project", name,
		"task", taskName, "kind", req.Kind, "id", id, "created", created)
	writeChatPosted(w, id, created)
}

// insertChat rate-limits and inserts the caller's message m; false after an error response.
func (s *Server) insertChat(w http.ResponseWriter, r *http.Request, m store.ChatMessage) (int64, bool, bool) {
	p := principalOf(r)
	if ok, _ := s.chats.Allow(p.Username, time.Now()); !ok {
		writeError(w, http.StatusTooManyRequests, "too many chat messages, try again in a minute")
		return 0, false, false
	}
	id, created, err := s.addChat(r.Context(), p, m)
	if errors.Is(err, errChatDown) {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return 0, false, false
	}
	if err != nil {
		s.internalError(w, err)
		return 0, false, false
	}
	return id, created, true
}

// messageInserter stores a user's chat message once per author and client key.
type messageInserter interface {
	InsertUserMessage(ctx context.Context, m store.ChatMessage) (id int64, created bool, err error)
}

var errChatDown = errors.New("the chat database is not connected yet")

// addChat inserts p's message m, stamped with author and expiry.
func (s *Server) addChat(ctx context.Context, p Principal, m store.ChatMessage) (int64, bool, error) {
	var st messageInserter = s.messages
	if db := s.chat.Load(); st == nil && db != nil {
		st = db
	}
	if st == nil {
		return 0, false, errChatDown
	}
	// The display name is not stored in the session.
	m.Author, m.AuthorName, m.ExpiresAt = p.Username, p.Username, time.Now().Add(s.historyRetention)
	return st.InsertUserMessage(ctx, m)
}

// writeChatPosted answers a chat post: 201 on create, 200 on a retry.
func writeChatPosted(w http.ResponseWriter, id int64, created bool) {
	code := http.StatusOK
	if created {
		code = http.StatusCreated
	}
	writeJSON(w, code, ChatPostResponse{ID: id})
}

// ChatPostResponse is POST .../tasks/{task}/chat: the message's id, also
// when its client key matched an earlier message.
type ChatPostResponse struct {
	ID int64 `json:"id"`
}

// ChatPage is GET .../tasks/{task}/chat (newest first).
type ChatPage struct {
	Messages []ChatMessageView `json:"messages"`
}

// getChat returns the task's chat messages, newest first. Bodies only with
// the conversation grant.
func (s *Server) getChat(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Research.Enabled() {
		notFound(w)
		return
	}
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	if !s.authz.CanView(principalOf(r), ns, name) {
		notFound(w)
		return
	}
	_, task, ok := s.loadTask(w, r)
	if !ok {
		return
	}
	s.writeChatPage(w, r, func(st *store.Store, before, after int64, limit int) ([]store.ChatMessage, error) {
		return st.ChatMessages(r.Context(), ns, name, task.Name, before, after, limit)
	})
}

// writeChatPage answers a chat read with what list returns for the request's
// before, after and limit, bodies only with the conversation grant.
func (s *Server) writeChatPage(w http.ResponseWriter, r *http.Request, list func(st *store.Store, before, after int64, limit int) ([]store.ChatMessage, error)) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	st := s.research.Load()
	if st == nil {
		writeError(w, http.StatusServiceUnavailable, "the history database is not connected yet")
		return
	}
	q := r.URL.Query()
	var before, after int64
	var err error
	if b := q.Get("before"); b != "" {
		if before, err = strconv.ParseInt(b, 10, 64); err != nil || before <= 0 {
			badRequest(w, "before must be a positive id")
			return
		}
	}
	if a := q.Get("after"); a != "" {
		if after, err = strconv.ParseInt(a, 10, 64); err != nil || after <= 0 {
			badRequest(w, "after must be a positive id")
			return
		}
	}
	limit := 50
	if l := q.Get("limit"); l != "" {
		if limit, err = strconv.Atoi(l); err != nil || limit < 1 || limit > maxStreamLimit {
			badRequest(w, fmt.Sprintf("limit must be 1 to %d", maxStreamLimit))
			return
		}
	}
	msgs, err := list(st, before, after, limit)
	if err != nil {
		s.internalError(w, err)
		return
	}
	conversation := s.authz.CanReadConversation(principalOf(r), ns, name)
	out := make([]ChatMessageView, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, chatView(m, conversation))
	}
	writeJSON(w, http.StatusOK, ChatPage{Messages: out})
}

func chatView(m store.ChatMessage, conversation bool) ChatMessageView {
	v := ChatMessageView{ChatMessage: m}
	if !conversation {
		v.Body, v.Decisions, v.Web, v.Redacted = "", nil, nil, true
	}
	return v
}

// A clientKey is the composer's retry key.
const (
	maxClientKey     = 128
	clientKeyInvalid = "clientKey must be 1 to 128 characters"
)

// readChat reads a posted chat message within the size limit. The body may
// be empty only when decisions are answered.
func readChat(w http.ResponseWriter, r *http.Request) (chatRequest, bool) {
	var req chatRequest
	// Room for the JSON envelope around a 16 KiB body and the answers.
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxChatBody+1024+maxPlanAnswers*maxAnswerBytes))
	if err := dec.Decode(&req); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeError(w, http.StatusRequestEntityTooLarge, "the message is larger than 16 KiB")
			return req, false
		}
		writeError(w, http.StatusBadRequest, "invalid request")
		return req, false
	}
	req.Body = strings.TrimSpace(req.Body)
	req.ClientKey = strings.TrimSpace(req.ClientKey)
	if req.Kind == "" {
		req.Kind = "message"
	}
	if !chatKinds[req.Kind] {
		writeError(w, http.StatusBadRequest, "kind must be message, interrupt or command")
		return req, false
	}
	// The composer's retry key: without it a retry would double the message.
	if req.ClientKey == "" || len(req.ClientKey) > maxClientKey {
		writeError(w, http.StatusBadRequest, clientKeyInvalid)
		return req, false
	}
	if len(req.Decisions) > maxPlanAnswers {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at most %d decisions are answered at once", maxPlanAnswers))
		return req, false
	}
	for i := range req.Decisions {
		req.Decisions[i].Other = strings.TrimSpace(req.Decisions[i].Other)
	}
	if req.Body == "" && len(req.Decisions) == 0 {
		writeError(w, http.StatusBadRequest, "the message must not be empty")
		return req, false
	}
	if utf8.RuneCountInString(req.Body) > maxChatBody {
		writeError(w, http.StatusRequestEntityTooLarge, "the message is larger than 16 KiB")
		return req, false
	}
	if req.Kind == "command" {
		if _, err := chatcmd.Parse(req.Body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return req, false
		}
	}
	return req, true
}

// loadTask loads the project and the named task of the request path. A
// missing task or project the user may not see is 404.
func (s *Server) loadTask(w http.ResponseWriter, r *http.Request) (*aiv1.AgentProject, *aiv1.AgentTask, bool) {
	ap, tasks, ok := s.loadProject(w, r)
	if !ok {
		return nil, nil, false
	}
	name := r.PathValue("task")
	for i := range tasks {
		if tasks[i].Name == name {
			return ap, &tasks[i], true
		}
	}
	notFound(w)
	return nil, nil, false
}

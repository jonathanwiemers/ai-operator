package controller

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const (
	maxChatQueued     = 20
	chatPollInterval  = 30 * time.Second
	chatListenMinWait = 5 * time.Second
	chatListenMaxWait = 5 * time.Minute
	chatDBRetry       = 5 * time.Second
	// chatSweepAge is how old a delivered message must be before sweep
	// checks that it is still on its task.
	chatSweepAge = time.Minute
	// chatQueuedLimit is generous so rows waiting behind a full task (20
	// in its spec) do not starve other tasks' rows.
	chatQueuedLimit = 500
)

// ChatDB is the research database as the chat dispatcher uses it.
type ChatDB interface {
	Ready() <-chan struct{}
	Store() *store.Store
}

// Chat hands Desk chat_messages to AgentTasks and copies replies back.
// As a leader-elected runnable it listens (and polls) for queued rows; as a
// reconciler it inserts status.chat.replies into the table and drops the
// answered messages from the spec.
type Chat struct {
	client.Client
	// APIReader reads tasks without the cache for dispatch, so a message
	// is appended to the current list; optional (falls back to Client).
	APIReader client.Reader
	DB        ChatDB
	Retention time.Duration
	Log       logr.Logger
	Now       func() time.Time
	// Wake asks the project reconciler to sync after a chat command was
	// delivered onto a task (optional).
	Wake func(types.NamespacedName)
	// Plan is the plan.* config; its MaxBudgetUSD caps plans that were not
	// raised.
	Plan PlanConfig
	// WakePlan asks the plan reconciler to start a plan's pod after a
	// message was delivered onto it (optional).
	WakePlan func(types.NamespacedName)
}

// +kubebuilder:rbac:groups=ai.wiemers.me,resources=agenttasks,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=ai.wiemers.me,resources=agentprojects,verbs=get;list;watch

// NeedLeaderElection makes the dispatch loop leader-only.
func (c *Chat) NeedLeaderElection() bool { return true }

func (c *Chat) now() time.Time { return nowOr(c.Now) }

// Start waits for the database, then dispatches queued messages until ctx
// ends: once immediately, on each LISTEN notification, and every poll.
func (c *Chat) Start(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return nil
	case <-c.DB.Ready():
	}
	wake := make(chan struct{}, 1)
	go c.listenLoop(ctx, wake)
	c.dispatch(ctx)
	tick := time.NewTicker(chatPollInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			c.dispatch(ctx)
			c.sweep(ctx)
		case <-wake:
			c.dispatch(ctx)
		}
	}
}

func (c *Chat) listenLoop(ctx context.Context, wake chan<- struct{}) {
	for delay := chatListenMinWait; ; delay = min(2*delay, chatListenMaxWait) {
		s := c.DB.Store()
		if s == nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			continue
		}
		err := s.ListenChat(ctx, func(int64) {
			select {
			case wake <- struct{}{}:
			default:
			}
		})
		if ctx.Err() != nil {
			return
		}
		c.Log.Error(err, "chat listen failed, retrying", "in", delay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

// dispatchQueued is the unit-test entry for one poll of queued rows.
func (c *Chat) dispatchQueued(ctx context.Context) {
	c.dispatch(ctx)
}

func (c *Chat) dispatch(ctx context.Context) {
	s := c.DB.Store()
	if s == nil {
		return
	}
	msgs, err := s.QueuedMessages(ctx, chatQueuedLimit)
	if err != nil {
		c.Log.Error(err, "listing queued chat messages")
		return
	}
	for _, m := range msgs {
		c.dispatchOne(ctx, s, m)
	}
}

// sweep fails delivered messages that are no longer on their task: the
// task was deleted (issue closed, task recreated) before the message was
// answered. A delivered message is on the task's spec until its reply is
// stored, which marks it answered first, so this finds only lost ones.
func (c *Chat) sweep(ctx context.Context) {
	s := c.DB.Store()
	if s == nil {
		return
	}
	msgs, err := s.DeliveredMessages(ctx, c.now().Add(-chatSweepAge), chatQueuedLimit)
	if err != nil {
		c.Log.Error(err, "listing delivered chat messages")
		return
	}
	for _, m := range msgs {
		target, list, err := c.chatList(ctx, m)
		if err != nil {
			c.Log.Error(err, "getting "+target+" for delivered chat message", "id", m.ID, "task", m.Task, "plan", m.Plan)
			continue
		}
		if slices.ContainsFunc(list, func(cm aiv1.ChatMessage) bool { return cm.ID == m.ID }) {
			continue
		}
		if err := s.SetMessageState(ctx, []int64{m.ID}, "failed", "the "+target+" was removed before an answer"); err != nil {
			c.Log.Error(err, "marking lost chat message failed", "id", m.ID)
			continue
		}
		c.Log.Info("chat message", "id", m.ID, "task", m.Task, "plan", m.Plan, "state", "failed", "reason", target+" removed")
	}
}

// reader reads without the cache when APIReader is set.
func (c *Chat) reader() client.Reader {
	if c.APIReader != nil {
		return c.APIReader
	}
	return c.Client
}

func (c *Chat) dispatchOne(ctx context.Context, s *store.Store, m store.ChatMessage) {
	fail := func(reason string) {
		if err := s.SetMessageState(ctx, []int64{m.ID}, "failed", reason); err != nil {
			c.Log.Error(err, "marking chat message failed", "id", m.ID)
			return
		}
		c.Log.Info("chat message", "id", m.ID, "task", m.Task, "state", "failed")
	}
	if m.Plan != "" {
		c.dispatchPlan(ctx, s, m, fail)
		return
	}
	var task aiv1.AgentTask
	if err := c.reader().Get(ctx, types.NamespacedName{Namespace: m.Namespace, Name: m.Task}, &task); err != nil {
		if apierrors.IsNotFound(err) {
			fail("task not found")
			return
		}
		c.Log.Error(err, "getting task for chat message", "id", m.ID, "task", m.Task)
		return
	}
	if task.Spec.ProjectRef != m.Project {
		fail("task belongs to another project")
		return
	}
	if !c.chatEnabled(ctx, m, fail) {
		return
	}
	if m.Kind == "command" {
		cmd, err := chatcmd.Parse(m.Body)
		if err != nil {
			fail(err.Error())
			return
		}
		if !chatCommandAllowed(task, cmd) {
			fail("not supported on this task yet")
			return
		}
	}
	if c.deliverChat(ctx, s, m, &task, &task.Spec.Source.ChatMessages) && m.Kind == "command" && c.Wake != nil {
		c.Wake(types.NamespacedName{Namespace: m.Namespace, Name: m.Project})
	}
}

// chatEnabled reports whether m's project has live chat on. It fails m when
// the project is missing or chat is off, and leaves m queued on a read error.
func (c *Chat) chatEnabled(ctx context.Context, m store.ChatMessage, fail func(string)) bool {
	project, ok := c.messageProject(ctx, m, fail)
	if !ok {
		return false
	}
	if !project.Spec.Agents.ChatOn() {
		fail("live chat is not enabled")
		return false
	}
	return true
}

// messageProject reads m's project. It fails m when the project is missing
// and leaves m queued on a read error; both report false.
func (c *Chat) messageProject(ctx context.Context, m store.ChatMessage, fail func(string)) (*aiv1.AgentProject, bool) {
	var project aiv1.AgentProject
	if err := c.Get(ctx, types.NamespacedName{Namespace: m.Namespace, Name: m.Project}, &project); err != nil {
		if apierrors.IsNotFound(err) {
			fail("project not found")
			return nil, false
		}
		c.Log.Error(err, "getting project for chat message", "id", m.ID, "project", m.Project)
		return nil, false
	}
	return &project, true
}

// projectExists reports whether m's project exists, like messageProject.
// Plan messages use it: plans do not need the project's agents.chat.
func (c *Chat) projectExists(ctx context.Context, m store.ChatMessage, fail func(string)) bool {
	_, ok := c.messageProject(ctx, m, fail)
	return ok
}

// deliverChat adds m to msgs, the chat list in obj's spec, in ID order and
// marks the row delivered. It reports whether it patched obj: a message
// already on the list is only marked, and a full list or a conflict leaves
// the row queued for the next round.
func (c *Chat) deliverChat(ctx context.Context, s *store.Store, m store.ChatMessage, obj client.Object, msgs *[]aiv1.ChatMessage) bool {
	on := slices.ContainsFunc(*msgs, func(cm aiv1.ChatMessage) bool { return cm.ID == m.ID })
	if !on {
		if len(*msgs) >= maxChatQueued {
			return false
		}
		orig := obj.DeepCopyObject().(client.Object)
		*msgs = append(*msgs, aiv1.ChatMessage{
			ID:         m.ID,
			Kind:       m.Kind,
			Text:       m.Body,
			Author:     m.Author,
			AuthorName: m.AuthorName,
			At:         metav1.NewTime(m.At),
			Decisions:  planAnswers(m.Decisions),
		})
		slices.SortFunc(*msgs, func(a, b aiv1.ChatMessage) int { return cmp.Compare(a.ID, b.ID) })
		// The patch replaces the whole list: the optimistic lock makes a
		// concurrent change (the reply copier dropping answered messages) a
		// conflict, and the row stays queued for the next round.
		if err := c.Patch(ctx, obj, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{})); err != nil {
			if !apierrors.IsConflict(err) {
				c.Log.Error(err, "patching chat message", "id", m.ID, "task", m.Task, "plan", m.Plan)
			}
			return false
		}
	}
	if err := s.SetMessageState(ctx, []int64{m.ID}, "delivered", ""); err != nil {
		c.Log.Error(err, "marking chat message delivered", "id", m.ID)
		return false
	}
	c.Log.Info("chat message", "id", m.ID, "task", m.Task, "plan", m.Plan, "state", "delivered")
	return !on
}

// planAnswers converts a message's decision answers to the CRD's, nil
// without any.
func planAnswers(answers []store.DecisionAnswer) []aiv1.PlanDecisionAnswer {
	if len(answers) == 0 {
		return nil
	}
	out := make([]aiv1.PlanDecisionAnswer, len(answers))
	for i, a := range answers {
		out[i] = aiv1.PlanDecisionAnswer{ID: a.ID, Version: a.Version, Keep: a.Keep, Option: a.Option, Other: a.Other}
	}
	return out
}

// Reconcile copies status.chat.replies and spec.source.chatAnswers whose
// message is still in the spec into chat_messages, then drops those
// messages (and their answers) from the spec. An operator answer is
// preferred over a runner reply for the same message (they cannot both
// exist for a command: the runner skips those).
func (c *Chat) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	s := c.readyStore()
	if s == nil {
		return ctrl.Result{RequeueAfter: chatDBRetry}, nil
	}
	var task aiv1.AgentTask
	if err := c.Get(ctx, req.NamespacedName, &task); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	answers := map[int64]aiv1.ChatReply{}
	for _, a := range task.Spec.Source.ChatAnswers {
		answers[a.MessageID] = a
	}
	orig := task.DeepCopy()
	keep, dropped, err := c.copyReplies(ctx, s, task.Spec.Source.ChatMessages, task.Status.Chat, answers, store.ChatMessage{
		Namespace: task.Namespace, Project: task.Spec.ProjectRef, Task: task.Name, AuthorName: chatAuthorName(&task),
	})
	if err != nil || !dropped {
		return ctrl.Result{}, err
	}
	task.Spec.Source.ChatMessages = keep
	keptIDs := map[int64]bool{}
	for _, m := range keep {
		keptIDs[m.ID] = true
	}
	var keepAnswers []aiv1.ChatReply
	for _, a := range task.Spec.Source.ChatAnswers {
		if keptIDs[a.MessageID] {
			keepAnswers = append(keepAnswers, a)
		}
	}
	task.Spec.Source.ChatAnswers = keepAnswers
	// Optimistic lock: a stale cached task must not drop a message the
	// dispatcher appended meanwhile (the patch replaces the whole list).
	if err := c.Patch(ctx, &task, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{})); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// readyStore is the research store once the database is ready, else nil.
func (c *Chat) readyStore() *store.Store {
	select {
	case <-c.DB.Ready():
		return c.DB.Store()
	default:
		return nil
	}
}

// copyReplies inserts a row like tmpl into chat_messages for each of msgs
// with an answer (role system) or a reply in st (role agent, or system with
// "error: …"). It returns the messages still waiting and whether any was
// answered. InsertReply is idempotent: a retry after a failed spec patch
// does not duplicate rows.
func (c *Chat) copyReplies(ctx context.Context, s *store.Store, msgs []aiv1.ChatMessage, st *aiv1.ChatStatus, answers map[int64]aiv1.ChatReply, tmpl store.ChatMessage) ([]aiv1.ChatMessage, bool, error) {
	replies := map[int64]aiv1.ChatReply{}
	if st != nil {
		for _, r := range st.Replies {
			replies[r.MessageID] = r
		}
	}
	var keep []aiv1.ChatMessage
	for _, m := range msgs {
		row := tmpl
		row.ReplyTo, row.ExpiresAt, row.Web = m.ID, c.now().Add(c.Retention), nil
		if ans, ok := answers[m.ID]; ok {
			row.AuthorName, row.Role, row.Body = "", "system", ans.Text
		} else if rep, ok := replies[m.ID]; !ok {
			keep = append(keep, m)
			continue
		} else if row.Role, row.Body, row.Web = "agent", rep.Text, storeTurnWeb(rep.Web); rep.Error != "" {
			row.Role, row.Body = "system", "error: "+rep.Error
			if rep.Text != "" {
				row.Body += "\n" + rep.Text
			}
		}
		if _, err := s.InsertReply(ctx, row); err != nil {
			return nil, false, fmt.Errorf("inserting chat reply to message %d: %w", m.ID, err)
		}
	}
	return keep, len(keep) < len(msgs), nil
}

// storeTurnWeb is the store's copy of a reply's web sources; nil stays nil.
func storeTurnWeb(w *aiv1.TurnWeb) *store.TurnWeb {
	if w == nil {
		return nil
	}
	out := &store.TurnWeb{Searches: slices.Clone(w.Searches)}
	for _, s := range w.Sources {
		out.Sources = append(out.Sources, store.WebSource{URL: s.URL, Title: s.Title, Host: s.Host,
			Helpful: s.Helpful, UsedFor: s.UsedFor, Opened: s.Opened, By: s.By})
	}
	return out
}

// chatAuthorName is the engine name when the task status has one reading.
func chatAuthorName(task *aiv1.AgentTask) string {
	if n := len(task.Status.Run.EngineUsage); n > 0 {
		return string(task.Status.Run.EngineUsage[n-1].Engine)
	}
	return ""
}

// chatCommandAllowed reports whether cmd may be delivered onto task.
func chatCommandAllowed(task aiv1.AgentTask, cmd chatcmd.Command) bool {
	switch {
	case (cmd.ImplementOnly() || cmd.PromptCmd()) && task.Spec.Type == aiv1.TaskTypeImplement:
		return true
	case cmd.Autopilot() && task.Spec.Type == aiv1.TaskTypeSpec && task.Spec.Autopilot:
		return true
	case (cmd.Queue() || cmd.Autopilot()) && task.Spec.Type == aiv1.TaskTypeQueue:
		// The queue answers the milestone words it does not take.
		return true
	case (cmd.ProposalOnly() || cmd.PromptCmd() || cmd.RevisitCmd() || cmd.DraftCmd()) && task.Spec.Type == aiv1.TaskTypeCoordinate:
		return true
	case cmd.DependenciesCmd() && task.Spec.Type == aiv1.TaskTypeDependencies:
		return true
	case cmd.LessonsCmd() && task.Spec.Type == aiv1.TaskTypeLessons:
		return true
	case cmd.RestartCmd() && (task.Spec.Type == aiv1.TaskTypeImplement || task.Spec.Type == aiv1.TaskTypeSpec || task.Spec.Type == aiv1.TaskTypeCoordinate):
		return true
	default:
		return false
	}
}

// SetupWithManager registers the reply reconcilers for tasks and plans.
func (c *Chat) SetupWithManager(mgr ctrl.Manager) error {
	if c.Log.GetSink() == nil {
		c.Log = ctrl.Log.WithName("chat")
	}
	if err := ctrl.NewControllerManagedBy(mgr).
		For(&aiv1.AgentTask{}).
		Named("chatreply").
		Complete(c); err != nil {
		return err
	}
	return ctrl.NewControllerManagedBy(mgr).
		For(&aiv1.AgentPlan{}).
		Named("chatplanreply").
		Complete(chatPlanReply{c})
}

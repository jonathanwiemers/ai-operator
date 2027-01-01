package ui

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/planarea"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// PlanListItem is one milestone plan of a project, without its draft.
type PlanListItem struct {
	Name                string              `json:"name"`
	Namespace           string              `json:"namespace"`
	Project             string              `json:"project"`
	Title               string              `json:"title"`
	Phase               aiv1.AgentPlanPhase `json:"phase"`
	CreatedBy           string              `json:"createdBy"`
	CreatedAt           time.Time           `json:"createdAt"`
	LastActivityAt      time.Time           `json:"lastActivityAt"`
	SpendUSD            string              `json:"spendUSD"`
	Tokens              int64               `json:"tokens"`
	BudgetUSD           string              `json:"budgetUSD"`
	BudgetLimitUSD      string              `json:"budgetLimitUSD"`
	CreatedMilestoneIID int64               `json:"createdMilestoneIID,omitempty"`
	CreatedMilestoneURL string              `json:"createdMilestoneURL,omitempty"`
	// DraftsTotal counts the plan's drafts, DraftsCreated those with a
	// milestone; CreatedMilestones are theirs in list order, never null.
	DraftsTotal       int                    `json:"draftsTotal"`
	DraftsCreated     int                    `json:"draftsCreated"`
	CreatedMilestones []PlanCreatedMilestone `json:"createdMilestones"`
	Permissions       PlanPermissions        `json:"permissions"`
	// Milestone is the created milestone's row on the Desk, nil without
	// one.
	Milestone *PlanMilestone `json:"milestone,omitempty"`
	// Message is the plan's status message, e.g. why it waits or failed.
	Message string `json:"message,omitempty"`
	// Source is what the plan was started from, nil for a plain plan.
	Source *PlanSourceView `json:"source,omitempty"`
	// Area is the area the plan was started for, nil for General.
	Area *aiv1.PlanArea `json:"area,omitempty"`
}

// PlanCreatedMilestone is a milestone created from one of a plan's drafts.
type PlanCreatedMilestone struct {
	IID int64  `json:"iid"`
	URL string `json:"url,omitempty"`
}

// PlanDraftView is one draft of a plan.
type PlanDraftView struct {
	Key                 int64  `json:"key"`
	Title               string `json:"title"`
	Draft               string `json:"draft"`
	Revision            int64  `json:"revision"`
	By                  string `json:"by,omitempty"`
	SHA                 string `json:"sha,omitempty"`
	CreatedMilestoneIID int64  `json:"createdMilestoneIID,omitempty"`
	CreatedMilestoneURL string `json:"createdMilestoneURL,omitempty"`
	// Creating: the draft's milestone is being created; the draft is not
	// created yet but read-only.
	Creating bool `json:"creating,omitempty"`
	// Companions are the companion targets the draft changes, as the
	// targets name them; never null.
	Companions []string `json:"companions"`
	// Requirements are the draft's numbered requirements in text order,
	// Removed those its last change took out; never null.
	Requirements []PlanRequirement `json:"requirements"`
	Removed      []PlanRequirement `json:"removed"`
	// Change is how the draft came to its current version: "new" for one
	// added to older drafts, "changed"; unset after an undo and once created.
	Change PlanChange `json:"change,omitempty"`
	// CanUndo: the draft has a previous version to go back to; Undone: that
	// version was taken back by an undo, so the next one is a redo.
	CanUndo bool `json:"canUndo,omitempty"`
	Undone  bool `json:"undone,omitempty"`
}

// PlanChange marks what the last change of a draft did, in the words of rules.CompareRequirements.
type PlanChange string

const (
	PlanChangeNew     PlanChange = "new"
	PlanChangeChanged PlanChange = "changed"
)

// PlanRequirement is one numbered requirement of a draft, by the rule that
// counts them for the estimate.
type PlanRequirement struct {
	// Number is the digits of its ID: "12" for R12.
	Number string `json:"number"`
	// Title is its first sentence as plain text, at most 120 characters.
	Title string `json:"title"`
	// Change is set when the draft's last change added or changed it.
	Change PlanChange `json:"change,omitempty"`
}

// PlanMilestone is where a plan's created milestone stands, from its row
// on the milestones dashboard. Stored: the row is the history snapshot's.
type PlanMilestone struct {
	State MilestoneState `json:"state"`
	// InCI as MilestoneRow has it.
	InCI     bool              `json:"inCI,omitempty"`
	Progress MilestoneProgress `json:"progress"`
	Stored   bool              `json:"stored"`
}

// PlanPermissions says what the caller may do with the project's plans.
type PlanPermissions struct {
	// Steer: post messages, edit drafts and create plans and milestones.
	Steer bool `json:"steer"`
}

// PlanView is one plan with its drafts.
type PlanView struct {
	PlanListItem `json:",inline" tstype:",extends"`
	// Drafts are the plan's drafts in list order, never null.
	Drafts []PlanDraftView `json:"drafts"`
	// Decisions is the current list in status order, never null;
	// DecisionsPending counts the open or not signed-off entries.
	Decisions        []aiv1.PlanDecision `json:"decisions"`
	DecisionsPending int                 `json:"decisionsPending"`
	// WebSources are the web pages the plan's research used, ranked; never null.
	WebSources []aiv1.PlanWebSource `json:"webSources"`
	// CompanionProjects are the project's status.companionProjects, never null.
	CompanionProjects []string `json:"companionProjects"`
}

func (s *Server) planItem(pl *aiv1.AgentPlan, steer bool) PlanListItem {
	last := pl.CreationTimestamp.Time
	if c := pl.Status.Chat; c != nil && c.LastTurnTime != nil && c.LastTurnTime.After(last) {
		last = c.LastTurnTime.Time
	}
	list, created := pl.Status.Drafts, []PlanCreatedMilestone{}
	for _, d := range list {
		if d.CreatedMilestoneIID > 0 {
			created = append(created, PlanCreatedMilestone{IID: d.CreatedMilestoneIID, URL: d.CreatedMilestoneURL})
		}
	}
	return PlanListItem{Name: pl.Name, Namespace: pl.Namespace, Project: pl.Spec.ProjectRef, Title: cmp.Or(pl.Status.Title, pl.Spec.Title), Phase: pl.Status.Phase, CreatedBy: pl.Spec.CreatedBy,
		CreatedAt: pl.CreationTimestamp.Time, LastActivityAt: last, SpendUSD: pl.Status.SpendUSD, Tokens: pl.Status.Tokens,
		BudgetUSD: pl.BudgetUSD(s.cfg.Plan.MaxBudgetUSD), BudgetLimitUSD: s.cfg.Plan.MaxBudgetUSDLimit,
		CreatedMilestoneIID: pl.Status.CreatedMilestoneIID, CreatedMilestoneURL: createdMilestoneURL(pl),
		DraftsTotal: len(list), DraftsCreated: len(created), CreatedMilestones: created,
		Permissions: PlanPermissions{Steer: steer}, Message: pl.Status.Message, Source: planSourceView(pl, nil), Area: pl.Spec.Area}
}

// createdMilestoneURL is the URL of the plan's first created milestone, from
// the draft that created it.
func createdMilestoneURL(pl *aiv1.AgentPlan) string {
	list := pl.Status.Drafts
	if i := slices.IndexFunc(list, func(d aiv1.PlanDraft) bool { return d.CreatedMilestoneIID == pl.Status.CreatedMilestoneIID }); i >= 0 && pl.Status.CreatedMilestoneIID != 0 {
		return list[i].CreatedMilestoneURL
	}
	return ""
}

// planDraftIndex is the index in list of the draft the plan's single-draft
// view and actions use: the first without a milestone (or being created),
// else the last; -1 without drafts.
func planDraftIndex(list []aiv1.PlanDraft) int {
	if i := slices.IndexFunc(list, func(d aiv1.PlanDraft) bool { return d.CreatedMilestoneIID <= 0 }); i >= 0 {
		return i
	}
	return len(list) - 1
}

// planDraft is the draft at planDraftIndex, zero without drafts.
func planDraft(pl *aiv1.AgentPlan) aiv1.PlanDraft {
	list := pl.Status.Drafts
	if i := planDraftIndex(list); i >= 0 {
		return list[i]
	}
	return aiv1.PlanDraft{}
}

// planDraftsLocked is why none of the plan's drafts may change: it failed, or
// it is not active (every draft created, or claiming a milestone); "" when
// they may.
func planDraftsLocked(pl *aiv1.AgentPlan) string {
	switch {
	case pl.Status.Phase == aiv1.AgentPlanFailed:
		return "the plan has failed"
	case !pl.Active():
		return "the plan has created its milestone"
	}
	return ""
}

// draftReadOnly is the 409 message for a change of the created draft d.
func draftReadOnly(d aiv1.PlanDraft) string {
	return "the draft is " + draftCreated(d) + " and read-only"
}

// draftCreated says how far the draft d with a milestone IID is: "created as
// %41", or "being created" while the UI server creates it (IID -1).
func draftCreated(d aiv1.PlanDraft) string {
	if d.CreatedMilestoneIID < 0 {
		return "being created"
	}
	return fmt.Sprintf("created as %%%d", d.CreatedMilestoneIID)
}

// planTitleOK reports whether title, trimmed, is one line of at most
// maxPlanTitle characters.
func planTitleOK(title string) bool {
	title = strings.TrimSpace(title)
	return utf8.RuneCountInString(title) <= maxPlanTitle && !strings.ContainsAny(title, "\r\n")
}

// planOwner reports whether p may steer the project's plans: the steer grant
// and p among the owner-subjects of its live Spec tasks, the grant alone
// when none has any.
func (s *Server) planOwner(p Principal, ap *aiv1.AgentProject, tasks []aiv1.AgentTask) bool {
	if !s.authz.CanSteer(p, ap.Namespace, ap.Name) {
		return false
	}
	owners := false
	for _, t := range tasks {
		if t.Spec.Type == aiv1.TaskTypeSpec && t.DeletionTimestamp == nil && len(t.Spec.OwnerSubjects) > 0 {
			if slices.Contains(t.Spec.OwnerSubjects, p.Username) {
				return true
			}
			owners = true
		}
	}
	return !owners
}

// planScope is what loadPlans read: the project, its tasks, its plans newest
// first and whether the caller steers them. Set names the project set of a
// stand-in project, an offered dormant entry without an AgentProject yet.
type planScope struct {
	Project *aiv1.AgentProject
	Tasks   []aiv1.AgentTask
	Plans   []aiv1.AgentPlan
	Steer   bool
	Set     string
}

// planWaiting answers the plan endpoints a stand-in project does not serve.
const planWaiting = "waiting for the project set to create the project"

// loadPlans loads the project, or its stand-in, its tasks and its plans: 404
// without chat or a view of the project.
func (s *Server) loadPlans(w http.ResponseWriter, r *http.Request) (planScope, bool) {
	if !s.cfg.ChatEnabled() {
		notFound(w)
		return planScope{}, false
	}
	sc, ok := s.planProject(w, r)
	if !ok {
		return planScope{}, false
	}
	var list aiv1.AgentPlanList
	if err := s.reader.List(r.Context(), &list, client.InNamespace(sc.Project.Namespace)); err != nil {
		s.internalError(w, err)
		return planScope{}, false
	}
	sc.Plans = slices.DeleteFunc(list.Items, func(pl aiv1.AgentPlan) bool { return pl.Spec.ProjectRef != sc.Project.Name })
	sort.SliceStable(sc.Plans, func(i, j int) bool { return sc.Plans[j].CreationTimestamp.Before(&sc.Plans[i].CreationTimestamp) })
	sc.Steer = s.planOwner(principalOf(r), sc.Project, sc.Tasks)
	return sc, true
}

// plan returns one plan with its draft and its milestone's row.
func (s *Server) plan(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.loadPlans(w, r)
	if !ok {
		return
	}
	pl, ok := pathPlan(w, r, sc.Plans)
	if !ok {
		return
	}
	ap := sc.Project
	v := s.planView(pl, ap, sc.Steer)
	v.Source = planSourceView(pl, sc.Tasks)
	items := []PlanListItem{v.PlanListItem}
	s.setPlanMilestones(r.Context(), items, map[string]*aiv1.AgentProject{ap.Namespace + "/" + ap.Name: ap}, sc.Tasks)
	v.PlanListItem = items[0]
	writeJSON(w, http.StatusOK, v)
}

// setPlanMilestones sets the items' milestone from the milestone row with
// the same namespace, project and IID. The rows are read only when an item
// of a visible project created a milestone, and only for those projects.
func (s *Server) setPlanMilestones(ctx context.Context, items []PlanListItem, visible map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask) {
	projects := map[string]*aiv1.AgentProject{}
	for _, it := range items {
		if k := it.Namespace + "/" + it.Project; it.CreatedMilestoneIID != 0 && visible[k] != nil {
			projects[k] = visible[k]
		}
	}
	if len(projects) == 0 {
		return
	}
	rows, _ := s.mergedMilestoneRows(ctx, projects, tasks, time.Now())
	byKey := make(map[milestoneKey]*MilestoneRow, len(rows))
	for i := range rows {
		byKey[milestoneKey{rows[i].Namespace, rows[i].Project, rows[i].IID}] = &rows[i]
	}
	for i := range items {
		it := &items[i]
		if m := byKey[milestoneKey{it.Namespace, it.Project, it.CreatedMilestoneIID}]; m != nil && it.CreatedMilestoneIID != 0 {
			it.Milestone = &PlanMilestone{State: m.State, InCI: m.InCI, Progress: m.Progress, Stored: m.Stored}
		}
	}
}

// planView is the view of pl, a plan of the project ap (nil: no companion
// projects).
func (s *Server) planView(pl *aiv1.AgentPlan, ap *aiv1.AgentProject, steer bool) PlanView {
	drafts := []PlanDraftView{}
	for i, d := range pl.Status.Drafts {
		c := draftChanges(pl.Status.Drafts, i)
		drafts = append(drafts, PlanDraftView{Key: d.Key, Title: d.Title, Draft: d.Draft, Revision: d.Revision, By: d.By, SHA: d.SHA,
			CreatedMilestoneIID: max(d.CreatedMilestoneIID, 0), CreatedMilestoneURL: d.CreatedMilestoneURL, Creating: d.CreatedMilestoneIID < 0,
			Companions: append([]string{}, d.Companions...), Requirements: c.Requirements, Removed: c.Removed,
			Change: c.Change, CanUndo: c.CanUndo, Undone: c.Undone})
	}
	projects := []string{}
	if ap != nil {
		projects = append(projects, ap.Status.CompanionProjects...)
	}
	return PlanView{PlanListItem: s.planItem(pl, steer), Drafts: drafts,
		Decisions: append([]aiv1.PlanDecision{}, pl.Status.Decisions...), DecisionsPending: planDecisionsPending(pl.Status.Decisions),
		WebSources: append([]aiv1.PlanWebSource{}, pl.Status.WebSources...), CompanionProjects: projects}
}

// Limits of the plans owners start from the Desk.
const (
	maxPlanTitle   = 255
	maxPlanDraft   = 64 << 10
	plansPerWindow = 10
)

// ownPlans is loadPlans for a change: 404 without the writer client, 403
// unless the caller steers the project's plans.
func (s *Server) ownPlans(w http.ResponseWriter, r *http.Request) (planScope, bool) {
	sc, ok := s.loadPlans(w, r)
	switch {
	case !ok:
	case s.writer == nil:
		notFound(w)
	case !sc.Steer:
		writeError(w, http.StatusForbidden, "only the project's owners change its plans")
	default:
		return sc, true
	}
	return planScope{}, false
}

// createPlan starts a plan of the project {"title"?, "message", "source"?, "area"?, "clientKey"?}, named by
// the server, stamped with its creator and owned by the project, or labelled
// with the set of a stand-in project, whose plan the set's child adopts.
// The message is required and stored as the plan's first; the plan is
// deleted again when that fails. A source links a Renovate merge request
// (planSource), checked before the hourly limit so a refusal costs none. An
// area is the picked area's snapshot, checked the same way (planarea.Check)
// and stored as the immutable spec.area; the file is not read again.
// A clientKey names the plan after its user, project and key, so a repeat of
// the request finds the first plan (repeatPlan) instead of starting another.
// The audit line never includes the text.
func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.ownPlans(w, r)
	if !ok {
		return
	}
	var req struct {
		Title   string             `json:"title"`
		Message string             `json:"message"`
		Source  *planSourceRequest `json:"source"`
		Area    *aiv1.PlanArea     `json:"area"`
		// ClientKey is the composer's retry key.
		ClientKey *string `json:"clientKey"`
	}
	// JSON escapes a byte of the message in up to 6, plus the title's room.
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 6*maxChatBody+4<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
			fieldError(w, "message", planMessageTooLong)
		} else {
			badRequest(w, "invalid request")
		}
		return
	}
	if req.Title = strings.TrimSpace(req.Title); !planTitleOK(req.Title) {
		fieldError(w, "title", fmt.Sprintf("the title must be one line of at most %d characters", maxPlanTitle))
		return
	}
	switch req.Message = strings.TrimSpace(req.Message); {
	case req.Message == "":
		fieldError(w, "message", "write what you want to plan")
		return
	case utf8.RuneCountInString(req.Message) > maxChatBody:
		fieldError(w, "message", planMessageTooLong)
		return
	}
	p, ap, name := principalOf(r), sc.Project, planName(time.Now())
	if req.ClientKey != nil {
		key := strings.TrimSpace(*req.ClientKey)
		if key == "" || len(key) > maxClientKey {
			badRequest(w, clientKeyInvalid)
			return
		}
		name = keyedPlanName(p.Username, ap.Namespace, ap.Name, key)
		// One request per key at a time: the plan one of them returns is never
		// the one another deletes after its message failed.
		defer s.planKeys.lock(ap.Namespace + "/" + name)()
		if s.repeatPlan(w, r, sc, name, req.Message) {
			return
		}
	}
	var source *aiv1.PlanSource
	if req.Source != nil {
		src, status, msg := planSource(sc, req.Source)
		switch status {
		case 0:
			source = src
		case http.StatusBadRequest:
			fieldError(w, "source", msg)
			return
		default:
			writeError(w, status, msg)
			return
		}
	}
	if req.Area != nil {
		if err := planarea.Check(*req.Area); err != nil {
			fieldError(w, "area", err.Error())
			return
		}
		req.Area.Name = strings.TrimSpace(req.Area.Name)
		req.Area.Description = strings.TrimSpace(req.Area.Description)
	}
	if ok, wait := s.planCreates.Allow(p.Username, time.Now()); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int((wait+time.Second-1)/time.Second)))
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("at most %d plans per hour, try again later", plansPerWindow))
		return
	}
	pl := &aiv1.AgentPlan{
		Namespace: ap.Namespace, Name: name,
		Spec: aiv1.AgentPlanSpec{ProjectRef: ap.Name, Title: req.Title, CreatedBy: p.Username, Source: source, Area: req.Area},
	}
	if sc.Set != "" {
		pl.Labels = map[string]string{aiv1.LabelProjectSet: sc.Set}
	} else {
		pl.OwnerReferences = []metav1.OwnerReference{{APIVersion: aiv1.GroupVersion.String(), Kind: "AgentProject", Name: ap.Name, UID: ap.UID}}
	}
	if err := s.writer.Create(r.Context(), pl); err != nil {
		// Another UI server was faster with the same key.
		if req.ClientKey == nil || !apierrors.IsAlreadyExists(err) || !s.repeatPlan(w, r, sc, name, req.Message) {
			s.internalError(w, err)
		}
		return
	}
	if _, _, ok := s.insertChat(w, r, firstPlanMessage(pl, req.Message, req.ClientKey != nil)); !ok {
		if err := s.writer.Delete(r.Context(), pl); client.IgnoreNotFound(err) != nil {
			s.log.Error(err, "deleting the plan whose first message failed", "namespace", pl.Namespace, "name", pl.Name)
		}
		return
	}
	kv := []any{"action", "plan.create", "user", p.Username, "namespace", pl.Namespace, "name", pl.Name, "project", ap.Name}
	if sc.Set != "" {
		kv = append(kv, "set", sc.Set)
	}
	if source != nil {
		kv = append(kv, "mr", source.DependencyUpdate.MR)
	}
	if req.Area != nil {
		kv = append(kv, "area", req.Area.Name)
	}
	s.log.Info("audit", kv...)
	v := s.planView(pl, ap, true)
	v.Source = planSourceView(pl, sc.Tasks)
	writeJSON(w, http.StatusCreated, v)
}

// repeatPlan answers a create whose keyed plan name exists already: 200 with
// that plan, adding its first message when it is missing, or 409 while the plan
// is being deleted. It never deletes the plan. False, and nothing is answered,
// without such a plan.
func (s *Server) repeatPlan(w http.ResponseWriter, r *http.Request, sc planScope, name, message string) bool {
	var pl aiv1.AgentPlan
	err := s.writer.Get(r.Context(), client.ObjectKey{Namespace: sc.Project.Namespace, Name: name}, &pl)
	p := principalOf(r)
	switch {
	case apierrors.IsNotFound(err):
		return false
	case err != nil:
		s.internalError(w, err)
		return true
	case pl.Spec.CreatedBy != p.Username || pl.Spec.ProjectRef != sc.Project.Name:
		writeError(w, http.StatusConflict, "another plan has the name of this one; send it again with another clientKey")
		return true
	case pl.DeletionTimestamp != nil:
		writeError(w, http.StatusConflict, "the plan is being deleted; try again in a moment")
		return true
	}
	id, added, ok := s.insertChat(w, r, firstPlanMessage(&pl, message, true))
	if !ok {
		return true
	}
	if added {
		s.log.Info("audit", "action", "plan.chat", "user", p.Username, "namespace", pl.Namespace, "name", pl.Name,
			"project", pl.Spec.ProjectRef, "kind", "message", "id", id, "created", true)
	}
	v := s.planView(&pl, sc.Project, true)
	v.Source = planSourceView(&pl, sc.Tasks)
	writeJSON(w, http.StatusOK, v)
	return true
}

// firstPlanMessage is pl's first message. A keyed plan's has a key of its own,
// made from the plan's UID, so a repeat stores it once, and a plan started
// again after a delete gets its own. The request's key would not do: a chat
// key is unique per author over all chats.
func firstPlanMessage(pl *aiv1.AgentPlan, body string, keyed bool) store.ChatMessage {
	m := store.ChatMessage{Namespace: pl.Namespace, Project: pl.Spec.ProjectRef, Plan: pl.Name, Kind: "message", Body: body}
	if keyed {
		m.ClientKey = "plan:" + pl.Name + ":" + string(pl.UID)
	}
	return m
}

// planMessageTooLong is the field error of a first message over maxChatBody.
const planMessageTooLong = "the message must be at most 16 KiB"

// deletePlan deletes one of the project's plans; its pod and PVC follow.
func (s *Server) deletePlan(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.ownPlans(w, r)
	if !ok {
		return
	}
	ap := sc.Project
	pl, ok := pathPlan(w, r, sc.Plans)
	if !ok {
		return
	}
	if err := s.writer.Delete(r.Context(), pl); client.IgnoreNotFound(err) != nil {
		s.internalError(w, err)
		return
	}
	s.log.Info("audit", "action", "plan.delete", "user", principalOf(r).Username, "namespace", ap.Namespace, "name", pl.Name, "project", ap.Name)
	w.WriteHeader(http.StatusNoContent)
}

// projectPlan is loadPlans for the plan of the request path: 404 when the
// project has none of that name.
func (s *Server) projectPlan(w http.ResponseWriter, r *http.Request) (*aiv1.AgentPlan, planScope, bool) {
	sc, ok := s.loadPlans(w, r)
	if !ok {
		return nil, planScope{}, false
	}
	pl, ok := pathPlan(w, r, sc.Plans)
	return pl, sc, ok
}

// pathPlan is the plan of the request path among plans, 404 without it.
func pathPlan(w http.ResponseWriter, r *http.Request, plans []aiv1.AgentPlan) (*aiv1.AgentPlan, bool) {
	i := slices.IndexFunc(plans, func(pl aiv1.AgentPlan) bool { return pl.Name == r.PathValue("plan") })
	if i < 0 {
		notFound(w)
		return nil, false
	}
	return &plans[i], true
}

// postPlanChat posts the owner's message or interrupt to a plan that has not
// created its milestone yet. The audit line never includes the text.
func (s *Server) postPlanChat(w http.ResponseWriter, r *http.Request) {
	pl, sc, ok := s.projectPlan(w, r)
	switch {
	case !ok:
		return
	case !sc.Steer:
		writeError(w, http.StatusForbidden, "only the project's owners change its plans")
		return
	case pl.Status.Phase == aiv1.AgentPlanCreated:
		writeError(w, http.StatusConflict, "the plan has created its milestone")
		return
	}
	req, ok := readChat(w, r)
	if !ok {
		return
	}
	if req.Kind == "command" {
		badRequest(w, "commands are not supported on a plan")
		return
	}
	if code, msg := checkPlanAnswers(pl, req.Kind, req.Decisions); code != 0 {
		writeError(w, code, msg)
		return
	}
	id, created, ok := s.insertChat(w, r, store.ChatMessage{Namespace: pl.Namespace, Project: pl.Spec.ProjectRef, Plan: pl.Name,
		Kind: req.Kind, Body: req.Body, ClientKey: req.ClientKey, Decisions: req.Decisions})
	if !ok {
		return
	}
	s.log.Info("audit", "action", "plan.chat", "user", principalOf(r).Username, "namespace", pl.Namespace, "name", pl.Name,
		"project", pl.Spec.ProjectRef, "kind", req.Kind, "answers", len(req.Decisions), "id", id, "created", created)
	writeChatPosted(w, id, created)
}

// getPlanChat returns the plan's messages, newest first, paged like getChat.
func (s *Server) getPlanChat(w http.ResponseWriter, r *http.Request) {
	pl, _, ok := s.projectPlan(w, r)
	if !ok {
		return
	}
	s.writeChatPage(w, r, func(st *store.Store, before, after int64, limit int) ([]store.ChatMessage, error) {
		return st.PlanMessages(r.Context(), pl.Namespace, pl.Spec.ProjectRef, pl.Name, before, after, limit)
	})
}

// ownPlan is projectPlan for a change by the plan's owners, decoding the
// request into req unless it is nil: 404 without the writer client, 403 for
// others, 409 on a stand-in project.
func (s *Server) ownPlan(w http.ResponseWriter, r *http.Request, limit int64, req any) (*aiv1.AgentPlan, *aiv1.AgentProject, bool) {
	pl, sc, ok := s.projectPlan(w, r)
	switch {
	case !ok:
	case s.writer == nil:
		notFound(w)
	case !sc.Steer:
		writeError(w, http.StatusForbidden, "only the project's owners change its plans")
	case sc.Set != "":
		writeError(w, http.StatusConflict, planWaiting)
	case req != nil && json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(req) != nil:
		badRequest(w, "invalid request")
	default:
		return pl, sc.Project, true
	}
	return nil, nil, false
}

// savePlanDraft saves the owner's edit {key, baseRevision, draft, title?} as
// the draft's next revision. Key 0 is the draft the single-draft fields
// mirror, or a new draft on a plan without any. 404 for an unknown key, 409
// for a created draft, 409 with the current view when the draft changed since.
// {key, baseRevision, undo: true} swaps the draft with its previous version
// instead (undoPlanDraft).
func (s *Server) savePlanDraft(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key          int64   `json:"key"`
		BaseRevision int64   `json:"baseRevision"`
		Draft        *string `json:"draft"`
		Title        *string `json:"title"`
		Undo         bool    `json:"undo"`
	}
	pl, ap, ok := s.ownPlan(w, r, 8*maxPlanDraft, &req) // JSON escapes a byte in up to 6
	if !ok {
		return
	}
	base := pl.DeepCopy()
	st := &pl.Status
	i := st.DraftIndex(req.Key)
	if req.Key == 0 {
		i = planDraftIndex(st.Drafts)
	}
	var cur aiv1.PlanDraft
	if i >= 0 {
		cur = st.Drafts[i]
	}
	text := ptr.Deref(req.Draft, "")
	switch {
	case req.Undo && (req.Draft != nil || req.Title != nil):
		badRequest(w, "undo takes no draft and no title")
	case req.Undo:
		s.undoPlanDraft(w, r, pl, ap, i, req.BaseRevision)
	case planDraftsLocked(base) != "":
		writeError(w, http.StatusConflict, planDraftsLocked(base))
	case len(text) > maxPlanDraft:
		fieldError(w, "draft", "the draft must be at most 64 KiB")
	case req.Title != nil && !planTitleOK(*req.Title):
		fieldError(w, "title", fmt.Sprintf("the title must be one line of at most %d characters", maxPlanTitle))
	case i < 0 && req.Key != 0:
		notFound(w)
	case cur.CreatedMilestoneIID != 0:
		writeError(w, http.StatusConflict, draftReadOnly(cur))
	case cur.Revision != req.BaseRevision:
		writeJSON(w, http.StatusConflict, s.planView(base, ap, true))
	default:
		if i < 0 {
			i = st.AddDraft(metav1.Now())
		}
		d := &st.Drafts[i]
		d.Change(aiv1.PlanDraftVersion{Draft: text, Title: strings.TrimSpace(ptr.Deref(req.Title, d.Title)), Companions: d.Companions, By: "owner"})
		err := s.writer.Status().Patch(r.Context(), pl, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
		s.planPatched(w, r, pl, ap, err, "plan.draft", "key", d.Key, "revision", d.Revision)
	}
}

// undoPlanDraft swaps pl's draft at index i with its previous version, as the
// owner's next revision; a second undo is a redo. 409 with the current view
// when the draft changed since base or is created (or being created), 409 with
// a message on a locked plan and without a previous version.
func (s *Server) undoPlanDraft(w http.ResponseWriter, r *http.Request, pl *aiv1.AgentPlan, ap *aiv1.AgentProject, i int, base int64) {
	if i < 0 {
		notFound(w)
		return
	}
	before, d := pl.DeepCopy(), &pl.Status.Drafts[i]
	switch {
	case d.CreatedMilestoneIID != 0 || d.Revision != base:
		writeJSON(w, http.StatusConflict, s.planView(pl, ap, true))
	case planDraftsLocked(pl) != "":
		writeError(w, http.StatusConflict, planDraftsLocked(pl))
	case !d.Undo():
		writeError(w, http.StatusConflict, "the draft has no previous version")
	default:
		err := s.writer.Status().Patch(r.Context(), pl, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
		s.planPatched(w, r, pl, ap, err, "plan.draft.undo", "key", d.Key, "revision", d.Revision)
	}
}

// raisePlanBudget raises the plan's cap {maxBudgetUSD} above its current one,
// up to plan.maxBudgetUSDLimit.
func (s *Server) raisePlanBudget(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MaxBudgetUSD string `json:"maxBudgetUSD"`
	}
	pl, ap, ok := s.ownPlan(w, r, 4<<10, &req)
	if !ok {
		return
	}
	cur, limit := pl.BudgetUSD(s.cfg.Plan.MaxBudgetUSD), s.cfg.Plan.MaxBudgetUSDLimit
	usd, err := aiv1.ParseBudget(req.MaxBudgetUSD)
	if err != nil || aiv1.CostOf(usd) <= aiv1.CostOf(cur) || aiv1.CostOf(usd) > aiv1.CostOf(limit) {
		fieldError(w, "maxBudgetUSD", fmt.Sprintf("the budget must be above $%s and at most $%s", cur, limit))
		return
	}
	base := pl.DeepCopy()
	pl.Spec.MaxBudgetUSD = usd
	s.planPatched(w, r, pl, ap, s.writer.Patch(r.Context(), pl, client.MergeFrom(base)), "plan.budget", "from", cur, "to", usd)
}

// planPatched answers the patch of pl with err: the new view and an audit
// line, 409 with the current view when the plan changed since it was read.
func (s *Server) planPatched(w http.ResponseWriter, r *http.Request, pl *aiv1.AgentPlan, ap *aiv1.AgentProject, err error, action string, kv ...any) {
	if apierrors.IsConflict(err) {
		if err = s.writer.Get(r.Context(), client.ObjectKeyFromObject(pl), pl); err == nil {
			writeJSON(w, http.StatusConflict, s.planView(pl, ap, true))
			return
		}
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	s.log.Info("audit", append([]any{"action", action, "user", principalOf(r).Username, "namespace", pl.Namespace,
		"name", pl.Name, "project", pl.Spec.ProjectRef}, kv...)...)
	writeJSON(w, http.StatusOK, s.planView(pl, ap, true))
}

// planName is plan-<yyyymmdd>-<6 random characters>.
func planName(now time.Time) string {
	return "plan-" + now.UTC().Format("20060102") + "-" + strings.ToLower(rand.Text()[:6])
}

// keyedPlanName is plan-<20 hex digits>, the same for the same user, project
// and clientKey.
func keyedPlanName(user, namespace, project, key string) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%q %q %q %q", user, namespace, project, key))
	return "plan-" + hex.EncodeToString(sum[:10])
}

// keyedLocks holds one lock per key in use.
type keyedLocks struct {
	mu   sync.Mutex
	held map[string]*keyedLock
}

type keyedLock struct {
	sync.Mutex
	users int
}

// lock waits for key and returns its unlock.
func (k *keyedLocks) lock(key string) func() {
	k.mu.Lock()
	l := k.held[key]
	if l == nil {
		if k.held == nil {
			k.held = map[string]*keyedLock{}
		}
		l = &keyedLock{}
		k.held[key] = l
	}
	l.users++
	k.mu.Unlock()
	l.Lock()
	return func() {
		l.Unlock()
		k.mu.Lock()
		defer k.mu.Unlock()
		if l.users--; l.users == 0 {
			delete(k.held, key)
		}
	}
}

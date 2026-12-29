package controller

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/milestoneorder"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/rules"
)

// projectPoll is the state of one GitLab poll of a project (sync): what the
// setup read, and what the phases fill in for the steps after them.
type projectPoll struct {
	r       *AgentProjectReconciler
	gl      gitlab.API
	gate    *commandGate
	project *aiv1.AgentProject
	spec    aiv1.AgentProjectSpec
	started time.Time
	titleRE *regexp.Regexp
	prefix  string
	// rateLimit is the poll's unwrapped client, for its token's rate limit
	// reading; nil when it has none.
	rateLimit rateLimiter

	tasks       aiv1.AgentTaskList
	byMilestone map[int64]*aiv1.AgentTask
	byIssue     map[int64]*aiv1.AgentTask
	pilots      map[int64]*aiv1.AgentTask
	keep        map[string]bool

	// Milestone descriptions by milestone ID.
	descriptions map[int64]string
	// The active milestones by IID, as syncMilestones listed them.
	openMilestones map[int64]bool
	// The older milestones still open, by milestone IID.
	ahead map[int64][]int64
	// Autopilot milestones by IID, with their spec task.
	autopilots map[int64]*aiv1.AgentTask
	specTasks  []*aiv1.AgentTask
	// What their pending issues wait for, where none can start.
	waits map[int64][]problem.Wait
	// The autopilot that drives the main-red issue, if any.
	lane                 *aiv1.AgentTask
	mainRed, urgentIssue int64
	// The loose issues queue's task, if the project keeps one.
	queueTask *aiv1.AgentTask
	// The comments on its tracking issue syncLoose read, for its pilot.
	queueNotes []gitlab.Note
	// The issues of its unfinished items syncLoose read, by IID.
	queueIssues map[int64]gitlab.Issue
	// The Dependencies task, while spec.dependencyUpdates is enabled.
	depsTask *aiv1.AgentTask
	// dependencyCheckRequested makes this sync list the dependency updates.
	dependencyCheckRequested bool

	// The agent-labelled issues of the poll.
	issues    map[int64]gitlab.Issue
	implTasks map[int64]*aiv1.AgentTask
	// The home merge requests the issue sync read, by task name.
	homeMRs map[string]*gitlab.MergeRequest
	// One failing issue does not hold up the other issues or the steps
	// below: its error is collected and returned at the end.
	errs []error
}

// botGitIdentity is the git name and email the operator commits with as u:
// its name, or its username when the name is empty, and its commit email,
// or else GitLab's private commit address, which GitLab links to u. Never
// the private email field.
func botGitIdentity(u *gitlab.User) (name, email string) {
	name = u.Name
	if name == "" {
		name = u.Username
	}
	email = u.CommitEmail
	if email == "" {
		email = fmt.Sprintf("%d-%s@users.noreply.gitlab.com", u.ID, u.Username)
	}
	return name, email
}

// newProjectPoll starts a poll with gl: the bot user, the webhook, the
// command gate and the project's tasks.
func (r *AgentProjectReconciler) newProjectPoll(ctx context.Context, gl gitlab.API, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec, started time.Time) (*projectPoll, error) {
	// The username on every poll, for mentions of a renamed bot. A status
	// from an older release has no git identity yet.
	if project.Status.BotUserID == 0 || *spec.Pilot.Mention || project.Status.BotGitEmail == "" {
		u, err := gl.CurrentUser(ctx)
		if err != nil {
			return nil, fmt.Errorf("resolving bot user: %w", err)
		}
		if project.Status.BotUserID == 0 {
			project.Status.BotUserID = u.ID
		}
		project.Status.BotUsername = u.Username
		project.Status.BotGitName, project.Status.BotGitEmail = botGitIdentity(u)
	}
	r.syncWebhook(ctx, gl, project, spec)

	gate := r.commandGate(gl, project, spec)

	titleRE, err := titlePattern(spec)
	if err != nil {
		return nil, err
	}

	p := &projectPoll{
		r: r, gl: gl, gate: gate, project: project, spec: spec, started: started, titleRE: titleRE,
		prefix:      spec.Workflow.CommandPrefix,
		byMilestone: map[int64]*aiv1.AgentTask{},
		byIssue:     map[int64]*aiv1.AgentTask{},
		pilots:      map[int64]*aiv1.AgentTask{},
		keep:        map[string]bool{},
		autopilots:  map[int64]*aiv1.AgentTask{},
		issues:      map[int64]gitlab.Issue{},
		implTasks:   map[int64]*aiv1.AgentTask{},
		homeMRs:     map[string]*gitlab.MergeRequest{},
	}
	if err := r.List(ctx, &p.tasks, client.InNamespace(project.Namespace), client.MatchingLabels{LabelProject: project.Name}); err != nil {
		return nil, err
	}
	for i := range p.tasks.Items {
		t := &p.tasks.Items[i]
		switch t.Spec.Type {
		case aiv1.TaskTypeSpec:
			if t.Spec.Milestone != nil {
				p.byMilestone[t.Spec.Milestone.IID] = t
			}
		case aiv1.TaskTypeImplement:
			if t.Spec.Issue != nil {
				p.byIssue[t.Spec.Issue.IID] = t
			}
		case aiv1.TaskTypeCoordinate:
			if t.Spec.Milestone != nil {
				p.pilots[t.Spec.Milestone.IID] = t
			}
		}
	}
	return p, nil
}

// The owners of a milestone and its issues.
func (p *projectPoll) owners(description string) []string {
	return notify.Resolve(description, p.prefix, p.spec.Notify.Users, p.r.DefaultOwners)
}

// syncMilestones keeps one spec task per selected milestone and picks the
// lane and the main-red issue.
func (p *projectPoll) syncMilestones(ctx context.Context) error {
	r, project, spec := p.r, p.project, p.spec
	// Milestones -> spec tasks.
	milestones, err := p.gl.ListMilestones(ctx, spec.GitLab.Project)
	if err != nil {
		return fmt.Errorf("listing milestones: %w", err)
	}
	var active int32
	p.descriptions = map[int64]string{}
	p.openMilestones = map[int64]bool{}
	for _, m := range milestones {
		p.descriptions[m.ID] = m.Description
		p.openMilestones[m.IID] = true
	}
	// Before any spec task changes: the stored run order, kept to the open
	// autopilot milestones, and the milestones ranked before each one that
	// are still open.
	entries := autopilotEntries(spec, p.titleRE, milestones, p.byMilestone)
	project.Status.MilestoneOrder = milestoneorder.Normalize(project.Status.MilestoneOrder, entries)
	p.ahead = milestoneorder.Ahead(project.Status.MilestoneOrder, entries)
	// Only milestones planned before have a Desk row to count in.
	requirements := map[int64]int{}
	for _, m := range milestones {
		selected, autopilot := milestoneSelection(spec, p.titleRE, m)
		if !selected {
			continue
		}
		if p.byMilestone[m.IID] != nil {
			requirements[m.IID] = rules.CountRequirements(m.Description)
		}
		task, err := r.syncSpecTask(ctx, project, spec, m, p.byMilestone[m.IID], autopilot, p.ahead[m.IID], p.owners(m.Description), notify.MilestoneOwnerSubjects(m.Description, p.prefix))
		if err != nil {
			return err
		}
		active++
		p.keep[task.Name] = true
		p.byMilestone[m.IID] = task
		p.specTasks = append(p.specTasks, task)
		if autopilot || task.Status.Autopilot != nil {
			p.autopilots[m.IID] = task
		}
	}
	project.Status.ActiveMilestones = active
	r.requirements.note(store.ProjectKey{Namespace: project.Namespace, Name: project.Name}, requirements)
	// One autopilot drives the main-red issue (the main-red lane): the
	// oldest milestone that is not done.
	for _, st := range p.autopilots {
		if st.Spec.Autopilot && (st.Status.Autopilot == nil || st.Status.Autopilot.Phase != aiv1.AutopilotDone) && (p.lane == nil || st.Spec.Milestone.IID < p.lane.Spec.Milestone.IID) {
			p.lane = st
		}
	}
	// Handed over by autoFix or by an owner: only agent-labelled issues are
	// listed below. The fix goes first in the run queue with or without a
	// lane.
	if mh := r.freshMainHealth(spec, project.Status.MainHealth, mainHealthStale); mh != nil {
		p.urgentIssue = mh.IssueIID
		if p.lane != nil && *spec.MainHealth.FreezeAutopilot {
			p.mainRed = mh.IssueIID
		}
	}
	return nil
}

// listIssues reads the issues with an agent label.
func (p *projectPoll) listIssues(ctx context.Context) error {
	project, spec := p.project, p.spec
	// Issues with an agent label -> implement tasks.
	for _, label := range spec.Workflow.ActiveLabels() {
		list, err := p.gl.ListIssues(ctx, spec.GitLab.Project, gitlab.ListIssuesOptions{Labels: []string{label}})
		if err != nil {
			return fmt.Errorf("listing issues with label %q: %w", label, err)
		}
		for _, is := range list {
			// The main-red issue handed to the agent (by autoFix or an
			// owner) has no milestone, nor may a flaky one.
			mh := project.Status.MainHealth
			autoFix := mh != nil && (mh.AutoFixIssueIID == is.IID || mh.IssueIID == is.IID) || flakyLatch(mh, is.IID) != nil
			// Nor has an issue of the loose issues queue.
			if _, it := p.queueItem(is.IID); it != nil && is.Milestone == nil {
				autoFix = true
			}
			if p.titleRE != nil && !autoFix && (is.Milestone == nil || !p.titleRE.MatchString(is.Milestone.Title)) {
				continue
			}
			p.issues[is.IID] = is
		}
	}
	return nil
}

// issueDescription is the description of the issue's milestone, empty
// without one.
func (p *projectPoll) issueDescription(is gitlab.Issue) string {
	description := ""
	if is.Milestone != nil {
		// Closed milestones are not listed; the issue carries its own.
		var ok bool
		if description, ok = p.descriptions[is.Milestone.ID]; !ok {
			description = is.Milestone.Description
		}
	}
	return description
}

// issuePhases are the per-issue steps of a poll: the implement task, its
// questions, run block, blocked state and CI.
type issuePhases struct {
	*projectPoll
}

// run runs the phases issue by issue, in this order: implement, questions,
// run block, blocked, CI. An issue's error is collected in errs; a failed
// implement, run block or blocked phase skips the issue's later phases.
func (ph issuePhases) run(ctx context.Context) {
	for _, is := range ph.issues {
		task, mr, err := ph.implement(ctx, is)
		if err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("issue #%d: %w", is.IID, err))
			continue
		}
		if err := ph.questions(ctx, is, task); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("issue #%d: %w", is.IID, err))
		}
		if err := ph.runBlock(ctx, is, task); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("issue #%d: %w", is.IID, err))
			continue
		}
		if err := ph.blocked(ctx, is, task); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("issue #%d: %w", is.IID, err))
			continue
		}
		if err := ph.ci(ctx, is, task, mr); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("issue #%d: %w", is.IID, err))
		}
	}
}

// implement keeps the issue's implement task and returns it with its home
// merge request. On an error the existing task is kept.
func (ph issuePhases) implement(ctx context.Context, is gitlab.Issue) (*aiv1.AgentTask, *gitlab.MergeRequest, error) {
	autopilot, pause, budgetStop := false, "", false
	var ms issueMilestone
	if is.Milestone != nil {
		if st := ph.autopilots[is.Milestone.IID]; st != nil {
			ms.autopilot = st.Spec.Autopilot
			// Only issues of the queue are merged by autopilot; others
			// in the milestone follow the normal flow.
			autopilot = st.Spec.Autopilot && onAutopilot(st, is.IID)
			// The pause reason goes in the same update as a run request,
			// so the run sees it; a pause from this poll is copied next poll.
			// A hold of the issue is its pause.
			if ap := st.Status.Autopilot; autopilot && ap != nil {
				if it := heldItem(ap, is.IID); ap.Phase == aiv1.AutopilotPaused && ap.PausedFor == is.IID {
					pause = ap.PausedReason
				} else if it != nil {
					pause = it.Hold.Reason
				}
			}
			budgetStop = budgetStopped(st, is.IID)
		}
	}
	if is.IID == ph.mainRed {
		autopilot = true // merged by the lane
	}
	description := ph.issueDescription(is)
	if is.Milestone != nil {
		ms.description = description
	}
	var ap *aiv1.AgentTask // the autopilot whose queue has the issue
	if autopilot && is.Milestone != nil {
		ap = ph.autopilots[is.Milestone.IID]
	} else if is.IID == ph.mainRed && is.Milestone == nil {
		ap = ph.lane // it pauses for the fix
	}
	owners, subjects := ph.owners(description), notify.MilestoneOwnerSubjects(description, ph.prefix)
	if qt, it := ph.queueItem(is.IID); is.Milestone == nil && it != nil && it.State == aiv1.AutopilotItemActive {
		// Started by the loose issues queue, which merges it: its owners, and
		// its hold (or the queue's pause) as the pause. Dropped, it is manual.
		autopilot, ap = true, qt
		owners, subjects = qt.Spec.Owners, qt.Spec.OwnerSubjects
		budgetStop = budgetStopped(qt, is.IID)
		switch q := qt.Status.Autopilot; {
		case it.Hold != nil:
			pause = it.Hold.Reason
		case q.Phase == aiv1.AutopilotPaused:
			pause = q.PausedReason
		}
	}
	task, mr, err := ph.r.syncImplementTask(ctx, ph.gl, ph.gate, ph.project, ph.spec, is, ph.byIssue[is.IID], autopilot, pause, budgetStop, is.IID == ph.urgentIssue, ms, owners, subjects, ap, ph.pilotOver(is),
		ph.dependencyUpdateOf(is.IID))
	if err != nil {
		// Keep the existing task, so the cleanup below does not delete
		// it and the autopilot still sees it.
		if t := ph.byIssue[is.IID]; t != nil {
			ph.keep[t.Name] = true
			ph.implTasks[is.IID] = t
		}
		return nil, nil, err
	}
	ph.keep[task.Name] = true
	ph.implTasks[is.IID] = task
	ph.homeMRs[task.Name] = mr
	return task, mr, nil
}

// pilotOver is the pilot of the issue's milestone, or of the loose issues queue
// that works on it; nil without one.
func (p *projectPoll) pilotOver(is gitlab.Issue) *aiv1.AgentTask {
	if is.Milestone != nil {
		return p.pilots[is.Milestone.IID]
	}
	if _, it := p.queueItem(is.IID); it != nil && it.State == aiv1.AutopilotItemActive {
		return p.findQueuePilot()
	}
	return nil
}

// questions syncs the questions of the issue's task.
func (ph issuePhases) questions(ctx context.Context, is gitlab.Issue, task *aiv1.AgentTask) error {
	var st *aiv1.AgentTask
	if is.Milestone != nil {
		st = ph.byMilestone[is.Milestone.IID]
	}
	return ph.r.syncQuestions(ctx, ph.gl, ph.spec, st, task, ph.pilotOver(is), ph.notWorkedOn(is))
}

// duringOwnersPause is what notWorkedOn says during an owner's pause.
const duringOwnersPause = "an owner's pause is on"

// notWorkedOn is why the operator starts no work on the issue by itself: it was
// skipped, it left the loose issues queue, it waits for its turn there or on
// autopilot, or an owner paused either (not for the fix of a red default
// branch). "" when it is worked on, or in no queue.
func (p *projectPoll) notWorkedOn(is gitlab.Issue) string {
	of := func(st *aiv1.AgentTask, on bool) string {
		if st == nil || st.Status.Autopilot == nil {
			return ""
		}
		items := st.Status.Autopilot.Items
		if fix := st.Status.Autopilot.MainRedFix; fix != nil {
			items = append(slices.Clone(items), *fix)
		}
		for _, it := range items {
			switch {
			case it.IID != is.IID:
			case it.State == aiv1.AutopilotItemSkipped:
				return "the issue is skipped"
			case it.State == aiv1.AutopilotItemLeft:
				return "the issue left the queue"
			case it.State == aiv1.AutopilotItemPending && on:
				return "the issue waits for its turn"
			case is.IID != p.mainRed && ownerPaused(st.Status.Autopilot):
				return duringOwnersPause
			}
		}
		return ""
	}
	if is.Milestone != nil {
		st := p.byMilestone[is.Milestone.IID]
		return of(st, st != nil && st.Spec.Autopilot && !autopilotDone(st))
	}
	if is.IID == p.mainRed {
		if why := of(p.lane, true); why != "" {
			return why
		}
	}
	return of(p.findQueueTask(), p.spec.LooseIssues.Enabled)
}

// runBlock blocks the issue while its run waits (a usage limit).
func (ph issuePhases) runBlock(ctx context.Context, is gitlab.Issue, task *aiv1.AgentTask) error {
	return ph.r.syncRunBlock(ctx, ph.gl, ph.spec, is, task)
}

// blocked syncs the issue's blocked label with its task.
func (ph issuePhases) blocked(ctx context.Context, is gitlab.Issue, task *aiv1.AgentTask) error {
	return ph.r.syncBlocked(ctx, ph.gl, ph.spec, is, task)
}

// ci follows the pipeline of the issue's merge request.
func (ph issuePhases) ci(ctx context.Context, is gitlab.Issue, task *aiv1.AgentTask, mr *gitlab.MergeRequest) error {
	if task.Status.Blocked != nil {
		return nil // its CI is followed again once the block is lifted
	}
	// With the milestone's switches (standing rules).
	return ph.r.syncCI(ctx, ph.gl, rules.For(ph.spec, ph.issueDescription(is), ph.prefix), ph.project.Status.MainHealth, is, task, mr)
}

// mainHealthPhase follows the default branch's health, with the lane that
// drives the main-red issue.
type mainHealthPhase struct {
	*projectPoll
}

func (ph mainHealthPhase) run(ctx context.Context) {
	r, gl, project, spec, lane := ph.r, ph.gl, ph.project, ph.spec, ph.lane
	var pilot *aiv1.AgentTask
	if lane != nil {
		pilot = ph.pilots[lane.Spec.Milestone.IID]
	}
	// The Queue task is looked up: syncQueueTask runs in the autopilot phase.
	if err := r.syncMainHealth(ctx, gl, project, spec, lane, ph.findQueueTask(), redHandedOver(spec, lane, pilot)); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("main health: %w", err))
	}
}

// autopilotPhase runs the revisits of decisions whose issues are merged,
// the follow-ups and companions, then the autopilot milestones: queue,
// merge gate, tracking issue.
type autopilotPhase struct {
	*projectPoll
}

func (ph autopilotPhase) run(ctx context.Context) {
	r, gl, gate, project, spec := ph.r, ph.gl, ph.gate, ph.project, ph.spec
	tasks, keep, byMilestone, pilots, descriptions, ahead := ph.tasks, ph.keep, ph.byMilestone, ph.pilots, ph.descriptions, ph.ahead
	autopilots, specTasks, lane, implTasks, homeMRs := ph.autopilots, ph.specTasks, ph.lane, ph.implTasks, ph.homeMRs
	for _, st := range specTasks {
		if err := r.syncRevisits(ctx, gl, gate, project, spec, st); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("revisits of milestone %q: %w", st.Spec.Milestone.Title, err))
		}
		if err := r.syncDecisions(ctx, gl, project, spec, st); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("decisions of milestone %q: %w", st.Spec.Milestone.Title, err))
		}
	}
	// Follow-ups taken over by a milestone's followup-of line, before
	// their milestone's autopilot decides whether it can close.
	if err := r.syncFollowUpOf(ctx, gl, project, spec, specTasks, pilots, descriptions); err != nil {
		ph.errs = append(ph.errs, err)
	}
	// Companions whose home merge request was merged (also of tasks deleted
	// below), before the autopilots pause or go on over them.
	if err := r.syncCompanions(ctx, gl, project, spec, tasks.Items, homeMRs, autopilots, byMilestone, keep); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("companions: %w", err))
	}
	// Oldest milestone first: a done one closes before the newer ones.
	ph.waits = map[int64][]problem.Wait{}
	for _, iid := range slices.Sorted(maps.Keys(autopilots)) {
		st := autopilots[iid]
		waits, err := r.syncAutopilot(ctx, gl, gate, project, spec, st, implTasks, pilots[st.Spec.Milestone.IID], st == lane, ahead[st.Spec.Milestone.IID], byMilestone)
		ph.waits[iid] = waits
		if err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("autopilot of milestone %q: %w", st.Spec.Milestone.Title, err))
		}
	}
	// The loose issues queue, beside the milestones.
	if err := ph.syncQueueTask(ctx); err != nil {
		ph.errs = append(ph.errs, fmt.Errorf("loose issues queue task: %w", err))
	}
	if qt := ph.queueTask; qt != nil {
		var err error
		if ph.queueNotes, ph.queueIssues, err = r.syncLoose(ctx, gl, gate, project, spec, qt, ph.findQueuePilot(), implTasks, ph.issues); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("loose issues queue: %w", err))
		}
	}
	// Without the autopilot only a restart reaches a Spec task.
	for _, st := range specTasks {
		if autopilots[st.Spec.Milestone.IID] == nil {
			if err := r.refuseChatCommands(ctx, st, "The autopilot is off for this milestone."); err != nil {
				ph.errs = append(ph.errs, fmt.Errorf("chat commands of milestone %q: %w", st.Spec.Milestone.Title, err))
			}
		}
	}
}

// pilotPhase closes the prompts whose source resolved, runs the pilots,
// records the open problems, mirrors the prompts to GitLab, replies to the
// commands the operator does not act on and tells the owners of the problems
// that are handed over.
type pilotPhase struct {
	*projectPoll
}

func (ph pilotPhase) run(ctx context.Context) {
	r, gl, project, spec, started := ph.r, ph.gl, ph.project, ph.spec, ph.started
	keep, byMilestone, pilots, autopilots, specTasks, lane := ph.keep, ph.byMilestone, ph.pilots, ph.autopilots, ph.specTasks, ph.lane
	issues, implTasks := ph.issues, ph.implTasks
	// Prompts whose source resolved close, on the state the steps above
	// left, before the pilots see them.
	holders := slices.Clone(specTasks)
	if ph.queueTask != nil {
		holders = append(holders, ph.queueTask)
	}
	if err := r.syncOpenPrompts(ctx, gl, project, spec, holders, byMilestone, issues, implTasks); err != nil {
		ph.errs = append(ph.errs, err)
	}
	if err := r.syncPilots(ctx, gl, project, spec, specTasks, lane, ph.queueTask, pilots, keep, issues, implTasks, ph.unread()); err != nil {
		ph.errs = append(ph.errs, err)
	}
	if qt := ph.queueTask; qt != nil {
		if err := r.syncQueuePilot(ctx, gl, project, spec, qt, ph.findQueuePilot(), ph.queueNotes, keep, issues, implTasks, ph.unread()); err != nil {
			ph.errs = append(ph.errs, err)
		}
	}
	// The agents' questions, now that every command of this poll was read.
	ph.takeQuestions(ctx)
	// The record of the open problems, now that the holds, prompts and tries
	// of this poll are known.
	var records []problemRecord
	for _, iid := range slices.Sorted(maps.Keys(autopilots)) {
		rec := r.newProblemRecord(spec, project.Status.MainHealth, autopilots[iid], pilots[iid], implTasks, ph.waits[iid])
		rec.lane = rec.st == lane
		records = append(records, rec)
	}
	if qt := ph.queueTask; qt != nil {
		records = append(records, r.newProblemRecord(spec, project.Status.MainHealth, qt, ph.findQueuePilot(), implTasks, nil))
	}
	recorded := true
	for i := range records {
		// The lane is the oldest milestone at work: its record comes first.
		rec := &records[i]
		rec.redElsewhere = !rec.lane && rec.redIssue != 0 && hasProblem(lane, rec.redIssue)
		if err := r.syncProblems(ctx, *rec); err != nil {
			ph.errs = append(ph.errs, err)
			recorded = false
		}
	}
	// The prompts' GitLab comments, once answers have their outcome.
	for _, st := range specTasks {
		tracking := trackingIssue(st, pilots[st.Spec.Milestone.IID])
		if ap := st.Status.Autopilot; tracking == 0 && ap != nil {
			tracking = ap.TrackingIssueIID
		}
		if err := r.mirrorPrompts(ctx, gl, project, spec, st, tracking, st.Status.Problems); err != nil {
			ph.errs = append(ph.errs, err)
		}
	}
	if qt := ph.queueTask; qt != nil {
		err := r.skipClosedPrompts(ctx, qt)
		if err == nil {
			err = r.mirrorPrompts(ctx, gl, project, spec, qt, queueTracking(spec, qt), qt.Status.Problems)
		}
		if err != nil {
			ph.errs = append(ph.errs, err)
		}
	}
	var problems []aiv1.ProblemStatus
	for _, rec := range records {
		problems = append(problems, rec.st.Status.Problems...)
	}
	for _, t := range implTasks {
		if err := r.mirrorPrompts(ctx, gl, project, spec, t, 0, problems); err != nil {
			ph.errs = append(ph.errs, err)
		}
	}

	// Commands on watched issues the operator does not act on get a reply.
	r.syncCommandReplies(ctx, gl, project, spec, autopilots, ph.queueTask, started)

	// The owners hear of what is handed over, once the prompts to link to have
	// their comments.
	for _, rec := range records {
		if err := r.tellOwners(ctx, gl, project, rec); err != nil {
			ph.errs = append(ph.errs, err)
		}
	}
	if recorded { // else an entry may be missing
		if err := r.tellOfUntoldRed(ctx, gl, project, spec, records); err != nil {
			ph.errs = append(ph.errs, err)
		}
	}
}

// cleanupPhase deletes the tasks not in keep, switching off the autopilots
// of unplanned milestones first, and records the project's task count,
// usage readings and usage limits.
type cleanupPhase struct {
	*projectPoll
}

// run collects its errors in errs, except a failed delete, which it
// returns at once.
func (ph cleanupPhase) run(ctx context.Context) error {
	r, gl, gate, project, spec, tasks, keep := ph.r, ph.gl, ph.gate, ph.project, ph.spec, ph.tasks, ph.keep
	// Everything else is done, closed, unlabeled or out of scope: delete the
	// task, which garbage collects its pod and workspace. Tasks of issues
	// that failed above are in keep too, so only tasks whose issue is gone
	// are deleted, never one because it or a sibling failed.
	for i := range tasks.Items {
		t := &tasks.Items[i]
		if keep[t.Name] || !t.DeletionTimestamp.IsZero() {
			continue
		}
		if t.Spec.Type == aiv1.TaskTypeSpec && t.Status.Autopilot != nil {
			// The milestone is no longer planned (closed, or every marker
			// removed): switch its autopilot off before the state is gone.
			t.Spec.Autopilot = false
			if _, err := r.syncAutopilot(ctx, gl, gate, project, spec, t, nil, nil, false, nil, nil); err != nil {
				ph.errs = append(ph.errs, fmt.Errorf("switching off the autopilot of task %s: %w", t.Name, err))
				continue // tried again on the next poll
			}
		}
		log.FromContext(ctx).Info("deleting finished task", "task", t.Name)
		if err := r.Delete(ctx, t); client.IgnoreNotFound(err) != nil {
			return err
		}
	}
	project.Status.ActiveTasks = int32(len(keep)) // #nosec G115 -- counts one project's AgentTasks listed from the API server, far below 2^31
	project.Status.EngineUsage = engineUsage(project.Status.EngineUsage, tasks.Items)
	var researches []aiv1.AgentResearch
	if r.Research {
		var list aiv1.AgentResearchList
		if err := r.List(ctx, &list, client.InNamespace(project.Namespace)); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("listing the researches: %w", err))
		} else {
			researches = list.Items
			addResearchUsage(&project.Status, project.Name, researches)
		}
	}
	var jobLimits []aiv1.UsageLimit
	if r.Jobs {
		var list aiv1.AgentJobList
		if err := r.List(ctx, &list, client.InNamespace(project.Namespace)); err != nil {
			ph.errs = append(ph.errs, fmt.Errorf("listing the jobs: %w", err))
		} else {
			jobLimits = addJobUsage(&project.Status, project.Name, list.Items, r.now())
		}
	}
	if err := r.applyUsageCap(ctx, project, spec.Agents); err != nil {
		ph.errs = append(ph.errs, err)
	}
	// The runners read the limits from the project status, so a limit one
	// run hit makes the others wait or fall back instead of hitting it again.
	project.Status.UsageLimits = aiv1.ProjectUsageLimits(tasks.Items, researches, project.Name, r.now())
	for _, l := range jobLimits {
		project.Status.UsageLimits = aiv1.MergeUsageLimit(project.Status.UsageLimits, l)
	}
	// A credit used up limits its engine like a usage limit, recomputed on
	// every sync: a call already running finishes.
	credits, creditLimits := r.engineCredits(ctx, spec.Agents.Credits)
	project.Status.EngineCredits = credits
	for _, l := range creditLimits {
		project.Status.UsageLimits = aiv1.MergeUsageLimit(project.Status.UsageLimits, l)
	}
	ph.recordGitLabRateLimit(tasks.Items)
	return nil
}

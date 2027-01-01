package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/command"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/rules"
	"github.com/jonathanwiemers/ai-operator/internal/writefail"
)

// labelProject is the controller's LabelProject.
const labelProject = "ai.wiemers.me/project"

// runPilot answers the owners' messages to a milestone's pilot, one turn of
// its session each, and assesses the events the operator woke it for. The
// replies are posted where the messages were written, the assessments on
// the tracking issue; proposals are recorded for the operator, which runs
// them once an owner accepts. Nothing else changes. Once autopilot is done,
// the run asked for writes the retrospective instead (runRetrospective), and
// one an owner asked for a draft of a follow-up milestone writes that
// (runFollowUpDraft). The loose issues queue's pilot (spec.queueTask) works
// the same on the queue's state (queuePilotState), without either.
func (r *Runner) runPilot(ctx context.Context, gl gitlab.API, task *aiv1.AgentTask, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec) (*Outcome, error) {
	queue := queuePilot(task)
	if task.Spec.Milestone == nil && !queue {
		return nil, fmt.Errorf("coordinate task has neither a milestone nor a queue")
	}
	// A queue has neither a retrospective nor follow-ups.
	if rq := task.Spec.Source.Retrospective; !queue && rq > task.Status.Run.ObservedRunRequest && rq <= task.Spec.RunRequest {
		return r.runRetrospective(ctx, gl, task, project, spec)
	}
	if d := task.Spec.Source.FollowUpDraft; !queue && d != nil && d.Request > task.Status.Run.ObservedRunRequest && d.Request <= task.Spec.RunRequest {
		return r.runFollowUpDraft(ctx, task, spec)
	}
	out := &Outcome{Result: aiv1.RunResultSucceeded, Summary: "no message to answer"}
	var noteErr error
	if queue {
		// The note ends a round in its session, a new round drops it after.
		st, err := r.loadState()
		if err != nil {
			return out, err
		}
		noteErr = r.runRoundNote(ctx, gl, task, project, spec, out, &st)
		if st.enterRound(task) {
			if err := r.saveState(st); err != nil {
				return out, fmt.Errorf("saving the pilot's new round: %w", err)
			}
		}
	}
	var msgs []aiv1.PilotMessage
	for _, m := range task.Spec.Source.PilotMessages {
		if m.Request > task.Status.Run.ObservedRunRequest && m.Request <= task.Spec.RunRequest {
			msgs = append(msgs, m)
		}
	}
	var events []aiv1.PilotEvent
	for _, e := range task.Spec.Source.PilotEvents {
		if e.Request > task.Status.Run.ObservedRunRequest && e.Request <= task.Spec.RunRequest {
			events = append(events, e)
		}
	}
	var refines []aiv1.PromptRefine
	for _, rf := range task.Spec.Source.PromptRefines {
		if rf.Request > task.Status.Run.ObservedRunRequest && rf.Request <= task.Spec.RunRequest {
			refines = append(refines, rf)
		}
	}
	if len(msgs)+len(events)+len(refines) == 0 {
		return out, noteErr
	}
	st, err := r.loadState()
	if err != nil {
		return out, err
	}
	// A refine needs only its prompt, not the milestone's state.
	refineErr := r.refinePrompts(ctx, task, spec, out, refines, &st)
	if _, limited := asUsageLimit(refineErr); limited {
		return out, refineErr
	}
	if len(msgs)+len(events) == 0 {
		out.Summary = fmt.Sprintf("refined %d answers", len(refines))
		return out, cmp.Or(refineErr, noteErr)
	}
	what, readState := r.pilotStateOf(task)
	s := r.step(ctx, "read "+what+" state", "messages", len(msgs))
	state, stateOf, factsOf, err := readState(ctx, gl, task, project, spec)
	if err != nil {
		// The run's request is done either way: say so instead of dropping
		// the messages.
		for _, m := range msgs {
			r.pilotReply(ctx, gl, spec, m, fmt.Sprintf("The pilot could not read the %s's state, so it cannot answer; ask again in a moment.", what))
		}
		// The events' own data is still worth an assessment.
		aerr := r.assessEvents(ctx, gl, task, spec, project.Status.BotUserID, fmt.Sprintf("(the %s's state could not be read: %v)", what, err), nil, nil, out, events, &st)
		if _, limited := asUsageLimit(aerr); limited {
			return out, aerr
		}
		return out, s.fail(err)
	}
	s.done(fmt.Sprintf("%d bytes", len(state)))
	role := spec.Agents.Pilot
	// A turn that failed does not hold up the others; the run reports it.
	failed := cmp.Or(refineErr, noteErr)
	for _, m := range msgs {
		// Answered before the run was cut off or deferred.
		if slices.Contains(st.PilotAnswered, m.NoteID) {
			continue
		}
		left := pilotLeft(spec, task, out)
		reply := pilotBudgetSpent(spec, task, "it does not answer any more")
		if left >= 0.01 {
			inv := roleInvocation(role, pilotSystem(task), readOnlyTools, pilotSchema, true)
			inv.Role, inv.Kind = "pilot", aiv1.CallKindPilot
			inv.Resume = st.session("pilot", role.Engine)
			inv.MaxBudgetUSD = aiv1.ShowCost(left)
			prompt := buildPilotPrompt(task, m, state)
			inv.Prompt = prompt
			s := r.step(ctx, "run pilot", "engine", role.Engine, "model", role.Model, "note", m.NoteID, "resume", inv.Resume != "")
			a, res, err := invokeAs[PilotAnswer](ctx, r, role, inv, prompt, &out.CostUSD)
			switch _, limited := asUsageLimit(err); {
			case limited:
				return out, s.fail(err) // the run is deferred and answers the rest
			case err != nil:
				failed = s.fail(err)
				reply = "The pilot could not answer: the run failed (the task's status has the details)."
			default:
				st.setSession("pilot", ranOn(role, res), res.SessionID)
				s.done(agentResult(role, res, "answered"), "session", res.SessionID, "costUSD", res.CostUSD)
				reply = a.Reply + rejectActions(a.Proposal, true)
				trigger := m.IssueIID
				if task.Spec.Issue != nil && trigger == task.Spec.Issue.IID {
					trigger = 0
				}
				why := fmt.Sprintf("@%s asked: %s", m.Author, textutil.Truncate(m.Body, 300))
				if err := r.propose(ctx, task, a.Proposal, stateOf, fmt.Sprintf("note/%d", m.NoteID), trigger, why, false); err != nil {
					failed = err
					reply += "\n\n_The pilot's proposal could not be recorded._"
				} else if a.Proposal != nil && len(a.Proposal.Actions) > 0 && task.Spec.Issue != nil {
					reply += "\n\n" + followsOn(spec, task)
				}
				if err := r.recordReleaseDecision(ctx, task, a.Release, fmt.Sprintf("note/%d", m.NoteID)); err != nil {
					failed = err
					reply += "\n\n_The pilot's release decision could not be recorded._"
				}
			}
		}
		r.pilotReply(ctx, gl, spec, m, reply)
		st.PilotAnswered = append(st.PilotAnswered, m.NoteID)
		if n := len(st.PilotAnswered); n > maxPilotAnswered {
			st.PilotAnswered = st.PilotAnswered[n-maxPilotAnswered:]
		}
		if err := r.saveState(st); err != nil {
			r.log().Error(err, "saving the pilot's session")
		}
	}
	err = r.assessEvents(ctx, gl, task, spec, project.Status.BotUserID, state, stateOf, factsOf, out, events, &st)
	out.Summary = fmt.Sprintf("answered %d messages, assessed %d events, refined %d answers", len(msgs), len(events), len(refines))
	if _, limited := asUsageLimit(err); limited || failed == nil {
		return out, err
	}
	return out, failed
}

// pilotLeft is what one turn of the pilot may spend: the rest of its
// budget, at most the role's own cap. The queue's pilot has its budget per
// round: what it spent before the round does not count.
func pilotLeft(spec aiv1.AgentProjectSpec, task *aiv1.AgentTask, out *Outcome) float64 {
	left := aiv1.BudgetLeft(spec.Pilot.MaxBudgetUSD, task.Status.Run.CostUSD, out.CostUSD)
	if rd := pilotRound(task); rd != nil {
		left += aiv1.CostOf(rd.StartCostUSD)
	}
	if turnCap := aiv1.CostOf(spec.Agents.Pilot.MaxBudgetUSD); turnCap > 0 {
		left = min(left, turnCap)
	}
	return left
}

// maxPilotAnswered is how many answered messages the runner remembers, so
// a message the operator hands over again is not answered twice.
const maxPilotAnswered = 100

// pilotReply posts a reply where the message was written. Agent text is made
// inert: no mentions, quick actions or markers.
func (r *Runner) pilotReply(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, m aiv1.PilotMessage, reply string) {
	body := "🧭 " + notify.Inert(reply)
	var err error
	if m.MergeRequestIID != 0 {
		_, err = gl.CreateMergeRequestNote(ctx, spec.GitLab.Project, m.MergeRequestIID, body)
	} else {
		_, err = gl.CreateIssueNote(ctx, spec.GitLab.Project, m.IssueIID, body)
	}
	if err != nil {
		r.log().Error(err, "posting the pilot's reply", "note", m.NoteID)
	}
}

// pilotIssue is what the pilot sees of an issue of its milestone.
type pilotIssue struct {
	IID        int64               `json:"iid"`
	Title      string              `json:"title"`
	State      string              `json:"state"`
	Labels     []string            `json:"labels,omitempty"`
	LastResult aiv1.RunResult      `json:"lastRunResult,omitempty"`
	Summary    string              `json:"lastRunSummary,omitempty"`
	CI         *aiv1.CIStatus      `json:"ci,omitempty"`
	Blocked    *aiv1.BlockedStatus `json:"blocked,omitempty"`
	// Checkpoint is the work a cut-off run saved (pilotPrompt says what it
	// means).
	Checkpoint *aiv1.CheckpointStatus `json:"checkpoint,omitempty"`
	// Running is what the issue's implementer does in the run in progress.
	Running *pilotRunning `json:"running,omitempty"`
}

// pilotRunning is the run in progress of an issue's task: its step and
// since when, the engine its implementer works on, and the owner messages
// the runner has not delivered yet.
type pilotRunning struct {
	Step    string              `json:"step,omitempty"`
	Since   *metav1.Time        `json:"since,omitempty"`
	Engine  aiv1.Engine         `json:"engine,omitempty"`
	Waiting []pilotOwnerMessage `json:"waitingOwnerMessages,omitempty"`
}

type pilotOwnerMessage struct {
	Owner string      `json:"owner"`
	At    metav1.Time `json:"at"`
	Text  string      `json:"text"`
}

// runningOf is the run in progress of t, nil between runs. The engine is
// that of the run's newest implementer call, else the one the issue's
// labels pick.
func runningOf(t *aiv1.AgentTask, spec aiv1.AgentProjectSpec, labels []string) *pilotRunning {
	run := t.Status.Run
	if run.ActiveRunRequest <= run.ObservedRunRequest {
		return nil
	}
	role, _, _ := spec.IssueRole(labels)
	out := &pilotRunning{Step: run.CurrentStep, Since: run.CurrentStepSince, Engine: role.Engine}
	for _, c := range slices.Backward(run.Calls) {
		if c.Run == int64(run.RunCount)+1 && c.Role == "implement" {
			out.Engine = c.Engine
			break
		}
	}
	for _, m := range t.PendingOwnerMessages() {
		out.Waiting = append(out.Waiting, pilotOwnerMessage{Owner: m.Owner, At: m.At, Text: textutil.Truncate(m.Text, 300)})
	}
	return out
}

// pilotCompanion is what the pilot sees of a companion merge request of
// its milestone: state "draft" before the home merge, then its landing
// state (status.companions). The operator lands it by rule; the pilot has
// no tool for it.
type pilotCompanion struct {
	HomeIssueIID int64  `json:"homeIssue"`
	Project      string `json:"project"`
	MRIID        int64  `json:"mrIID,omitempty"`
	State        string `json:"state"`
	Reason       string `json:"reason,omitempty"`
}

// pilotCompanions lists the companions of the milestone with the IID: the
// landing entries, then the drafts of its tasks (byIID) not merged yet, by
// home issue.
func pilotCompanions(project *aiv1.AgentProject, byIID map[int64]*aiv1.AgentTask, milestone int64) []pilotCompanion {
	var out []pilotCompanion
	landing := map[int64]bool{}
	for _, c := range project.Status.Companions {
		if c.MilestoneIID == milestone {
			out = append(out, pilotCompanion{HomeIssueIID: c.HomeIssueIID, Project: c.Project, MRIID: c.MRIID, State: string(c.State), Reason: c.Reason})
			landing[c.HomeIssueIID] = true
		}
	}
	for iid, t := range byIID {
		if landing[iid] {
			continue
		}
		for _, c := range t.Status.Run.Companions {
			out = append(out, pilotCompanion{HomeIssueIID: iid, Project: c.Project, MRIID: c.MRIID, State: "draft",
				Reason: "lands after the home merge request is merged"})
		}
	}
	slices.SortStableFunc(out, func(a, b pilotCompanion) int { return cmp.Compare(a.HomeIssueIID, b.HomeIssueIID) })
	return out
}

// pilotRelease is what the pilot sees of a release record of its milestone
// (status.autopilot.releases).
type pilotRelease struct {
	By         aiv1.ReleaseBy    `json:"by"`
	Why        string            `json:"why,omitempty"`
	AfterIssue int64             `json:"afterIssue,omitempty"`
	State      aiv1.ReleaseState `json:"state"`
	Version    string            `json:"version,omitempty"`
	Final      bool              `json:"final,omitempty"`
}

func pilotReleases(recs []aiv1.ReleaseRecord) []pilotRelease {
	var out []pilotRelease
	for _, r := range recs {
		out = append(out, pilotRelease{By: r.By, Why: r.Why, AfterIssue: r.AfterIssue, State: r.State, Version: r.Version, Final: r.Final})
	}
	return out
}

// planWithoutBriefs is a copy of plan without the issues' goals and
// acceptance points: they are for the Desk and stay out of the pilot's
// prompts and tools.
func planWithoutBriefs(plan []aiv1.PlannedIssue) []aiv1.PlannedIssue {
	plan = slices.Clone(plan)
	for i := range plan {
		plan[i].Brief = nil
	}
	return plan
}

// pilotState renders the milestone's state as JSON: the spec, autopilot,
// the issues with their tasks, the default branch's health and the last
// comments of the tracking issue.
// It also returns the state proposals are made on (aiv1.PilotState) and the
// events' problem facts.
func (r *Runner) pilotState(ctx context.Context, gl gitlab.API, task *aiv1.AgentTask, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec) (string, stateFunc, factsFunc, error) {
	glProject := spec.GitLab.Project
	m, err := gl.GetMilestone(ctx, glProject, task.Spec.Milestone.ID)
	if err != nil {
		return "", nil, nil, fmt.Errorf("getting milestone: %w", err)
	}
	issues, err := gl.ListIssues(ctx, glProject, gitlab.ListIssuesOptions{Milestone: m.Title, State: "all"})
	if err != nil {
		return "", nil, nil, fmt.Errorf("listing milestone issues: %w", err)
	}
	var tasks aiv1.AgentTaskList
	if err := r.K8s.List(ctx, &tasks, client.InNamespace(r.Namespace), client.MatchingLabels{labelProject: project.Name}); err != nil {
		return "", nil, nil, fmt.Errorf("listing tasks: %w", err)
	}
	var specTask *aiv1.AgentTask
	var v struct {
		Milestone  string                 `json:"milestone"`
		Spec       string                 `json:"spec"`
		Plan       []aiv1.PlannedIssue    `json:"plan,omitempty"`
		Autopilot  *aiv1.AutopilotStatus  `json:"autopilot,omitempty"`
		Releases   []pilotRelease         `json:"releases,omitempty"`
		PauseExits []aiv1.PauseExit       `json:"pauseExits,omitempty"`
		Issues     []pilotIssue           `json:"issues"`
		Companions []pilotCompanion       `json:"companions,omitempty"`
		Others     []string               `json:"otherMilestones,omitempty"`
		MainHealth *aiv1.MainHealthStatus `json:"mainHealth,omitempty"`
		Comments   []string               `json:"trackingIssueComments,omitempty"`
		Proposals  []aiv1.PilotProposal   `json:"openProposals,omitempty"`
		Rules      []rules.Rule           `json:"rules,omitempty"`
		Engines    pilotEngines           `json:"engines"`
	}
	v.Milestone, v.Spec, v.MainHealth = m.Title, rules.Spec(m.Description, spec.Workflow.CommandPrefix), project.Status.MainHealth
	v.Rules = rules.Parse(rules.Lines(m.Description, spec.Workflow.CommandPrefix))
	v.Engines = enginesOf(project, spec, r.now())
	byIID := map[int64]*aiv1.AgentTask{}
	for i := range tasks.Items {
		t := &tasks.Items[i]
		switch {
		case t.Spec.Milestone == nil || t.Spec.Milestone.IID != m.IID:
		case t.Spec.Type == aiv1.TaskTypeSpec:
			v.Plan, v.Autopilot, specTask = planWithoutBriefs(t.Status.Plan), t.Status.Autopilot, t
		case t.Spec.Type == aiv1.TaskTypeImplement && t.Spec.Issue != nil:
			byIID[t.Spec.Issue.IID] = t
		}
	}
	if ap := v.Autopilot; ap != nil {
		if ap.Phase == aiv1.AutopilotPaused {
			v.PauseExits = aiv1.PauseExits(ap.PauseKind) // the ways out of the pause
		}
		// The release records once, in their short form.
		v.Releases = pilotReleases(ap.Releases)
		short := *ap
		short.Releases = nil
		v.Autopilot = &short
	}
	open, known := map[int64]bool{}, map[int64]problem.IssueFacts{}
	for _, is := range issues {
		pi := pilotIssue{IID: is.IID, Title: is.Title, State: is.State, Labels: is.Labels}
		if t := byIID[is.IID]; t != nil {
			pi.LastResult, pi.Summary, pi.CI, pi.Blocked = t.Status.Run.LastResult, textutil.Truncate(t.Status.Run.Summary, 500), t.Status.CI.WithoutJobs(), t.Status.Blocked
			pi.Checkpoint, pi.Running = t.Status.Run.Checkpoint, runningOf(t, spec, is.Labels)
		}
		v.Issues = append(v.Issues, pi)
		open[is.IID], known[is.IID] = is.State == "opened", problem.IssueFacts{IID: is.IID, Title: is.Title, URL: is.WebURL, Labels: is.Labels}
	}
	v.Companions = pilotCompanions(project, byIID, m.IID)
	var items []aiv1.AutopilotItem
	if v.Autopilot != nil {
		items = v.Autopilot.Items
	}
	v.Others = r.references(ctx, gl, glProject, m, issues, items)
	if v.Comments, err = trackingComments(ctx, gl, glProject, task); err != nil {
		return "", nil, nil, err
	}
	if ps := task.Status.Pilot; ps != nil {
		v.Proposals = ps.Proposals
	}
	b, err := json.MarshalIndent(v, "", "  ")
	stateOf := func(a []aiv1.PilotAction) string {
		if specTask == nil {
			return ""
		}
		return aiv1.PilotState(specTask, byIID, a)
	}
	factsOf := func(e aiv1.PilotEvent) string {
		iid := e.IssueIID
		if iid == 0 && (strings.HasPrefix(e.Key, "pause-") || aiv1.StalledEvent(e)) {
			iid = aiv1.ProblemIssue(v.Autopilot) // a pause over one held issue is its problem
		}
		is, ok := known[iid]
		if !ok {
			return ""
		}
		fb, _ := json.MarshalIndent(problem.Build(is, byIID[iid], v.Plan, open), "", "  ")
		return string(fb)
	}
	return string(b), stateOf, factsOf, err
}

// trackingComments are the last pilotComments comments of the pilot's
// tracking issue that are not system notes, none without one.
func trackingComments(ctx context.Context, gl gitlab.API, glProject string, task *aiv1.AgentTask) ([]string, error) {
	if task.Spec.Issue == nil {
		return nil, nil
	}
	notes, err := gl.ListIssueNotes(ctx, glProject, task.Spec.Issue.IID)
	if err != nil {
		return nil, fmt.Errorf("listing notes of the tracking issue #%d: %w", task.Spec.Issue.IID, err)
	}
	var out []string
	for _, n := range notes[max(0, len(notes)-pilotComments):] {
		if !n.System {
			out = append(out, "@"+n.Author.Username+": "+textutil.Truncate(n.Body, 1000))
		}
	}
	return out, nil
}

// factsFunc is the problem facts (problem.Facts) of an event's issue as
// JSON: its own, or for a pause without one the single held issue's; "" for
// none or an issue outside the milestone.
type factsFunc func(aiv1.PilotEvent) string

// pilotEngines is what the pilot knows about the engines: the usage limits
// in force and, per role and profile, where it runs and its fallback, so a
// pause over a limited engine is not called hopeless when a fallback runs.
type pilotEngines struct {
	UsageLimits []pilotLimit         `json:"usageLimits,omitempty"`
	Roles       map[string]pilotRole `json:"roles"`
	// Profiles are the project's tiers in order, lowest first: a setTier
	// proposes one of them.
	Profiles []pilotProfile `json:"profiles,omitempty"`
}

type pilotProfile struct {
	Name   string `json:"name"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

type pilotLimit struct {
	Engine aiv1.Engine `json:"engine"`
	Until  metav1.Time `json:"until"`
}

type pilotRole struct {
	Engine   aiv1.Engine        `json:"engine"`
	Model    string             `json:"model,omitempty"`
	Fallback *aiv1.RoleFallback `json:"fallback,omitempty"`
}

func enginesOf(project *aiv1.AgentProject, spec aiv1.AgentProjectSpec, now time.Time) pilotEngines {
	e := pilotEngines{Roles: map[string]pilotRole{}}
	for _, l := range project.Status.UsageLimits {
		if l.Until.After(now) {
			e.UsageLimits = append(e.UsageLimits, pilotLimit{Engine: l.Engine, Until: l.Until})
		}
	}
	role := func(r aiv1.RoleSpec) pilotRole {
		return pilotRole{Engine: r.Engine, Model: r.Model, Fallback: r.Fallback}
	}
	e.Roles["spec"], e.Roles["implement"], e.Roles["review"] = role(spec.Agents.Spec.RoleSpec), role(spec.Agents.Implement.RoleSpec), role(spec.Agents.Review.RoleSpec)
	for _, p := range spec.Agents.Profiles {
		e.Roles["profile "+p.Name] = role(p.RoleSpec)
		e.Profiles = append(e.Profiles, pilotProfile{Name: p.Name, Model: p.Model, Effort: p.Effort})
	}
	return e
}

// pilotComments is how many of the tracking issue's last comments the pilot
// sees.
const pilotComments = 20

// pilotAddressed reports whether a human's comment is addressed to the
// pilot, or a comment of the bot is the pilot's or the operator's answer
// (they start with 🧭). A project without GitLab input takes no "/agent"
// comment either: the operator answered them with the Desk.
func pilotAddressed(project *aiv1.AgentProject, spec aiv1.AgentProjectSpec) func(gitlab.Note) bool {
	bot := ""
	if *spec.Pilot.Mention {
		bot = project.Status.BotUsername
	}
	desk := !spec.Workflow.Takes(aiv1.InputGitLab)
	return func(n gitlab.Note) bool {
		if n.Author.ID == project.Status.BotUserID {
			return strings.HasPrefix(n.Body, "🧭 ")
		}
		if _, ok := command.Pilot(n.Body, spec.Workflow.CommandPrefix, ""); ok && desk {
			return true
		}
		_, ok := command.Pilot(n.Body, spec.Workflow.PilotPrefix, bot)
		return ok
	}
}

// withoutPilot drops the conversation with the pilot from an issue's
// comments: it is no input for the implementer.
func (r *Runner) withoutPilot(notes []gitlab.Note) []gitlab.Note {
	if r.pilot == nil {
		return notes
	}
	return slices.DeleteFunc(notes, r.pilot)
}

// stateFunc is aiv1.PilotState of the state the pilot read; nil when it
// could not read it.
type stateFunc func([]aiv1.PilotAction) string

// maxProposed bounds the proposals that wait for the operator.
const maxProposed = 10

// propose records the pilot's proposal in status.pilot.proposed with the
// state it was made on; the operator checks it, posts it on the tracking
// issue and runs it once an owner accepts it. The runner executes nothing.
// A milestone without owners, whom nobody could accept it from, or a state
// it could not read get none.
// source names the message or event it answers: a run started again does
// not propose it twice.
// trigger is the issue it answers (0: the milestone), why the
// classification and evidence or the message, for the audit comment;
// quiet says the run did not mention the owners.
func (r *Runner) propose(ctx context.Context, task *aiv1.AgentTask, p *ProposalAnswer, stateOf stateFunc, source string, trigger int64, why string, quiet bool) error {
	if p == nil || len(p.Actions) == 0 || len(task.Spec.Owners) == 0 || stateOf == nil {
		return nil
	}
	prop := aiv1.PilotProposal{Summary: textutil.Truncate(p.Summary, 500), Source: source, Trigger: trigger, Why: textutil.Truncate(why, 1000), Quiet: quiet}
	prop.Actions = pilotActions(p.Actions)
	if prop.State = stateOf(prop.Actions); prop.State == "" {
		return nil
	}
	return r.recordProposal(ctx, task, prop)
}

// pilotActions are the first 5 of the model's actions, cut to the
// operator's bounds.
func pilotActions(actions []ProposalAction) []aiv1.PilotAction {
	var out []aiv1.PilotAction
	for _, a := range actions[:min(len(actions), 5)] {
		out = append(out, aiv1.PilotAction{Tool: textutil.Truncate(a.Tool, 40), IssueIID: a.Issue, Kind: textutil.Truncate(a.Kind, 40),
			Note: textutil.Truncate(a.Note, 2000), Title: textutil.Truncate(a.Title, 200), Decision: textutil.Truncate(a.Decision, 40), Rule: textutil.Truncate(a.Rule, 10), Spec: a.Spec,
			PipelineID: a.Pipeline, Profile: textutil.Truncate(a.Profile, 100), Version: textutil.Truncate(a.Version, 20), On: a.On, Blocks: a.Blocks[:min(len(a.Blocks), 10)]})
	}
	return out
}

// recordProposal appends prop to status.pilot.proposed, once per source.
func (r *Runner) recordProposal(ctx context.Context, task *aiv1.AgentTask, prop aiv1.PilotProposal) error {
	source := prop.Source
	// Optimistic: the operator takes proposals out concurrently.
	return r.writeFailed(ctx, task, "recordProposal", retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var t aiv1.AgentTask
		if err := r.K8s.Get(ctx, client.ObjectKeyFromObject(task), &t); err != nil {
			return err
		}
		orig := t.DeepCopy()
		if t.Status.Pilot == nil {
			t.Status.Pilot = &aiv1.PilotStatus{}
		}
		ps := t.Status.Pilot
		if slices.ContainsFunc(slices.Concat(ps.Proposed, ps.Proposals, ps.Accepted), func(q aiv1.PilotProposal) bool { return q.Source == source }) {
			return nil
		}
		if len(ps.Proposed) >= maxProposed {
			return fmt.Errorf("%d proposals wait for the operator already", maxProposed)
		}
		t.Status.Pilot.Proposed = append(t.Status.Pilot.Proposed, prop)
		return r.K8s.Status().Patch(ctx, &t, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
	}))
}

// recordReleaseDecision appends the pilot's release decision a to
// status.pilot.releaseDecisions with the next Seq, once per source, and
// keeps the newest MaxPilotReleaseDecisions. The operator validates and
// applies it; the runner executes nothing. The reason is cut to its first
// line (releaseDecision's rule).
func (r *Runner) recordReleaseDecision(ctx context.Context, task *aiv1.AgentTask, a *ReleaseAnswer, source string) error {
	if a == nil {
		return nil
	}
	_, why := releaseDecision(PlannedItem{Release: true, ReleaseWhy: a.Why})
	d := aiv1.PilotReleaseDecision{IssueIID: a.Issue, Release: a.Release, Why: why, Source: source, At: metav1.NewTime(r.now())}
	return r.writeFailed(ctx, task, "recordReleaseDecision", retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var t aiv1.AgentTask
		if err := r.K8s.Get(ctx, client.ObjectKeyFromObject(task), &t); err != nil {
			return err
		}
		orig := t.DeepCopy()
		if t.Status.Pilot == nil {
			t.Status.Pilot = &aiv1.PilotStatus{}
		}
		ps := t.Status.Pilot
		if slices.ContainsFunc(ps.ReleaseDecisions, func(q aiv1.PilotReleaseDecision) bool { return q.Source == source }) {
			return nil
		}
		d.Seq = 1
		if n := len(ps.ReleaseDecisions); n > 0 {
			d.Seq = ps.ReleaseDecisions[n-1].Seq + 1
		}
		ps.ReleaseDecisions = append(ps.ReleaseDecisions, d)
		if n := len(ps.ReleaseDecisions); n > aiv1.MaxPilotReleaseDecisions {
			ps.ReleaseDecisions = ps.ReleaseDecisions[n-aiv1.MaxPilotReleaseDecisions:]
		}
		return r.K8s.Status().Patch(ctx, &t, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
	}))
}

// writeFailed reports a status write of the pilot that the API server
// rejected (writefail) and returns err.
func (r *Runner) writeFailed(ctx context.Context, task *aiv1.AgentTask, source string, err error) error {
	if !writefail.Rejected(err) {
		return err
	}
	var gl gitlab.API
	if r.NewGitLab != nil {
		gl = r.guardedGitLab(r.projectSpec, task)
	}
	if rerr := writefail.Report(ctx, r.K8s, gl, r.projectSpec.GitLab.Project, task, writefail.Tracking(task), "runner/"+source, err); rerr != nil {
		r.log().Error(rerr, "reporting a rejected status write", "source", source)
	}
	return err
}

// patchPilot applies set to the task's status.pilot (created if missing)
// with an optimistic-lock status patch, retried on conflict.
func (r *Runner) patchPilot(ctx context.Context, task *aiv1.AgentTask, source string, set func(*aiv1.PilotStatus)) error {
	return r.writeFailed(ctx, task, source, retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var t aiv1.AgentTask
		if err := r.K8s.Get(ctx, client.ObjectKeyFromObject(task), &t); err != nil {
			return err
		}
		orig := t.DeepCopy()
		if t.Status.Pilot == nil {
			t.Status.Pilot = &aiv1.PilotStatus{}
		}
		set(t.Status.Pilot)
		return r.K8s.Status().Patch(ctx, &t, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
	}))
}

// followsOn says what becomes of the pilot's proposal: a pilot that
// manages runs its counted tools itself, within its tries.
func followsOn(spec aiv1.AgentProjectSpec, task *aiv1.AgentTask) string {
	if spec.Pilot.AutonomyOf(task) == aiv1.PilotManaged {
		return fmt.Sprintf("_The pilot runs it within its tries, with an audit comment on #%d, or proposes it there._", task.Spec.Issue.IID)
	}
	return fmt.Sprintf("_The proposal follows on #%d as a prompt; an owner answers it in the Desk._", task.Spec.Issue.IID)
}

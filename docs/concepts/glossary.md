# Glossary

The terms the docs use, in alphabetical order. Other pages link a term here
the first time they use it. Each entry links the page that explains it.

### Agent container

The container in each pod that runs the agent CLI and the model's commands. It holds the model credentials and the checkout, but no GitLab token and no cluster credentials. See [Security](security.md#two-containers-per-pod).

### AgentProject

The Kubernetes resource you write once per GitLab project: which project, which tokens, which models, how many runs at a time. Its fields are in the [AgentProject reference](../reference/agentproject.md).

### API credit

A prepaid amount an [engine](#engine)'s credential gets each month, such as the $100 of Claude API credit of a plan. See [Use a monthly API credit](../guides/budgets-and-spend.md#use-a-monthly-api-credit).

### Area

A named part of a project, such as "Billing", that a plan can be about. A project lists its areas in `.ai-operator/areas.yaml`, and New plan offers them in the *Area* field. Not the same as the Desk sections you may see. See [Areas file](../reference/areas-file.md).

### Arm

One variant of an [experiment](#experiment): a name and the implementer
settings it changes, such as a fresh session per step, a lower effort or a
[profile](#profile). An issue keeps its arm for every run. See [Cost levers](../guides/cost-levers.md#how-issues-get-their-arm).

### Assessment

The verdict on one [dependency update](#dependency-update) for one head, with three answers, posted on its merge request. See [Dependency updates](../guides/dependency-updates.md#the-verdicts).

### Autopilot

A milestone with `/agent autopilot` in its description runs end to end: planned, implemented, reviewed and merged issue by issue, with the [pilot](#pilot) handling what goes wrong. See [How it works](how-it-works.md#from-spec-to-merged-work) and [Run a milestone on autopilot](../guides/autopilot.md).

### Budget

A spending cap in US dollars for an issue or a milestone (`/agent budget <usd>`). When it is spent, autopilot pauses and asks an owner; see [Budgets and spend](../guides/budgets-and-spend.md).

### Case

A problem or question that stopped the work, as the operator records it: the cause, what was done about it, the hint, and whether it worked. The [pilot](#pilot) and [lessons](#lesson) learn from cases. See [When you are needed](../guides/when-you-are-needed.md#what-is-kept-and-how-it-is-used).

### Cockpit

The main view of a milestone, a project and the Overview in the [Desk](#desk). A milestone's Cockpit reads from the top: the message box to its [pilot](#pilot), the latest exchange with it, what [needs you](#needs-you), then the feed of steps, newest first: one line each, naming who acted, with a state badge. Merges, milestone state changes and [decisions](#decision) are steps of their own; its steps group what belongs together: an issue's [round](#round), a release, a pause and a milestone's finish, each opening to one line per part (not on the Overview, which folds per project). [Now & next](#now--next) sits beside it. See [The Cockpit](../guides/steer-from-the-desk.md#the-cockpit).

### Companion repository

Another GitLab project an issue may change in the same run, such as an infrastructure repository. The cluster allows it with the chart value `crossRepo.allowedProjects` (minus `crossRepo.neverProjects`), and the planner or an owner gives it to an issue with a label `agent-repo:<project>`. An issue can have several, each with its own merge request. See [Cross-repo changes](../guides/cross-repo-changes.md).

### Decision

A choice an agent made and recorded on the issue, with why and the alternatives it rejected, under an ID such as `D42-3` (or `D42-P1` for the planner's). You can [revisit](#revisit) any of them. The Desk's *Decisions* panel shows them; see [Read and revisit decisions](../guides/decisions.md) and [How it works](how-it-works.md#from-spec-to-merged-work).

### Dependency update

An open Renovate merge request of the project itself that the operator [assesses](#assessment). See [Dependency updates](../guides/dependency-updates.md#what-counts-as-a-renovate-merge-request).

### Describer

The agent that writes and updates a merge request's description after each push that changed the diff. See [Roles](roles.md#describer).

### Desk

The web UI where you steer: ask the [pilot](#pilot), chat with an agent,
answer [prompts](#prompt), revisit decisions, and watch runs, CI and costs.
See [How it works](how-it-works.md#steering-it) and the guides
[The Desk](../guides/desk.md) and [Steer from the Desk](../guides/steer-from-the-desk.md).

### Dormant project

A project that a [project set](#project-set) matches but that has no work: no
milestone with the spec marker, no ready issue and no task. It has no
[set child](#set-child), or loses it after `dormantAfter`. See
[Project sets](../guides/project-sets.md#active-and-dormant).

### Engine

The coding agent CLI a role runs on: Claude Code on a subscription (`claude`)
or an API key (`claude-api`), or Cursor (`cursor`). See [Roles](roles.md).

### Experiment

Two to four [arms](#arm) of implementer settings that a project tries side
by side, set in `agents.implement.experiment`. Each issue runs on one arm,
and the Desk's Metrics page compares the arms' cost per written line. See
[Cost levers](../guides/cost-levers.md).

### Hand-over

The moment the operator and its [pilot](#pilot) cannot get further with a
problem and ask the [owners](#owner), once: one comment with a mention, one
Inbox item, one notification. See [When you are needed](../guides/when-you-are-needed.md#when-you-hear).

### Hold

A problem of one issue, such as red CI, holds only that issue when the
parallel limit is above 1. If every running issue is held and nothing can
start, the milestone [pauses](#pause) as `stuck`. A hold ends when the cause is gone, or with `/agent resume #N`; see [When autopilot pauses](../guides/pauses.md#pause-or-hold).

### Implementer

The agent that writes the code for one issue, in steps on a draft merge request. See [Roles](roles.md#implementer).

### Job

One agent run that another app starts through the [jobs API](../reference/jobs-api.md): a prompt and the app's own tools, in its own pod, without a repository. In the cluster it is an [`AgentJob`](../reference/agentjob.md). See [Run jobs from your app](../guides/run-jobs-from-your-app.md).

### Job client

An app that may start [jobs](#job), registered in the chart values `jobs.clients` with its login and its limits. It sees only its own jobs. See the [chart README](../../charts/ai-operator/README.md#jobs-of-other-apps).

### Landing lane

On an autopilot milestone, merge requests that passed the
[merge gate](#merge-gate) land one at a time: rebased when needed, checked
by CI on that head and merged, in the order they became ready. See
[Several issues at once](../guides/autopilot.md#several-issues-at-once).

### Lesson

A small change to a prompt or a house rule that the weekly lessons run proposes, with evidence from several milestones. An [owner](#owner) accepts or dismisses it in the [Desk](#desk), which then counts whether the problem came back. See [Lessons](../guides/lessons.md).

### Loose issues queue

A project queue for open issues without a milestone. Owners take issues in
the Desk or with `/agent take #N`, and the operator merges them through the
[merge gate](#merge-gate). See [Loose issues](../guides/loose-issues.md).

### Marker line

A line in a milestone description that starts with `/agent`, such as
`/agent spec` or `/agent budget <usd>`. See
[Write a milestone](../guides/write-a-milestone.md#marker-lines) and
[Commands](../reference/commands.md#in-the-milestone-description).

### Merge gate

The rule autopilot merges by: CI green, the review clean, the last run
succeeded, and the merge request's head is the one that was checked. A
model never decides to merge. See [The merge gate](../guides/autopilot.md#the-merge-gate).

### Merged lines

The lines an issue's merge requests merged, its [companions'](#companion-repository)
included, split into production, tests, docs and generated files. They
measure the outcome; [written lines](#written-lines) the effort. See
[Lines of code](../guides/lines-of-code.md).

### Milestone

A GitLab milestone whose description holds a [spec](#spec): the unit the operator plans, runs on [autopilot](#autopilot) and releases. See [How it works](how-it-works.md).

### Owner

A person the operator mentions and asks about a milestone, named with `/agent owners @you` (GitLab users) and `/agent owner-subjects` (Desk logins). Only owners answer [prompts](#prompt) and, with `workflow.commandsFrom: owners`, give commands. See [Security](security.md#who-may-command).

### Needs you

What waits for a milestone's owners: the [problems](#problem-thread)
[handed over](#hand-over) to them, the questions nobody else answers, and the pilot's proposals. The *Where it stands* card
under the message box of its Cockpit in the [Desk](#desk) shows them. See
[The Desk](../guides/desk.md#where-it-stands).

### Now & next

The sidebar beside a [Cockpit](#cockpit) in the [Desk](#desk): what is going on and what comes next. *Running* lists the issues an agent works on, with step and time; *Waiting* the issues that wait for CI or a review and the held ones; *Up next* the next issues; *Milestones* the milestone and the ones after it. It collapses to a rail with counts; below 1180 px a one-line strip under the header opens it. See [The Cockpit](../guides/steer-from-the-desk.md#the-cockpit).

### Pacing

How the operator, the runners and the Desk spread their GitLab calls over
GitLab's per-minute [rate limit](#rate-limit): when few requests are left,
background reads wait for the reset and the work of runs goes first. See
[How it works](how-it-works.md#gitlabs-rate-limit).

### Pause

Autopilot stops the whole milestone: nothing new starts until the pause
ends. Each pause has a kind with its ways out. Kinds such as `budget` always
pause the milestone; others, such as `ciRed`, only [hold](#hold) the issue
when the parallel limit is above 1. See [When autopilot pauses](../guides/pauses.md).

### Pilot

The agent that watches a milestone, or the [loose issues queue](#loose-issues-queue)
in [rounds](#round), for you: it answers your questions, fixes what it may
on its own, asks the [owners](#owner) when it needs a decision, and writes
a milestone's [retrospective](#retrospective). See
[Roles](roles.md#pilot) and [The pilot](../guides/pilot.md).

### Plan draft

One milestone [spec](#spec) in a Desk plan, before it exists in GitLab. A
plan holds up to 5 drafts in order, and their milestones are created in
that order, so a later draft can build on an earlier one as `%draft-N`. See
[Write a milestone](../guides/write-a-milestone.md#draft-a-series-of-milestones).

### Planned

A Renovate merge request that a Desk plan links, because you started the plan with **Plan a milestone** on its Dependencies row. While planned, it is never handed to the loose issues queue, never waits for you and has no Inbox entry. Its row shows the plan, then the milestone `%N`. See [Plan a milestone](../guides/dependency-updates.md#plan-a-milestone).

### Planner

The agent that turns a milestone [spec](#spec) into [sub-issues](#sub-issue). See [Roles](roles.md#planner).

### Problem thread

One stuck issue, or the milestone's own pause, pinned in a milestone's *Cockpit*
as a chat: what is wrong and why, the [problem facts](#problem-facts), what
happened, and one place to act, with the pilot chat. See [The problem thread](../guides/pilot.md#the-problem-thread).

### Problem facts

What the operator collected about a stuck issue from task status and GitLab:
the merge request, the pipeline, the failed run, saved work and what waits on
the issue. The pilot gets the same facts. See
[The problem thread](../guides/pilot.md#the-problem-thread).

### Profile

A named implementer setup, with its own engine, model and effort, that an issue selects with an `agent-profile::<name>` label. The default profiles are the [tiers](#tier). See [Roles](roles.md#implementer).

### Project entry

One project a [project set](#project-set) names in `spec.projects`, with its own settings on top of the set's template. A named project always has a [set child](#set-child), and the set can adopt an existing AgentProject for it. See [Settings for one project](../guides/project-sets.md#settings-for-one-project) and the [reference](../reference/agentprojectset.md#specprojects).

### Project set

An `AgentProjectSet`: one resource that makes the operator work in every
project of a GitLab group that its globs match, writing a [set child](#set-child)
for each project with work. See [Project sets](../guides/project-sets.md) and
the [reference](../reference/agentprojectset.md).

### Prompt

A question to the owners with two to four options, one of them
recommended, from the operator, the pilot or an agent, under an ID such as
`Q5`. You answer it in the Desk with one click or one sentence; see
[Steer from the Desk](../guides/steer-from-the-desk.md#answer-prompts).

### Push subscription

A device's permission to get [Desk](#desk) notifications while no Desk tab
is open. It is made in the Notifications dialog, stored with your user name
and roles, and deleted when you turn notifications off, sign out or don't
open the Desk for 30 days. See [Notifications](../reference/notifications.md#push).

### Rate limit

GitLab's budget of requests per minute for one user, shared by every call
made with the bot's token. A run that GitLab limits is deferred, blocked
with `agent-blocked::gitlab`, and starts again at the reset by itself. See
[When runs go wrong](../guides/when-runs-go-wrong.md#when-gitlab-limits-a-run).

### Read gate

A rule on a role that stops it from reading big files whole, so it reads a
section or asks a subagent. See [Roles](roles.md#read-gate).

### Release point

A place in the plan after which the operator cuts a release, written into
the issue as a `**Release:**` line by the planner. The pilot can add or drop
one, and an owner can cut a release in between with `/agent release`; see
[How it works](how-it-works.md#planned-releases) and [Releases](../guides/releases.md).

### Retrospective

The pilot's last comment on a finished autopilot milestone: what was
merged, the decisions and pauses, cost and time, and numbered follow-ups you
can open as new issues. See
[The retrospective](../guides/pilot.md#the-retrospective).

### Reviewer

An agent that reads each change of the implementer: bugbot for bugs, security for security problems. See [Roles](roles.md#reviewers).

### Research

A question an agent answers on the web, once or on a schedule, as an
`AgentResearch` next to your projects. The Desk shows the result as a news
flash or a report. See [Research](../guides/research.md).

### Revisit

Asking to change a recorded [decision](#decision), in the Desk or with
`/agent revisit D42-3 <what you want instead>`. Before the merge a new run
changes the code; after the merge the operator opens a follow-up issue. See
[Decisions and Revisit](../guides/iterate-and-finish.md#decisions-and-revisit).

### Round

A stretch of the loose issues queue's [pilot](#pilot). It ends after a number of finished issues or hours; the next round starts a fresh session that knows the last one from its round note. See [Loose issues](../guides/loose-issues.md#rounds).
In a [Cockpit](#cockpit), a round is also one issue's events from one agent [run](#run) up to the next, shown as one step. See [Rounds, pairs and the finish](../guides/steer-from-the-desk.md#rounds-pairs-and-the-finish).

### Run

One piece of agent work in a [task](#task): planning, implementing with its reviews, a CI fix or a chat turn. Each has a report and a cost; see [How it works](how-it-works.md#pods-per-issue).

### Run order

The order in which a project's open [autopilot](#autopilot) milestones run.
Only the first starts new issues. New milestones join at the bottom; done
or closed ones leave. An [owner](#owner) changes it by dragging in the
[Desk](#desk) or with `/agent move`. See [Order milestones and read the timeline](../guides/milestone-order-and-timeline.md#the-queue).

### Runner

The trusted container in each pod. It holds the GitLab token, talks to
GitLab and pushes; it never runs the model's code. See
[Security](security.md#two-containers-per-pod).

### Scout

An optional subagent that searches and reads for a role on a cheap model. See [Roles](roles.md#scout-and-writer).

### Set child

An [AgentProject](#agentproject) that a [project set](#project-set) wrote for
an active project and owns. It polls through its set and goes when the
project is [dormant](#dormant-project). See
[Project sets](../guides/project-sets.md#active-and-dormant).

### Sign-off

An owner's confirmation of one version of a plan's decision in the Desk,
made by keeping it or changing it in the wizard. A decision the agent
changed on its own shows *Not signed off* until an owner keeps it. See
[Write a milestone](../guides/write-a-milestone.md#the-decisions-tab-and-sign-off).

### Spec

The description of a milestone: the goal, the requirements and the
decisions, with the [marker lines](#marker-line). The planner turns it into
issues, and each issue gets a short spec of its own. See
[Write a milestone](../guides/write-a-milestone.md).

### Stale issue

An open issue of a done [autopilot](#autopilot) milestone that the operator
closes, with a comment, when the milestone closes. It stays in the closed
milestone; reopen it and give it a new milestone if you still want it. See
[The retrospective](../guides/pilot.md#the-retrospective).

### Sub-issue

An issue the planner writes for a milestone, one per merge request, with its
short spec, acceptance criteria and dependencies. See [How it works](how-it-works.md#from-spec-to-merged-work).

### Task

What the operator keeps per piece of work: one per planned milestone for
the planner, one per issue, and one per milestone with a pilot. Each task
has its own pod and volume; see [How it works](how-it-works.md#pods-per-issue).

### Tier

One of the implementer [profiles](#profile) the planner picks per issue,
with a model and an effort: by default `fast`, `balanced`, `strong` and
`deep`. The planner picks the lowest that fits and says why; the Desk shows
it as a badge. See [Profiles](../reference/agents-and-models.md#profiles).

### Tracking issue

The issue the operator opens for an autopilot milestone (or for a pilot started with `/pilot coordinate`). It shows the queue and its state, takes commands such as `/agent pause`, and is where the pilot posts. See [The tracking issue](../guides/autopilot.md#the-tracking-issue).

### Usage cap

A percent of a `claude` usage window at which the operator holds new autonomous runs until the window resets. See [Usage cap](../reference/agents-and-models.md#usage-cap).

### Watchdog

The operator's check for runs that hang: no pod output for a long time, a
command that never ends, or a pod that cannot start. The pilot or an owner (*Restart run* in the Desk) restarts the run, which leaves a note on the issue; see [How it works](how-it-works.md#when-something-goes-wrong)
and the [`stalled` pause](../guides/pauses.md#stalled).

### Wave

A layer of the plan in the Desk: issues without dependencies are the first
wave, each later wave depends on an earlier one. Waves are for reading only;
an issue starts as soon as its own dependencies are merged.

### Web subagent

The subagent named `web` that the planner and the Desk plan chat get when `agents.spec.webResearch` is set. Its only tools are web search and opening pages, and it sees only the question it is asked. See [Web research](../guides/web-research.md) and [Security](security.md#web-research-for-the-planner).

### Writer

An optional subagent that writes boilerplate, such as tests that follow an existing file, for a role. See [Roles](roles.md#scout-and-writer).

### Written lines

The lines the [implementer](#implementer) calls wrote: every step commit, rewrites and fix rounds included, every file counted. They measure the effort; [merged lines](#merged-lines) measure the outcome. See [Lines of code](../guides/lines-of-code.md).

## Next

- [How it works](how-it-works.md): the terms in context, from spec to release.
- [Roles](roles.md): the agents behind the terms.

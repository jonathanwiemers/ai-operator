# The Desk

The [Desk](../concepts/glossary.md#desk) is the web UI where you steer ai-operator. You see what needs you, follow every [milestone](../concepts/glossary.md#milestone) and
[task](../concepts/glossary.md#task), and act on them: answer prompts, talk to the [pilot](../concepts/glossary.md#pilot), tell a running agent something, resume a pause. This page
shows how you get in, who sees what, and what each view shows. What you do is in [Steer from the Desk](steer-from-the-desk.md); to turn the Desk on, see
[Turn on the Desk](../getting-started/turn-on-the-desk.md).

## Log in

Open the Desk's address and sign in at your identity provider. The Desk opens on *Overview*; the [account menu](#the-account-menu) shows your roles. Your login
renews itself while you use it, and your roles are read again each time: a
role you lose is gone within minutes. If the login ends while a page is open,
the Desk signs you in again and puts back text you had not sent yet.

## Who sees what

Nobody sees anything unless an access rule grants it. You write the rules
in the chart values, under `ui.authorization.rules`. A rule matches a user
who has **any** of its `roles`; `"*"` matches every logged-in user. A user
sees what all matching rules grant together.

```yaml
ui:
  authorization:
    rules:
      - roles: [ai-operator-admin]      # every project, every grant
        transcript: true
        steer: true
        conversation: true
        chat: true
      - roles: [shop-devs]
        projects: ["agents/shop"]       # streams, boards and tasks only
```

- **`projects`** are `namespace/name` patterns with `*` and `?`; `*` does not
  cross the `/`. Without `projects` the rule grants every project. Seeing a
  project means seeing all its tasks, with each issue's title, goal and
  acceptance points and what its merge request changes. That holds for a
  confidential issue too, also for people who cannot open it on GitLab. A
  project you may not see does not exist for you in the Desk.
- **`chat: true`** lets you message the pilot in the Desk, answer
  [prompts](../concepts/glossary.md#prompt), and use the buttons on pause
  cards and in the queue. It needs the chat writer login (`ui.chat.writerSecret`),
  and a project with `agents.chat: false` takes no task messages; plans work there. Who may chat is decided by this
  grant, not by GitLab membership.
- **`steer: true`** lets you write GitLab comments from the Desk, in your
  own name (see [GitLab comments](steer-from-the-desk.md#gitlab-comments-from-the-desk)).
  GitLab's own permissions apply on top. It also lets
  [owners](../concepts/glossary.md#owner) plan milestones, read a task's
  logs and turn leftovers into a follow-up milestone.
- **`conversation: true`** shows the text of GitLab comments in the streams
  and of Desk chat messages. These are readable without access to the
  GitLab project, so they are a grant of their own. Without it a comment
  shows as who commented where, with a link.
- **`transcript: true`** shows the live transcripts of runs and the command a
  run is in. They can quote code, issue text and CI logs.

Answering a milestone's prompts and the owner-only buttons (such as
*Move to top*, *Merge anyway*, *Revisit* and *Restart run*) also need your Desk user name on the milestone's
`/agent owner-subjects` line (see [Owners and pings](owners-and-pings.md)).

A user whose roles match no rule sees *No projects* in the rail. The roles
under your user name help you fix the role mapping.

To read the user name and the roles from your provider's login token, and to
grant the *Research* section, see [Desk access](desk-access.md).

## Find your way

- **The rail** on the left starts with [New plan](write-a-milestone.md#draft-it-in-the-desk)
  (with Desk chat; an icon when collapsed), then *Inbox*, [*Map*](live-map.md) (everything that runs, on one page you zoom into), *Overview*, *Metrics* (cost, speed and quality across
  projects, see [The Metrics page](metrics-page.md); old `/costs` links open it), *Plans*, [*Jobs*](run-jobs-from-your-app.md#see-the-jobs-in-the-desk) of other apps when one is registered, your projects
  (running first, then by last activity; sets the same; each with [what it is doing](#what-each-project-is-doing), its milestone's progress and a needs-you count),
  the researches, and how much of each [engine's](../concepts/glossary.md#engine) usage window is used, with
  when it resets (*resets 14:05*, *resets Tue 09:00*, or *reset* once past). It ends in the
  [account menu](#the-account-menu).
- **Breadcrumbs** lead back up from pages below the top level: *Overview* ›
  project › milestone › issue, *Plans* › project › plan, *Dependencies* › project › merge request; on a phone the first crumb leads back.
- **Search**: ⌘K (macOS) or Ctrl+K opens the search from anywhere. It finds
  projects, milestones, issues, merge requests, the figures of the Metrics page, and pages such as the
  Inbox, *Plans* or *Plan milestone*, which opens the project's *Plans* tab.
- **Live**: every page updates by itself.
- **Pages** share one header (status, title, main button, ⋯ menu, cost and
  counts) and one row of tabs. On a touch screen, swipe the content sideways
  to the next or previous tab. A tab's switches, filters and search sit on top.

### The account menu

The button with your name and the live dot at the bottom of the rail opens
it (on a phone, tap *Projects* in the bottom bar first). It has your login,
roles and how long the login lasts; **Appearance** (*Light*, *Dark* or
*Auto*); **Notifications**; the operator's version, with a note when an update
is rolling out or *2026.11.6 released, not running here yet*; **Reload Desk**,
which loads the page again (a Desk on the home screen has no reload button);
and **Sign out** (not shown without login).

When the cluster runs another version than your open page, a banner says
*Desk 2026.11.5 is running* with **Reload**, within 5 minutes, or seconds after
you bring the Desk back. Reload keeps text you did not send; Close hides the
banner until the cluster runs yet another version.

## What each project is doing

One line per project says what is going on, such as *Working on #1343 for 1h 52m*.
It is the same in the sidebar, on the Overview's cards and in the header of the project and its milestones. An issue or a milestone where something goes on has the same words and colours in the *In progress* table, the issues table with its lanes and *Board*, the loose issues queue, *Now & next*, the issue page and the [map](live-map.md): a badge, and one line that says what and for how long. The line leads to the task, or to where you answer.
With several runs it describes the one that needs attention most. When several states apply, the first one counts:

| State | Colour | Meaning | Do you have to act? |
| --- | --- | --- | --- |
| **Needs you: 2** | Orange, and nothing else is | Items in your [Inbox](#inbox) wait for an owner. | Yes, answer them. |
| **Overdue** | Red | A run is stalled: a command passed its limit, or the agent went silent. | Mostly not: the line says what the [pilot](pilot.md) does. Without one it says *restart it on the task page*. |
| **Slow** | Purple | One command runs for more than 10 minutes. | No. |
| **Working** | Purple | An agent works on an issue or a plan. | No. |
| **In CI** | Purple | The agent has pushed, and the pipeline runs. Also a held issue once its [fix is in CI](pauses.md#pause-or-hold), and a milestone that only waits for it. | No. |
| **Waiting** | Grey | Nothing runs; the line says why: a usage limit and until when, a pause, a held issue. | Only to lift a pause, a hold or a used budget. |
| **Failed** (issues only) | Red | The last run failed, and nothing is in your Inbox. | No: the operator or the pilot goes on with it. |
| **Idle** | Grey | Nothing to do. | No. |

Below the line, the project and milestone headers list the running issues: state, step, last sign of progress, age of the run, restarts and CI. Each opens its [task page](#a-task), which shows the command.

## Inbox

The *Inbox* lists what needs you across your projects, newest first. The
count also shows in the browser tab's title, as `(3) Desk`:

- problems [handed over](when-you-are-needed.md) to you, one row per issue,
  with what is wrong. A strip on top says how many autopilots are paused;
- prompts and questions no answer is taken for;
- tasks outside autopilot that failed or are blocked;
- [companion](../concepts/glossary.md#companion-repository) merge requests
  ready for the owners to merge;
- issues that spent 80 % of their own [budget](../concepts/glossary.md#budget);
- a status write of the pilot that the cluster refused, for a day;
- open proposals of the [lessons](lessons.md) runs, until an owner decides or they expire.
  They send no notification.

*The operator is on it (n)* below lists the problems you need not act on, with what is tried, and the questions that can wait: those the operator answers itself, with a countdown and *Answer now*, and those that recommend "Do nothing", which their row opens. They count nowhere and send no notification.

A row says first what to decide: the question, or what is wrong in one sentence. Then come the issue, what it blocks ("Blocks #1384 and #1385") and "Waiting for you for 2 h". It opens where you act: the milestone's *Cockpit* with its card open and in view, or the task page.

The *Open | Handled* switch on top changes the list. *Handled* shows up to
50 rows that closed in the last 7 days, newest first: the prompts, with who
closed them and why, and the pilot's actions. A row opens its card in the milestone's *Cockpit*;
`/inbox?view=handled` opens *Handled* directly.

*Notify me* in the Inbox header, or **Notifications** in the account menu,
picks what notifies: see [Notifications and the Desk on your phone](notifications.md).

## Overview

*Overview* (`/`) has the tabs *Projects | Timeline | Cockpit* and opens on *Projects*: one card per project. A row of counts per [state](#what-each-project-is-doing) is on top; click one to see only those projects, again to see all. A card shows the project's name, its state, a *Suspended* badge when it is, and *N need you* linking to its Cockpit. *Building now* lists the running or paused milestone with its progress and the issues running with their step and last sign of progress (*active 20s ago*), also *Loose issues*, whose title opens [their tab](loose-issues.md#read-the-loose-issues-tab); *Up next* the first three queued milestones, each with its place in the queue, and "N more"; the foot "N finishing" and "N planned without autopilot". Cards list running projects first, then by last activity; idle ones fold into one "Idle:" line in that order, and *Recently done* sits below.

The *Cockpit* tab is the [Cockpit](../concepts/glossary.md#cockpit) across all your projects:

- **Pinned**: the open items of the [Inbox](#inbox) of every project. A click opens the item's card in its milestone's Cockpit, where you answer it.
- **The feed**: [steps](#the-feed) of all projects, newest first, each with its project and milestone chip, with merges and milestone state changes.

There is no message box. The **Now & next** sidebar beside the stream has
one card per project:

- *Running*: each running issue with what it does, "#712 Working for 4m ·
  implementing · active 20s ago". A row opens the issue's thread in its milestone's
  Cockpit.
- *Waiting*: issues in CI, and held issues with the reason.
- *Up next*: the issue the project runs next.
- *Milestones*: the milestone that runs and the next one.
- *N finishing*, next to the project's name, for done milestones not yet
  closed.

Below the projects are the summary (milestones running, paused and waiting,
what needs you, spend today and in 7 days) and each project's engine usage
and limits. The sidebar collapses to a rail with the counts, as on a
milestone. On a narrow screen the one-line strip under the header, "1
running · 2 waiting · next #278", opens it.

*Timeline* (`/?tab=timeline`) shows only the
[Overview timeline](milestone-order-and-timeline.md#the-overview-timeline)
(which issue ran when, in the last 6 h, 24 h or 7 d). *Recently done* (*Show all* for more)
is a list of milestones with progress, open issues, cost (a dash when unknown), tokens
and leftovers. Old `?tab=overview` links open *Projects*; `activity` and `stream` open *Cockpit*.

## A project

![Project Cockpit: the paused milestone's Where it stands card with its remedies and open question, and the Now & next sidebar](../assets/screenshots/project-stream.webp)

A project page has the tabs *Milestones | History | Cockpit | Decisions | Metrics*, *Loose issues* after the Cockpit with the [loose issues queue](loose-issues.md) on, and *Plans* with Desk chat. It opens on *Milestones*:

- **Milestones**: a *Queue | Issues* switch. *Queue* starts with a summary line ("1 running · 3 queued · 1 finishing · 2 planned"). Then comes the *In progress* table: the [run-order queue](milestone-order-and-timeline.md#the-queue) first, numbered, which owners drag into order, then the other open milestones. *Recently done* shows the newest 5 and when each was done, with *All in History*. *Issues* shows one board per milestone, plus the issues without one (`?view=issues`).
- **History**: the [milestones that are finishing](steer-from-the-desk.md#the-queue-and-finishing), with *Close issue*, then every done milestone with when it was done, newest first, up to 200.
- **Cockpit**: the stream of all the project's milestones. On top is a [*Where it stands*](#where-it-stands) card for every milestone that waits for you, each under the milestone's name, answered there.
  *Talk to the pilot* opens that milestone's Cockpit, which has the message box; the project page has none.
  Below come a line per running issue that links to its milestone, a search, and one [feed of steps](#the-feed), newest first, each with its milestone chip.
- **Loose issues**: the [queue of issues without a milestone](loose-issues.md#read-the-loose-issues-tab) in four views: *Queue*, one list with a badge per state and what needs you on top, *Add issues*, *Done* and *Pilot*. The number on the tab counts what waits for you.
- **Decisions**: the [decisions](decisions.md) of all milestones, or of the one you pick in the *Milestone* select.
- **Metrics**: what the project's agent calls cost, with its lines of code.
- **Plans**: the project's [plans](write-a-milestone.md#draft-it-in-the-desk) and *New plan* for this project; a [plan's decisions](write-a-milestone.md#answer-the-agents-decisions) have a wizard.
  A plan page's *Sources* tab [ranks the web pages](web-research.md#see-what-the-planner-read) its research used.

The **Now & next** sidebar on the right shows what runs in all the project's milestones:
*Running* and *Waiting*, grouped by milestone, each a link to the issue's thread in its milestone's Cockpit; *Up next* of the milestone that runs first; and *Milestones*, the project's queue.
At the bottom, *History* (closed until you open it) shows the active milestone's companions and the last 30 days. Pick a day to page the Cockpit back to it; *Back to now* returns.
You can collapse the sidebar to a rail with the counts, as on a milestone. Below 1180 px the Now strip under the header opens it from the right; Escape closes it.

Old links open where their content is now: `?tab=activity` and `stream` open *Cockpit*, `?panel=queue` opens the sidebar, `?panel=decisions` the *Decisions* tab (the milestone you picked stays), and `?tab=board` and `?view=board` open *Issues* on *Milestones* (`?view=issues`).

## A milestone

A milestone page opens on *Issues*. Its tabs are *Issues | Timeline | Cockpit | Decisions | Metrics*, and *Retrospective* once written; *Timeline* (the issue timeline, full width) shows only with the research database. *Cockpit* counts what waits for you. It starts with the [message box to the pilot](#message-the-pilot), then the [*Where it stands*](#where-it-stands) card,
a search, and the [feed of steps](#the-feed), newest first.
The tab is in the address, so you can link to it; a link to a card (`#prompt-…`, `#issue-…`) without `?tab=` opens *Cockpit*.
The *Now & next* sidebar on the right shows what runs (with its [state](#what-each-project-is-doing), step and time), what waits (for CI, or held with the reason), what comes next and the next milestones. A running or waiting row opens the issue's steps in the Cockpit. *Collapse Now & next* shrinks it to a rail with the counts, and your browser keeps that choice on every page. Below 1180 px, and on the Issues tab, a one-line strip under the header ("1 running · 2 waiting · next #717") opens it from the right; Escape closes it.

Old links to the former tabs open where their content is now, and the address changes to match: `?tab=activity`, `stream`, `needs` and `pilot` open *Cockpit*, `?panel=decisions` the *Decisions* tab (`?tab=decisions`), and `?tab=board` the *Board* view of *Issues* (`?tab=issues&view=board`).

### The feed

The Cockpit is one list of **steps**, newest first. A step is one line: who acted (*You*, *Pilot*, *Operator*, *Agent* or *CI*), a short summary, the issue, a badge such as the CI result, and the time. Click the line to expand it into the full card, with links and the run log. Click the issue chip to show only that issue's steps; *#919 ×* clears it. Runs, pushes and CI rounds of one issue that follow each other fold into one step.

The feed shows 20 steps; *Show older* shows 20 more. When a step arrives while you read further down, the page stays put and *N new* jumps back to the top. Your message and the pilot's answer are one step with a state line: *Sent*, *Pilot picked it up*, *Answered*.

### Where it stands

![Milestone Cockpit: the message box to the pilot, the Where it stands card of a paused milestone with its way out and remedies, and the Now & next sidebar](../assets/screenshots/milestone-pilot.webp)

A card under the message box says in one line what the milestone does, for example `Paused · 3/4 merged · #919 needs you: CI is red on web`. When nothing needs you, it says what the milestone waits for (`#920 ready to land`, or `#1383 fixed, 9 of 12 jobs done, then #1384`). The top need follows with its buttons: the pause or hold with what is wrong, why, and the ways to fix it (*Retry*, *Skip*, *Resume*), a question with its options, or a
pilot proposal with *Accept* and *Reject*. The other needs are rows you expand; the *Cockpit* tab counts them all.
Each [problem](../concepts/glossary.md#problem-thread) has its own page (*Open its problem*, or a `#prompt-Q3` or `#problem-280` link):
the card, then the problem's **thread**, with one place to act ([The problem thread](pilot.md#the-problem-thread)).
The newest message sits right under the text box, and an answer sits above the message it answers. A late answer to an older message shows *Answer to: …* with that message's first sentence.

### Issues

![Paused milestone with its issue table, release rows and the pause banner](../assets/screenshots/milestone-issues.webp)

The milestone's state, progress and cost, then one row per issue: its
title, state, merge request, when it merged (minutes or hours ago, then the date), wall time (first run to merge), agent time,
time paused, cost, tokens, and written and merged lines (see [Lines of
code](lines-of-code.md)). An issue that shipped shows its version. A planned issue shows its
[tier](../concepts/glossary.md#tier) as a badge such as `balanced · Sonnet · high`; hover it for the planner's reason.
Between the issues sit the releases, at the point they were decided:
*Release after #N*, *Releasing…* with its pipeline, or the version with a
link to the GitLab release.

Below, a switch picks the view, kept in the address (`?view=`):

- *Timeline* shows when each issue ran, waited and was held (see
  [The issue timeline](milestone-order-and-timeline.md#the-issue-timeline)).
- *Lanes* groups the issues: *Running*, *Landing*, *Ready to land*, *Waiting*, *Held* and *Done*, with the
  [waves](../concepts/glossary.md#wave) of the plan. Each item shows its merge
  request, task and [decisions](../concepts/glossary.md#decision). Owners set
  how many issues run at a time here.
- *Board* shows the milestone's tasks in columns: *In progress*, *Needs you* (only what is in your Inbox), *CI* and *Review*.

A milestone with companion merge requests lists them under *Companions*.
Click a row to open the **issue page**: the same figures, the tier with its reason, the task while one
works on the issue, and the issue's own stream.

### Decisions

The *Decisions* tab lists every [decision](../concepts/glossary.md#decision) of the milestone's
issues as a card. It needs the history database. A link ending in `#D42-3` scrolls to that card. Each card shows the
question, the option chosen (*Chosen*), the alternatives, why, the run and a link to the comment on
GitLab. Above the cards are a search and the *All*, *Active* and *Superseded* pills.

A revisited decision shows its chain: who asked, what for, the comment or
follow-up issue, and the decision that replaced it. Owners get *Revisit* (opens the prompt in the milestone's *Cockpit*),
*Comment* (on an open issue, in your GitLab name) or a command to copy.
See [Read and revisit decisions](decisions.md).

### Message the pilot

The Cockpit starts with *Message the pilot*: the pilot's autonomy, cost and
task link, then the box. Your message shows at once as the top step of the feed, with
its state under it, and the answer lands under it. A done milestone has
no box. See [Talk to the pilot](steer-from-the-desk.md#talk-to-the-pilot).

### Retrospective

![Retrospective with what went well and what did not, cost drivers by issue and role, and numbered leftovers](../assets/screenshots/milestone-retrospective.webp)

Once the milestone is done: the pilot's [retrospective](../concepts/glossary.md#retrospective),
the cost drivers (the issues and roles that cost most), and the leftovers
with their state. Owners turn leftovers into a follow-up milestone here, see
[The retrospective](pilot.md#the-retrospective).

### Metrics

*Metrics* is the milestone's cost and
[lines](lines-of-code.md); `?tab=spend` still opens it.

### Done milestones

With the research database, a done milestone stays after its tasks are
deleted, read from history: *Issues* says *From history*, with no board and no
message box. Without the database the Desk shows only milestones with live
tasks, and no spend or per-issue figures.

## A task

A task page's header has its status (such as *Running*), the title, and a
line with the step and how long it runs, the last result and activity,
restarts, *Stalled* with the reason when the [watchdog](../concepts/glossary.md#watchdog)
sees no progress, and the cost. On the right are the merge request and
*Restart run* (owners with `chat`), the rest in ⋯. Banners below the tabs
show a block, a usage limit or an out-of-memory restart.

Below that line you see what the agent does right now, so you can tell a slow
run from a stuck one:

- **A command**, how long it runs and its own limit, such as
  `Bash go test ./...` *for 5m, limit 10m*. Without the `transcript` grant it
  says *one command for 5m, limit 10m*.
- ***Thinking***: the model works and no command runs.
- **Nothing**: the run does not report it, for example between two steps or
  with an agent image from before this feature.

***Stalled · Overdue*** means the command runs far longer than it should. You
have nothing to do: [the pilot looks at it](pauses.md#stalled) and restarts the run if
the command hangs. *Restart run* works at any time. It first names the command, how
long it runs and the CPU time it used in the last 5 minutes. A command that
still uses CPU is probably only slow, and a restart starts it over.

Its tabs, each shown when there is something in it:

- **Overview**: runs, spend, branch and last push on top, then the last
  run's summary, the agent's questions, the GitLab *Conversation*, review findings, and the pipeline
  with its fix rounds and failed jobs. A Spec task adds the plan and the
  autopilot's state. The pod, how to follow its logs, and the conditions
  close the tab. Old `?tab=details` and `?tab=chat` links open it. A task has no chat: [talk to the pilot](steer-from-the-desk.md#talk-to-the-pilot).
- **Live**: the [live transcript](#live-transcript), with the `transcript`
  grant.
- **Logs**: for owners with the `steer` grant, the last 500 lines of the
  runner's or agent's container, *Download*, and *Follow* for new lines.
- **Calls**: every agent call, with the database: per run its written lines
  and its calls with model, tokens, duration and cost; for the implementer
  the lines each call changed; a 💾 badge where a call saved a checkpoint;
  and a chart of how the session's context grew.

A task's stage follows its status the same way the operator sets the GitLab
labels; hover a badge to see why. After a push the task stays in *CI* until
the operator has seen that commit's pipeline.

### Live transcript

The *Live* tab follows the task's pod while it runs:

- the runner's steps, with their results;
- which agent runs: role, engine, model, read-only or not;
- what the agent says and thinks (thinking: claude only), and the tools it
  calls with their main argument;
- a message passed on to a running claude implementer, as a *user* line,
  once claude has taken it in;
- a subagent's work as one folded row with its name, model and tokens, which
  opens to its own lines;
- with `spec.agents.logPrompts: true` in the project, every prompt the
  agent gets (see [Agents and models](../reference/agents-and-models.md)).

The lines are what the containers logged, shown as text. A pod stops about
a minute after its run; then the tab is empty, and the run log is on the
merge request. A project in a namespace the chart does not list in
`agent.namespaces` has no transcripts.

## Research

With the research database and a research rule, the rail (and on a phone the
bottom bar) has *Research*: one row per research with its view (news flash
or report), schedule or *one-off*, last and next run, and agent. A research's
page shows its prompt, feeds and latest result: a news flash groups items by
topic, important and new ones first; a report shows its blocks in order. *Run
history* lists the stored runs with their cost. With `research: write`, *New
research* starts a one-off research. More in [Research](research.md).

## Watch progress in GitLab

The operator assigns its bot user to an issue it picks up, so GitLab lists it
as **Ongoing** (see [`workflow.assignBot`](../reference/agentproject.md#specworkflow)),
and the agent's merge requests carry the issue's milestone.

## What the login protects

The Desk runs apart from the operator, with its own account: it reads
projects, tasks and agent pod logs, and never holds the operator's GitLab
token, the agent credentials or any Secret. It changes no task itself; it
steers by comments and chat messages the operator checks, and writes to
GitLab only in your name, with your token and the `steer` grant. Agent text
is shown as text with safe markdown (no HTML, no images, `http(s)` links
only). The Desk runs over https only; your session lives in encrypted
cookies. More in [Security](../concepts/security.md#what-the-desk-login-protects).

## Next

- [Steer from the Desk](steer-from-the-desk.md): the Cockpit, the pilot, prompts, Revisit,
  pause cards, the queue and the planner.
- [Order milestones and read the timeline](milestone-order-and-timeline.md).
- [Turn on the Desk](../getting-started/turn-on-the-desk.md): set it up.
- [Desk API](../reference/desk-api.md): the same data for scripts.

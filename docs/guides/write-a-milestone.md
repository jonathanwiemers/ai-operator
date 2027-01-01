# Write a milestone

A [milestone](../concepts/glossary.md#milestone) is one feature: its
description is the [spec](../concepts/glossary.md#spec) for the whole of it,
and the [planner](../concepts/glossary.md#planner) splits it into issues,
one per merge request. This page shows how to write that spec, which
[marker lines](../concepts/glossary.md#marker-line) to add, what the planner
makes of it, and how the order of the issues is kept.

You can draft the spec with an agent in the [Desk](../concepts/glossary.md#desk),
or write it in GitLab yourself. Either way it ends up as the description of
a GitLab milestone, and that is where it lives.

## Draft it in the Desk

With Desk chat on, an owner of the project can plan a milestone with an
agent that reads the project's default branch, its milestones and its
issues:

1. Click **New plan** at the top of the rail, from any page. *New plan* on
   *Plans* and on a project's *Plans* tab opens the same page, the tab with
   its project picked.
2. Pick the project, write what you want to plan, for example "Add a CSV
   export to the Metrics page", add a title if you like, and click
   **Start plan**. The plan opens with your message first in the chat, and
   the agent answers it. Each finished turn [notifies you](notifications.md#when-a-plan-agent-answers-you) and shows the plan in your Inbox until your next message: as *Plan ready*, or as *Plan stopped* when the turn failed.
3. Go on in the chat on the left. The agent writes the draft on the right,
   and you can edit the draft yourself with *Edit* and *Save*. The next chat
   turn sees your edit.
4. Click *Create milestone*. The dialog shows the title, the final draft,
   the switches *Spec* and *Autopilot*, the `/agent` lines it adds (with the
   project's owners) and an estimate of the cost.

The operator then creates the milestone in GitLab with your GitLab login.
A plan has its own budget; the chart values are in the [chart README](../../charts/ai-operator/README.md#plan).

To show the agent a screenshot or log, [attach files](attach-files-to-a-plan.md). To see what an answer changed, and undo it, [plan on the live map](plan-on-the-live-map.md).

**Start from a Renovate merge request.** On the Dependencies page, **Plan a
milestone** in a row's menu opens this page with the project, title and first
message filled in from the assessment. The plan stays linked to the merge
request, which is then [planned](../concepts/glossary.md#planned). See
[Plan a milestone](dependency-updates.md#plan-a-milestone).

### Pick the project

The picker offers only projects you may steer; type to search it.
*Projects* lists the projects with their own
[AgentProject](../concepts/glossary.md#agentproject), set children
included. Each [project set](../concepts/glossary.md#project-set) then has
a group with its [dormant projects](../concepts/glossary.md#dormant-project),
marked *dormant, starts with the plan*. Excluded, explicit and `nameTaken`
projects are not offered.

A plan in a dormant project wakes its set, which creates the project
within seconds; until then the plan says *Waiting for the project set to
create the project*. After 10 minutes without it, the plan fails with "The
project set did not create *name*: *reason*". The project stays active
while it has a plan, see [Project sets](project-sets.md#active-and-dormant).

### Start from an area

The optional *Area* field under *Project* lists the
[areas](../concepts/glossary.md#area) the project names in its repo.
*General* is the default and has no area. Pick one, and the plan agent
reads that part first and keeps the milestone inside it; the plan page
shows an *Area: name* badge. Without the
[areas file](../reference/areas-file.md), only *General* shows. A warning
below the field names each
[broken entry](../reference/areas-file.md#when-the-file-breaks-a-rule).

### Draft a series of milestones

One plan can draft several milestones that build on each other, for
example a data model first and the page that shows it second:

1. Ask the agent: "Split this into two milestones: the API first, then the
   page." It writes two [plan drafts](../concepts/glossary.md#plan-draft),
   and the right pane shows one tab per draft.
2. In draft 2 the agent writes "builds on %draft-1" where it uses the API.
3. Click *Create milestone* on draft 1. GitLab gives it the next number,
   say %41.
4. Click *Create milestone* on draft 2. Its description now says "builds
   on %41".

A plan holds up to 5 drafts, in order. Only the agent adds drafts: ask it
in the chat. A draft the agent leaves out of its answer stays as it is.
On a tab you can edit the draft, *Remove* it, and move it left or right
with the arrow buttons. Once a draft has its milestone, its tab shows the
*%IID* badge that links to it, and the draft is read-only: you can't
edit, remove or move it any more.

The drafts are created in list order, one by one, so their milestone
numbers follow the order they build on each other:

- *Create milestone* shows only on the first draft without a milestone.
- **Create all** asks once for *Spec* and *Autopilot*, lists the drafts in
  order and creates them one after the other with the same choices. It
  stops at the first error. The dialog then shows which drafts were
  created, which one failed and why, and which stay drafts.
- On create, a `%draft-N` of a draft with a milestone becomes its `%IID`.
  One of the draft itself, of an unknown draft, or in the title is refused.

An earlier draft may name a later one. On create, the reference becomes
the later draft's title in quotes, and *Create milestone* says so first:
"Refers to later drafts: 1". When you create the later draft, the Desk
puts its `%IID` in place of the title while the earlier milestone waits
for its turn. The result lists each: "%41: filled in %42", or "%41: kept
the title (already planning)" once planning started there. "Text changed
in GitLab" means you removed the title from it. Removing a draft leaves
its title.

The plan stays open, and you can keep chatting, until every draft has its
milestone.

### Companion repositories

When the cluster allows [companion repositories](../concepts/glossary.md#companion-repository),
the plan chat sees the projects an issue may change. The agent names in
each draft the companions whose files it changes, and the draft's tab shows
them as badges, for example `jo.wiemers/infra/cluster`.

Your milestone needs no line for them: the planner gives an issue any
allowed project its change needs. *Create milestone* and **Create all** add
no repo lines. If you want the planner to see a project's files, pin it
with a line such as `/agent repo jo.wiemers/infra/cluster`: the planner then
gets its file tree, under its path limit or the top two levels. See
[Cross-repo changes](cross-repo-changes.md).

### Build on the queue

Before it writes, the agent reads the project's open milestones and the 5 newest closed ones: their goals, locked decisions, requirements, planned issues, autopilot state, place in the queue and what has merged. It writes the draft against the code as it will be when the new milestone's turn comes, because milestones run oldest first. The draft's Background gets a *Builds on* part that names each thing an earlier milestone adds and whether it is on main yet, for example:

```markdown
### Builds on

- `status.decisions`, added by %34 R2, not on main yet.
```

The agent reuses the names and decisions of queued work and does not
specify it again; it names it under Non-goals instead. When your request
overlaps a queued milestone, the agent says so and proposes to merge it
into that milestone or to narrow the draft. The same rules hold between
the drafts of one plan.

To point the agent at a milestone, name it in your message: "build on
%38". The agent reads %38 in full before it answers, also when %38 is an older closed milestone.

Type `%` in the plan chat to pick a reference from a menu. It lists the
project's open milestones in queue order, then the newest closed ones,
then the plan's drafts not created yet as `%draft-N`, each with its state.
Type on to filter by number or title, use the arrow keys to move, Enter to
insert the reference and Escape to close the menu.

### Answer the agent's decisions

The agent returns its decisions as a list, not only as prose in the draft.
Each plan decision (like a [decision](../concepts/glossary.md#decision) on
an issue) has an ID (`D1`, `D2`, …), a question, a few options, the option
the agent recommends and why. It is *open* while it is a question in the
agent's reply, and *locked* once it is in the draft's
`## Decisions (locked)` section.

On the plan page, the button reads **Answer 3 questions** while three
decisions are open, and **Review decisions** otherwise. It is in the
*Decisions* tab and in the draft's toolbar. It is for owners, and it is off
while a turn runs and once the milestone is created.

A review goes like this:

1. Click **Review decisions**. The wizard opens on the first decision that
   is open or not signed off. A phone shows it full screen.
2. Each step shows one decision. The agent's pick is preselected and marked
   *Recommended*; a decision you signed off shows your choice instead. Keep
   it, pick another option, or choose *Other* and write your own answer.
3. *Back* and *Next* stay in place at the top; the step list opens any step.
4. The last step lists every decision as *kept* or *changed*. Add text if
   you like, then click **Send**, which takes the place of *Next*.

The answers go to the agent as one chat message. The chat shows it as
"Answered 7 decisions: 5 kept, 2 changed", with the changed ones listed
and your text below. The agent's next turn updates the draft and the list.
Your picks stay in your browser until a send succeeds. If you edited the
draft since the agent's last turn, the wizard warns you and still sends; the
agent reads your edit with the answers.

If another owner sent first, the decisions changed under you. The wizard
says so and reloads them, and it keeps your picks of the decisions that did
not change. Answers in a turn that you interrupt are not applied: send them again.
When a turn fails, a red notice in the chat says why, and *Send again* sends the same message with your answers. If the plan's budget is used up, the button reads, for example, *Raise to $10 and send again*. If the decisions changed meanwhile, the wizard opens with your answers to those that did not.

### The Decisions tab and sign-off

The *Decisions* tab shows every current decision. On a phone the plan has
the tabs *Chat*, *Decisions* and *Draft*. On a wider screen the chat stays
on the left and the right pane has *Draft* and *Decisions*.

A card shows the state, the question, the options with the recommended or
chosen one marked, and why. Under it, one line says who decided and who
signed off, for example "Decided by the agent · signed off by Sam". Open
*History* on a card to see every version and each
[sign-off](../concepts/glossary.md#sign-off) with its time.

A decision gets a new version each time its title, question, options,
recommendation or state changes. These rules say who decided and who signed
off:

- You **keep** a decision: you sign off its current version. A second
  owner's keep adds a second sign-off.
- You **change** a decision and the agent applies it: you decided the new
  version and signed it off.
- The agent changes a decision on its own, for example when you ask it in
  the chat to rethink D3: the new version is decided by the agent and shows
  *Not signed off* until an owner keeps it. The wizard leads to it first.
- You change a decision and the agent does not apply it: nothing is signed
  off. The agent says why in its reply.

*Create milestone* warns "2 decisions are open or not signed off" and still
creates the milestone. The milestone's description is the draft as it is,
with no sign-off notes. The history expires with the plan's chat history.

### Find your plans

*Plans* in the rail lists the plans of every project you may see, with the
project's name. A project's *Plans* tab lists only its plans. Both show
*Drafting* first, then *Milestones created*, each last active first. A row
shows the title, the phase, the spend of the plan's budget and the last
activity.

The agent names a new plan after your first message. Once the milestone
is created, the plan takes the milestone's title and keeps it. A plan you
started with a title through the API keeps that title until then.

A plan that created a milestone links to it as *%N*, with the milestone's
state (running, waiting, paused, planned or done) and how many of its
issues are merged. When the operator does not plan that milestone, for
example because you switched *Spec* off, *%N* opens it in GitLab and the
row says *Not planned*. A plan with several drafts also shows "2 of 3
created" and links its other created milestones.

## Write it in GitLab

In GitLab, open *Plan > Milestones*, create a milestone and write the spec
into its description:

```markdown
/agent spec
/agent autopilot
/agent owners @alice
/agent owner-subjects alice@example.com

# Checkout: customers can pay with PayPal

## Goal

Customers can pay with PayPal in the new checkout.

## Requirements

- **R1** A PayPal button on the payment step starts the PayPal flow.
- **R2** A paid order shows "Paid with PayPal" on the order page.

## Constraints

- No new dependencies.
- Run `make test` before you push.
```

The planner starts within a poll interval, and the milestone shows up in
the Desk. [Your first milestone](../getting-started/first-milestone.md)
walks through what you see then.

## What a good spec says

On [autopilot](../concepts/glossary.md#autopilot) nobody answers questions
once the work starts: every gap in the spec becomes a default the agents
pick. So say what you want, what you already decided, and what is out of
scope. Write what and why, not how. Short, numbered requirements give the
planner a clear split.

A spec that works well has these sections:

| Section | What goes in |
|---------|--------------|
| Goal | What a user can do when the milestone is done. |
| Background | What exists today, so the planner does not guess. |
| Decisions | What you already decided, with the options you rejected. |
| Requirements | Numbered, one outcome each (`R1`, `R2`, …). |
| Constraints | Rules every merge request follows, such as a check to run. |
| Non-goals | What is out of scope, so no agent adds it. |
| Acceptance | How you will tell the milestone is done. |

The [`milestone-spec` skill](../../skills/milestone-spec/SKILL.md) is the
house style for these specs, with a
[template](../../skills/milestone-spec/template.md) to copy and a checklist.
A coding assistant that reads skills, such as Claude Code, can use it to
write or review a spec with you.

The Desk planner writes the project's [house rules](../reference/agentproject.md#spechouserules) into a draft's constraints. A milestone's own constraints win over them.

## Marker lines

Marker lines start with `/agent` and tell the operator what to do with the
milestone. They can stand anywhere in the description; the top is easiest
to find.

- **`/agent spec`** plans the milestone.
- **`/agent autopilot`** plans it and runs it end to end. This is the main
  way to run a milestone; see [Autopilot](autopilot.md#a-milestone-end-to-end).
- **`/agent owners @alice`** names the [owners](../concepts/glossary.md#owner)
  the operator mentions in GitLab (see
  [Owners and pings](owners-and-pings.md)).
- **`/agent owner-subjects alice@example.com`** names who may answer the
  milestone's prompts in the Desk.

More lines set a budget, the number of issues that run at once, standing
rules and [companion repositories](../concepts/glossary.md#companion-repository).
Every line is in [Commands](../reference/commands.md#in-the-milestone-description).

## What the planner makes

### One merge request per release

The planner first lists the releases your milestone needs: each step users can notice on its own, or that must be live before the next one. Then it plans one [sub-issue](../concepts/glossary.md#sub-issue), and so one merge request, for each. A milestone that ships at once is one merge request, whatever its size. It splits a release only when a part is risky and needs a review of its own, when another repository must merge first, or when your constraints set a size limit. To get smaller steps, name the releases you want under *Suggested order*.

### What an issue holds

The operator creates the issues in the milestone. Each holds a spec of its own:

- a *Goal*: what is different for users or callers afterwards;
- the part of the milestone it implements, with context and a plan;
- acceptance criteria and a test plan;
- a *Depends on* list with the issues that must be merged first (see
  [Dependencies](#dependencies));
- a **Release:** line: `after this issue: <why>` when the change is a step
  users notice or must be live before the next one, else
  `not after this issue`. A release without a reason counts as none (see
  [Planned releases](../concepts/how-it-works.md#planned-releases));
- a **Split:** line with the reason, when the issue is only a part of its release;
- *Open questions*, each with the default the agent would pick;
- the labels `ai-generated`, `agent::draft` and the [tier](../concepts/glossary.md#tier)
  the planner chose, such as `agent-profile::fast`, with a `Tier:` line near
  the end that says why.

The planner records the choices it made for each issue as [decisions](../concepts/glossary.md#decision) in a comment on that issue. On autopilot it asks no questions: its defaults show up there. You can change each of them later, see [Decisions and Revisit](iterate-and-finish.md#decisions-and-revisit).

Without autopilot, the drafts wait for you: read them, answer the open
questions and hand them over (see
[Answer and hand over](answer-and-hand-over.md)).

## Change the spec later

When you edit the spec, the planner runs again. It updates the issues that
are still drafts and leaves the others alone: issues in progress, done, or
written by hand. It keeps the release decision of an issue that is no draft
any more.

Changing `owners`, `owner-subjects`, a rule, the budget or `parallel` does
not plan again. The spec text and `repo` lines do.

The operator rewrites your spec only when an owner asked for it: the pilot's
[spec changes and rules](pilot.md#spec-changes-through-the-pilot) after
an owner's `yes`, a `parallel N` command, or a budget raise an owner picked
in a prompt.

## Screenshots and files

Files you attach to the milestone description, an issue or a comment reach
the [planner](../concepts/glossary.md#planner) and the implementer, which
copies a needed link into each issue. Only uploads of this project count; a
missing file is named in the prompt and the run goes on. Reviewers do not
see them. Limits: [Plan attachments](../reference/plan-attachments.md).

## When planning fails

If planning fails for an outside reason, such as a GitLab or network error or a lost pod, the operator plans once more, after [`lifecycle.infraRetryAfter`](../reference/lifecycle-and-ci.md#speclifecycle). Issues a failed run created stay, and the next run finds them again.

Any other failure, or a retry that fails too, waits for you: change the spec to plan again. On autopilot every planning failure is a comment on the milestone's [tracking issue](../concepts/glossary.md#tracking-issue) with the error and whether a retry follows. It mentions the owners when none does. Without autopilot, the task's status and the spec pod's log have it (see [Watch from Kubernetes](watch-from-kubernetes.md)).

## Dependencies

The planner orders the work: an issue that needs another one lists it under *Depends on*. On autopilot, issues with no dependency between them may run at the same time, so the planner keeps them off the same files. Where they would overlap, it makes one depend on the other. Conflicts that happen anyway are [resolved by the agent](while-the-agent-works.md#merge-conflicts).

The dependencies are also GitLab issue links, so the issue page and the boards show them:

- On **GitLab Premium and Ultimate**, an issue is linked as *is blocked by* the issues it depends on.
- On **GitLab Free**, blocking links do not exist. The operator uses *relates to* links, which have no direction, and the *Depends on* list stays the record of the order.

A re-plan adds links for new dependencies and removes the links it made for dependencies it dropped, on drafts only. Links you made stay, and a link of the plan you removed stays removed. The run log's `link dependencies` step says which link type was used.

**Order work yourself.** On autopilot, an *is blocked by* link you add (Premium) holds an issue back until the linked issue is closed, even if the plan does not list it, and even if the linked issue is in another project.

## Next

- [Answer and hand over](answer-and-hand-over.md): answer the planner's questions and start the work.
- [Commands](../reference/commands.md#in-the-milestone-description): every marker line.
- [Your first milestone](../getting-started/first-milestone.md): a short spec on autopilot, step by step.
- [Attach files to a plan](attach-files-to-a-plan.md): screenshots, PDFs and logs in a plan message.
- [Plans API](../reference/plans-api.md#plans): the plan endpoints, the drafts, the decisions history and the `decisions` field of the plan chat.

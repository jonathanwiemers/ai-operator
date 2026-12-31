# Loose issues

The loose issues queue runs and merges issues that have no milestone, beside
your milestones. This page shows how to turn it on, how to read its tab in the
[Desk](../concepts/glossary.md#desk), how you take issues there and on GitLab,
what to do when nothing starts, what holds an issue and what merges it, who may
act, how flaky issues join, how the queue's pilot works in rounds, and how to
switch it off.

An issue without a milestone normally stops in `agent::review`, and a human
merges it. With the [loose issues queue](../concepts/glossary.md#loose-issues-queue),
an [owner](../concepts/glossary.md#owner) takes the issues that should go
the whole way, and the operator merges each one when its pipeline is green
and its review is clean, as on an [autopilot](autopilot.md) milestone.

## Turn it on

Set `spec.looseIssues` on the [AgentProject](../reference/agentproject.md#speclooseissues):

```yaml
apiVersion: ai.wiemers.me/v1alpha1
kind: AgentProject
metadata:
  name: shop
  namespace: agents
spec:
  gitlab:
    project: acme/shop
  looseIssues:
    enabled: true
    owners: [alice, bob]
    ownerSubjects: [alice@example.com, bob]
    maxParallel: 2
```

The operator creates one [tracking issue](../concepts/glossary.md#tracking-issue)
titled `🤖 Loose issues`, without a milestone. It lists the queue by state:
pending with the position, active with the stage, held with the reason,
merged with the merge request, and left with the reason. It keeps the last
50 finished issues.

Nothing joins the queue by label. Anyone can write an issue, so your take is
the only way in.

## Read the Loose issues tab

Open the project and its **Loose issues** tab. A number on the tab counts what
waits for you: problems [handed over](when-you-are-needed.md) to you, issues
with a question for you, and the pilot's proposals. Without a number, nothing
waits for you. While loose issues run, the title *Loose issues* on the project's
card in the Overview opens the tab too.

The tab has four views, each with its own URL:

- **Queue** opens first: what happens with each issue, and what needs you. Its
  number counts the unfinished issues.
- **Add issues** has the issues you can still [hand over](#take-issues-in-the-desk).
- **Done** has what came out of the finished ones.
- **Pilot** is your [conversation with the queue's pilot](#the-queues-pilot). A
  queue without a pilot does not show it.

**The status line** beside the views is the same in all four, for example:

```text
Running. 2 of 2 slots used, both by held issues. Nothing starts until one is solved or dropped.
```

It names the state (*Running*, *Paused* or *Frozen*), the used slots out of
`maxParallel`, and [why nothing starts](#when-nothing-starts).

### What a row says

*Queue* is one list with one row per unfinished issue. The badge is its state,
and the second line says what happens. The list is sorted in this order:

| Badge | Second line | Order |
|-------|-------------|-------|
| *Needs you* | What is wrong, or the question only you can answer | Longest waiting first |
| *Left by an owner* | What is wrong. The number on the tab does not count it. | As in the queue |
| *Operator on it* | What is wrong and the pilot's try, such as "Try 2 of 3: rebase, running for 4 min"; or a question and when the operator answers it | Next to be handed over to you first |
| *Working*, *Slow*, *Overdue*, *In CI* or *Waiting* | What it does, such as "For 14m · implementing · active 20s ago", or what it waits for, such as "Usage limit until 14:40". The words and colours are [those of the whole Desk](desk.md#what-each-project-is-doing) | As in the queue |
| *Next* | "1st in line. Taken by ada, 20 min ago" | As in the queue |

Beside it are the merge request, the pipeline's state, *Live run* while a run is
going on, and since when, if that is known.

**Click a title to open its row.** Rows with a problem or a question open. You
see why it is stuck, what was tried, the ways to fix it, and when the problem is
handed over to you. A fix is a button where the Desk can do it, else a command
or steps by hand. In an *Operator on it* row you can answer a question before
the operator does. Rows that need you are open when you come to the tab. A row
that needs you later moves up but stays closed, so the page does not jump.

**The queue's own rows come first:** a pause with its reason and *Resume the
queue*, a problem of the queue itself, and each proposal of the pilot with
*Accept* and *Reject*. A pause by an owner does not count in the tab's number.

**The ⋯ menu** of an issue has **Resume** while it is held, **Drop**, and
**Merge head**, which merges the head the agent pushed. If you are not one of
the queue's `ownerSubjects`, the actions are hidden and a note names who may act.

**An empty queue** says "The queue is empty" and names the last finished issue.

### Finished issues

*Done* lists the finished issues, newest first: the merge request, *Merged* or
*Left* with the reason, and when. It shows 20; *Show older* adds more. A link
from your Inbox or an old notification to an issue that has finished since opens
*Done* at its row.

## Take issues in the Desk

1. Open **Add issues**.
2. Tick the issues in the order they should start. Each tick shows its number.
   Search narrows the list, and *Select all* ticks the ones you see.
3. Click **Hand to autopilot (n)**.

You stay on *Add issues*. A toast shows the answer and names each refused issue
with its reason; **Show queue** in it leads to what was taken. Each taken issue
gets the comment "Taken into the loose issues queue by … (position 3)." It shows
in *Queue* as *Next* and leaves this list. An issue that is already in work
becomes active at once.

Your ticks stay while you look at another view, and go when you leave the tab.
An issue in the queue is hidden here. When you search for it, it shows with the
badge *in queue* and no checkbox. Issues the queue never takes, such as
`🤖 Loose issues` itself, are not listed.

The Desk reads this list from GitLab with your account. If your account is not
connected, the view says so: click **Connect GitLab**, log in, and you come back
to it. The other views do not need your GitLab account.

## When nothing starts

The status line gives the reason, in every view. When several apply, it names the
first of this list:

| The line says | What to do |
|---------------|------------|
| "Paused. … Nothing starts while the queue is paused." | Read the first row in *Queue*: it has the reason. **Resume the queue** ends an owner's pause. |
| "Frozen … Nothing starts or merges until the default branch is green." | Wait for the fix of the default branch, or fix it. The freeze ends by itself. See [Main health](while-the-agent-works.md#main-health). |
| "2 of 2 slots used, both by held issues. Nothing starts until one is solved or dropped." | Solve a held issue with one of its fixes, or **Drop** it in its ⋯ menu. |
| "2 of 2 slots used … The next issue starts when one of these is finished." | Nothing. To run more at a time, raise `maxParallel`. |
| "No run starts until the usage window resets (14:05)." | Wait until then, or raise the [usage cap](../reference/agents-and-models.md#usage-cap). |

**A held issue keeps its slot.** With `maxParallel: 2`, two held issues stop the
whole queue. The operator may still solve them itself: look for
*Operator on it* first. If one takes too long, drop it, and the next issue starts within a
poll.

If the line gives no reason but an issue does not run, look at its
row. "No free slot" means that the project's other runs use
all of [`maxConcurrentRuns`](../reference/agentproject.md#other-spec-fields), or
that no node has room.

## Take issues on GitLab

Comment on the `🤖 Loose issues` issue. Only the queue's `owners` may command
it:

```text
/agent take #350 #421
/agent drop #421
/agent pause
/agent resume #421
```

A take names up to 20 issues. The queue refuses an issue that is closed, is
in a milestone, is a tracking issue of the operator, is the main-red issue,
or is in the queue already. One reply names every refusal. The full list of
commands is in [Commands](../reference/commands.md#on-the-loose-issues-tracking-issue).

## What runs, what holds and what merges

Issues start first taken, first started, up to `maxParallel` at a time. The
queue does not wait for a milestone, and a milestone does not wait for it.

Each issue merges through the same [merge gate](../concepts/glossary.md#merge-gate)
as a milestone's: CI green, review clean, no run pending and no foreign push.
A budget applies too: `budget.perIssueUSD` and `/agent budget` on the issue.

A problem [holds](../concepts/glossary.md#hold) only its own issue, because the
issues are unrelated. The other active issues go on. The held issue
[keeps its slot](#when-nothing-starts), so with `maxParallel: 1` nothing new
starts until it is solved or dropped. The tracking issue and the tab say why it
is held. These also stop an issue:

- **A spent budget** holds that issue until you raise the budget.
- **A companion repository** holds the issue with "companion repositories
  need a milestone". The queue does not land companions.
- **A red default branch** with `mainHealth.freezeAutopilot` freezes the
  whole queue: nothing starts or merges until the branch is green. The
  tracking issue says so.

An issue leaves the queue when it is merged, closed, moved into a milestone
or dropped. The tracking issue logs each leave with its reason. Dropping a
pending issue takes it off. Dropping an active issue lets its run end and
leaves it in `agent::review` for a human to merge.

## Issues the dependency updates take

With [`spec.dependencyUpdates`](dependency-updates.md#what-merges-alone) on,
the operator itself takes the issue "Update ‹title› (Renovate !45)" for a
harmless Renovate merge request, with "Taken into the loose issues queue by
the dependency updates (Renovate !45)". The run branches from Renovate's head
into `agent/renovate-45`. These issues behave like the ones you take:

- They count against `maxParallel` and merge through the same gate.
- A hold, such as a spent budget, stops only that issue. A fix that grows
  past 300 production lines, changes behaviour or needs more than 3 extra
  bumps holds it too, and the Dependencies page shows why.
- `budget.perIssueUSD` and `/agent budget` apply.
- With the queue off, they are not taken at all.

They have one more way out. When Renovate's merge request is merged or closed,
the operator closes the issue and it leaves the queue, also while it is in work
or held. The tracking issue logs "Renovate !45 was merged" or "Renovate !45 was
closed", and the slot is free for the next issue. The queue checks this again
right before it starts one. See
[When Renovate's merge request is merged or closed](dependency-updates.md#when-renovates-merge-request-is-merged-or-closed).

## Issues from accepted lessons

When you accept a [lesson](lessons.md#what-happens-after-you-accept) on the
Desk, its issue goes into the queue at once if you are one of the queue's
`ownerSubjects` and may use the Desk chat in the project. It merges like any
other queue issue, with no second approval.

## Owners and questions

The queue has its own owners, like a milestone:

- `owners` are GitLab users. The operator mentions them when it cannot get
  further, and they may command the queue. Left empty, they are `spec.notify.users`.
- `ownerSubjects` are Desk logins. Only they may take issues in the Desk and
  answer the agent's questions on a queue issue. There is no fallback. A queue
  without them runs, but nobody can act on it in the Desk, and the tab says so.

A held issue notifies nobody while the operator works on it. You hear once,
when it is [handed over](when-you-are-needed.md) to you: one comment with a
mention on the `🤖 Loose issues` issue, and one item in your
[Inbox](desk.md#inbox). The agent's questions reach your Inbox when no
answer is taken for you. See [Owners and pings](owners-and-pings.md).

## Flaky issues

With the queue on, a `ci::flaky` issue handed to the agent goes into the
queue and not into a milestone. This covers `mainHealth.autoFixFlaky`, the
[pilot](pilot.md)'s hand-over and an owner's accepted proposal. The issue keeps
its fix task, and its note says "in the loose issues queue". With the queue off
nothing changes. See [Main health](while-the-agent-works.md#main-health).

## The queue's pilot

The queue has its own [pilot](pilot.md), like a milestone. It looks into
stuck queue issues, red CI after the fix rounds, stalled runs and holds. It
posts its assessment on the `🤖 Loose issues` issue and answers the queue's
owners.

**In the Desk.** On the [Loose issues tab](#read-the-loose-issues-tab), open
**Pilot**, type into *Message the queue's pilot…* and send with Ctrl+Enter
(Cmd+Enter on a Mac). The view also shows the [round](#rounds) and links the
pilot's task. Accept or reject its proposals in their rows in *Queue*. Only the queue's `ownerSubjects` may write; others read "Read-only: only
the queue's owners can message the pilot."

**The conversation.** Your messages and the pilot's answers show right under
the text box, newest first. The view shows 20 entries; *Show older* at the
bottom loads more. After you send a message, a typing indicator shows until
the answer arrives, for at most five minutes. The pilot answers knowing the
queue's current state, for example why an issue is held.

Accept, Reject and answers to a row's question show as one short line, not
as a command:

- "You accepted P3" and "You rejected P3".
- "You answered Q4: B", or "You answered Q4" when you typed free text.
- "failed: …" at the end of the line, with the first sentence of the reason,
  when the operator refuses the command.

**History of a problem.** Talk about one issue in its row: open it in *Queue* and
click *History and chat*. A second click closes the thread. It shows, newest first, the issue's events since it got stuck (holds, runs,
reviews and the pilot's actions) and the chat about it. Owners write to the
pilot about the issue in its text box; the pilot gets the issue's facts with
the message. *Show older* loads more. The thread lasts while the problem is open.

**In the Cockpit.** A step of the queue's pilot in a project's Cockpit or in
the Overview's Cockpit carries a *Loose issues* chip that opens this tab. A
step of a milestone's pilot carries the milestone's `%` chip. The milestone's
own Cockpit shows neither.

**On GitLab.** Comment on the tracking issue or on a queue issue:

```text
/pilot why is #421 held?
/pilot tell #421: use the existing retry helper
/pilot stop
```

Only the queue's `owners` may instruct it. The commands are in
[Commands](../reference/commands.md#the-queues-pilot).

**What it may do.** It follows [`pilot.autonomy`](../reference/agentproject.md#specpilot),
managing as on an autopilot milestone, and audits each action on the
tracking issue. It may retry a run, ask for another review, instruct the
implementer, retry the default branch's pipeline, rebase, merge the default
branch in, hand a flaky test into the queue and open an issue. On your answer
it also marks a pending issue done, pauses, resumes or skips. A skip drops the issue from the queue. An
issue it opens is not taken: an owner takes it. Milestone tools such as
revisiting a decision, standing rules or spec changes are refused with the
reason.

It has the same [tries per problem](when-you-are-needed.md#tries-per-problem)
as a milestone's pilot, and the
[recommended answer](when-you-are-needed.md#answers-taken-without-you) of a
question is taken when nobody answers. It resumes a held issue once
that has a new push, run or answer, and never the queue after your own pause. A
hold whose cause is gone, such as a missing approval, ends by itself.

### Rounds

The queue's pilot works in [rounds](../concepts/glossary.md#round). A round
ends at the first of two limits: a number of finished queue issues (merged,
closed or dropped), or hours since the round started. You set both in
`looseIssues.pilot`:

```yaml
spec:
  looseIssues:
    enabled: true
    owners: [alice]
    ownerSubjects: [alice@example.com]
    pilot:
      roundIssues: 5
      roundHours: 24
```

`0` switches a limit off. With both `0` the pilot keeps one session. The
hours count from the round's start, not from a time of day.

At the end of a round the pilot writes a round note of at most 1500
characters: what merged, what is held and why, and the open threads. The
tracking issue gets it as "🧭 **Round 2 note**" with "Round 3 started." If
the pilot cannot write it, the operator posts the facts: what merged, left
and is held, and what the pilot spent.

**What carries over.** The next round starts a fresh session. It knows the
last round only from the note, the queue's current state, and the open
prompts and proposals, which stay open. Nothing else carries over.

A round never ends in the middle of a pilot call: the running call finishes
first. While the pilot writes its note, new messages wait for the next
round. Its budget, [`pilot.maxBudgetUSD`](../reference/agentproject.md#specpilot),
counts per round. When it is used up, the pilot says so until the next round
starts.

*Pilot* shows the current round, for example "Round 3, started 09:12. 2 of 5
issues, $1.40." The tracking issue shows it too, with the time in UTC.

## Switch it off

Set `looseIssues.enabled: false`. The operator drops the pending issues,
leaves the active ones in the manual flow (their runs end and a human merges
them) and closes the tracking issue with a note that names them. Switch the
queue on again and the same tracking issue reopens.

## Next

- [Run a milestone on autopilot](autopilot.md): the gate the queue reuses.
- [When autopilot pauses](pauses.md): holds and how they end.
- [Lessons](lessons.md): weekly proposals whose issues join the queue.
- [The pilot](pilot.md): what a pilot does and how you talk to it.
- [When you are needed](when-you-are-needed.md): when you hear of a problem,
  and what waits for you.
- [Answer and hand over](answer-and-hand-over.md): hand one issue over by
  label.
- [AgentProject](../reference/agentproject.md#speclooseissues): the fields.

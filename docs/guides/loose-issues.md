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

**The first line** says how the queue is doing, for example:

```text
Running. 2 of 2 slots used, both by held issues. Nothing starts until one is solved or dropped. Round 3 · started 09:12 · 2 of 5 issues · $1.40
```

It names the state (*Running*, *Paused* or *Frozen*), the used slots out of
`maxParallel`, why nothing starts, and the pilot's [round](#rounds).

**The sections** follow in this order. Each issue is in exactly one of them:

1. **Needs you** has a card per problem that is handed over to you, or that has
   a question only you can answer. The card says what is wrong, why, what was
   tried, and the ways to fix it. A fix is a button where the Desk can do it,
   else a command or steps by hand. Open proposals of the pilot are here too,
   with *Accept* and *Reject*. So are the queue's own pause and the problems an
   owner left alone (*Left by an owner*), which the number does not count.
   With nothing to do it says "Nothing needs you."
2. **The operator is on it** has a row per problem you need not act on:
   - what is wrong, and the pilot's current try, such as "try 2 of 3: rebase,
     running for 4 min";
   - what happens next, and when you are asked: "Handed over to you in 1 h
     20 min if nothing moves";
   - for a question, when the operator answers it. **Answer now** opens it, so
     you can answer earlier. *Details* opens the same facts as on a card.
3. **Working now** has a row per issue in work without a problem: its step, such
   as "Implementing", or what it waits for, since when if that is known, the
   merge request, the pipeline's state, and *Live run* while a run is going on.
4. **Up next** has the issues that wait to start, in their order, with who took
   them and when.
5. **Finished (n)** is closed at first. It lists the newest 20 with *Show
   older*: the merge request, and when the issue merged, or when and why it left.

The [conversation with the queue's pilot](#the-queues-pilot) is between *The
operator is on it* and *Working now*. The issues you can still take are at the
end of the page.

An issue in *Working now* can wait for its CI, its review, its turn to merge,
the operator's next check, a run slot, or the usage limit.

**The ⋯ menu** of an unfinished issue has **Resume** while it is held, **Drop**,
and **Merge head**, which merges the head the agent pushed. If you are not one
of the queue's `ownerSubjects`, the actions are hidden and a note names who may
act.

## Take issues in the Desk

1. Scroll to **Issues without a milestone**, below the sections.
2. Tick one or more issues. Search narrows the list, and *Select all* ticks the
   ones you see.
3. Click **Hand to autopilot (n)**.

A toast shows the answer. A refused issue is named with its reason. Each
taken issue gets the comment "Taken into the loose issues queue by … (position
3)." It moves to *Up next* and leaves the list. An issue that is already in
work becomes active at once. Turn on **Show issues in the queue** to see the
taken ones in the list too, with the badge *in queue*.

The Desk reads this list from GitLab with your account. If your account is not
connected, the list says so: click **Connect GitLab**, log in, and you come back
to the tab. The sections above need no GitLab, so they also show while GitLab
does not answer.

## When nothing starts

The first line of the tab gives the reason. When several apply, it names the
first of this list:

| The line says | What to do |
|---------------|------------|
| "Paused. … Nothing starts while the queue is paused." | Read the card of the queue under *Needs you* or its row under *The operator is on it*. **Resume** ends an owner's pause. |
| "Frozen … Nothing starts or merges until the default branch is green." | Wait for the fix of the default branch, or fix it. The freeze ends by itself. See [Main health](while-the-agent-works.md#main-health). |
| "2 of 2 slots used, both by held issues. Nothing starts until one is solved or dropped." | Solve a held issue with one of its fixes, or **Drop** it in its ⋯ menu. |
| "2 of 2 slots used … The next issue starts when one of these is finished." | Nothing. To run more at a time, raise `maxParallel`. |
| "No run starts until the usage window resets (14:05)." | Wait until then, or raise the [usage cap](../reference/agents-and-models.md#usage-cap). |

**A held issue keeps its slot.** With `maxParallel: 2`, two held issues stop the
whole queue. The operator may still solve them itself: look at *The operator is
on it* first. If one takes too long, drop it, and the next issue starts within a
poll.

If the line gives no reason but an issue does not run, look at its row in
*Working now*. "Waits for a run slot" means that the project's other runs use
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
  past `houseRules.maxMRLines`, changes behaviour or needs more than 3 extra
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

**In the Desk.** On the [Loose issues tab](#read-the-loose-issues-tab), below
*The operator is on it*, type into *Message the queue's pilot…* and send with
Ctrl+Enter (Cmd+Enter on a Mac). Accept or reject its proposals under *Needs
you*. Only the queue's `ownerSubjects` may write; others read "Read-only: only
the queue's owners can message the pilot."

**The conversation.** Your messages and the pilot's answers show right under
the text box, newest first. The tab shows 20 entries; *Show older* at the
bottom loads more. After you send a message, a typing indicator shows until
the answer arrives, for at most five minutes. The pilot answers knowing the
queue's current state, for example why an issue is held.

Accept, Reject and answers to a card's question show as one short line, not
as a command:

- "You accepted P3" and "You rejected P3".
- "You answered Q4: B", or "You answered Q4" when you typed free text.
- "failed: …" at the end of the line, with the first sentence of the reason,
  when the operator refuses the command.

**History of a problem.** The card of an issue's problem has a *History* button,
and so has its row under *The operator is on it* once you open it. It opens the
issue's thread in place, and a second click closes it. The thread
shows, newest first, the issue's events since it got stuck (holds, runs,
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
question is taken when nobody answers. It never resumes the queue or a held
issue on its own. A hold whose cause is gone, such as a missing approval, ends
by itself.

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

The tab's first line and the tracking issue show the current round, for example
"Round 3 · started 09:12 · 2 of 5 issues · $1.40". The tracking issue gives
the time in UTC.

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

# Owners and pings

The [owners](../concepts/glossary.md#owner) of a milestone are the people
the operator turns to when the agent needs a human. This page shows how you
name them, when GitLab notifies them, and how you keep `/agent` commands to
them.

A milestone has two lists of owners, one for each place you steer from:

```
/agent owners @alice @bob
/agent owner-subjects alice@example.com bob
```

- **`/agent owners`** names GitLab users. The operator mentions them, and
  they may give the owners-only commands.
- **`/agent owner-subjects`** names Desk users, by the user name of their
  Desk login. Only they may answer the milestone's
  [prompts](../concepts/glossary.md#prompt), accept the pilot's proposals
  and restart runs in the [Desk](../concepts/glossary.md#desk).

Neither list stands in for the other. Both are
[marker lines](../concepts/glossary.md#marker-line) in the milestone
description, and changing them does not plan the milestone again.

## Who the owners are

The GitLab owners are, most specific first:

1. the milestone's `/agent owners` line, for the milestone and its issues.
   The line without names turns the mentions off for the milestone;
2. the project's [`spec.notify.users`](../reference/agentproject.md#specnotify);
3. the operator's default owners, the chart value `defaultOwners`.

An issue without a milestone takes the project's users, else the default.
The Desk owners have no fallback: without an `/agent owner-subjects` line,
nobody can answer the milestone's prompts in the Desk.

## When the owners get pinged

The operator mentions the owners (`cc @alice @bob`) in the comments that
need a human, so GitLab sends them a mail and a to-do.

**On autopilot and in the loose issues queue** the owners hear once per
problem, when the operator cannot get further. That one comment on the
[tracking issue](../concepts/glossary.md#tracking-issue) says what is wrong,
why, what was tried and how to fix it. Comments about a hold, a pause, a
failed run or a blocked issue mention nobody. See
[When you are needed](when-you-are-needed.md).

The other mentions there:

| When | Where |
|------|-------|
| the agent asks a question that has no [recommended answer to take](when-you-are-needed.md#answers-taken-without-you) | the issue |
| a prompt that is about no problem: a [revisit](../concepts/glossary.md#revisit), a flaky job that waits for your answer, or a proposal you asked for in the Desk | the prompt's comment |
| planning failed and no automatic retry follows | the tracking issue |
| autopilot is done | the tracking issue |
| a companion merge request waits for a human | its issue |
| the default branch stayed red and no managing pilot looks after it, or `pilot.escalateAfter` is `0` | the new `ci::main-red` issue, with the project's owners |
| a default-branch pipeline was canceled twice | the new `ci::main-canceled` issue, with the project's owners |

**Everywhere else,** on milestones without autopilot and on loose issues
outside the queue:

| When | Where |
|------|-------|
| a run failed | the issue |
| a run gave up for an outside reason and the issue stays blocked: after 20 usage-limit waits, or when the automatic retry after an outside failure failed too | the issue |
| the agent asks questions | the issue, in the first question's comment |
| the agent could not finish alone, for example conflicts it could not resolve | the merge request's report |
| CI is still red after the fix rounds | the issue |
| the issue reached review | the merge request's report, or "Ready for review" on the merge request once CI passed. The owners also become its reviewers if it has none. |

Only new comments carry the mention, never the progress comment that is
updated while a run goes on, nor an edit.

To pick the situations, set `spec.notify.events`; `autopilotPaused` is the
one comment per problem. To keep the reviewers of
merge requests to yourself, set `spec.notify.requestReview: false`. Both
are in [`spec.notify`](../reference/agentproject.md#specnotify). Owners
must be members of the project to be notified.

## Commands from owners only

By default anyone who can comment gives `/agent` commands. With
`workflow.commandsFrom: owners` only the GitLab owners count, checked by
their GitLab user, on issues, their merge requests, the tracking issue and
closed issues:

- Anyone else's command starts and changes nothing. It gets one reply in
  its thread: "🤖 Only the owners of this milestone can give `/agent`
  commands here". The replies are limited per author, see
  [Replies to comments not acted on](../reference/commands.md#replies-to-comments-not-acted-on).
- On a milestone without owners nobody's command counts, and the reply
  says to add an `/agent owners` line.
- Comments without `/agent` still reach the agent with its next run.

In the Desk, the owner-subjects decide the same things, whatever
`commandsFrom` says. See also
[Who may command](../concepts/security.md#who-may-command).

## Next

- [When you are needed](when-you-are-needed.md): the one message per problem.
- [While the agent works](while-the-agent-works.md): the merge request, CI
  and conflicts.
- [Iterate and finish](iterate-and-finish.md): change requests, decisions
  and merging.
- [Commands](../reference/commands.md): every command, and which are owners
  only.

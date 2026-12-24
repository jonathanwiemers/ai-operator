# Dependency updates

The operator can assess the [dependency updates](../concepts/glossary.md#dependency-update)
that Renovate opens in your project. Each gets an
[assessment](../concepts/glossary.md#assessment): a verdict and three
answers, posted as a comment on the merge request and listed in the
[Desk](../concepts/glossary.md#desk). This page shows how to turn it on, what
counts as a Renovate merge request, what the verdicts mean, when an
assessment runs, where you read it, who may check on demand, what merges
alone and what waits for you, and how it works in a
[project set](../concepts/glossary.md#project-set).

The assessment only reads and comments. With the
[loose issues queue](loose-issues.md) on, the operator also
[fixes and merges](#what-merges-alone) the harmless ones. It never pushes to
a Renovate branch: a fix goes into its own `agent/` branch.

## Turn it on

Set `spec.dependencyUpdates` on the [AgentProject](../reference/agentproject.md#specdependencyupdates):

```yaml
apiVersion: ai.wiemers.me/v1alpha1
kind: AgentProject
metadata:
  name: shop
  namespace: agents
spec:
  gitlab:
    project: acme/shop
    tokenSecretRef: {name: gitlab, key: token}
  agents:
    credentialsSecretName: agent-credentials
  dependencyUpdates:
    enabled: true
    branchPrefix: renovate/
    authors: [renovate-bot]
    maxAssessmentUSD: "1.00"
  looseIssues:
    ownerSubjects: [alice]       # may press Check now in the Desk
    owners: [alice]              # may run /agent renovate on GitLab
```

Without `authors`, the branch alone decides. Set `authors` to the GitLab
username Renovate opens its merge requests as, so a developer's branch named
`renovate/try-x` is not assessed. The
[reference](../reference/agentproject.md#specdependencyupdates) has the
defaults.

## What counts as a Renovate merge request

An open merge request counts when all of this holds:

- its source branch starts with `branchPrefix`;
- its source project is your project itself, not a fork: a fork can name any
  branch `renovate/x`, and the assessment builds and tests the code;
- if you set `authors`, its author is one of them, ignoring case, so
  `Renovate-Bot` matches `renovate-bot`.

The author is the author of the merge request, not the user of the last push.
Whether GitLab auto-merge is set does not matter.

## The verdicts

The agent reads the diff and the pipeline result, checks out the head,
may build and run the tests, and answers three questions:

1. Does the update make sense?
2. Is it harmless, or does it need a code change that keeps the behaviour
   the same?
3. If other dependencies must move too, is that feasible?

The assessment of a Claude Code CLI update names model switches in a "Model change:" line.

The operator then sets one verdict, using the first rule that fits:

| Verdict | When |
|---------|------|
| **Doesn't make sense** | The answer to question 1 is no, for example a downgrade, a package that was replaced, or a pre-release. |
| **Risky** | Behaviour may change, the estimated fix is longer than `houseRules.maxMRLines`, or more than 3 other dependencies must move too. |
| **Same behaviour** | A code change or an extra bump is needed, and behaviour stays the same. |
| **Harmless** | Otherwise. |

The note also lists the extra bumps, each with its open Renovate merge
request if there is one, and the cost.

**Not assessed** is no verdict. It means the assessment stopped at
`maxAssessmentUSD`, failed, or ended without a result. The Desk shows the
reason. The merge request gets no note then.

## When an assessment runs

A new Renovate merge request is assessed once its pipeline has finished, or
30 minutes after its push, whichever comes first. A head without a pipeline
is assessed at once. Assessments run one at a time per project, in its normal
run queue, on the [pilot](../concepts/glossary.md#pilot)'s engine and model.

A merge request is assessed again only for a new head. Renovate's rebase adds
a new note for the new head; old notes stay as they are.

The operator lists the open merge requests after a merge request delivery on
a matching branch, on a check you ask for, and once per
`webhook.fallbackInterval` on a full sync, so a missed delivery is caught.
One that was merged or closed is not assessed again; its row says
[how it ended](#when-renovates-merge-request-is-merged-or-closed).

## In the Desk

The **Dependencies** page in the sidebar, after Plans, lists the open
Renovate merge requests of all enabled projects. Each project also has a
**Dependencies** tab after Loose issues. Both show one line per merge request: its
verdict, state, CI and when it was assessed. Risky merge requests come first.
`!N` opens GitLab. The title opens the merge request's own page, which shows:

- the verdict, state, CI, assessed time and cost (the cost moved there from
  the table);
- the reason, or the reason it waits for you;
- the three answers;
- details such as the author, branch, heads, extra bumps, estimated lines and
  the assessment note;
- the queue fix, when there is one;
- the ⋯ menu in its header.

The page filters by project and verdict. The page and the tab appear only
while a project has `dependencyUpdates.enabled`.

## What merges alone

With `looseIssues.enabled` on, a **Harmless** or **Same behaviour** merge
request is handed over to the queue.
This happens once per merge request, not per head:

1. The operator opens the issue "Update ‹title› (Renovate !45)". It links the
   merge request, has no milestone and carries the assessment.
2. It takes the issue with "Taken into the loose issues queue by the
   dependency updates (Renovate !45)".
3. The run branches from the head Renovate had when it was assessed, into
   `agent/renovate-45`. Renovate's commits are part of the agent's merge
   request. The run may add the code change the assessment named and bump up
   to 3 of the extra dependencies it listed.
4. The fix merges through the queue's
   [merge gate](../concepts/glossary.md#merge-gate): CI green, review clean.

A Harmless run may add no commit of its own. Its merge request then holds
only Renovate's commits, and that counts as done.

If Renovate pushes a new head while the issue is active, the run goes on from
the old head. The new head gets its own assessment, and the row keeps the
issue.

## What waits for you

These stay out of the queue until an owner acts:

- **Risky** and **Doesn't make sense** merge requests.
- A fix whose own production lines exceed `houseRules.maxMRLines`: "the fix
  is bigger than 300 lines". The issue is
  [held](../concepts/glossary.md#hold).
- A fix that would change behaviour, or that needs more than 3 extra bumps or
  one the assessment did not list. The issue is held too.
- An issue that left the queue unmerged.

Such a merge request shows **Waiting for you** with the reason, and an Inbox
entry whose link opens the merge request's page.

## Go ahead, Close MR and Dismiss

In the Desk, open the row menu on the Dependencies page or tab:

- **Go ahead** opens the issue and takes it like above. The run is told that
  the owner accepted the risk. The line cap still holds: a fix over
  `maxMRLines` is held again.
- **Close MR** asks first, then closes Renovate's merge request with a note
  that names who closed it. Renovate then ignores that version.
- **Dismiss** removes the Inbox entry only. The row stays.

On GitLab, comment `/agent renovate go !45` or `/agent renovate close !45` on
any issue of the project. See [Commands](../reference/commands.md#on-any-issue-of-an-enabled-project).

Only `looseIssues.ownerSubjects` (Desk) and `looseIssues.owners` (GitLab) may.
Go ahead needs the loose issues queue.

With the queue off, nothing is handed over. The page says "Fixing and merging
needs the loose issues queue" and Go ahead is disabled with that reason.
Assessments go on as before.

## Plan a milestone

Some updates are too big for one queue fix, such as a major TypeScript or
Node version. Turn one into a [milestone](../concepts/glossary.md#milestone)
when it is Risky, or when the queue held its fix: over the line cap, too many
extra bumps or a behaviour change.

1. Open the row menu and pick **Plan a milestone**. It shows on an assessed
   merge request without a queue issue, if you may start plans in the
   project.
2. The New plan page opens with the project, a title like "Plan typescript
   update (Renovate !750)" and a first message that holds the assessment:
   the verdict, the three answers, extra bumps, the estimated lines, CI and
   the link. Add your own words on the empty last line.
3. The chip "Renovate !750 · ‹title›" links the plan to the merge request.
   Remove it to start a plan without the link; your text stays.
4. Click **Start plan**. Nothing starts before you do.

The plan agent reads Renovate's merge request, its release notes, its diff
and the assessment, and also sees the project's other open Renovate merge
requests. The plan page shows "From Renovate !750".

While the plan links it, the merge request is
[planned](../concepts/glossary.md#planned): the row shows **Planned** with a
link to the plan, and `%N` once **Create milestone** made the milestone. It
gets no Inbox entry and goes to no queue, even after a new head is assessed
Harmless. One plan links one merge request; a second plan for it is
refused and names the first one.

When `%N` is closed and Renovate's merge request is still open, the operator
closes it with "Landed in %N". The row then shows Merged with `%N`.

Delete the plan before it has a milestone, and the link goes away: the row
goes back to Waiting for you with its reason, or to no state.

## After the merge

- Renovate's merge request shows merged once its head is in the target
  branch. If it is still open, the operator closes it with "Landed in !N".
- When the fix bumped a dependency that has its own open Renovate merge
  request, that one is closed with "Superseded by !N". Only a merge request
  that [counts](#what-counts-as-a-renovate-merge-request) is closed this way;
  one a person opened never is.

The row's **State** column shows where it stands:

- **Queued** with the issue, **Planned** with the plan or its milestone, or
  **Waiting for you** with the reason.
- **Merged** with `!N`, the agent's merge request that landed it, or with
  `%N`, the milestone that did.
- **Merged by itself**: Renovate's own merge request was merged, by Renovate,
  by GitLab auto-merge or by a person. The agent's fix was not needed.
- **Closed**, with the owner's name after Close MR. Without a name it was
  closed on GitLab, for example by Renovate.
- **Superseded** with `!N`, the merge request that bumped it too.
- **Left**, only on its own page: it was merged or closed before it got a queue
  issue or a plan, also when it was waiting for you.

The sidebar item carries a badge with the number of merge requests waiting.

## When Renovate's merge request is merged or closed

Renovate's merge request can end while its issue is still in the
[queue](../concepts/glossary.md#loose-issues-queue): Renovate or GitLab
auto-merge merges it, a newer version replaces it, or you merge or close it
yourself. The operator then finishes everything that belongs to it. It does
not matter whether the issue is pending, in work or
[held](../concepts/glossary.md#hold), and you have nothing to clean up:

- **The issue** gets one comment, such as "Renovate !45 was merged, so this
  issue is finished", and is closed. It gets the done label only after a merge.
- **The run** ends, as when you close an issue by hand.
- **The agent's merge request** gets one comment and is closed.
- **The queue** logs "#310 left the queue: Renovate !45 was merged" on the
  tracking issue, and the next issue can start.
- **Your Inbox** loses the entry, the hold and any open question about it.

This happens once the operator sees the end: soon after a merge request
delivery, or on the next listing. The queue also checks again right before it
starts such an issue, so no run starts for an update that is already over.

**A fix that landed counts first.** If the agent's merge request was merged,
the row links it, also when GitLab marks Renovate's one as merged too.

**The agent's branch stays.** `agent/renovate-45` keeps the work of the run.
To pick it up, open a merge request from that branch yourself. If somebody
reopens `!45`, the update starts over with a new assessment and a new issue,
and its run goes on from that branch. Delete the branch first if you want a
fresh start from Renovate's head.

**If you close the issue by hand** while `!45` is open, `!45` stays open. The
row shows Waiting for you with "#310 was closed, but !45 is still open", or
"#310 left the queue: closed" when you closed it without the done label.
Press **Close MR**, or merge `!45` on GitLab. The row then shows how it ended.

An issue you wrote yourself, or one you moved into a milestone, is never
closed this way.

## On the queue's tracking issue

The [tracking issue](loose-issues.md#issues-the-dependency-updates-take) lists
these issues like any other queue item. A held one shows its reason, for
example "the fix is bigger than 300 lines". The take comment names
"(Renovate !45)", so you can tell the issue from one you took yourself.

## Example

Renovate opens `!45`, bumping `left-pad` in `renovate/left-pad-2.x`. The
assessment says **Same behaviour**: 20 lines of code change and a bump of
`@types/node`, which has its own merge request `!47`.

1. The operator opens issue #310 "Update left-pad to 2.1 (Renovate !45)" and
   takes it. The row shows Queued with #310.
2. The run branches into `agent/renovate-45`, changes 20 lines and bumps
   `@types/node`. The agent's merge request `!52` goes green and clean, and
   merges.
3. `!45` is open, so the operator closes it with "Landed in !52". It closes
   `!47` with "Superseded by !52". The row for `!45` shows Merged with `!52`.

Had the fix needed 400 lines, #310 would be held, the row would show Waiting
for you with "the fix is bigger than 300 lines", and the Inbox would list it.
You could press **Go ahead** or **Close MR**.

## Check now and `/agent renovate`

A check lists the project's open Renovate merge requests and assesses the
ones never assessed and the ones with a new head. Use it for merge requests
that were open before you turned the feature on.

- In the Desk, press **Check now** on the page (with one project picked) or
  on the tab. Only the project's `looseIssues.ownerSubjects` may. For anyone
  else the button is disabled and its tooltip names who may act.
- On GitLab, comment `/agent renovate` on any issue of the project. Only
  `looseIssues.owners` may (`notify.users` when empty). The operator replies
  with what it found, for example "Renovate check: 3 open, 1 new, 1 with a
  new head." Anyone else gets the usual refusal.

Both work while the loose issues queue is off. Everyone who can see the
project in the Desk can read the page.

`/agent renovate` is read from issues that webhook deliveries name. Turn on
[webhook deliveries](../reference/agentproject.md#specwebhook) for note
events, or the comment waits for the next full sync.

## In a project set

Put `dependencyUpdates` in the [set's](project-sets.md) `template` and it
reaches every child. A `spec.projects` entry overrides it for one project;
its `authors` list replaces the template's list.

```yaml
spec:
  template:
    dependencyUpdates:
      enabled: true
      authors: [renovate-bot]
  projects:
    - path: my-group/shop
      spec:
        dependencyUpdates:
          authors: [renovate-bot, mend-bot]
```

A [dormant project](../concepts/glossary.md#dormant-project) wakes up when
it has an open Renovate merge request from itself that matches its resulting
`branchPrefix` and `authors`. Within one discovery it gets its child back,
and the child assesses the merge request. A fork's merge request, or one by
another user when `authors` is set, does not wake it. With
`dependencyUpdates` off everywhere, discovery is unchanged.

## Next

- [AgentProject reference](../reference/agentproject.md#specdependencyupdates):
  the fields and their defaults.
- [Commands](../reference/commands.md#on-any-issue-of-an-enabled-project): `/agent renovate`.
- [Write a milestone](write-a-milestone.md#draft-it-in-the-desk): the plan
  page, its chat and Create milestone.
- [Project sets](project-sets.md): templates, entries and dormant projects.
- [Loose issues](loose-issues.md): the queue the fixes go through, and the
  owners who may check.
- [Dependency updates internals](../contributing/dependency-updates.md#hand-over-hold-and-landing):
  where the steps run.

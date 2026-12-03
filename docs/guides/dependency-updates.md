# Dependency updates

The operator can assess the [dependency updates](../concepts/glossary.md#dependency-update)
that Renovate opens in your project. Each gets an
[assessment](../concepts/glossary.md#assessment): a verdict and three
answers, posted as a comment on the merge request and listed in the
[Desk](../concepts/glossary.md#desk). This page shows how to turn it on, what
counts as a Renovate merge request, what the verdicts mean, when an
assessment runs, where you read it, who may check on demand, and how it works
in a [project set](../concepts/glossary.md#project-set).

The operator only reads and comments. It pushes to no Renovate branch and
merges, closes or labels nothing.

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
A merge request that is merged or closed leaves the list.

## In the Desk

The **Dependencies** page in the sidebar, after Plans, lists the open
Renovate merge requests of all enabled projects. Each project also has a
**Dependencies** tab after Loose issues. Both show the merge request, its
verdict, CI state, when it was assessed and its cost. Open a row to read the
three answers, the extra bumps and the estimated lines. Risky merge requests
come first.

The page filters by project and verdict. The page and the tab appear only
while a project has `dependencyUpdates.enabled`.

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
- [Project sets](project-sets.md): templates, entries and dormant projects.
- [Loose issues](loose-issues.md): the owners who may check.

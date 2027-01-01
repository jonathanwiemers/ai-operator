# AgentProject

An [AgentProject](../concepts/glossary.md#agentproject) connects one GitLab
project to the operator: which milestones it plans, how it labels issues,
which agents work on them and when it asks you. This page shows a complete
example and then every `spec` field group with its default. Default values
are stated here and on the pages it links, and nowhere else.

The reference is split into four pages:

- **AgentProject** (this page): GitLab, milestones, autopilot, house rules, workflow and releases, notifications, dependency updates, lessons, the pilot, budgets, webhooks, cross-repo changes and the other fields.
- **[Agents and models](agents-and-models.md)**: `spec.agents`, roles, the read gate, models, effort, profiles, experiments, fallbacks and engines.
- **[Lifecycle and CI](lifecycle-and-ci.md)**: `spec.lifecycle`, `spec.ci`, `spec.checkpoint` and `spec.mainHealth`.
- **[Agent image](agent-image.md)**: the agents' image and network policy.

The Helm chart's values are in the
[chart README](../../charts/ai-operator/README.md#values).

## Example

A project that runs milestones on [autopilot](../concepts/glossary.md#autopilot),
two issues at a time, with Desk chat, budgets and an
[owner](../concepts/glossary.md#owner) list. Only `gitlab.project`,
`gitlab.tokenSecretRef` and `agents.credentialsSecretName` are required;
every field you leave out takes its default.

```yaml
apiVersion: ai.wiemers.me/v1alpha1
kind: AgentProject
metadata:
  name: shop
  namespace: agents
spec:
  gitlab:
    url: https://gitlab.com
    project: my-group/shop
    tokenSecretRef: {name: gitlab, key: token}
  milestones:
    specMarker: /agent spec
    autopilotMarker: /agent autopilot
  autopilot:
    maxParallel: 2
  houseRules:
    constraints:
      - "Run `make test` before you push; CI runs it too."
  workflow:
    commandsFrom: owners
    inputs: [gitlab, desk]
    conventionalCommits: true
    release:
      mode: Auto
  agents:
    credentialsSecretName: agent-credentials
    resources:
      requests: {cpu: "1", memory: 2Gi}
      limits: {memory: 6Gi}
    chat: true                 # Desk chat, needs the research database
    implement:
      model: opus
      readGate: {}
  ci:
    maxFixRounds: 2
  mainHealth:
    autoFix: true
  notify:
    users: [alice, bob]        # the owners when a milestone names none
  pilot:
    maxBudgetUSD: "20"
  budget:                      # needs the research database
    perIssueUSD: "20"
    perIssueAlertUSD: "15"
  maxConcurrentRuns: 3
```

The GitLab token and the agent credentials are Secrets in the same namespace. How to create them is part of the installation, see [Secrets](../getting-started/install.md#create-the-secrets).

**Existing installs and `agents.chat`.** Desk chat is on unless a project sets `agents.chat: false`. An AgentProject you created before this default changed keeps the `chat: false` that Kubernetes stored for it, even when your manifest leaves the field out. Set it once in the manifest and apply it again:

```yaml
spec:
  agents:
    chat: true
```

## `spec.gitlab`

| Field | Meaning | Default |
|-------|---------|---------|
| `url` | The GitLab instance. | `https://gitlab.com` |
| `project` | The project's full path, e.g. `my-group/shop`. Required. | – |
| `tokenSecretRef` | `{name, key}` of the Secret with the project access token. Required. | – |

## `spec.milestones`

A [marker line](../concepts/glossary.md#marker-line) in a milestone's
description tells the operator to plan it.

| Field | Meaning | Default |
|-------|---------|---------|
| `specMarker` | Text a milestone description must contain to be planned. `""` plans every active milestone that has a description. | `/agent spec` |
| `autopilotMarker` | Text that plans a milestone and runs it end to end on autopilot. `""` turns autopilot off. The bot must be allowed to merge into the default branch. | `/agent autopilot` |
| `titlePattern` | A regular expression for milestone titles. When set, only matching milestones are planned, and issues are only picked up from them. | – |

A milestone with only the `specMarker` is planned when you create it, and an owner reviews the issues. An autopilot milestone is planned when its turn comes: when no older autopilot milestone of the project is still open, or when an owner comments `/agent start`. Until then it only has a [tracking issue](../concepts/glossary.md#tracking-issue). See [Autopilot](../guides/autopilot.md#a-milestone-end-to-end).

## `spec.autopilot`

| Field | Meaning | Default |
|-------|---------|---------|
| `maxParallel` | How many issues of an autopilot milestone are worked on at the same time, at least 1. | `3` |

An issue starts once every issue it depends on is merged and fewer than
`maxParallel` issues are running. Held issues do not count, and above 1 the
issue that is landing does not count either. With `1`, one issue runs at a
time, and every problem of an issue pauses the milestone instead of holding
only that issue (see [When it pauses](../guides/pauses.md#when-it-pauses)).

A milestone sets its own limit with the line `/agent parallel N` (1 to 10).
An owner can also change it with `parallel N` on the tracking issue or with
the stepper in the Desk (see [Commands](commands.md#in-the-milestone-description)).
Any other value is ignored, and the project's value applies.

Merges stay one at a time, whatever the limit: the issues that are ready
wait in the order they became ready, and one of them is landing (rebase,
CI, merge). See [The merge gate](../guides/autopilot.md#the-merge-gate).

Every running issue needs an agent run, and runs count against the
project's [`maxConcurrentRuns`](#other-spec-fields), as do chat, review and
fix runs. When a milestone's limit is above `maxConcurrentRuns`, the
tracking issue warns you, and the extra runs wait in the project's queue.
Set `maxConcurrentRuns` to at least `maxParallel` plus one.

A free slot is not enough: the agent pod is created only when its CPU and
memory requests fit on a node it may run on
([node room](../guides/autopilot.md#node-room)). Until then the task stays
`Queued`, with [`status.queuedAt`](status-and-history.md#agenttask-queue-status) set.

## `spec.houseRules`

The rules the Desk [planner](../concepts/glossary.md#planner) writes into a
milestone draft's Constraints, next to the rule that each
[release is one merge request](../guides/write-a-milestone.md#one-merge-request-per-release).
A milestone's own Constraints win over these.

| Field | Meaning | Default |
|-------|---------|---------|
| `constraints` | Rules, one line each, e.g. a check CI runs. | – |

## `spec.workflow`

How the operator talks to GitLab: its labels, its commands, where it takes
instructions and how it commits.

Labels and prefixes (see [Labels](labels.md) for what each label means):

| Field | Default |
|-------|---------|
| `draftLabel` | `agent::draft` |
| `readyLabel` | `agent::ready` |
| `workingLabel` | `agent::working` |
| `needsInputLabel` | `agent::needs-input` |
| `reviewLabel` | `agent::review` |
| `doneLabel` | `agent::done` |
| `blockedLabel` | `agent::blocked` |
| `blockedReasonPrefix` | `agent-blocked::` (reasons `infra`, `main-red`, `quota` and `gitlab`) |
| `generatedLabel` | `ai-generated` |
| `profileLabelPrefix` | `agent-profile::` |
| `modelLabelPrefix` | `agent-model::` |
| `effortLabelPrefix` | `agent-effort::` |
| `commandPrefix` | `/agent` |
| `pilotPrefix` | `/pilot` |

Behaviour:

| Field | Meaning | Default |
|-------|---------|---------|
| `commandsFrom` | Who may give `/agent` commands: `members` (anyone who can comment) or `owners`. | `members` |
| `inputs` | Where you may give instructions: `gitlab` (comments), `desk`, or both. At least one. | both |
| `assignBot` | Assign the bot user to an issue it picks up that has no assignee, so GitLab lists it under **Ongoing**. A human assignee is never replaced. | `true` |
| `resolveConflicts` | Let the agent resolve merge conflicts with the default branch (see [Merge conflicts](../guides/while-the-agent-works.md#merge-conflicts)). With `false` you resolve them; autopilot pauses on them. | `true` |
| `stepCommits` | While the merge request is a draft, the agent works in steps and pushes each one, so you can follow and steer it (see [The agent works](../guides/while-the-agent-works.md#steps-and-steering-while-it-works)). `false` makes one commit per run. | `true` |
| `conventionalCommits` | Commit messages and merge request titles follow Conventional Commits. | `false` |
| `commitTypes` | The allowed commit types, 1 to 20, lowercase. `chore` is always added. | `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `build`, `ci`, `chore`, `style`, `revert` |

**`commandsFrom: owners`.** An `/agent` comment on an issue, its merge
request, the tracking issue or a closed issue counts only when one of the
milestone's owners wrote it. The owners are the milestone's
`/agent owners` line, else `notify.users`, else the operator's default
owners. Anyone else's command starts and changes nothing, and gets one
reply in its thread (at most 10 a day per author).

**`inputs: [desk]`.** `/agent` and `/pilot` comments start and change
nothing. Each gets one reply, "This project takes instructions in the
Desk", with a link to the open prompt, the task or the milestone in the
Desk. Replies in a prompt's thread (option letters, `yes` or `no`) are not
read. The agent does not take comments as instructions, and its reports
tell you what to do in the Desk. A fresh session reads the issue, the
agent's own comments and notes, the merge request's comments and the
task's last 20 Desk chat messages instead of the issue's comment thread.
Labels, milestone planning and review threads on merge requests stay on
GitLab either way, and the operator still mirrors every prompt and answer
there. With `gitlab` in the list, owners may also answer a prompt with its
option's letter in the prompt's thread (see [Commands](commands.md)).

The links in these replies and prompts point to the Desk's address, the
chart's `ui.externalURL`. Without it, prompts say "Answer in the Desk." and
replies carry no link.

**`conventionalCommits: true`.** Messages look like
`type(scope): subject`, with a subject of at most 72 characters. A message
that does not match becomes `chore(agent): <first line, lowercased>`, and
the run report counts it. A new branch starts with
`chore: start work on #N`. The merge request title follows the same format
(with `Draft: ` while it is a draft), unless you renamed it by hand, and an
autopilot merge sends a matching squash commit message. See
[Commit messages](../guides/while-the-agent-works.md#commit-messages).

### `spec.workflow.release`

When the operator starts a release on its own, see
[Releases](../guides/releases.md).

| Field | Meaning | Default |
|-------|---------|---------|
| `mode` | `Auto` or `Off`. With `Off` the operator never starts a release pipeline. Empty means `Auto`. | `Auto` |
| `minInterval` | The shortest time between two releases the operator starts. A milestone's final release does not wait for it. | `15m` |
| `maxUnreleasedAge` | Outside milestones, with no autopilot running or paused: release the default branch once its oldest unreleased change is this old and the branch is green (see [Outside milestones](../guides/releases.md#outside-milestones)). | `24h` |

## `spec.notify`

Whom the operator mentions (`cc @alice @bob`) when something needs a human,
and asks for reviews. See [Owners and pings](../guides/owners-and-pings.md).

| Field | Meaning | Default |
|-------|---------|---------|
| `users` | GitLab usernames, without `@`. A milestone replaces them for itself and its issues with the line `/agent owners @alice @bob`. | the chart's `defaultOwners` |
| `events` | Which situations mention them: `failed`, `needsInput`, `ciFailed`, `review` (not on autopilot), `autopilotPaused`, `autopilotDone`, `mainRed`, `blocked`. On autopilot and in the loose issues queue, `autopilotPaused` is the one comment per [problem](../guides/when-you-are-needed.md); `failed` is a planning run without a retry, and `blocked` and `ciFailed` mention nobody. | all |
| `requestReview` | When an issue reaches review (not on autopilot), make the users the reviewers of its merge request, unless it has some. | `true` |

The users must be members of the project to be notified. The pilot's proposals
in the Desk need the milestone line `/agent owner-subjects …`, with no fallback.

## `spec.looseIssues`

The [loose issues queue](../concepts/glossary.md#loose-issues-queue) merges
issues without a milestone that owners take: [Loose issues](../guides/loose-issues.md).

| Field | Meaning | Default |
|-------|---------|---------|
| `enabled` | Turn the queue on. | `false` |
| `owners` | GitLab usernames the queue mentions and who may command it. | `notify.users` |
| `ownerSubjects` | Desk logins that may take issues and answer questions. No fallback. | none |
| `maxParallel` | Issues that run at the same time, 1 to 10. | `1` |
| `pilot.roundIssues` | Finished queue issues (merged or left) that end a [round](../concepts/glossary.md#round) of the queue's pilot, 0 to 50. `0` switches this limit off. | `5` |
| `pilot.roundHours` | Hours after its start that a round ends, 0 to 168, counted from the round's start, not a time of day. `0` switches this limit off; with both `0` the pilot keeps one session. | `24` |

## `spec.dependencyUpdates`

[Assesses](../concepts/glossary.md#assessment) the project's Renovate merge requests on the `agents.pilot` model: [Dependency updates](../guides/dependency-updates.md).

| Field | Meaning | Default |
|-------|---------|---------|
| `enabled` | Turn the assessment on. It adds a Dependencies task, the Desk page and tab, and `/agent renovate`. | `false` |
| `branchPrefix` | What the source branch of a [dependency update](../concepts/glossary.md#dependency-update) starts with. | `renovate/` |
| `authors` | GitLab usernames Renovate opens its merge requests as, up to 20, matched ignoring case. Empty: the branch alone decides. | none |
| `maxAssessmentUSD` | One assessment stops at this spend, as a decimal string. It then shows *Not assessed* with its reason. | `"1.00"` |

## `spec.lessons`

A weekly run proposes changes to prompts and house rules from the last 90 days: [Lessons](../guides/lessons.md). It needs the research database.

| Field | Meaning | Default |
|-------|---------|---------|
| `enabled` | Run lessons for this project. | `true` |
| `maxUSD` | One run stops at this spend, as a decimal string, or at `agent.maxBudgetUSD` when that is lower. | `"5"` |
| `agent` | The role that writes the proposals, with the fields of [every role](agents-and-models.md#roles). | engine `claude`, model `opus`, effort `high` |

`status.lessons` says when it runs: [Lessons status](status-and-history.md#lessons-status).

## `spec.pilot`

The [pilot](../concepts/glossary.md#pilot) watches each milestone and
answers its owners, see [The pilot](../guides/pilot.md) and [When you are needed](../guides/when-you-are-needed.md).
Its model is `agents.pilot` (see [Roles](agents-and-models.md#roles)).

| Field | Meaning | Default |
|-------|---------|---------|
| `mention` | A comment that starts with `@<bot>` talks to the pilot, like `/pilot`. | `true` |
| `maxBudgetUSD` | What the pilot may spend per milestone, as a decimal string. On the loose issues queue it caps each round: a new round starts with a fresh budget. When it is used up, the pilot says so and assessments only report what happened. Cursor reports no cost, so on cursor it never runs out. | `"20"` |
| `autonomy` | `managed`: the pilot retries, re-reviews, instructs, opens issues, fixes flaky tests, retries pipelines, rebases, resumes what is stuck and raises an issue's tier once on its own, [within limits](../guides/pilot.md#when-it-acts-on-its-own). `propose`: every action waits for an owner's `yes`. A set value applies to every milestone. | `managed` on autopilot, `propose` otherwise |
| `maxTriesPerProblem` | The pilot's own actions per problem when it manages, at least 1. A problem is an issue, or the milestone, with one kind of [hold or pause](../guides/pauses.md). Opening an issue and raising the tier use none, and a raised tier gets at least one; past the limit, the problem is [handed over](../guides/when-you-are-needed.md#when-you-hear) to the owners. A new push does not start the count again; a merge, an owner's action on the problem and 24 hours without it do. See [Tries per problem](../guides/when-you-are-needed.md#tries-per-problem). | `3` |
| `escalateAfter` | Any problem of an autopilot milestone or of the loose issues queue that nothing moves for this long is handed over to the owners: one tracking issue comment and one Desk notification. A run that works, a running pipeline and a wait with a known end do not count as idle. `0` switches only this reason off; a red default branch, and a question of the pilot that recommends "Do nothing", then ask the owners at once. See [When you hear](../guides/when-you-are-needed.md#when-you-hear). | `2h` |
| `answerAfter` | A prompt with a recommended answer that no owner answered for this long gets that answer from the operator; the prompt says when. An agent's questions are answered together, once every open one of the run has a recommended answer. The pilot's prompts are answered only when it manages and may run every action of the answer without an owner. `0`, an explicit `autonomy: propose` and an owner's `/pilot stop` switch it off. See [Answers taken without you](../guides/when-you-are-needed.md#answers-taken-without-you). | `2h` |
| `stuckAfter` | An autopilot pause that has not changed for this long is stuck: the pilot assesses it once. Not when it only waits for its held issues, since each is assessed on its own; with `escalateAfter: "0"` it is. When it manages, it runs its recommended way out if every action in it may run without an owner; else the owners get the options as a prompt. | `30m` |

An owner's `/pilot stop` lowers a milestone to `propose`; `/pilot go` returns it to the configured value.

**Per milestone.** A milestone's rules (`/agent rule R<n>: switch
<setting>=<value>`, see [Commands](commands.md#in-the-milestone-description))
override four settings for its issues: `ci.maxFixRounds` (0 to 5),
`ci.retryFailedJobs`, `review.retries` and `review.maxIterations` (0 to 5).
Nothing else can be switched per milestone.

## `spec.budget`

Budgets of autopilot work, from what its agent calls cost. They need the
research database. The operator checks them between calls: a running call is
never killed, but the run makes no further call once its budget is used up.
See [Budgets and spend](../guides/budgets-and-spend.md).

| Field | Meaning | Default |
|-------|---------|---------|
| `perIssueUSD` | Budget of every open issue of an autopilot milestone, e.g. `"20"`. When an issue's calls cost that much, autopilot pauses. `/agent budget <usd>` on the issue overrides it. `0` means none. | none |
| `perIssueAlertUSD` | Spend at which autopilot posts one heads-up on the tracking issue, without pausing. A new value arms it again. `0` means none. | none |

The same heads-up also comes at 80 % of an issue's own budget. A milestone's budget in all is its description line `/agent budget <usd>`.

## `spec.webhook`

GitLab webhooks wake the operator within seconds instead of at the next
poll. See [Webhook](../getting-started/install.md#webhook-optional) for the setup. Without
`secretRef` every delivery is refused and the project is polled as before.

| Field | Meaning | Default |
|-------|---------|---------|
| `secretRef` | `{name, key}` of a Secret with the hook's secret token. A delivery counts only when its token matches. | – |
| `enabled` | Register the project hook in GitLab for `url`, and keep it in place. Needs the bot's Maintainer role. | `false` |
| `url` | The receiver's public URL, e.g. `https://ai-operator.example.com/hooks/gitlab`. Needed with `enabled`. | – |
| `jobEvents` | Have the hook send GitLab's job events too, and record each CI job in [`status.ci.jobs`](status-and-history.md#ci-status), which the [live map](../guides/live-map.md#the-jobs-of-a-pipeline) shows. They start no sync. `false` takes them off the hook at the next full sync and removes the recorded jobs. | `true` |
| `fallbackInterval` | While deliveries arrive, how often the project is fully synced anyway. | `10m` |
| `silenceThreshold` | How long after the last delivery the project still counts as receiving. After it, every poll is a full sync again. | `30m` |

While deliveries arrive, steps that only time moves on (infra retries, autopilot's auto-resume,
the main health check) can be up to `fallbackInterval` late. The hook sends issues, notes, merge requests, pipelines, pushes, milestones and, with `jobEvents`, jobs.
GitLab sends nothing for an edited milestone: an AgentProjectSet's discovery sees the edit, else each
poll lists the milestones. To wake a project at once, close and reopen the milestone. A quiet project
gets a heartbeat: when its last delivery is half a `silenceThreshold` old, the operator asks GitLab for a
test delivery (`status.webhook.heartbeatTrigger` and `heartbeatTime`), so it stays receiving.
The conditions `WebhookRegistered` and `WebhookDeliveries` say how it goes. `WebhookDeliveries` shows
`ViaProjectSet` while a set's discovery is current and the set watches the milestones: on its children
and on an AgentProject it lists as `explicit`. Between full syncs the polls then send no GitLab request.
The receiver itself is a chart setting (`webhook.*`, see the
[chart values](../../charts/ai-operator/README.md#gitlab-webhooks)).

## Companion repositories

The cluster alone decides which [companion repositories](../concepts/glossary.md#companion-repository)
an issue may change, see
[Cross-repo changes](../guides/cross-repo-changes.md). There is no field for
it on the AgentProject.

The cluster's side is set in the chart: `crossRepo.allowedProjects` (empty turns cross-repo changes off), `crossRepo.neverProjects`, `crossRepo.pathLimits` and `selfProject`, see the [chart values](../../charts/ai-operator/README.md#values). The two lists (the operator's `--cross-repo-allowed-projects` and `--cross-repo-never-projects` flags) take full paths or globs, `*` within a path segment and `**` across segments, like the `include` of an [AgentProjectSet](agentprojectset.md); the never-list wins.

### `status.companionProjects`

Status, read only: the projects an issue of this project may change, by
full path, newest activity first, at most 200. The operator lists the
allowed projects, leaves out archived projects, the home project and
never-listed projects, and refreshes the list at most every 15 minutes
(`status.companionProjectsAt`, the time of the last refresh). With an empty
allow-list the list is empty.

The planner, the plan chat and the Desk read it. It is not a gate: a project
the cluster allows counts even when the list misses it.

## Other `spec` fields

| Field | Meaning | Default |
|-------|---------|---------|
| `pollInterval` | How often GitLab is polled. While webhooks arrive, most polls only list the milestones, see [`spec.webhook`](#specwebhook). | `1m` |
| `maxConcurrentRuns` | Runs in flight per project, at least 1. More runs queue: the main-red fix first, then review-only runs, then issues without a milestone, then the oldest milestone. Pilots do not count. [Node room](../guides/autopilot.md#node-room) applies after it, with no setting. Keep it low on subscriptions, and above `autopilot.maxParallel`. | `3` |
| `status.activeMilestones` | Status, read only: the number of tracked milestones, done ones that are still open included. | – |
| `status.companions` | Status, read only: the companion merge requests of the project's issues. A merged entry carries `mergedLines`, the lines it merged by category, which count to the home issue, see [`mergedLines`](status-and-history.md#mergedlines). | – |
| `status.gitLab.rateLimit` | Status, read only: the bot token's GitLab usage this minute and `limitedUntil` while runs wait for it, see [GitLab rate limit](status-and-history.md#gitlab-rate-limit). | – |
| `status.vibePlanUsage` | Status, read only: display-only Mistral month/week usage for Vibe-opted projects; never an input to run limits. See [Mistral Vibe](../guides/mistral-vibe.md#usage-in-the-operator-desk). | – |
| `suspend` | Stop polling and starting runs. | `false` |
| `research` | Settings for research runs of this project: `writerSecret` (the database login) and `candidates`, see [`spec.research`](agentresearch.md#specresearch-on-agentproject). | – |

### `status.engineCredits`

Status, read only: one entry per credit of
[`agents.credits`](agents-and-models.md#api-credit), written on every sync.

| Field | Meaning |
|-------|---------|
| `engine` | The engine of the [API credit](../concepts/glossary.md#api-credit). |
| `usd` | The credit per month, as configured. |
| `spentUSD` | What the engine's calls cost since the last reset day, across all projects. It may exceed `usd`: a running call finishes. |
| `resetsAt` | The next reset day, 00:00 UTC. |
| `observedAt` | When the spend was read. |

When `spentUSD` reaches `usd`, `status.usageLimits` gets a limit of the engine until `resetsAt`, with the message "API credit used up ($100.40 of $100)". Without the research database, or when the read fails, no entry and no limit are written.

## Next

- [Agents and models](agents-and-models.md): who does the work.
- [Lifecycle and CI](lifecycle-and-ci.md): pods, retries, CI, branch health.
- [Commands](commands.md): the milestone lines that override these fields.

# Agents and models

`spec.agents` of an [AgentProject](agentproject.md) decides who does the work and on which model: the pod the agents run in, the [roles](../concepts/roles.md) (planner, implementer, reviewer, describer, pilot), the [profiles](../concepts/glossary.md#profile) an issue picks from, and what happens when an [engine](../concepts/glossary.md#engine) is at its usage limit. `spec.agents` itself is required, and so is its `credentialsSecretName`; every other field is optional.

## Example

```yaml
spec:
  agents:
    credentialsSecretName: agent-credentials
    resources:
      requests: {cpu: "1", memory: 2Gi}
      limits: {memory: 6Gi}
    spec:                       # planning, one run per milestone
      model: opus
      effort: high
    implement:                  # issues without a profile label
      model: opus
      maxStepLines: 400
      readGate: {}
      subagents:
        - name: scout
          description: Searches the code, looks things up on the web and reads logs. Use it for every search and lookup.
          model: haiku
          tools: [Read, Grep, Glob, WebFetch, WebSearch]
          prompt: You search and read for the implementing agent and never edit. Answer in bullets with exact names, paths and line numbers, no preamble.
      conflict:
        model: sonnet
        effort: medium
    profiles:
      - {name: fast, description: "Follows an existing pattern, leaves no decision open.", model: sonnet, effort: medium, fallback: {engine: cursor, model: auto}}
      - {name: balanced, description: "New logic in one area with a clear spec.", model: sonnet, effort: high, fallback: {engine: cursor, model: auto}}
      - {name: strong, description: "Crosses layers, changes a CRD or needs design.", model: opus, effort: medium}
      - {name: deep, description: "Concurrency, security, spend accounting or work that failed before.", model: opus, effort: high}
    review:
      model: sonnet
      reviewers: [bugbot, security]
    models:
      - {engine: claude, model: opus}
      - {engine: claude, model: claude-opus-5-6, alias: opus-5-6}   # pinned
      - {engine: cursor, model: auto}
    maxEffort: high
```

## `spec.agents`

The pod and the settings that apply to every role:

| Field | Meaning | Default |
|-------|---------|---------|
| `image` | The agent image, see [Agent image](agent-image.md). | the agent image of the installed release |
| `imagePullPolicy` | Pull policy of the agent image. | `IfNotPresent` |
| `credentialsSecretName` | A Secret whose keys become environment variables of the agents, e.g. `CLAUDE_CODE_OAUTH_TOKEN`, `ANTHROPIC_API_KEY`, `CURSOR_API_KEY` (see [Secrets](../getting-started/install.md#create-the-secrets)). Required. | – |
| `vibe` | Opt in the one-shot Mistral Vibe engine. `vibe.models` maps command aliases to Mistral model IDs; see [Mistral Vibe with a subscription](../guides/mistral-vibe.md). Requires the installation's `oidcBroker.enabled`. | omitted: Vibe disabled |
| `serviceAccountName` | Service account of the agent pods. | `ai-operator-agent` |
| `resources` | Resources of the agent container, where the CLIs, builds and tests run. Size the memory for your build and tests plus about 1Gi for the CLI. Requests as high as the limits avoid kills when the node runs short. | – |
| `maxMemory` | Cap for raising the memory limit after an out-of-memory kill: each kill raises the task's limit by half and starts the run again, at most 3 times per run. Set it to the limit to turn raising off. Without a memory limit nothing is raised. | twice `resources.limits.memory` |
| `runnerResources` | Resources of the runner container (GitLab, git). | requests 50m CPU and 128Mi, limit 1Gi |
| `workspaceSize` | Size of each task's workspace volume. | `10Gi` |
| `storageClassName` | Storage class of the workspace. | cluster default |
| `cacheClaimName` | An existing volume claim, ideally ReadWriteMany, mounted at `/cache` for shared Go, npm, pip and yarn caches. | – |
| `env`, `nodeSelector`, `tolerations` | Passed to the pod. | – |
| `logLevel` | `debug`, `info` or `error` for the pod's logs. `info` logs every step, `debug` adds git commands. A pod picks it up when it next starts. | the chart's `agent.logLevel`, else `info` |
| `logPrompts` | Log every prompt (cut at 64 KiB) for the Desk's [live transcript](../guides/desk.md#live-transcript). Prompts hold issue text, comments, diffs and CI logs. | `false` |
| `chat` | Desk chat for this project's tasks. `false` turns it off: the Desk then refuses messages and commands to the tasks and offers no chat or Renovate actions. Desk plans never need it. Needs the research database. Projects created before `true` became the default may still store `false`, see [existing installs](agentproject.md#example). | `true` |
| `models` | The models an issue may switch to, see [Per-issue model and effort](#per-issue-model-and-effort). | opus, sonnet and haiku |
| `maxEffort` | The highest effort an issue may ask for; higher values are lowered. A role's own `effort` is not capped. | `high` |
| `fallbackAtPercent` | 1 to 100: switch a role to its [fallback](#fallback-engine) once a usage window of its engine is this full, e.g. `90`. | – |
| `maxUsagePercent` | 1 to 100: hold new autonomous runs while a `claude` usage window is this full. `100` turns the hold off. See [Usage cap](#usage-cap). | `80` (chart `agent.maxUsagePercent`) |
| `credits` | A monthly [API credit](../concepts/glossary.md#api-credit) per engine, see [API credit](#api-credit). | – |

When `resources` sets a memory or CPU limit, the implementer is told it and asked to stay within it (a CPU request alone is not passed on, it caps nothing): few test workers, one heavy command at a time, no watch modes. Build tools size themselves by the node, not the container, and a container over its memory limit is killed with the run.

The roles, each a block under `spec.agents`:

| Field | Role | Default |
|-------|------|---------|
| `spec` | Plans a milestone into issues. | claude, `opus`, `high` |
| `implement` | Works on issues without a profile label. | claude, `opus`, `medium` |
| `profiles` | The [tiers](../concepts/glossary.md#tier) an issue picks with a label, see [Profiles](#profiles). | `fast`, `balanced`, `strong`, `deep` |
| `review` | Reviews each change before it is merged. | claude, `sonnet`, `medium` |
| `describe` | Writes the merge request description after each push that changed the diff. `disabled: true` keeps the placeholder. | claude, `sonnet`, `low` |
| `pilot` | The milestone's [pilot](../concepts/glossary.md#pilot). Read-only, one session per milestone. | claude, `sonnet`, `medium` |

## Claude models

The claude defaults are the family aliases `opus`, `sonnet` and `haiku`, on `claude` and `claude-api`. The Claude Code CLI in the [agent image](agent-image.md) resolves each alias to the newest model of its family, so the model changes when the image gets a newer CLI. With Claude Code 2.1.354, `opus` runs Claude Opus 5.6, `sonnet` Sonnet 5.6 and `haiku` Haiku 5.5. To pin a model, set its full ID; a project that sets one keeps it:

```yaml
spec:
  agents:
    credentialsSecretName: agent-credentials
    implement:
      model: claude-opus-5-6
```

The Desk and the Costs page show the model that ran, for example `claude-opus-5-6`. The AgentTask status keeps the configured alias of each call in `requestedModel`.

## Mistral Vibe models

Set `agents.vibe.models` to make aliases available to Vibe roles and `/agent use`.
The alias is passed to `vibe --model`; see [Mistral Vibe with a subscription](../guides/mistral-vibe.md) for model IDs and security.

## Roles

Every role and profile has these fields:

| Field | Engines | Meaning | Default |
|-------|---------|---------|---------|
| `engine` | – | `claude`, `claude-api`, `cursor` or `vibe`. | `claude` |
| `model` | all | e.g. `opus`, `auto` on cursor, or a configured Vibe alias. | see above; cursor and Vibe pick their own when unset |
| `effort` | claude, vibe | Both: `low`, `medium`, `high`, `xhigh` or `max`. | the role's, see above; other engines get none; the conflict role follows the implementer |
| `maxBudgetUSD` | claude | Spend cap per call, e.g. `"5"`. | – |
| `allowedTools` | claude, vibe | Replaces the role's tool list. Vibe translates the engine-neutral names and `Bash(command:*)` rules to its own tool and bash policy. | the role's |
| `instructions` | both | Added to the role's prompt: house rules, test commands. | – |
| `fallback` | both | `{engine, model, effort}` to run on while the engine is at a usage limit, see [Fallback engine](#fallback-engine). | – |
| `subagents` | claude | Up to 8 helpers the role delegates to, see [Subagents](#subagents). | none |
| `readGate` | claude | `{minLines}`: block whole reads of big files, see [Read gate](#read-gate). | no gate |
| `bashMaxOutputChars` | claude | Sets Claude Code's `BASH_MAX_OUTPUT_LENGTH` for the role's calls: longer Bash output is cut before it fills the context. 1,000 to 200,000. A conflict role's value replaces the implementer's. | not set: Claude Code's own limit |

`review` also has:

| Field | Meaning | Default |
|-------|---------|---------|
| `reviewers` | Which reviewers run: `bugbot`, `security`. | both |
| `maxIterations` | Review and fix rounds per push. It also bounds the fixes of a broken [areas file](areas-file.md#keeping-the-file-current), without reviewers too. | `2` |
| `retries` | How often a reviewer that failed for a passing reason (an engine outage) is called again. `0` turns it off. | `2` |
| `retryAfter` | How long [autopilot](../guides/pauses.md#when-it-pauses) waits before it asks for one more review of a head whose reviewers all failed that way. | `15m` |
| `reviewerSettings` | Per reviewer, by `name`: `maxInlineDiff`, the largest diff in characters pasted into its prompt. A larger diff is only referenced and read through git. `0` never pastes it. | `150000` |

A lower `maxInlineDiff` saves input tokens, but the reviewer then reads files itself. Compare the *Review rounds* in the [Metrics tab](../guides/budgets-and-spend.md#the-metrics-tab); go back up if the cost per call or the rounds rise.

`implement` and every profile also have:

| Field | Meaning | Default |
|-------|---------|---------|
| `stepSession` | How a run that works in steps goes on after each step: `resume` continues the same session, `fresh` starts a new one. Set on `implement`, it applies to the profiles too. | `resume` |
| `maxStepLines` | The step-size gate: once the uncommitted change passes this many lines, the agent is told to finish the step. At least 1. A profile without one takes `implement`'s. | off |

With `resume`, the agent remembers everything, but each step carries the
whole session and costs more as the run goes on. With `fresh`, each step
after the first gets the issue, the earlier steps' summaries, the agent's
notes and new comments: it costs about as much as the first step, but
forgets what is in neither notes nor code. The *Implementer steps: resumed
vs fresh* table in the Metrics tab compares the two.

The step-size gate is claude only; a cursor role just gets the sentence
"Keep a step under N changed lines where you can." (see
[`spec.checkpoint`](lifecycle-and-ci.md#speccheckpoint)).

### Conflict role

`implement.conflict` is the role that resolves the conflicts of a
[conflict run](../guides/while-the-agent-works.md#merge-conflicts), for every profile. Unset, the
implementer resolves them in its own session. Set, it handles a conflict
run that asks nothing else of the implementer (no new comments, CI fix or
revisit).

It has the [role fields](#roles). Each field you set replaces the issue's
implementer's; an unset field is the implementer's. The exception is
`engine`: it defaults to `claude`, so a conflict role on an implementer
that runs on cursor moves the conflict call to claude unless you set
`engine: cursor`. A conflict role on another engine takes neither the
implementer's model and effort nor a fallback on its own engine. It also
has:

| Field | Meaning | Default |
|-------|---------|---------|
| `freshSession` | Start a new session from the issue, the agent's notes and the conflicting files, and keep the implementer's session for later. `false` resumes the implementer's session on the conflict role's model, if the engine is the same. | `true` |

A fresh call on a lighter model is cheaper for a mostly mechanical merge.

### Web research

`agents.spec.webResearch` lets the planner and the Desk plan chat look
things up through the [web subagent](../concepts/glossary.md#web-subagent);
see [Web research](../guides/web-research.md) for examples. Its one field,
`model`, is the subagent's model; empty takes the spec role's. Unset
`webResearch` means no web research. It is claude only, and no other role
has it. A subagent of the role may not be named `web`.

## Subagents

A role's `subagents` are helpers the agent hands work to, so it keeps its
own context small. They are claude only, and the default is none: claude
then uses its built-in helpers as it likes. Each one has:

| Field | Meaning |
|-------|---------|
| `name` | Lowercase letters, digits and `-`, starting with a letter, at most 40 characters. |
| `description` | When to use it. Required. |
| `model` | Its model. Empty takes the role's. |
| `tools` | From `Read`, `Grep`, `Glob`, `WebFetch`, `WebSearch`, `Bash`, `Edit`, `Write`, `NotebookEdit`, `TodoWrite`. Empty is claude's default. |
| `prompt` | Its instructions. Required. |

A subagent whose `tools` list `Write` or `Edit` is a
[writer](../concepts/glossary.md#writer); every other one is a reader, like
the [scout](../concepts/glossary.md#scout) in the example. The role is told
to delegate searches, lookups and log reading to the readers. With a
writer, it is also told to give it boilerplate (tests, fixtures, configs)
with a short spec and one reference file, and to review the result. A
writer answers with the paths it wrote only, so its code never fills the
role's context. Give a writer only work that follows an existing file.

On cursor, a role runs without its subagents, and the run log says so.

The *With vs without subagents* table in the Metrics tab shows whether
delegation pays: a lower cost per call *with* means it does.

## Read gate

Models often read big files whole anyway, even when told to delegate. A
role's [read gate](../concepts/glossary.md#read-gate) makes it a rule:

- Reading a file of more than `minLines` lines whole is denied, unless the
  call reads a section. Images, PDFs and notebooks go through.
- Shell commands that dump such a file (`cat`, `head`, `tail`, `less`,
  `more`) are denied, unless they read at most `minLines` lines.
- Subagents are exempt: reading big files is the scout's job.

A denied call tells the agent to ask a subagent or read a section, and the
agent goes on. The gate fails open: an error lets the call through, so it
never fails a run.

| Field | Meaning | Default |
|-------|---------|---------|
| `minLines` | Files over this many lines are gated, at least 100. | `350` |

`readGate: {}` turns it on with the default; unset, there is no gate. Like
subagents it is claude only: on cursor the role runs without it.

## Per-issue model and effort

On top of its profile, an issue can pick the implementer's engine, model and
effort with labels, set by `/agent use` and `/agent effort` or by hand (see
[Model and effort](commands.md#model-and-effort)). Only the models in
`agents.models`, plus those of the profiles and `implement`, are allowed:

```yaml
agents:
  models:
    - {engine: claude, model: opus}
    - {engine: claude, model: claude-opus-5-6, alias: opus-5-6}
    - {engine: cursor, model: auto}
  maxEffort: high
```

Each entry has `engine`, `model` and an optional `alias`, the name labels use. Unset, the list is the [aliases](#claude-models) `opus`, `sonnet` and `haiku`, all on claude. An empty list `[]` allows only the models of the profiles and `implement`.

The planner sets one `agent-profile::` label, which fixes model and effort, and no effort label. A label you set wins over the profile and is kept when the milestone is planned again. `maxEffort` caps these labels only, never a role's or profile's own `effort`.

## Profiles

Profiles are the implementer [tiers](../concepts/glossary.md#tier) an issue
picks with a label. The default four, lowest first, with each
`description`, the rubric the planner reads:

| Tier | Model | Effort | Description |
|------|-------|--------|-------------|
| `fast` | `sonnet` | `medium` | Follows an existing pattern, touches a few files, adds no new API, type or migration, leaves no decision open (docs, config, tests of existing code, small UI changes). |
| `balanced` | `sonnet` | `high` | New logic in one package or one area of the UI, with a clear spec and some edge cases. |
| `strong` | `opus` | `medium` | Crosses layers (for example API, controller and Desk), changes a CRD or the store schema, or needs design within the issue. |
| `deep` | `opus` | `high` | Concurrency, reconcile or state-machine logic, security, spend accounting, stream parsing, changes that can lose data, or work whose earlier attempt failed. |

The planner picks the lowest tier whose description fits, one up when in doubt, and gives a one-line reason. It sets one `agent-profile::<name>` label. The example [above](#example) lists the four tiers, with cursor as the [fallback](#fallback-engine) of the two Sonnet tiers; write your own descriptions to change the rubric.

A profile has `name`, `description`, the [role fields](#roles) and the implementer's `maxStepLines`. An issue with a missing or unknown label runs on `implement`. A label you set by hand is never replaced when the milestone is planned again. A project that lists profiles replaces the default four. The pilot can raise an issue's tier with [`setTier`](../guides/pilot.md#raise-an-issues-tier).

## Fallback engine

A role or profile can name a fallback: another engine and model to run on
while its own engine is at a usage limit, for example when cursor's monthly
budget is used up.

```yaml
profiles:
  - name: fast
    engine: cursor
    model: auto
    fallback: {engine: claude, model: sonnet}
review:
  engine: cursor
  model: auto
  fallback: {engine: claude, model: sonnet, effort: medium}
```

When the role's engine reports a limit and the fallback's engine is not
limited, the same request runs on the fallback at once, and the run report
says so. The fallback starts a new session with the full context. When the
fallback's engine is limited too, the run waits for the reset.

With `agents.fallbackAtPercent`, a role switches already when a usage
window of its engine is that full, which keeps headroom for the roles
without a fallback. Only claude reports its windows. The threshold never
makes a run wait.

A cursor role with a fallback also switches while the Cursor account is in
the slow pool: past the plan's usage Cursor delays every request by seconds
without an error. The runner asks Cursor's dashboard API at most every 10
minutes and treats an unreadable answer as "not slow". This never makes a
run wait.

The fallback must be on another engine and name an allowed model, by name or alias. `effort` is claude only. The role's other fields stay. Model and effort labels on an issue change the implementer, not its fallback. The condition `FallbacksValid` on the AgentProject names the roles whose fallback is broken, so you see a mistake before a limit needs it.

An issue with a [companion repository](../concepts/glossary.md#companion-repository)
needs a claude implementer. When the implementer is on cursor, it runs on
its fallback if that is claude, else on `implement` if that is claude, and
the run report says so. Without either, the run fails before any agent
call. A companion run never falls back to cursor: at a claude limit it
waits.

## Usage cap

While any `claude` usage window with a reset still ahead is at or over the [usage cap](../concepts/glossary.md#usage-cap), the operator starts no new autonomous run: issue runs (including CI-fix and conflict runs), Spec runs, Dependencies assessments, [lessons](../guides/lessons.md) runs, and pilot runs that only assess events or write the retrospective. Runs already going finish. Fallbacks and `fallbackAtPercent` act inside runs as before. Task chat turns, Desk plan turns and pilot runs that answer an owner's message, refine a prompt or draft a follow-up still run. An interrupted run restarts. The hold ends at the latest reset among the windows at or over the cap. All projects share the freshest `claude` reading of the install; usage outside the operator is only seen after its next call. Set `100` to turn the cap off: only hard limits then defer. In the Desk, the sidebar marks the cap on each `claude` usage meter and shows it in a line below them. While the cap holds, the line says until when runs wait. With several projects, you see the lowest cap, and the line's tooltip names each project's cap. A meter whose window has reset keeps its old value, muted, until the next `claude` call brings a new reading.

```yaml
spec:
  agents:
    credentialsSecretName: agent-credentials
    maxUsagePercent: 90
    implement:
      model: opus
```

## Engines

| | `claude` | `claude-api` | `cursor` |
|-|----------|--------------|----------|
| Credential | `CLAUDE_CODE_OAUTH_TOKEN` only | `ANTHROPIC_API_KEY` only | `CURSOR_API_KEY` |
| Structured answers | built in | built in | from the prompt |
| Tool restrictions | yes | yes | none; read-only roles get their changes reset |
| Resumes sessions | yes | yes | yes |
| Reports cost | yes (notional with a subscription) | yes | no |
| Live transcript | thinking, messages, tool calls | same | messages, tool calls |
| Subagents, read gate, step-size gate | yes | yes | no |
| Effort | yes | yes | no |

`claude-api` is the Claude Code CLI billed to an Anthropic API key, with
the same models and efforts as `claude`. Each run gets exactly one Claude
credential, also when both are in `credentialsSecretName`. A `claude-api`
call without `ANTHROPIC_API_KEY` counts as a one-hour usage limit of
`claude-api` ("ANTHROPIC_API_KEY is not set"), so the role's
[fallback](#fallback-engine) takes over.

Sessions are kept per role and engine. Switching an issue to a profile on
another engine, from `claude` to `claude-api` too, starts a new session with
the full context.

## API credit

```yaml
agents:
  credits:
    - engine: claude-api
      usd: "100"
      resetDay: 1
```

`credits` holds the monthly [API credit](../concepts/glossary.md#api-credit)
of an engine, one entry per engine. The operator adds up what the engine's
calls cost since the last reset day and writes it to
[`status.engineCredits`](agentproject.md#statusenginecredits). When the
spend reaches `usd`, the engine counts as at its usage limit until the next
reset day: roles with a [fallback](#fallback-engine) run on it, the others
wait.

| Field | Meaning | Default |
|-------|---------|---------|
| `engine` | The engine the credit pays for. | – |
| `usd` | The credit per month, a decimal string above 0. | – |
| `resetDay` | Day of the month the credit renews at 00:00 UTC, 1 to 28. | `1` |

The answer "credit balance is too low" is a usage limit too: with a credit
for the engine it lasts until the next reset day, else the usual backoff
applies. A complete setup is in
[Use a monthly API credit](../guides/budgets-and-spend.md#use-a-monthly-api-credit).

## Language
```yaml
agent:
  language: de
```

`agent.language` is a language tag such as `en`, `de` or `pt-BR`. Every
agent writes all it produces (comments, titles, commit messages, decisions,
research results) in it, even when the owner or the sources use another
language. Quotes, code, identifiers and error messages stay as they are.

It applies to every project and role, the [pilot](../concepts/glossary.md#pilot)
and Desk chats included. There is no per-project setting. The default is
`en`. `""` turns the rule off: the agents copy the language they read. An
invalid tag fails `helm install` and `helm upgrade`. Running pods keep their
language until they restart.

## Next

- [AgentProject](agentproject.md): the other field groups.
- [Agent image](agent-image.md): what the agents run in.
- [Roles](../concepts/roles.md): what each role does.
- [Experiment](experiment.md): `implement.experiment`, arms side by side.

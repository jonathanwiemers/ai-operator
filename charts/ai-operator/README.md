# ai-operator Helm chart

Installs the ai-operator, its CRDs and RBAC, and (optionally) the service
accounts that agent pods use in the namespaces hosting your `AgentProject`s.
The operator ClusterRole includes cluster-wide `get;list;watch` on `nodes`.
The operator reads them to create an agent pod only when its CPU and memory
requests fit on a node. Without the permission it falls back to the project
caps (`maxConcurrentRuns`) only and logs this once.
The operator ClusterRole includes `get` on `pods/log` (stall checks and
pilot evidence for hung runs; see
[Stall detection](../../docs/contributing/design.md#stall-detection)); the UI role stays
`get` on `pods` and `pods/log` only. AgentProject
`spec.lifecycle.stallAfter` and
`lifecycle.stallCheckInterval` are CRD fields, not chart
values: set them on each `AgentProject` (see
[Lifecycle and CI](../../docs/reference/lifecycle-and-ci.md#speclifecycle)). The same goes
for `spec.autopilot.maxParallel`: how many issues
of an autopilot milestone run at the same time, overridden per milestone by
an `/agent parallel N` line; keep `spec.maxConcurrentRuns` above it (see
[AgentProject](../../docs/reference/agentproject.md#specautopilot)).

```sh
helm install ai-operator oci://ghcr.io/jonathanwiemers/charts/ai-operator \
  --version 2026.10.1 \
  --namespace ai-operator-system --create-namespace \
  --set 'agent.namespaces={agents}' --set agent.createNamespaces=true
```

Releases use calendar versions `YEAR.MONTH.N`: `2026.10.1`, `2026.10.2`, …
Chart version, app version and image tags are always the same, so
`--version 2026.10.3` installs operator and agent images `2026.10.3`.
Available versions are listed on the [releases page](https://github.com/jonathanwiemers/ai-operator/releases).

Upgrade with `helm upgrade ai-operator oci://ghcr.io/jonathanwiemers/charts/ai-operator --version <new>`.
The CRDs are part of the templates, so they are upgraded too.

**Upgrade note:** from this release on, the AgentProject and AgentProjectSet CRDs have no `spec.crossRepo`, no template `crossRepo`, no `status.droppedTargets` and no `CrossRepoReady` condition. A manifest that still carries `spec.crossRepo` (on an AgentProject or in an AgentProjectSet template) fails to apply, so remove the field first. Companions come from `crossRepo.allowedProjects` (`--cross-repo-allowed-projects`) and `crossRepo.pathLimits` (`--cross-repo-path-limits`).

## Values

| Key | Default | Description |
|-----|---------|-------------|
| `image.repository` | `ghcr.io/jonathanwiemers/ai-operator` | operator image |
| `image.tag` | chart `appVersion` | |
| `image.pullPolicy` | `IfNotPresent` | |
| `imagePullSecrets` | `[]` | for private registries; set on the operator pod and on the agent service accounts in each of `agent.namespaces` (the Secret must exist there) |
| `nameOverride`, `fullnameOverride` | `""` | |
| `replicaCount` | `1` | with more than 1, only the leader serves the webhook receiver and the job API |
| `leaderElection` | `true` | |
| `logLevel` | `info` | `debug`, `info`, `error` |
| `defaultOwners` | `[]` | GitLab usernames mentioned when a task needs a human, for AgentProjects without `spec.notify.users`; a milestone line `/agent owners @a @b` overrides them |
| `crossRepo.allowedProjects` | `[]` | full paths of the GitLab projects any issue may change as its companion repository, besides its own project, or globs (`*` within one path segment, `**` across segments, e.g. `my-group/**`; an invalid glob stops the operator at startup); together with `neverProjects` the only gate for a companion, no AgentProject or milestone line has to name it; empty turns cross-repo changes off |
| `crossRepo.neverProjects` | `[]` | full paths or globs (as in `allowedProjects`, e.g. `my-group/secret*`) of the GitLab projects that are never a companion, even when `allowedProjects` names them (`--cross-repo-never-projects`): repositories whose content must stay out of agent pods |
| `crossRepo.pathLimits` | `[]` | list of `{project, paths}` (`--cross-repo-path-limits`): a companion in a project that `project` (full path or glob) matches may change only the union of the matching entries' gitignore-style `paths`; without a match, the whole tree except `.gitlab-ci.yml`, `.gitlab/`, `.gitmodules`, symlinks and submodules. A pattern matching `.gitlab-ci.yml`, `.gitlab/` or the whole tree stops the operator at startup |
| `selfProject` | `""` | full path of the GitLab project the operator is built from (`--self-project`, e.g. `my-group/ai-operator`): a [companion](../../docs/guides/cross-repo-changes.md#how-a-companion-lands) of one of its merge requests lands once the running operator is a release (`YEAR.MONTH.N`, the image's build version) that contains the merge. Empty: that project's companions follow the tag rule like any other project's |
| `lessons.operatorProject` | `""` | full path of the GitLab project (`--lessons-operator-project` of the operator and the Desk, e.g. `my-group/ai-operator`) that gets the issues of accepted lessons about the operator's built-in prompts. Empty: lessons only propose changes to each project's own guidance. `spec.lessons.enabled: false` turns an AgentProject's lessons off |
| `crds.install` | `true` | install and upgrade the CRDs |
| `crds.keep` | `true` | keep the CRDs, and with them all AgentProjects and AgentTasks, on `helm uninstall` |
| `serviceAccount.create` | `true` | |
| `serviceAccount.name` | release full name | |
| `serviceAccount.annotations` | `{}` | |
| `agent.image.repository` | `ghcr.io/jonathanwiemers/ai-operator-agent` | default agent image for AgentProjects without `spec.agents.image` (CLIs, `mise` and `rustup` for the toolchains a repository pins); empty disables the default |
| `agent.image.tag` | chart `appVersion` | |
| `agent.logLevel` | `logLevel` if it is `debug`, `info` or `error`, else `info` | `debug`, `info`, `error` for the agent pods; `spec.agents.logLevel` overrides it per project |
| `agent.language` | `en` | a language tag (`en`, `de`, `pt-BR`); every agent writes in it. `""` turns the rule off. Pods pick up a change when they next start |
| `agent.maxUsagePercent` | `80` | usage cap, 1 to 100: no new autonomous agent run starts while a `claude` usage window is at or over it. `100` turns it off; `spec.agents.maxUsagePercent` overrides it per project |
| `agent.serviceAccountName` | `ai-operator-agent` | must match `spec.agents.serviceAccountName` of your AgentProjects |
| `agent.namespaces` | `[]` | namespaces that host AgentProjects; the chart creates the agent service account and RoleBinding there |
| `agent.createNamespaces` | `false` | also create those namespaces |
| `agent.pilotClusterRead.enabled` | `true` | the pilot may read pods, pod logs and events in `agent.namespaces` and the release namespace, and nodes; never Secrets, no writes. The chart creates the service account `<agent.serviceAccountName>-pilot` with the same `imagePullSecrets` in each of `agent.namespaces`; only the pilot's pods use it, and only in AgentProjects that use `agent.serviceAccountName`. Pull secrets you added to the agent service account by hand are missing on it: set `imagePullSecrets` instead. `false` creates none of this |
| `agent.networkPolicy.enabled` | `false` | NetworkPolicy for agent pods in `agent.namespaces`: no ingress, no egress to blocked CIDRs |
| `agent.networkPolicy.allowedCIDRs` | `[]` | private destinations still allowed (Kubernetes API endpoints, self-hosted GitLab, mirrors) |
| `agent.networkPolicy.blockedCIDRs` | link-local, RFC 1918, CGNAT, IPv6 ULA / link-local | |
| `agent.networkPolicy.dnsSelector` | pods labelled `k8s-app: kube-dns` | where DNS is allowed |
| `metrics.port` | `8080` | |
| `metrics.service.enabled` | `false` | expose metrics through a Service |
| `metrics.service.type`, `metrics.service.annotations` | `ClusterIP`, `{}` | |
| `healthProbePort` | `8081` | |
| `gitlab.rateLimit.reserve` | `20` | requests of GitLab's per-minute bucket that the operator's and the Desk's background reads (polls, discovery, Desk reads) leave to work calls: at or below it they wait for the reset |
| `webhook.enabled` | `true` | serve the GitLab webhook receiver (`POST /hooks/gitlab`) and its Service `<release>-webhook`; see below |
| `webhook.port` | `8082` | port of the receiver and of the Service |
| `webhook.service.type`, `webhook.service.annotations` | `ClusterIP`, `{}` | |
| `jobs.enabled` | `false` | serve the job API (`/api/v1/jobs`), through which other apps start small agent jobs; see [Jobs of other apps](#jobs-of-other-apps) |
| `jobs.port` | `8083` | port of the job API and of its Service `<release>-jobs` |
| `jobs.service.type`, `jobs.service.annotations` | `ClusterIP`, `{}` | |
| `jobs.clients` | `[]` | the apps that may start jobs, at least one with `jobs.enabled`; fields under [Jobs of other apps](#jobs-of-other-apps) |
| `resources` | 50m / 64Mi requests, 256Mi limit | |
| `podSecurityContext`, `securityContext` | non-root, read-only root FS, no capabilities | |
| `nodeSelector`, `tolerations`, `affinity`, `podAnnotations`, `podLabels` | | |
| `extraArgs` | `[]` | extra operator flags |

### GitLab webhooks

With `webhook.enabled`, the operator listens on `webhook.port` for GitLab
project hook deliveries on `POST /hooks/gitlab`. A delivery wakes the
sync of the AgentProjects on that GitLab project whose
`spec.webhook.secretRef` matches the hook's secret token; projects without a
`secretRef` are never woken. A burst of deliveries for one project leads to
at most one sync per 5 seconds (the last delivery is never lost). A job event
wakes nothing: it only updates the CI jobs in the status of the AgentTasks that
have its pipeline.

The chart renders no route: exposing `<release>-webhook` to GitLab (an
HTTPRoute or Ingress for `/hooks/gitlab`) is up to the cluster.

With `spec.webhook.enabled: true` and `spec.webhook.url` (the public URL of
`/hooks/gitlab`), the operator registers the project hook itself: one hook
for issues, notes, merge requests, pipelines, pushes, milestones and (unless
`spec.webhook.jobEvents` is `false`) jobs, with SSL verification and the
`secretRef`'s token. It updates that hook when the URL, the secret or
`jobEvents` changes, looks it up hourly to recreate one deleted by hand,
and deletes it when `enabled` is switched off; other hooks are left alone.
This needs the bot's Maintainer role. The AgentProject's `WebhookRegistered`
condition tells how it went (`Registered`, `Forbidden`, `Invalid`, `Failed`);
a failed registration never fails the sync, polling goes on.

While deliveries arrive, polling slows down to save the bot's API budget: a
project is fully synced on every delivery and every
`spec.webhook.fallbackInterval` (default `10m`); in between, each
`pollInterval` lists only the milestones (milestone changes cause no
deliveries) and syncs fully when a planned one changed, appeared or vanished,
or the AgentProject's spec changed. After `spec.webhook.silenceThreshold`
(default `30m`) without a delivery, after a restart (deliveries are kept in
memory) or without `secretRef`, every poll is a full sync again. Steps that
only time advances (infra retries, auto-resume, the main health interval) run
on full syncs, so up to `fallbackInterval` late while deliveries arrive. The
`WebhookDeliveries` condition (`Receiving` or `Silent`) and
`status.webhook.lastDeliveryTime` show the state.

Only the leader serves the receiver. With `replicaCount` above 1, a delivery
that reaches a non-leader pod fails and GitLab's own retry covers it.

### Jobs of other apps

With `jobs.enabled`, the apps in `jobs.clients` can start small agent jobs
over HTTP (`POST /api/v1/jobs`). Off, the chart opens no port and grants no
rights for it. On, it renders:

- the ConfigMap `<release>-jobs` with the clients, mounted into the operator
  and passed as `--jobs-config`, next to `--jobs-bind-address`. A change
  restarts the operator. It names Secrets and never holds their values.
- the Service `<release>-jobs`. The chart renders no route and no
  NetworkPolicy for it: exposing the API is up to the cluster. Only the leader
  serves it, so with `replicaCount` above 1 a request that reaches another
  pod fails.
- a Role and RoleBinding `<release>-jobs` in each client's project namespace,
  which let the operator create Secrets there (the jobs' MCP tokens), and
  `agentjobs` rules for the agent pods.
- with `ui.enabled`, the name, project and `maxConcurrent` of each client in the
  UI's configuration, and `get`/`list`/`watch` on `agentjobs` in its ClusterRole,
  for the [Jobs page](../../docs/guides/run-jobs-from-your-app.md#see-the-jobs-in-the-desk).

```yaml
agent:
  namespaces: [agents]
jobs:
  enabled: true
  clients:
    - name: paintbox
      oidc:
        issuer: https://login.example.com
        audience: "312345678901234567"
        subject: "298765432109876543"
      callbackSecret: {name: paintbox-jobs, key: callback}
      project: {namespace: agents, name: paintbox}
      models: [sonnet]
      mcpHosts: [paintbox.example.com]
      callbackHosts: [paintbox.example.com]
      maxCostUSD: "1.00"
      maxTimeout: 15m
      maxConcurrent: 2
```

A client logs in in exactly one way, `oidc` or `tokenSecret`. Its Secrets live
in the release's namespace.

| Field of a client | Required | Description |
|-----|---------|-------------|
| `name` | yes | unique; at most 30 lowercase letters, digits and inner hyphens |
| `oidc` | one login | `{issuer, audience, subject}` of a service account of an OIDC provider, whose JWT access tokens the app sends: the exact `iss`, a value of `aud`, and the `sub`. Put long numeric IDs in quotes, YAML would read them as numbers; the chart refuses those |
| `tokenSecret` | one login | `{name, key}` of a Secret with a fixed bearer token; `key` defaults to `token` |
| `callbackSecret` | with `callbackHosts` | `{name, key}` of a Secret with the key that signs callbacks; `key` defaults to `callback` |
| `project` | yes | `{namespace, name}` of the AgentProject whose credentials, image and engine the jobs use; the namespace must be in `agent.namespaces` |
| `models` | yes | model names the app may ask for (claude engine) |
| `mcpHosts` | yes | exact hosts, with an optional port, of the MCP servers the app may name, and of the `link` it may give a job; https only, no wildcards |
| `callbackHosts` | no | the same for callback URLs; without it the app gets no callbacks |
| `webSearch` | no | whether the app may give a job web search, with `webSearch` in its request; `false` by default |
| `maxCostUSD` | yes | the most one job may cost, a decimal string |
| `maxTimeout` | yes | the longest one job may run, a duration from `10s` to `24h` |
| `maxConcurrent` | yes | how many of the app's jobs run at once; more wait |

The chart fails for an incomplete client and names the client and the field.
An invalid value, such as a host with a wildcard, stops the operator at start.

### Project sets

One `AgentProjectSet` ([Project sets](../../docs/guides/project-sets.md)) makes
the operator work in every project of a GitLab group. The chart installs the
`AgentProjectSet` CRD with the others (`crds.install`) and the Desk's service
account may read sets. Fields: [AgentProjectSet](../../docs/reference/agentprojectset.md).

### Research

Research runs (`AgentResearch`, see [Research](../../docs/guides/research.md))
store their results in Postgres. The feature is off while
`research.database.host` is empty. The chart installs the `AgentResearch` CRD
either way. With a host the operator connects as the owner, applies the
migrations and grants at start (retrying while the database is unreachable)
and deletes expired results hourly; see
[Research internals](../../docs/contributing/research.md#database). It
also runs the research controller: one pod per run, whose runner logs in
with the project's `spec.research.writerSecret`. The agent Role gets
`get` on `agentresearches` and `get`/`patch` on their status. The operator
chooses each run's agent from `research.candidates` and leaves an engine to
the factory once it is limited or at `research.maxUsagePercent`; see
[Choosing agents](../../docs/guides/research.md#choose-agents). With `ui.enabled`
the UI logs in with `readerSecret` and its ClusterRole gets
`get`/`list`/`watch` on `agentresearches` for its Research section and on
`agentplans` (milestone plans), plus a Role `…-plan-write` in each
`agent.namespaces` entry with `create`/`delete`/`get`/`list`/`watch`/`patch`
on `agentplans` and `patch` on `agentplans/status` (see
[Plan a milestone](../../docs/guides/steer-from-the-desk.md#plan-a-milestone)); `ui.research.*` is under
[Web UI](#web-ui).

| Key | Default | Description |
|-----|---------|-------------|
| `research.database.host` | `""` | Postgres host; empty turns research off |
| `research.database.port` | `5432` | |
| `research.database.name` | `""` | database, required with a host |
| `research.database.sslMode` | `require` | libpq `sslmode`: `disable`, `require`, `verify-ca` or `verify-full` |
| `research.database.ownerSecret` | `{name: "", usernameKey: username, passwordKey: password}` | login of the operator (owns the schema), a Secret in the release's namespace; `name` is required with a host. Passed as the env `AI_RESEARCH_DB_USER`/`AI_RESEARCH_DB_PASSWORD` |
| `research.database.readerSecret` | `{name: "", usernameKey: username, passwordKey: password}` | login of the UI (read only), a Secret in the release's namespace; `name` is required with a host and `ui.enabled`. Passed as the env `AI_OPERATOR_UI_RESEARCH_DB_USER`/`AI_OPERATOR_UI_RESEARCH_DB_PASSWORD` |
| `research.database.readerRole` | `""` | role the migrations grant read access to |
| `research.database.writerRoles` | `[]` | roles the migrations grant write access to: the logins of `spec.research.writerSecret` of the AgentProjects |
| `research.database.chatWriterRole` | `""` | role the migrations grant chat insert access to (the UI's chat login from `ui.chat.writerSecret`) |
| `research.database.networkPolicyPeer` | `{namespace: "", podLabels: {}}` | the database pods. With `agent.networkPolicy.enabled` and a `namespace`, the chart adds a NetworkPolicy `<agent role>-research-db` per agent namespace: pods with the label `ai.wiemers.me/research` (research runs, not tasks) may reach these pods on TCP `research.database.port` |
| `research.candidates.quick` | `claude/sonnet`, `cursor/auto` | agents tried in order for quick runs without `spec.agent`; `spec.research.candidates` of an AgentProject overrides them. Each entry is `{engine, model, effort?}`; passed as `--research-candidates-quick=engine/model[@effort],…` |
| `research.candidates.deep` | `claude/opus` (high), `claude/sonnet`, `cursor/auto` | the same for deep runs, passed as `--research-candidates-deep` |
| `research.maxUsagePercent` | `70` | research uses an engine only while all its usage windows (not reset since) are below this, 1 to 100, a fixed `spec.agent` included; passed as `--research-max-usage-percent` |
| `research.historyRetention` | `8760h` | how long the factory's history (comments, runs, CI, reviews, merges: the web UI's streams; every agent call in `agent_calls`; every review finding in `review_findings`; every problem that stopped the work and what was done about it in `pilot_cases` and `pilot_case_actions`; lesson proposals in `lesson_proposals`) and Desk chat messages are kept in the database; passed as `--history-retention` |

With the database of the Zalando postgres-operator on my-cluster (the
AgentProject's writer login and the UI part are in
[Research internals](../../docs/contributing/research.md#example-my-cluster)):

```yaml
research:
  database:
    host: ai-operator-postgres.ai-operator-system.svc.cluster.local
    name: ai_operator
    ownerSecret: {name: research-owner.ai-operator-postgres.credentials.postgresql.acid.zalan.do}
    readerSecret: {name: research-reader.ai-operator-postgres.credentials.postgresql.acid.zalan.do}
    readerRole: research_reader
    writerRoles: [agents.research_writer]
    networkPolicyPeer:
      namespace: ai-operator-system
      podLabels: {cluster-name: ai-operator-postgres}
```

### Plan

Milestone plans (`AgentPlan`): idle stop, retention delete, and spend cap.
The operator gets `idleTimeout`, `retention` and `maxBudgetUSD` as flags; the
UI config gets `maxBudgetUSD` and `maxBudgetUSDLimit`. The chart fails when
`maxBudgetUSDLimit` is below `maxBudgetUSD`, and invalid values stop the
operator at start or the UI from loading its config. Plans are started and
followed in the [Desk](../../docs/getting-started/turn-on-the-desk.md).

| Key | Default | Description |
|-----|---------|-------------|
| `plan.idleTimeout` | `30m` | after the last message or turn, how long a plan pod stays before it ends (phase Idle; the workspace stays for the next pod). A running turn or an unanswered message keeps the pod; `--plan-idle-timeout` |
| `plan.retention` | `720h` | how long plans are kept after their last message, turn or creation; the pod and workspace go with the plan; `--plan-retention` |
| `plan.maxBudgetUSD` | `"5"` | default spend cap per plan (USD decimal string); `--plan-max-budget-usd` and the UI's default for new plans |
| `plan.maxBudgetUSDLimit` | `"20"` | highest cap an owner may raise a plan to in the Desk; UI config only |

### Pricing

Cost of agent calls in `agent_calls` (needs `research.database.host`):

| Engine | Cost | `cost_source` |
|---|---|---|
| claude | the `total_cost_usd` claude reports (the notional API price), kept even when `pricing` has the model | `reported` |
| cursor, with tokens and a price in `pricing` | tokens × price, estimated by the operator when it writes the row | `estimated` |
| cursor without tokens or without a price | NULL, shown as "n/a", never $0 | `unknown` |

| Key | Default | Description |
|-----|---------|-------------|
| `pricing` | `{}` | prices in USD per million tokens under `models`, keyed `<engine>/<model>`, a bare model or `<engine>/*` (engine-wide fallback), looked up in that order; each with `input`, `output`, `cacheRead`, `cacheWrite` (missing = 0). Non-empty: rendered into the ConfigMap `<release>-pricing` (`pricing.yaml`), mounted into the operator and passed as `--pricing-file`; a change restarts the operator. Unknown keys or negative prices stop the operator at start |

```yaml
pricing:
  models:
    "cursor/auto": {input: 1.25, output: 10, cacheRead: 0.125, cacheWrite: 1.25}
    "cursor/*": {input: 3, output: 15, cacheRead: 0.3, cacheWrite: 3.75}
```

Prices apply to calls written after the operator starts with them; rows
already written keep their cost.

### Subagents

Not a chart value: a role of an AgentProject can have `subagents`, passed to
claude as `--agents` (claude only; the default is none). A read-only scout on
haiku and a writer on sonnet for the implementer:

```yaml
# AgentProject spec
agents:
  implement:
    readGate: {}        # optional: block whole reads of files over 350 lines
    maxStepLines: 400   # optional: tell it to close a step past 400 changed lines
    conflict:           # optional: resolve merge conflicts on sonnet, in a fresh session
      model: sonnet
    subagents:
      - name: scout
        description: Searches the code, looks things up on the web and reads logs. Use it for every search and lookup.
        model: haiku
        tools: [Read, Grep, Glob, WebFetch, WebSearch]
        prompt: You search and read for the implementing agent and never edit. Answer in bullets with exact names, paths and line numbers, no preamble. The caller checks line numbers before editing.
      - name: writer
        description: Writes boilerplate (tests, fixtures, configs, stubs that follow an existing file) from a short spec and one reference file.
        model: sonnet
        tools: [Read, Grep, Glob, Write, Edit]
        prompt: You write boilerplate for the implementing agent. Read the reference file it names and follow its patterns (naming, structure, imports, style). Write the files with Write or Edit. Never answer with code; answer with the list of paths you wrote, one per line.
```

A subagent whose `tools` list `Write` or `Edit` is a writer: the role is told
to hand it boilerplate with a short spec and one reference file, and what it
writes never enters the main context (it answers with paths only), at the
cost of its own calls. Every other subagent is a reader.

See [Subagents](../../docs/reference/agents-and-models.md#subagents) for how
the role is told to use it and how to compare the cost in the Spend tab, and
[Read gate](../../docs/reference/agents-and-models.md#read-gate) for what `readGate`
blocks (claude only, like `subagents`), and [Roles](../../docs/reference/agents-and-models.md#roles)
for `maxStepLines`, the step-size gate of draft runs (claude only too), and
[Conflict role](../../docs/reference/agents-and-models.md#conflict-role) for `conflict`.

### Web UI

The optional web UI, the Desk, where you steer the agents: answer prompts,
ask the pilot, chat with an agent and watch runs, CI and costs.
[Turn on the Desk](../../docs/getting-started/turn-on-the-desk.md) shows the
setup, [The Desk](../../docs/guides/desk.md) what it shows. It runs as its own
Deployment (`<release>-ui`) with a service account that can only read
AgentProjects and AgentTasks (and AgentResearches with
`research.database.host`). The exceptions are the milestone plans with
`research.database.host` (see [Research](#research)) and
`ui.research.allowCreate`: `create`/`delete` on AgentResearches in
`ui.research.namespace` only. Your answers and chat messages do not go
through the Kubernetes API: the UI writes them with its chat login into
the database, and the operator acts on them.

| Key | Default | Description |
|-----|---------|-------------|
| `ui.enabled` | `false` | |
| `ui.externalURL` | | URL users open, without a path, e.g. `https://ai.example.com`; required with `oidc`. The redirect URI is `<externalURL>/oauth2/callback` . With the UI enabled, the operator gets it as `--desk-url` (agent pods as `AI_DESK_URL`) for the "Answer in the Desk" links in the prompts it mirrors to GitLab and in its replies to comments; without it those carry no link. Each project's `spec.workflow.inputs` (default `[gitlab, desk]`; `[desk]` stops `/agent` and `/pilot` comments from being acted on) is described in the [AgentProject reference](../../docs/reference/agentproject.md#specworkflow) |
| `ui.auth.mode` | `oidc` | `oidc`, or `none`: no login, listens on `127.0.0.1` only (reach it with `kubectl port-forward`), no Service, no HTTPRoute |
| `ui.auth.sessionTTL` | `12h` | how long a login lasts when the provider returns no refresh token (it is then not renewed); roles are read at login |
| `ui.auth.renewAfter` | `15m` | how long a session cookie is valid before it is renewed with the refresh token |
| `ui.auth.idleTimeout` | `168h` | a login that was not renewed for this long ends |
| `ui.auth.maxLifetime` | `0s` | cap on a login from its start, fixed at login (a change applies to new logins only); `0s` leaves it to the provider |
| `ui.oidc.issuerURL` | | required with `oidc` |
| `ui.oidc.clientID` | | required with `oidc` |
| `ui.oidc.existingSecret` | | required with `oidc`: Secret with `session-key` (at least 32 characters) and, for confidential clients, `client-secret` |
| `ui.oidc.scopes` | `[openid, profile, email, offline_access]` | without `offline_access` the provider returns no refresh token: logins last `ui.auth.sessionTTL` and are not renewed |
| `ui.oidc.claims.username` | `has(claims.email) ? claims.email : claims.sub` | CEL expression giving the user name |
| `ui.oidc.claims.roles` | `has(claims.groups) ? claims.groups : []` | CEL expression giving the roles: a list, a string or a map whose keys are the roles (Zitadel: `claims["urn:zitadel:iam:org:project:roles"]`) |
| `ui.authorization.rules` | `[]` | `{roles: [...], projects: ["namespace/name", ...], transcript, steer, conversation, chat}`; a user with any of the roles sees the matching projects (all if `projects` is empty, globs allowed); `transcript: true` adds live transcripts and prompts, `steer: true` writing comments, the milestone chat included, `conversation: true` the bodies of the comments and Desk chat in the streams, `chat: true` posting Desk chat (needs `ui.chat.writerSecret`). `"*"` matches every user. Nobody sees anything without a rule. A research rule `{roles, research: read\|write, researches: ["namespace/name", ...]}` grants researches instead (no projects, no `transcript`, `steer`, `conversation` or `chat`), see [Access rules](../../docs/guides/desk.md#who-sees-what) |
| `ui.research.allowCreate` | `false` | let users with the research write grant start one-off researches and delete their own (needs `research.database.host`); renders a Role and RoleBinding with `create`/`delete`/`get` on `agentresearches` in `ui.research.namespace` only, see [Research rules](../../docs/guides/desk-access.md#research-rules) |
| `ui.research.namespace` | `""` | namespace the UI creates one-off researches in; required with `allowCreate` (the chart fails without it). One-offs run with an AgentProject there that has `spec.research.writerSecret` |
| `ui.chat.writerSecret` | `{name: "", usernameKey: username, passwordKey: password}` | Desk chat writer login, a Secret in the release's namespace; empty `name` turns chat off. Passed as `AI_OPERATOR_UI_CHAT_DB_USER`/`AI_OPERATOR_UI_CHAT_DB_PASSWORD`; needs `research.database.host` and `research.database.chatWriterRole` |
| `ui.gitlab.url`, `ui.gitlab.clientID` | | GitLab and its OAuth application (confidential, scope `api`, redirect URI `<externalURL>/oauth2/gitlab/callback`) for [steering](../../docs/guides/steer-from-the-desk.md#gitlab-comments-from-the-desk): users connect their account, see the comments and post in their own name |
| `ui.gitlab.tokenUser` | | instead of OAuth, for one user: the UI user name whose fixed GitLab token (key `gitlab-token`) the UI uses for them |
| `ui.gitlab.existingSecret` | `ui.oidc.existingSecret` | Secret with `gitlab-client-secret` (OAuth) and/or `gitlab-token` (`tokenUser`) |
| `ui.httpRoute.enabled` | `false` | Gateway API HTTPRoute for the UI's host |
| `ui.httpRoute.parentRefs` | `[]` | the Gateway (listener); required when enabled |
| `ui.httpRoute.hostnames` | host of `externalURL` | |
| `ui.httpRoute.timeouts` | `{}` | timeouts of the route's rule, e.g. `{request: 0s}` if the Gateway cuts the event stream |
| `ui.httpRoute.annotations` | `{}` | |
| `ui.networkPolicy.enabled` | `false` | allow ingress to the UI only from `ui.networkPolicy.from` (and to the probe port) |
| `ui.networkPolicy.from` | `[]` | NetworkPolicy peers, e.g. the Gateway's namespace |
| `ui.service.type`, `ui.service.annotations` | `ClusterIP`, `{}` | |
| `ui.port`, `ui.healthProbePort` | `9080`, `8081` | |
| `ui.webPush.enabled` | `true` | Web Push notifications while the Desk is closed. Push also needs `research.database.host` and `ui.externalURL`; without them it is off |
| `ui.webPush.allowedHosts` | `fcm.googleapis.com`, `*.push.apple.com`, `updates.push.services.mozilla.com`, `*.notify.windows.com` | host names push endpoints must be https on (anti-SSRF); `*.` matches any subdomain; an empty list allows no host |
| `ui.replicaCount` | `1` | replicas share logins through the session key, but refresh tokens rotate on use and renewals are single-flight per process: with more than 1 replica, a parallel renewal on another pod can lose and end the login. Logout revokes the refresh token at the provider |
| `ui.resources` | 20m / 48Mi requests, 192Mi limit | |
| `ui.nodeSelector`, `ui.tolerations`, `ui.affinity`, `ui.podAnnotations`, `ui.podLabels`, `ui.extraArgs` | | |

## Central OIDC broker

`oidcBroker.enabled` is `false` by default. When enabled, the chart starts one
`<release>-oidc-broker` Deployment and Service, with a `ReadWriteOnce` PVC for
its encrypted state. The broker is the only workload that receives the
bootstrap refresh token and state-encryption key. The trusted operator and the
broker also receive a separate credential-signing key so the operator can sign
project-scoped pod credentials and the broker can verify them after a restart.
Agent pods receive neither key nor a shared `VIBE_HOME`.

Create the bootstrap Secret in the release namespace before enabling the
broker. It needs `refreshToken`, `encryptionKey`, `credentialSigningKey`, and
`metricsToken`. The two keys are base64-encoded 32-byte key material;
`metricsToken` is a separate bearer token for trusted metrics scrapers.
`clientSecret` is optional for Mistral's public CLI registration; include it
only for a confidential client that requires one.

```sh
kubectl -n ai-operator-system create secret generic ai-operator-oidc-broker \
  --from-literal=refreshToken='…' \
  --from-literal=encryptionKey="$(openssl rand -base64 32)" \
  --from-literal=credentialSigningKey="$(openssl rand -base64 32)" \
  --from-literal=metricsToken="$(openssl rand -base64 32)"
```

Set `oidcBroker.issuer`, `clientID`, `organizationID`, `workspaceID` and
`bootstrapSecretName`. The first release supports one Mistral SaaS
subscription and one tenant. The broker returns the OIDC **ID token** with the
tenant headers expected by Vibe's CLI and caches it by the ID-token expiry.
Refresh-token rotation is serialized and persisted before ID-token validation,
so a transient JWKS or validation failure does not discard the rotated token.

The HTTP API has `GET /token?project=...` for a current token and
`POST /token/reject` with a JSON `project` and either `token` or `tokenSha256` body when Mistral rejects
a token. Both require the operator-issued signed pod credential. `GET /usage`
is a separate operator-scoped endpoint for the trusted operator's Desk usage
reading; it returns only sanitized month/week percentages and timestamps, never
the ID token or raw Billing response. Pod credentials and the metrics token
cannot call it. The Vibe helper stores only the SHA-256 digest of the last token
it returned; it uses `tokenSha256` when Vibe invokes the helper again with the
same cached token. Rejections are rate-limited per credential and project; a
limited caller receives `429` and should retry after the broker's refresh
cooldown. `GET /healthz` and `GET /readyz` are public probes returning only a
status; `/readyz` fails when no usable cached token remains and the last refresh
is degraded. `GET /metrics` requires either the `metricsToken` from the broker
Secret or a separate operator-scoped signed credential, and exposes token-free
refresh counters and timestamps plus Billing usage counters. The metrics token is never
given to agent pods. The operator injects the signed credential, broker URL,
tenant IDs and a pod-private `VIBE_HOME` into agent containers only; the runner
container receives none of them. MR 2 adds the one-shot Vibe engine and leaves
ACP/live chat for a later release.

Keep the broker at one replica. The Deployment uses `Recreate`, and the PVC has
`helm.sh/resource-policy: keep` so an uninstall does not delete the only state.
The broker inherits the installation-level `imagePullSecrets`, `nodeSelector`,
`affinity`, and `tolerations`; the corresponding `oidcBroker` scheduling values
can override them.

**Recovery:** the bootstrap refresh token is only used when no state exists.
After the first rotation it is normally dead, and changing `refreshToken` in
the Secret while encrypted state exists has no effect. To recover a lost or
rejected session, obtain a fresh OIDC refresh token, stop the broker, explicitly
delete the old broker state/PVC (the `keep` policy prevents accidental Helm
deletion), and recreate it with the updated Secret. This requires reauthentication;
it is not a routine Secret update.

**Residual crash window:** a hard crash or persistent write failure between the
provider's token exchange and the atomic state rename can still lose the newly
rotated refresh token. Graceful shutdown and immediate persistence reduce the
window but cannot make the provider exchange and local file transaction atomic.
The recovery procedure above is therefore required after that failure mode.

| Key | Default | Description |
|-----|---------|-------------|
| `oidcBroker.enabled` | `false` | Start the central broker and inject its agent-only pod credentials when projects opt into Vibe. |
| `oidcBroker.issuer`, `clientID` | | Mistral OIDC issuer and client ID. |
| `oidcBroker.organizationID`, `workspaceID` | | Tenant IDs sent to Vibe as headers. |
| `oidcBroker.bootstrapSecretName` | | Secret with `refreshToken`, `encryptionKey`, `credentialSigningKey`, `metricsToken` and optional `clientSecret`. |
| `oidcBroker.url` | in-cluster Service DNS over HTTP | Optional broker URL override; use HTTPS when TLS termination is provided externally. |
| `oidcBroker.port` | `8080` | Broker HTTP port. |
| `oidcBroker.state.size`, `storageClassName` | `1Gi`, cluster default | Encrypted state volume. |
| `oidcBroker.networkPolicy.enabled` | `false` | Restrict broker ingress to agent/operator pods and configured CIDRs. Agent egress allows the broker whenever the broker is enabled. |
| `oidcBroker.networkPolicy.namespace` | release namespace | Broker namespace for the optional NetworkPolicy peer. |
| `oidcBroker.networkPolicy.podLabels` | broker component label | Optional broker pod selector override. |
| `oidcBroker.networkPolicy.ingressCIDRs` | `[]` | Additional trusted node, CNI, or monitoring CIDRs for broker ingress. |
| `oidcBroker.nodeSelector`, `affinity`, `tolerations` | inherit installation values | Broker scheduling overrides. |

## Without Helm

`make deploy` applies the same resources with kustomize from `config/`
(CRDs, RBAC, the operator in `ai-operator-system`). Agent pods run in the
namespace of their `AgentProject`, and every such namespace needs the
`ai-operator-agent` service account bound to the agent ClusterRole (read
tasks and projects, patch `agenttasks/status`); the chart creates both for
every namespace in `agent.namespaces`. Without the chart, the pilot cannot
read the cluster, and you create the account yourself:

```sh
make deploy
kubectl create namespace agents
kubectl apply -f config/samples/agent_serviceaccount.yaml
```

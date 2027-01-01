# Security

A coding agent runs code and reads text that strangers may have written:
issues, comments, the repository itself. This page explains what the model
can and cannot reach, what the Desk login protects, and where your secrets
live. Read it before you give the operator a GitLab token.

## The starting point

Assume the model can do anything a shell in its container can do, including
following instructions someone planted in an issue, a comment or the code.
The operator is built so that even then the model cannot get your GitLab
token or access to your cluster, and cannot make something that has them
run its code.

## Two containers per pod

Every [task](glossary.md#task) runs in its own pod with two containers (see
[How it works](how-it-works.md#the-trusted-runner-and-the-agent-container)):

| | The runner | The agent container |
|--|------------|---------------------|
| Trusted | yes | no |
| Runs | the operator's own code | the agent CLI and the model's commands |
| Holds | the GitLab token, the pod's access to the cluster | the model credentials, the checkout |
| Talks to | GitLab, the cluster | the model provider, whatever the network allows |

What the agent container does **not** have:

- **No GitLab token.** The model cannot comment, push, merge or read other
  projects in your name. The runner does all of that.
- **No cluster credentials.** Only the runner gets the pod's service account
  token. That account may read its project and the tasks, and write only
  their status. It cannot read Secrets or change pods. The pilot's account
  [reads a little more](#what-the-pilot-can-read).
- **No look into the runner.** The containers do not share processes, so
  the model cannot read the runner's environment.

The model credentials (an Anthropic API key, a Claude subscription login, a
Cursor key, or a short-lived Mistral Vibe ID token) are exposed to the model.
Use provider-scoped credentials and spending limits. Vibe's refresh token and
broker keys never enter this container; see [Mistral Vibe with a subscription](../guides/mistral-vibe.md).

Each run gets exactly one Claude credential: a `claude` run never sees
`ANTHROPIC_API_KEY`, and a `claude-api` run never sees
`CLAUDE_CODE_OAUTH_TOKEN`. The operator only counts the
[API credit](glossary.md#api-credit); set a limit in the Console too.

## Commits move as git bundles

Git can run commands from a repository's own settings: hooks, filters and a
few config options. The model can change those settings in its checkout.
So the runner never runs git in the agent's checkout:

- The runner keeps its own copy of the repository, which only it touches.
- Before a run, it hands new commits to the agent container as a git
  bundle, a file that carries commits and nothing else.
- After a run, the agent container hands its commits back the same way.
  Importing a bundle cannot run anything.
- Everything the agent returns, its report, its diff and its answers, is
  treated as untrusted data.

## What the runner may push and merge

The runner and the operator limit themselves, also when the bot account in
GitLab has wider rights:

- They push only commits to branches that start with `agent/`, never to the
  default branch, never with force, and no tags. (One exception: the runner
  may fold the agent's own checkpoint commits on its branch.) The only tags
  are the releases the operator creates through the GitLab API.
- They merge only in your project, after the merge gate on autopilot, or
  in the issue's [companion repository](glossary.md#companion-repository),
  as below.
- They delete only `agent/` branches.
- A model never decides to merge. The operator merges by rule: CI green,
  review clean, the head unchanged.

### Companion repositories

An issue may change other projects, its companions, as many as it needs. Only the cluster
decides which projects can be one, in the chart, never an agent or a
project's configuration:

- **The allow-list** `crossRepo.allowedProjects` names them, by full path or
  glob. Empty, it turns cross-repo changes off.
- **The never-list** `crossRepo.neverProjects` wins over the allow-list. Put
  every repository there whose content must stay out of agent pods, for
  example one that holds live secrets. A never-listed project reaches no
  pod, no planner prompt and no project list.
- **Path limits** `crossRepo.pathLimits` keep changes in a matching project
  inside the folders you list. Without one, a change may touch the whole
  tree except the fixed guard.
- **The fixed guard** holds for every companion: no change to
  `.gitlab-ci.yml`, `.gitlab/` or `.gitmodules`, no symlink, no submodule,
  no merge commit, at most 1 MiB of added or changed files. The runner
  checks every commit before any push.

In another project, the runner and the operator write merge requests,
pipelines and branches only for the issue's own companions, and refuse any
project the cluster does not allow. The runner checks every companion tree
before it pushes any: one violation pushes nothing. All companions use the
one home project's token, held by the runner; the agent container holds no token. Autopilot
merges a companion only while its milestone is on autopilot, and only after
the home change is live. Otherwise the owners merge it.

The [pilot](glossary.md#pilot) runs in a pod with the same two containers,
and it cannot merge, push or close issues either. Its actions go through the
operator, which checks each one before it runs it.

Still use a GitLab account with as few rights as possible, and protect the
default branch. Autopilot needs the right to merge into it.

## What the pilot can read

To find the cause of a problem, an assessment of the
[pilot](glossary.md#pilot) may look things up. The model gets no token for
it: it asks the runner in its pod, which has a fixed list of read operations,
checks each request and redacts the answer.

**It can read:**

- **In GitLab,** in the project and the [companions](glossary.md#companion-repository)
  the cluster allows: issues with their comments and links, merge requests
  with their discussions, approvals and diffs, pipelines, jobs and job logs,
  commits, files and folders.
- **In the cluster,** in the agent namespaces and the operator's namespace:
  the state of every pod (phase, conditions, restarts, how it ended, images,
  resources, node) and all events; the logs of *this project's* pods; the
  [tasks](glossary.md#task) and the settings of this project; and of other
  projects' tasks the name, type and phase.
- **All nodes:** their conditions, taints and room, and what the readable
  pods request on them.

**It cannot read:**

- Secrets, ConfigMaps, or anything in another namespace.
- Environment values, volumes, annotations and commands of a pod, and the
  values of `spec.agents.env`.
- The logs of other projects' pods, and the message a container of theirs
  ended with.
- The operator's own log, for now. The runner may show it only without the
  lines about other projects. It cannot tell those yet, so it shows none.
- Confidential issues and internal comments. CI variables, members, hooks,
  tokens and settings of a GitLab project.
- A project on the never-list, or one the cluster does not allow.

**The summary is readable by every project member.** The pilot writes what it
found into comments on the tracking issue, and the Desk shows it. So a line
of a job log, a pod's name or a node's state can appear there. The runner
redacts credentials it knows. It does not recognise other private data, a
very short secret, or an old value of a Secret that changed after the pilot's
pod or the log was written. Keep such things out of your logs.
A planted instruction in a log can mislead the summary, but the operator
still checks every action.

**To turn the cluster part off,** set `agent.pilotClusterRead.enabled: false`
in the chart. The pilot then runs with the account of the other agents, and
still reads GitLab and explains problems. With the value on, only the pilot's pods
get the account `<agent.serviceAccountName>-pilot`, only their runner holds
its token, and only in the namespaces of `agent.namespaces`. Kubernetes
itself lets that account read the logs of all pods in those namespaces and
the operator's; the runner is what narrows it. This must answer `no`:

```sh
kubectl auth can-i get secrets -n agents --as=system:serviceaccount:agents:ai-operator-agent-pilot
```

## Names that could become options

Branch names, models and session IDs end up on the command lines of git and
the engines. The runner refuses a value that git or the engine could read as
an option, before anything runs:

- A branch name must be one git accepts and must not start with `-`.
- A model, an effort or a session ID must start with a letter or a digit and
  hold no spaces. Allowed and denied tools must not start with `-`.

A run with such a value fails, and the error names it.

## The network

The pods run without root and without extra privileges. The chart can add a
network policy (`agent.networkPolicy.enabled`, with your exceptions in
`agent.networkPolicy.allowedCIDRs`):

- nothing can connect to the pods;
- the pods cannot reach cloud metadata endpoints or private networks, except
  the address ranges you allow (for example your Kubernetes API or a
  self-hosted GitLab).

The agent container can still reach the internet: the model providers,
package registries and GitLab. To restrict that further, for example to a
package mirror, use your cluster's own egress controls.

The implementer installs the toolchains your repository pins, from their
official sources. That is an instruction, not a sandbox: the model can
download and run what the network allows.

## What the Desk login protects

The [Desk](glossary.md#desk) is optional and runs apart from the operator.

- **Login.** You log in with OpenID Connect at your own identity provider.
  The Desk serves without login only when you set `auth.mode: none`. Then
  it only listens on localhost inside its pod, and you reach it with
  `kubectl port-forward`. An unknown or broken auth setting stops the Desk
  from starting; it never falls back to no login.
- **Rules.** Access rules map the roles your identity provider gives you to
  projects. You see only the projects a rule grants you; without a rule you
  see nothing. Whoever sees a project also sees each issue's title, goal and acceptance points and what its merge request changes, even if the issue is confidential on GitLab. Reading transcripts, chatting and steering are granted per
  rule too. Answering a milestone's
  prompts also needs your Desk login among its
  [owners](glossary.md#owner) (`/agent owner-subjects`).
- **No operator token.** The Desk never holds the operator's GitLab token
  or the agent credentials. When you connect your GitLab account, it reads
  threads and posts comments with your own token, in your name.
- **Little in the cluster.** The Desk's own account can read projects and
  tasks, and create plans and, if you allow it, researches. It cannot change
  a task.
- **Sessions** live in encrypted cookies, not in a database.

## Who may command

By default, anyone who can comment on an issue can give `/agent` commands,
as in GitLab itself. With `workflow.commandsFrom: owners` only the
milestone's owners can. Owners named with `/agent owners` are checked by
their GitLab user ID, and the owners of a prompt or proposal are pinned when
it is posted, so a renamed account or a later owner cannot answer it in
GitLab.

In the Desk, only the Desk logins named with `/agent owner-subjects` may
answer a milestone's prompts. A milestone with `/agent owners` but no
`/agent owner-subjects` cannot be answered in the Desk.

## Where secrets live

All secrets are Kubernetes Secrets in your cluster. You name them in the
`AgentProject` or in the chart values:

| Secret | Named in | Who gets it |
|--------|----------|-------------|
| GitLab token | `spec.gitlab.tokenSecretRef` | the operator and the runner, also for a [companion repository](glossary.md#companion-repository) |
| Model credentials | `spec.agents.credentialsSecretName` | the agent container |
| Webhook secret | `spec.webhook.secretRef` | the operator |
| Desk login (OIDC client, session key) | `ui.oidc.existingSecret` | the Desk |
| Desk's GitLab app, or a fixed token for one user | `ui.gitlab.existingSecret` | the Desk |
| Research database logins | `spec.research.writerSecret`, chart values under `research.database` and `ui.chat` | the runner of a research pod, the operator, the Desk |
| Fixed login token of a [job client](glossary.md#job-client) | `jobs.clients[].tokenSecret` | the operator, the app |
| Key that signs a client's callbacks | `jobs.clients[].callbackSecret` | the operator, the app |
| MCP token of a [job](glossary.md#job) | a Secret per job, made by the operator and deleted with the job | the operator, the job's pod, the app |

Nothing is stored in GitLab, and the model never sees a secret except its
own model credentials.

The model can read those credentials in its container and repeat them. So
the runner redacts them before text leaves the pod: the credentials it holds,
GitLab and Anthropic tokens by their prefixes (`glpat-`, `sk-ant-`, …) and
passwords in URLs. This covers the logs in the Desk, comments, the agent's
answers and the CI logs in prompts. The model can still push a key in the
code it writes, so keep your model credentials scoped to this use.

### Commit identity

The runner makes every commit, also in a
[companion repository](glossary.md#companion-repository), as the GitLab user
that owns the project's token, with that user's name and commit email, else
its GitLab noreply address. The identity is not a secret, and the agent
container knows it. See
[Commit identity](../reference/status-and-history.md#botgitname-and-botgitemail).

## What is kept of your hints

With a research database, the operator stores what you tell an agent or the
pilot about a problem, as a hint of its [case](glossary.md#case).

- **As a hint:** in the table
  [`pilot_case_actions`](../reference/history-events.md#cases), cut to 2000
  characters, with your user name.
- **As the message it came in:** in full, with your user name. A GitLab
  comment is a [`note` event](../reference/history-events.md#events) in
  `history_events` and stays in GitLab. A Desk chat message is in
  `chat_messages`.
- **How long:** for `research.historyRetention` in the chart, like the rest
  of the history.
- **Who reads it:** the pilot of the same project, without your name, and the
  lessons run, which may quote it on the Lessons page and in an issue.

Don't write secrets into a hint or a comment. To remove one, look in all
three tables and in GitLab.

## Webhook deliveries

A delivery wakes the operator to sync a project now. It counts only when its `X-Gitlab-Token` matches the
webhook secret of an `AgentProject`, or of an `AgentProjectSet` with a hook on that project, and when that
project is the one the delivery names. The token is compared in constant time.

- A wrong or missing token gets `401` before the body is read, a body over 1 MiB `413`.
- A repeated delivery only wakes another sync. A command runs once.

A job event wakes nothing, but its content is used: the name, stage, state and times of each CI job go into the
status of the AgentTasks of its namespace that have the pipeline. At worst, whoever has the hook's secret can make up
job names and states for that project, and make the operator list a pipeline's jobs at GitLab. Nothing decides by
them: no merge, no fix, no notification, and no prompt holds them. The Desk shows them as text to whoever may see the
project, and builds the link to a job's log from the pipeline's URL, which comes from GitLab's API. `spec.webhook.jobEvents: false` turns them off.

The projects of one `AgentProjectSet` share the set's webhook secret, so it does all this for each of them.

## Push notifications

With [push](../reference/notifications.md#push) on, the Desk server sends
notifications to your devices while no Desk tab is open. Each is encrypted to the device, goes only to
known push services, and holds the Inbox item or event, never a token or a
log. The details are in
[What a push holds](../reference/notifications.md#what-a-push-holds).

## Attachments

The planner and the implementer see files linked in the milestone, the issue and comments (see
[Screenshots and files](../guides/write-a-milestone.md#screenshots-and-files)). The runner fetches a link with the
bot token, and only when it is an upload of the agent's own project: no other project, no other host, no repository file. Limits: [Plan attachments](../reference/plan-attachments.md).

The files land only in the agent's checkout, in a folder git ignores, so
they are never committed. The prompt marks them as untrusted data.

## Research runs

Researches read web pages, which may carry instructions too. A research pod
holds no GitLab token, and its database login only in the runner, which
checks the answer. The Desk shows the result as checked blocks, never as HTML.

## Jobs of other apps

Off by default. With `jobs.enabled`, the apps you register in the chart start
agent [jobs](glossary.md#job) through an API
([guide](../guides/run-jobs-from-your-app.md)).

- **An app can** start jobs within its limits, spend the model credentials of
  its one project up to its cost limit per job and its number of jobs at once,
  and read and cancel its own jobs. There is no limit per day.
- **An app cannot** choose a host or model outside its lists, reach a
  repository, GitLab or the database, or see another app's jobs.
- **The agent in a job** has the tools of the app's MCP server and nothing
  else: no shell, file or web tools. With `webSearch` it can also search the
  web, so a misled agent can leak data in a search. Its pod holds the model
  credentials and the job's MCP token, no GitLab token and no database login.
- **Login.** A fixed token, or an OIDC token whose signature, issuer,
  audience, expiry and account the operator checks. Whoever controls the
  provider can log in as the app, and an ID token of the same account and
  audience counts like an access token. Tokens are never logged.
- **Callbacks** go only to `https` hosts on the app's list, follow no redirect
  and are signed with the `callbackSecret`, never with the login token.
- **In the Desk** only the project's owners see what an app or its agent wrote: title, link, messages and instructions. Others who may see the project get the job's name, state, model, times, cost, limits, tools, MCP host and callback state. Nobody is an owner without a login (`auth.mode: none`). The Desk can read jobs, but neither change them nor read their MCP tokens. The history keeps titles, links and messages for `research.historyRetention`, never instructions, tokens or the full MCP and callback URLs.

What is left to you:

- The API speaks http inside the cluster, and the chart adds no network policy
  for it. Put TLS in front of it before a token crosses a network.
- The prompt and the tool results are untrusted, and they can mislead the agent
  into anything the app's tools allow. Give a job's MCP token only the rights
  that this job needs.
- **Creating an `AgentJob` with `kubectl` can give away Secrets.** Such a job
  goes around the app's models, hosts, cost and time limits, and it may name any
  Secret of its namespace as the MCP token, also the GitLab token, and any
  `https` server to send it to. Give that right only to people who may read all
  Secrets in that namespace.

## Web research for the planner

Off by default. With `agents.spec.webResearch` set, the planner and the
Desk plan chat get a [web subagent](glossary.md#web-subagent). Its only
tools are web search and opening pages. It cannot see the repository or the
pod, and it sees only the question the planner asks. Its prompt is fixed, and
the role's instructions do not reach it.

Everything it reads is untrusted data, and the prompts say so. There is no
host list: any https URL may be opened. The planner is also allowed the web
tools itself and is only told to leave them to `web`. See [Web research](../guides/web-research.md).

## What is left

- With web research on, the planner can open any URL itself, and a planted
  instruction in a milestone, an issue or a page could make it send what it
  can read. Only its prompt asks it not to. The implementer, with Bash and
  the network, can do the same.
- The model can push anything to its own `agent/` branch and write anything
  into the comments it posts. Humans or the merge gate review the merge
  request before it merges.
- CI pipelines of agent branches run code the model wrote. Do not expose
  protected CI variables to unprotected branches.
- The model can read and send out whatever is in its checkout. Do not let
  it work on repositories that hold plaintext secrets.

## Next

- [Roles](roles.md): which agent does what.
- [How it works](how-it-works.md): the flow from spec to release.
- [Glossary](glossary.md): the terms on this page.
- [The full threat model](../contributing/design.md#security), for contributors and reviewers.
- [Reporting a vulnerability](../../SECURITY.md).

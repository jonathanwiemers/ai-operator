# AgentJob

An `AgentJob` is one [job](../concepts/glossary.md#job): an agent run with one
prompt and one MCP server, in its own pod and without a repository. The
[jobs API](jobs-api.md) creates one per job. This page lists its fields for
when you look at jobs with `kubectl` or create one by hand.

## Example

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: lighthouse-mcp
  namespace: agents
stringData:
  token: made-up-token-for-this-job-only
---
apiVersion: ai.wiemers.me/v1alpha1
kind: AgentJob
metadata:
  name: lighthouse
  namespace: agents
spec:
  projectRef: paintbox
  client: paintbox
  prompt: Design a postcard with a lighthouse and save it with your tool.
  model: sonnet
  timeoutSeconds: 600
  maxCostUSD: "0.50"
  mcp:
    name: paintbox
    url: https://paintbox.example.com/mcp
    tokenSecretRef: {name: lighthouse-mcp, key: token}
  callbackURL: https://paintbox.example.com/jobs/callback
  title: "Postcard: lighthouse"
  link: https://paintbox.example.com/projects/4711
```

The operator runs jobs only with `jobs.enabled` in the chart. A job made with
`kubectl` needs a registered [client](../concepts/glossary.md#job-client) in
its project's namespace. It waits for a slot like any other, but the client's
`models`, `maxCostUSD`, `maxTimeout`, `mcpHosts` and `webSearch` do **not**
limit it.

**Whoever may create an `AgentJob` can send Secrets of that namespace to a
server of their choice:** `mcp.tokenSecretRef` may name any Secret there, also
the one with the GitLab token, and `mcp.url` any `https` host. Grant the right
only to people who may read all Secrets in the namespace. See
[Security](../concepts/security.md#jobs-of-other-apps).

## Look at jobs

```sh
kubectl -n agents get agentjobs                       # client, phase, cost, age; short name aj
kubectl -n agents get agentjobs -l ai.wiemers.me/job-client=paintbox
kubectl -n agents get agentjob lighthouse -o yaml     # the message, the callback, the calls
```

The label is on jobs the API started and on the pods of all jobs.

## `spec`

The spec cannot be changed after creation, and only `webSearch` has a
default, `false`.

| Field | Required | Meaning |
|-------|----------|---------|
| `projectRef` | yes | The [`AgentProject`](../concepts/glossary.md#agentproject) in the same namespace whose credentials, agent image and engine the job uses. It must be the client's `project`. |
| `client` | yes | The name of the registered client. |
| `prompt` | yes | The instructions, 1 to 32768 characters. |
| `model` | yes | A model the project allows on a claude engine, or its alias. |
| `timeoutSeconds` | yes | How long the agent may work, 10 to 86400. |
| `maxCostUSD` | yes | The job's budget, a decimal string with at most 4 decimals. |
| `mcp.name` | yes | The name of the MCP server: a lowercase letter, then at most 31 lowercase letters, digits and hyphens. |
| `mcp.url` | yes | Its `https` URL, at most 2048 characters, without user info, `$`, `{` or `}`. |
| `mcp.tokenSecretRef` | yes | `{name, key}` of the Secret in the same namespace with the server's bearer token. |
| `webSearch` | no | `true` also gives the agent web search. |
| `callbackURL` | no | The `https` URL to call at the end. Its host must be in the client's `callbackHosts`. |
| `title` | no | What people call the job on the Desk, at most 120 characters without control characters. The agent does not get it. |
| `link` | no | The app's `https` page about the job, for the same place. |

## Cancel a job

```sh
kubectl -n agents annotate agentjob lighthouse ai.wiemers.me/cancel=true
```

The operator stops the pod and sets the phase `Cancelled`. Only the value
`true` counts. If you delete the `AgentJob` instead, its pod goes too, but the
app gets no callback and `GET` answers `404`.

## `status`

| Field | Written by | Meaning |
|-------|------------|---------|
| `phase` | operator | See [Phases](#phases). |
| `message` | both | Why the job is in this phase. |
| `engine` | operator | `claude` or `claude-api`. |
| `startedAt`, `finishedAt` | operator | When the pod started and when the end was recorded. |
| `outcome` | runner | How the agent run ended, `Succeeded` or `Failed`; the operator then sets the phase. |
| `costUSD` | runner | The model spend. Missing when it is unknown, never 0 instead. |
| `calls`, `engineUsage`, `usageLimits` | runner | The engine calls, the usage they saw and the limits they hit. |
| `callsRecorded` | operator | The calls are in the history. |
| `recorded` | operator | The ended job is in the history. |
| `callback` | operator | `attempts`, `lastAttemptAt`, `deliveredAt`, and in `error` why the last attempt failed. `not sent: …` means that no attempt will be made. |

## Phases

| Phase | Meaning |
|-------|---------|
| `Pending` | It waits for a slot of the client's `maxConcurrent`, oldest first, or for up to a minute for its Secret. |
| `Running` | Its pod was started. |
| `Succeeded` | The agent run ended without an error. |
| `Failed` | The agent run failed, reached its budget or timeout, the MCP server was not reachable, the pod was lost, or the job cannot run at all. The message says which. |
| `Cancelled` | It was cancelled on request. |

Jobs are not repeated by the operator. They take no slot of the project's
`maxConcurrentRuns`, and the [usage cap](../concepts/glossary.md#usage-cap)
does not hold them, but their usage counts for the project.

## How long a job is kept

The operator deletes a job 24 hours after its end, with its pod and the Secret
the API made. A Secret you made yourself stays. So a finished job is no
archive: the app has to store the outcome and the cost it needs.

With the research database, more stays for `research.historyRetention`:

- the job as the Desk's [Jobs page](../guides/run-jobs-from-your-app.md#see-the-jobs-in-the-desk)
  shows it, with its title, link and message, but never its instructions, its
  token or a full MCP or callback URL;
- its model calls, in the project's usage and cost history, under the task
  `job/<client>/<name>`.

## Next

- [Jobs API](jobs-api.md): how an app starts, reads and cancels jobs.
- [AgentProject](agentproject.md): the project a job runs with.
- [Security](../concepts/security.md#jobs-of-other-apps): what the agent in a
  job can reach.

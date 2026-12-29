# Other apps can run small agent jobs through an API

Status: the milestone's spec as built, run by autopilot. Decisions and
requirements are as planned; what was built differently is in the
[Steering log](#steering-log). The behaviour is in the
[guide](../guides/run-jobs-from-your-app.md) and the
[reference](../reference/jobs-api.md); when this file and the docs disagree,
the docs win.

## Goal

1. A registered app can start an agent job with one HTTP request. The job runs
   in its own short-lived pod, without a repository and without a GitLab token.
2. The agent in the job works only through the tools the app offers on its MCP
   server. It has no shell, no file tools and no web tools, except web search
   where the client and the request both ask for it.
3. The app can read a job's state, cancel it, and is told when it ends, with
   the outcome and the cost in USD.
4. The cluster decides which apps may start jobs, which hosts a job may talk
   to, which models it may use and what one job may cost.
5. Without a registered app nothing changes: no new port, no new pods.

## Background

The first app is Paintbox, a small tool that designs postcards. Its agent
connection already worked locally with the Claude CLI and
`--strict-mcp-config --mcp-config <file> --tools "" --allowedTools mcp__<server>`:
the CLI listed exactly the app's tools. This milestone brings the same contract
into the cluster. At `67accf92` there was:

- **A pod without git.** A research pod has a `runner` and an `agent`
  container, emptyDir volumes, a deadline and `restartPolicy: Never`, but its
  runner needs a database writer login, which a job does not have.
- **A run without a repository.** The research runner reads a resource, calls
  the agent and patches the outcome into the status.
- **An HTTP server on the leader**, for GitLab webhooks.
- **A spend cap per call.** The claude engine passes `--max-budget-usd`.
- **Missing:** every Desk route needs a person's login, so no app could call
  the operator, and no engine call could be given an MCP server.

## Decisions (locked)

1. **A new resource `AgentJob`, not a mode of `AgentResearch`.** Research has
   schedules, feeds and a database. A job is one prompt, one MCP server and one
   run. Shared pod code moves into helpers. Rejected: extending
   `AgentResearch`, whose validation and views would be full of exceptions.
2. **The operator serves the API on its own port, on the leader, off by
   default.** Rejected: the Desk server, because its service account stays
   small and its routes are for people.
3. **Apps are registered in the Helm values, never through the API.** An entry
   of `jobs.clients[]` has `name`; its login, `tokenSecret` or `oidc`;
   `callbackSecret`, required with `callbackHosts`; `project`, whose
   credentials, image and engine are used; `models`; `mcpHosts`;
   `callbackHosts`; `maxCostUSD` per job; `maxTimeout`; `maxConcurrent`.
4. **A client logs in in exactly one of two ways** (changed by the owner on
   2026-12-24). It sees only its own jobs; another client's job is 404.
   - `tokenSecret`: a fixed bearer token, compared in constant time.
   - `oidc` {`issuer`, `audience`, `subject`}: a service account of an OIDC
     provider such as Zitadel. The app sends a JWT access token. The operator
     checks signature, issuer, audience and expiry with
     `github.com/coreos/go-oidc/v3` and finds the client by the exact issuer
     and `sub`. It never holds a credential of such a client. Rejected: token
     introspection (a credential in the operator and a call per request) and
     roles from claims (the registry already says what a client may do).
5. **claude engine only.** It has a spend cap and strict MCP configuration.
   Other engines are refused with a clear message.
6. **The MCP token is secret and short-lived.** It is in a Secret owned by the
   `AgentJob`, never in the spec, status, events, logs or a command line, and
   reaches the agent container in a file with mode 0600. The app makes it valid
   for this one job only.
7. **Hosts are exact names from the client's lists, https only.** No wildcards,
   no user info in URLs, no redirects on callbacks. The agent NetworkPolicy
   stays as it is.
8. **Callbacks help, polling decides.** The callback is signed and retried a
   few times. If it is lost, `GET` still tells the truth.
9. **Cost is reported even when a job fails.** If the runner cannot tell, the
   cost is missing, not zero, so the app can count the maximum.
10. **Job runs count in the project's usage and cost history**, with the
    client's name. Jobs have their own limit `maxConcurrent` and take no slot
    from issue runs.

## Requirements

- **R1** `AgentJob`: spec `projectRef`, `client`, `prompt` (at most 32 KiB),
  `model`, `timeoutSeconds`, `maxCostUSD`, `mcp` (`name`, `url`,
  `tokenSecretRef`), optional `callbackURL`; status `phase` (`Pending`,
  `Running`, `Succeeded`, `Failed`, `Cancelled`), `message`, `costUSD`,
  `startedAt`, `finishedAt`. The spec is immutable.
- **R2** The runner command `ai-runner job` and an MCP option on the engine
  invocation: strict MCP configuration from a 0600 file, built-in tools off,
  only that server's tools allowed, the job's budget. Calls without MCP keep
  their exact arguments. A failed call still reports its cost.
- **R3** The controller: pod from the shared helpers, without database login,
  git or GitLab token; deadline from the timeout; cancel deletes the pod; a pod
  that disappears ends the job as `Failed`; jobs above `maxConcurrent` wait as
  `Pending`; finished jobs and their Secret are deleted after 24 hours.
- **R4** The API, with strict validation of its configuration at start:
  - `POST /api/v1/jobs` with an `Idempotency-Key`: 201 with `id`; the same key
    and body returns the same job with 200; the same key with another body is
    409. `GET` and `DELETE /api/v1/jobs/{id}` read and cancel; repeating a
    cancel is fine.
  - Errors are JSON with `error`. Bodies are limited to 64 KiB. Unknown fields
    are refused.
  - The provider's keys are fetched on first use and cached, so a provider that
    is down stops neither the operator nor clients with a `tokenSecret`. An
    invalid token is 401, a provider that cannot be reached 503. Tokens and
    their claims never reach a log line. Two clients with the same issuer and
    subject are refused.
  - Nothing about a job depends on the login token: the same key and body with
    a renewed access token returns the same job, and signing a callback never
    uses it.
- **R5** The callback at the end of a job: the same JSON as `GET`, with
  `X-Job-Timestamp` and `X-Job-Signature` (HMAC-SHA256 over timestamp, a dot
  and the body, with the client's `callbackSecret`). Up to 5 attempts within 10
  minutes. A failing callback does not change the job's outcome.
- **R6** The chart: `jobs.enabled` (default false), `jobs.clients`, a Service
  for the port and the RBAC for `AgentJob`. Rendering fails with a clear
  message for a client without exactly one login, or without project, models or
  hosts, and for `callbackHosts` without `callbackSecret`.
- **R7** The docs: the [guide](../guides/run-jobs-from-your-app.md), the
  references of the [API](../reference/jobs-api.md) and of
  [AgentJob](../reference/agentjob.md), the
  [security section](../concepts/security.md#jobs-of-other-apps), the glossary,
  the chart README and this spec.

## Constraints

- With default settings the behaviour stays as before. Prompts and arguments of
  the existing roles do not change.
- Prompts, tool results and MCP answers are untrusted data for the operator:
  they never become a command, a label value or a Kubernetes name.
- Under 300 production lines per merge request. No new dependencies.

## Non-goals

- A Desk page for jobs; `kubectl get agentjobs` is enough for now. (Added later:
  [Desk: a Jobs page](desk-jobs-page.spec.md).)
- The registration of Paintbox in a cluster and a public route to the API: a
  separate change after the release.
- Engines besides claude, streaming of agent output, a conversation that
  continues after a job, files in or out: the app's tools do that.
- Limits per end user. The app owns those.

## Steering log

Written from the merged code. Lines name the commit on `main` where the
repository does not record the merge request.

- 2026-12-24, by the owner: OIDC service accounts became a second login, and
  callbacks got a `callbackSecret` of their own, after #1194 had merged the
  registry with `tokenSecret` only. Decisions 3 and 4 and R4 to R7 were
  changed.
- 2026-12-24, by the owner: nothing about a job depends on the login token. A
  repeated request is therefore compared with the stored job and its Secret,
  not with a hash. A key ends with its job, 24 hours after the job's end.
- R1 (`89c91c33`, "Add the AgentJob resource and the registry of job clients"):
  built with stricter values. `client` has at most 30 characters, so it is a
  valid label, and `mcp.name` holds no `_`, so the tool prefix is never
  ambiguous. The registry of R4 came with it.
- R1, extra status fields: `engine`, `outcome` (the runner's report, from which
  the operator sets the phase), `engineUsage`, `usageLimits`, `calls` and
  `callsRecorded` for Decision 10, and `callback` with the attempts (added with
  R5).
- R2 (`1520ae22`, "Run a job with only the app's MCP tools"): built as written.
  Added: the runner fails a job whose MCP server does not connect, because
  claude would go on without it; it recognises a used-up budget by the result's
  subtype `error_max_budget_usd`, not by text; and it turns file mentions off,
  as `@/file` in a prompt would read a file without any tool.
- R1, R2 and R4, URLs and tokens: the operator refuses `$` in URLs and MCP
  tokens, and `{` and `}` too, because the claude CLI expands `${VAR}` in an
  MCP configuration. A URL could have carried the pod's credentials to the app.
- R3, split in two: `c4ec4737` ("Run each AgentJob in its own pod, with cancel
  and a limit per client") and `23658eb8` ("Count job runs in history and
  usage, and delete finished jobs after 24 hours"). Built as written. Added: a
  job waits up to a minute for its Secret, and one without a report ends as
  `Failed` 7 minutes after its timeout. A job is deleted after 24 hours also
  when the history could not take its calls.
- R4, split in four: the registry (`89c91c33`, with R1), the login
  (`37783ab9`), `POST` (`28006dc5`), and `GET` and `DELETE` (`4c550755`).
  Built as written. Added: 422 for a request outside the client's limits, 413
  for a body that is too large, and `Retry-After` with 503. The API checks the
  limits on models, hosts, cost and timeout; the controller does not, so a job
  made with `kubectl` goes around them. Its `mcp.tokenSecretRef` may also name
  any Secret of the namespace, which the job then sends to `mcp.url`. The
  [security page](../concepts/security.md#jobs-of-other-apps) says so.
- R5 (`4c550755`, with `GET` and `DELETE`): built as written. The fifth attempt
  starts 8.5 minutes after the first. An attempt is counted before it is made,
  so a restart of the operator never leads to a sixth.
- R6 (`390fab4d`, "Turn jobs on and register clients in the Helm chart"): built
  as written. The chart also refuses OIDC values that are not strings, as YAML
  may round a long ID, and a project outside `agent.namespaces`. Exact hosts
  and durations are checked by the operator, which does not start with an
  invalid one.
- R7 (#1201, !1185): docs only, with this spec written last. The example MCP
  server ran against `curl` and connected to the claude CLI, without a model
  call. The Zitadel steps were neither run nor compared with Zitadel's pages in
  that run.
- 2026-12-24: the owner wants Art's jobs to look up known clips on the web.
  Added: `webSearch` for a client of `jobs.clients[]`, in the request and in the
  `AgentJob` spec, each off by default. Both allow it, or the request is 422.
  The call then gets `--tools WebSearch` and `WebSearch` among the allowed
  tools beside the MCP server, never WebFetch, a shell or file tools; without
  it the arguments stay as they were. The field counts for the comparison of a
  repeated key.
- Follow-up, found in the review of R7 and not opened as an issue yet: the
  controller should accept only a Secret that is meant for the job (owned by it
  or labelled for it) and check `mcpHosts`, so that the right to create an
  `AgentJob` no longer reaches other Secrets. No requirement was narrowed.

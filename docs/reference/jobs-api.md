# Jobs API

With the jobs API, a registered app (a
[job client](../concepts/glossary.md#job-client)) starts small agent
[jobs](../concepts/glossary.md#job), reads and cancels them, and is told when
they end. This page lists the logins, requests, limits, status codes and
callback headers.

The API is off by default. You turn it on and register apps with the chart
values `jobs.*`; their fields are in the
[chart README](../../charts/ai-operator/README.md#jobs-of-other-apps). It
speaks http on the Service `<release>-jobs`, port `8083` by default. For the
way from registration to the first job, see
[Run jobs from your app](../guides/run-jobs-from-your-app.md).

## Example

```http
POST /api/v1/jobs HTTP/1.1
Authorization: Bearer <login token>
Idempotency-Key: postcard-4711
Content-Type: application/json

{
  "prompt": "Design a postcard with a lighthouse and save it with your tool.",
  "model": "sonnet",
  "timeoutSeconds": 600,
  "maxCostUSD": "0.50",
  "mcp": {
    "name": "paintbox",
    "url": "https://paintbox.example.com/mcp",
    "token": "<MCP token for this job>"
  },
  "callbackUrl": "https://paintbox.example.com/jobs/callback",
  "title": "Postcard: lighthouse",
  "link": "https://paintbox.example.com/projects/4711"
}
```

```http
HTTP/1.1 201 Created
Content-Type: application/json

{"id":"paintbox-0123456789abcdef0123456789abcdef","phase":"Pending"}
```

## Login

Every request needs `Authorization: Bearer <token>`. A client has exactly one
of two logins:

| Login | The token | How it is checked |
|-------|-----------|-------------------|
| `oidc` | A JWT access token of a service account at your OIDC provider | Signature with the provider's keys, `iss` equal to `issuer`, `aud` contains `audience`, `sub` equal to `subject`, not expired |
| `tokenSecret` | The fixed token in the client's Secret, at least 32 characters | Compared in constant time. The Secret is read for every request, so a new token works at once |

The provider's keys are fetched on first use and cached. After a failed first
contact the operator leaves the provider alone for 10 seconds.

A job belongs to the client, not to the token that started it. You can start a
job with one access token and read, cancel or repeat it with a newer one.

## Start a job

`POST /api/v1/jobs` with the header `Idempotency-Key` and a JSON object of at
most 64 KiB. Unknown fields are refused.

| Field | Required | Value |
|-------|----------|-------|
| `prompt` | yes | The instructions, at most 32768 bytes. |
| `model` | yes | One of the client's `models`. The project must allow it too, on a claude engine. |
| `timeoutSeconds` | yes | How long the agent may work: a whole number from 10 to the client's `maxTimeout`. |
| `maxCostUSD` | yes | The job's budget: a decimal string above 0 with at most 4 decimals, such as `"0.50"`, up to the client's `maxCostUSD`. |
| `mcp.name` | yes | A lowercase letter, then at most 31 lowercase letters, digits and hyphens. The agent sees your tools as `mcp__<name>__<tool>`. |
| `mcp.url` | yes | The URL of your MCP server (streamable HTTP), on a host of the client's `mcpHosts`. |
| `mcp.token` | yes | The bearer token the agent sends to your MCP server: 16 to 4096 letters, digits and characters of `._~+/=-`. |
| `webSearch` | no | `true` also gives the agent web search, if the client has `webSearch: true`. It can search but not open pages. `false` by default. |
| `callbackUrl` | no | Where to send the [callback](#callback), on a host of the client's `callbackHosts`. |
| `title` | no | What people call this job, on the Desk's [Jobs page](../guides/run-jobs-from-your-app.md#see-the-jobs-in-the-desk): at most 120 characters, without line breaks or other control characters. |
| `link` | no | Your app's page about this job, on a host of the client's `mcpHosts`. |

`title` and `link` are for the owners of the project. The agent never gets
them, and no answer or log line has them.

All URLs must be `https`, at most 2048 characters, without user info,
fragment, `$`, `{` or `}`. The host and port must match an entry of the list
exactly; upper and lower case do not matter, and `:443` equals no port.

The answer is the [job](#the-job), with `201` when the request started it.

### `Idempotency-Key`

One header with 1 to 200 visible ASCII characters. Use a new key for each job.

- The same key with the same fields returns the same job as it is now, with
  `200`. Two requests at the same time also start one job.
- The same key with any other value is `409`. That includes another
  `mcp.token`, and `"0.5"` instead of `"0.50"`. The order of the JSON fields
  and the login token do not count.
- The client's limits are checked first, for a repeat too.
- A key is valid until 24 hours after the job's end, when the job is deleted.
  After that, the same key starts a new job.
- Each client has its own keys.

## Read a job

`GET /api/v1/jobs/{id}` returns `200` with the [job](#the-job).

## Cancel a job

`DELETE /api/v1/jobs/{id}` asks the operator to cancel the job and returns
`200` with the job as it is now, often still `Running`. Read it again until
its phase is `Cancelled`. Repeating the request is fine, and a job that has
ended stays as it is. If the agent's result arrives first, the job ends
`Succeeded` or `Failed` instead.

## The job

All three requests and the callback use the same JSON. Unknown values are left
out.

| Field | Meaning |
|-------|---------|
| `id` | The client's name, a hyphen and 32 hex digits. |
| `phase` | `Pending`, `Running`, `Succeeded`, `Failed` or `Cancelled`; see [phases](agentjob.md#phases). |
| `message` | Why the job is in this phase, such as `waiting for a free slot (2 of 2 in use)`. |
| `costUSD` | What the job spent, as a decimal string. **Missing means unknown, not 0**: count the job's `maxCostUSD`. |
| `startedAt`, `finishedAt` | When the job's pod started and when the job ended, in UTC (RFC 3339). |

The agent's text is not returned: a job's result is what the agent did with
your tools. `Succeeded` means that the agent run ended without an error, not
that it called a certain tool.

## Status codes

Errors are JSON with one field: `{"error": "the model opus is not in this client's models"}`.

| Code | When |
|------|------|
| `200` | A job read, cancelled, or returned for a repeated key. |
| `201` | The job was created. |
| `400` | A missing or invalid `Idempotency-Key`, invalid JSON, or a field that is unknown, missing or malformed. |
| `401` | No token, or one that belongs to no client, with `WWW-Authenticate: Bearer`. The answer is always `unauthorized`; the operator's log has the reason. |
| `404` | No such job, a deleted one, a job of another client, or an unknown path. |
| `405` | The path does not know the method; `Allow` names those it knows. |
| `409` | The key was used for another request. |
| `413` | The body is over 64 KiB. |
| `422` | A model, cost, timeout or host outside the client's limits, `webSearch` for a client without it, or a model the project does not allow. The message names the limit. |
| `500` | An internal error, such as a missing `AgentProject`. The operator's log has the reason. |
| `503` | The login provider or the cluster is not available right now, or an earlier job with this key is still being deleted. Wait the seconds in `Retry-After` (10) and send the same request with the same key. |

## Callback

When a job with a `callbackUrl` ends, in any phase, the operator sends a
`POST` there with the [job](#the-job) as JSON:

| Header | Value |
|--------|-------|
| `Content-Type` | `application/json` |
| `X-Job-Timestamp` | When this attempt was signed, in Unix seconds. |
| `X-Job-Signature` | `sha256=` and the HMAC-SHA256, in lowercase hex, of the timestamp, a dot and the exact body. |

The key is the value in the client's `callbackSecret`, at least 32 characters,
without spaces or newlines around it. It is read for every attempt. The login
token never signs a callback.

- **Delivered** means any `2xx` within 10 seconds. A redirect is not followed
  and counts as a failure.
- **Attempts:** up to 5. The next ones start 30 seconds, 1, 2 and 5 minutes
  after the start of the one before, so the last one starts about 9 minutes
  after the job's end.
- A callback can arrive twice, for example when your answer got lost. Each
  attempt has its own timestamp and signature.
- A lost callback changes nothing about the job: `GET` still has its end.

A cluster owner sees the attempts in the job's
[`status.callback`](agentjob.md#status).

## Next

- [Run jobs from your app](../guides/run-jobs-from-your-app.md): the guide, with
  a complete MCP server and what to do when something fails.
- [AgentJob](agentjob.md): the resource behind each job.
- [Security](../concepts/security.md#jobs-of-other-apps): what an app can and
  cannot do.
- [Chart README](../../charts/ai-operator/README.md#jobs-of-other-apps): the
  fields of a client.

# Run jobs from your app

Your own app can start a small agent [job](../concepts/glossary.md#job) with
one HTTP request. The agent works only with the tools your app offers, so a
job fits work such as "design this postcard", "sort these tickets" or
"summarise this order". It has no repository, shell or files, and no web
access unless you allow [web search](#let-a-job-search-the-web). This page
takes you from registering the app to checking the first callback.

You need a running operator, an
[`AgentProject`](../reference/agentproject.md) whose model credentials the
jobs may use, and an app that can serve an MCP server over https. The examples
use the app `paintbox`, its AgentProject `paintbox` in the namespace `agents`,
and made-up IDs.

## Three secrets, kept apart

| Secret | Who makes it | What it does |
|--------|--------------|--------------|
| **Login token** | your OIDC provider, or you | Your app shows it to the operator with every request. |
| **MCP token** | your app, a new one per job | The agent shows it to your MCP server. |
| **`callbackSecret`** | you, once per app | The operator signs [callbacks](#check-the-callback) with it. No other key does, with either login. |

## 1. Choose a login

- **OIDC service account:** use it when you have an OIDC provider. The operator
  then holds no credential of your app, and the tokens expire by themselves.
- **Fixed token:** use it when you have no provider. It is quicker to set up,
  but it is valid until you replace it, and it lives in your cluster.

### With an OIDC service account

The example is Zitadel; another provider works too if it issues JWT access
tokens.

1. Create a service account for the app, and a client secret for it.
2. In its general settings, set the access token type to **JWT**. The default
   is an opaque token, which the operator refuses with `401`.
3. Note three values:
   - `issuer`: `https://<your Zitadel domain>`, exactly as in the token's
     `iss`;
   - `audience`: the ID of the Zitadel project the token is for;
   - `subject`: the service account's **user ID**. This is not its client ID.
4. Get a token:

```sh
curl -sS https://login.example.com/oauth/v2/token \
  -u "$CLIENT_ID:$CLIENT_SECRET" \
  -d grant_type=client_credentials \
  --data-urlencode "scope=openid urn:zitadel:iam:org:project:id:312345678901234567:aud"
```

The last scope puts the project ID into the token's `aud`. The answer holds
`access_token` and, in `expires_in`, its lifetime in seconds. See Zitadel's
pages on [client credentials](https://zitadel.com/docs/guides/integrate/service-accounts/client-credentials)
and, if you prefer a key to a secret,
[private key JWT](https://zitadel.com/docs/guides/integrate/service-accounts/private-key-jwt).

Use a token until it expires, then get a new one. A job belongs to your app,
not to the token, so you can read, cancel or repeat a request with the new one.

### With a fixed token

Create a token of at least 32 characters in the operator's namespace, and give
the same value to your app:

```sh
kubectl -n ai-operator-system create secret generic paintbox-login \
  --from-literal=token="$(openssl rand -hex 32)"
```

## 2. Register the app

Create the key that signs callbacks, also at least 32 characters, and give your
app the same value:

```sh
kubectl -n ai-operator-system create secret generic paintbox-jobs \
  --from-literal=callback="$(openssl rand -hex 32)"
```

Add the app to your Helm values and run `helm upgrade`. With OIDC:

```yaml
agent:
  namespaces: [agents]
jobs:
  enabled: true
  clients:
    - name: paintbox
      oidc:
        issuer: https://login.example.com
        audience: "312345678901234567"     # keep the quotes: a long ID is no number
        subject: "298765432109876543"
      callbackSecret: {name: paintbox-jobs}
      project: {namespace: agents, name: paintbox}
      models: [sonnet]
      mcpHosts: [paintbox.example.com]
      callbackHosts: [paintbox.example.com]
      maxCostUSD: "1.00"
      maxTimeout: 15m
      maxConcurrent: 2
```

With a fixed token:

```yaml
agent:
  namespaces: [agents]
jobs:
  enabled: true
  clients:
    - name: paintbox
      tokenSecret: {name: paintbox-login}
      callbackSecret: {name: paintbox-jobs}
      project: {namespace: agents, name: paintbox}
      models: [sonnet]
      mcpHosts: [paintbox.example.com]
      callbackHosts: [paintbox.example.com]
      maxCostUSD: "1.00"
      maxTimeout: 15m
      maxConcurrent: 2
```

Hosts are exact names, without wildcards. The AgentProject must allow the
models on a claude engine. Every field is in the
[chart README](../../charts/ai-operator/README.md#jobs-of-other-apps).

## 3. Make the API reachable

The chart creates the Service `ai-operator-jobs` (`<release>-jobs`) and no route:

- **Your app runs in the cluster:** it calls
  `http://ai-operator-jobs.ai-operator-system.svc:8083`.
- **It runs elsewhere:** add an HTTPRoute or Ingress for `/api/v1/jobs` with TLS.
  The API itself speaks http, and the login token must not cross a network in
  the clear.
- **To try it:** forward the port to your computer.

```sh
kubectl -n ai-operator-system port-forward svc/ai-operator-jobs 8083
```

## 4. Offer your tools

The agent reaches your app through an MCP server over https (streamable HTTP)
with a bearer token. This complete example has one tool and needs only Node.js:

```js
import { createHash, timingSafeEqual } from "node:crypto";
import { readFileSync } from "node:fs";
import { createServer } from "node:https";

const digest = (s) => createHash("sha256").update(s).digest();
const wanted = digest(`Bearer ${process.env.MCP_TOKEN}`);
const tool = {
  name: "save_postcard",
  description: "Saves the finished postcard. Call it once.",
  inputSchema: {
    type: "object",
    properties: { title: { type: "string" }, svg: { type: "string" } },
    required: ["title", "svg"],
  },
};

function answer({ method, params }) {
  switch (method) {
    case "initialize":
      return {
        protocolVersion: "2025-11-25",
        capabilities: { tools: {} },
        serverInfo: { name: "paintbox", version: "1.0.0" },
      };
    case "tools/list":
      return { tools: [tool] };
    case "tools/call": {
      const { title, svg } = params.arguments ?? {};
      if (params.name !== tool.name || typeof title !== "string" || typeof svg !== "string") {
        return { isError: true, content: [{ type: "text", text: "unknown tool or missing title or svg" }] };
      }
      console.log(`saved ${JSON.stringify(title)}, ${svg.length} characters`);
      return { content: [{ type: "text", text: "saved" }] };
    }
  }
}

createServer(
  { cert: readFileSync(process.env.TLS_CERT), key: readFileSync(process.env.TLS_KEY) },
  async (req, res) => {
    const send = (status, body) => {
      res.writeHead(status, { "Content-Type": "application/json" });
      res.end(body && JSON.stringify(body));
    };
    if (!timingSafeEqual(digest(req.headers.authorization ?? ""), wanted)) return send(401);
    if (req.url !== "/mcp") return send(404);
    if (req.method !== "POST") return send(405);
    let message;
    try {
      let body = "";
      for await (const chunk of req.setEncoding("utf8")) body += chunk;
      message = JSON.parse(body);
    } catch {
      return send(400);
    }
    if (message.id === undefined) return send(202); // a notification
    const result = answer(message);
    const error = { code: -32601, message: "method not found" };
    send(200, { jsonrpc: "2.0", id: message.id, ...(result ? { result } : { error }) });
  },
).listen(8443);
```

Save it, then start it with the token of the job and a certificate that public
clients trust, on a host and port from `mcpHosts` (here put port 443 in front
of 8443, or list `paintbox.example.com:8443`):

```sh
MCP_TOKEN="$MCP_TOKEN" TLS_CERT=tls.crt TLS_KEY=tls.key node <your file>
```

The example knows one token. A real app makes a token per job, stores it with
the job's `Idempotency-Key`, looks up the job by it, and refuses it once the
job has ended.

## 5. Start a job

Make the MCP token first, for example with
`MCP_TOKEN="$(openssl rand -hex 32)"`. `$TOKEN` is the login token.

```sh
curl -sS http://localhost:8083/api/v1/jobs \
  -H "Authorization: Bearer $TOKEN" \
  -H "Idempotency-Key: postcard-4711" \
  -d @- <<JSON
{
  "prompt": "Design a postcard with a lighthouse as an SVG. Save it with save_postcard.",
  "model": "sonnet",
  "timeoutSeconds": 600,
  "maxCostUSD": "0.50",
  "mcp": {
    "name": "paintbox",
    "url": "https://paintbox.example.com/mcp",
    "token": "$MCP_TOKEN"
  },
  "callbackUrl": "https://paintbox.example.com/jobs/callback",
  "title": "Postcard: lighthouse",
  "link": "https://paintbox.example.com/projects/4711"
}
JSON
```

The answer has the job's `id`. Read the job, or cancel it:

```sh
curl -sS -H "Authorization: Bearer $TOKEN" http://localhost:8083/api/v1/jobs/$ID
curl -sS -H "Authorization: Bearer $TOKEN" -X DELETE http://localhost:8083/api/v1/jobs/$ID
```

The result is what the agent did with your tools; the API returns only the
state and the cost. All fields and limits are in the
[Jobs API](../reference/jobs-api.md).

## See the jobs in the Desk

The [Desk](desk.md) has a page *Jobs* for everybody who may see the project of
a registered app. It has a card per app, with its running and waiting jobs and
what they cost, and one list of all jobs, newest first. A row opens to the tools
the agent used, the limits and the callback. When the last 3 jobs of an app
failed, its card says so.

- **Send a `title` and a `link`** with each job. Without a title the list says
  *Paintbox job 0bd3ff71*. The link becomes *Open in Paintbox*.
- **The texts are for owners.** Only the project's
  [`looseIssues.ownerSubjects`](../reference/agentproject.md#speclooseissues) see
  the title, the link, the messages and the instructions. Others see the app,
  the state, the model, the times, the cost, the limits, the tools,
  the MCP host and whether the callback arrived.
- **The instructions are never stored.** Owners can read them until the job is
  deleted, 24 hours after its end.
- **The rest is kept** for `research.historyRetention` when you have the
  [research database](../../charts/ai-operator/README.md#research), also the
  title. Put no personal details into a title that you do not want there. Without
  the database the page has only the jobs that still exist.

## Let a job search the web

Set `webSearch: true` for the app in `jobs.clients`, and send
`"webSearch": true` with each job that needs it. The agent can then search, but
not open pages. Search results are untrusted, and what the agent searches for
leaves your cluster, so use it only for jobs whose data may.

## Check the callback

When the job ends, the operator posts the same JSON as a read to your
`callbackUrl`, signed with your `callbackSecret`. Check the signature over the
**raw** body, before you parse it, and refuse an old timestamp:

```js
import { createHmac, timingSafeEqual } from "node:crypto";

export function callbackIsValid(key, timestamp, signature, rawBody, now = Date.now() / 1000) {
  if (!/^\d+$/.test(timestamp ?? "") || Math.abs(now - Number(timestamp)) > 300) return false;
  const mac = createHmac("sha256", key).update(`${timestamp}.`).update(rawBody).digest("hex");
  const want = Buffer.from(`sha256=${mac}`);
  const got = Buffer.from(signature ?? "");
  return got.length === want.length && timingSafeEqual(got, want);
}
```

`timestamp` is the header `X-Job-Timestamp`, `signature` is
`X-Job-Signature`. Compare your code with this fixed example:

| Part | Value |
|------|-------|
| Key | `paintbox-callback-key-0123456789abcdef` |
| Timestamp | `1798114500` |
| Body | `{"id":"paintbox-0123456789abcdef0123456789abcdef","phase":"Succeeded","message":"the agent run succeeded","costUSD":"0.12"}` |
| Signature | `sha256=7d7ad448cc484100541d2e7dd2e29ecff98dd82cd9bb2d875a58a955350c50c7` |

```sh
printf '%s' '1798114500.{"id":"paintbox-0123456789abcdef0123456789abcdef","phase":"Succeeded","message":"the agent run succeeded","costUSD":"0.12"}' \
  | openssl dgst -sha256 -hmac 'paintbox-callback-key-0123456789abcdef'
```

Answer with any `2xx` within 10 seconds, and do slow work afterwards.

## Build your app for the bad days

- **One MCP token per job.** Store it with the `Idempotency-Key` before you send
  the request, so a repeat sends the same body.
- **One new `Idempotency-Key` per job.** When a request times out, repeat it
  with the same key: it never starts a second job.
- **Reuse the access token** until it expires, instead of getting one per request.
- **Poll when no callback comes.** Callbacks can get lost; reading the job always
  tells the truth, until 24 hours after its end. Store what you need before.
- **Expect a callback twice**, and let the second one change nothing.

## When something fails

| You see | What to do |
|---------|------------|
| `401` with OIDC | The token is opaque (set the type to JWT), has the wrong audience (check the scope), has expired, or `subject` is the client ID instead of the user ID. The operator's log names the reason, see below. |
| `401` with a fixed token | The Secret is missing, its value has under 32 characters, two apps share it, or your app sends another one. |
| `404` | The ID is wrong, the job belongs to another app, or it ended over 24 hours ago. |
| `409` | The key was used with another body. A new MCP token is another body too: send the stored one, or use a new key for a new job. |
| `422` | A model, host, cost, timeout or `webSearch` is outside your app's limits. The message names the limit; the cluster owner can change it in the Helm values. |
| `503` | The login provider or the cluster is not available. Wait the seconds in `Retry-After`, then send the same request with the same key. |
| `Failed`: `the MCP server … is not reachable` | Check the URL, the certificate and the token from outside your app. Your server must answer `initialize` with this job's token. |
| The same, and your server has a private address | The [agent network policy](../reference/agent-image.md#network-policy) blocks private networks. Add the address to `agent.networkPolicy.allowedCIDRs`, or use a public one. |
| `Failed`: `the job reached its budget of $…` | Raise `maxCostUSD`, or ask for less in the prompt. What the agent saved before stays saved. |
| `Failed`: `the job did not finish within … s` | Raise `timeoutSeconds`, or split the work. |
| No `costUSD` on an ended job | The cost is unknown, not 0. Count the job's `maxCostUSD`. |
| `Pending` for long | Your app's other jobs use all `maxConcurrent` slots, or the message says what is missing. |
| No callback | Look at `status.callback` of the [AgentJob](../reference/agentjob.md#status): it has the attempts and the last error. |

The operator logs why it refused a login, without the token:

```sh
kubectl -n ai-operator-system logs deploy/ai-operator | grep "Job client"
```

An opaque token or a wrong `subject` shows as `no client has this login`. The
other reasons are `wrong audience`, `expired`, `invalid signature`,
`invalid token` and `provider unavailable`.

## Next

- [Jobs API](../reference/jobs-api.md): every field, limit and status code.
- [AgentJob](../reference/agentjob.md): look at jobs with `kubectl`.
- [Security](../concepts/security.md#jobs-of-other-apps): what an app and its
  agent can and cannot do.
- [Budgets and spend](budgets-and-spend.md): what your project spends.

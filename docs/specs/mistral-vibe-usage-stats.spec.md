# Mistral Vibe weekly and monthly usage in the Operator Desk

Status: approved and implemented on `feat/vibe-usage-stats`; [MR !1286](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1286) is open with green CI, not merged or deployed.
Base: `origin/main` `a8d66900` (fetched before branching).
Branch: `feat/vibe-usage-stats`.

## Problem

The Desk shows Claude's short usage windows, but it does not show how much of
the Mistral subscription used by Vibe remains. Vibe 3.2.10 reads the account's
monthly Vibe Code budget and its weekly window from Mistral Billing. The
Operator Desk should show those two values without asking each agent pod or the
browser to hold Mistral credentials.

## Goals

1. Show the Mistral account's monthly (`month`) and weekly (`week`) Vibe Code
   usage in the Operator Desk, including percent used and reset time when
   Mistral supplies one.
2. Read Billing through the existing central OIDC broker, using its current
   ID token and configured organization/workspace tenant headers.
3. Keep the readings display-only. They must not create usage limits, usage
   caps, fallback decisions, or research scheduling decisions.
4. Preserve the trusted-runner/untrusted-agent boundary and the opt-in behavior
   of `agents.vibe`.
5. Keep the last good reading visible as stale when a later Billing read fails;
   never turn a Billing outage into a failed GitLab project sync.

## Non-goals

- ACP, live chat, companions, MCP, subagents, or a new `SessionEngine`.
- Per-project attribution of Mistral usage: Billing reports an account/workspace
  total, not which AgentProject consumed it.
- Plan names, pay-as-you-go state, costs, or a new billing settings page.
- A browser-direct call to Mistral, a new UI login, or a new credential Secret.
- Changing the existing Claude `five_hour`/`seven_day` readings or usage caps.

## Constraints and security

- The ID token, not the OAuth access token, is the Vibe platform credential.
  The broker remains the only component that refreshes and persists the
  rotating refresh token.
- Agent containers receive no refresh token, state-encryption key,
  credential-signing key, metrics token, or Billing response credentials.
  There is no shared writable `VIBE_HOME` between pods.
- The Desk UI and browser receive only sanitized percentages and timestamps.
  They never receive the ID token, refresh token, tenant secret material, or
  raw Mistral response.
- `GET /usage` on the broker requires an operator-scoped signed credential.
  Pod-scoped credentials and the metrics token are not sufficient. The trusted
  operator already has the signing key; the UI process does not need it.
- Projects without `spec.agents.vibe` remain unchanged. Removing the Vibe opt-in
  clears the optional Vibe plan reading on the next reconcile.
- Billing failures are logged with safe status information and counted in
  broker metrics. Provider response bodies and tokens are never logged.

## Approach

### 1. Broker reads and sanitizes Billing

Add an operator-only `GET /usage` endpoint to `internal/oidcbroker`.

- Obtain the current ID token and tenant IDs through the broker's existing
  `Token` path, so normal refresh and rotation rules apply.
- Call `https://api.mistral.ai/v1/billing/budget` with:
  - `Authorization: Bearer <ID token>`;
  - `x-external-organization-id: <configured organization>`;
  - `x-external-workspace-id: <configured workspace>`.
- The budget endpoint is sufficient for this feature. The monthly value is
  `vibe_budget.usage_percentage` and `vibe_budget.reset_at`; the weekly value is
  the entry named `week` in `vibe_budget.windows`, using `usage_percentage` and
  `resets_at`. This matches Vibe 3.2.10's `/usage` data source. A separate
  subscription request is not needed.
- Validate the response and emit only a small sanitized document:

  ```json
  {
    "observedAt": "2027-01-01T12:00:00Z",
    "windows": [
      {"name": "month", "percent": 42, "resetsAt": "2027-02-01T00:00:00Z"},
      {"name": "week", "percent": 17, "resetsAt": "2027-01-04T09:00:00Z"}
    ]
  }
  ```

  Percentages are floored to integers like Vibe's `/usage` display, clamped at
  zero, and may remain above 100 when pay-as-you-go usage is reported. The Desk
  already caps only the progress-bar width. A missing reset remains absent;
  the UI does not invent a reset time.
- Cache the last successful sanitized read for five minutes and coalesce
  concurrent upstream reads. After a failure, serve any cached reading as stale
  during a 30-second cooldown instead of retrying once per project poll. Use
  short bounded HTTP timeouts. Do not persist Billing data or credentials in
  the broker state file.
- On a 401, reject that ID token through the broker's existing rejection path
  and retry once. Do not retry 403/404 or malformed responses repeatedly.
- Return 200 with the sanitized document when an allowance exists, 204 when the
  plan has no Vibe allowance, and 503 when no usable reading is available. If a
  previous successful read exists but the new read fails, return that reading
  with `status: "stale"` and its original `observedAt`; do not present it as a
  fresh observation.

### 2. Operator copies display-only status

Add an optional field to `AgentProjectStatus`:

```go
VibePlanUsage *EngineUsage `json:"vibePlanUsage,omitempty"`
```

The operator's existing `PodBroker` configuration issues a short-lived
operator-scoped credential and calls the broker's `GET /usage`. It converts the
sanitized response to `EngineUsage{Engine: EngineVibe, ...}` and stores it in
`status.vibePlanUsage` only for projects with `agents.vibe` and a usable broker.
The operator reads on the normal full project sync; the broker cache prevents
one upstream Billing request per project from becoming a billing-request flood.
A read failure does not fail the GitLab sync. It retains the prior reading with
`status: "stale"` when one exists, or leaves the field absent when there is no
reading. A 204 clears the field.

This separate status field is intentional. `status.engineUsage` is also read by
`Runner.nearLimit`, research candidate selection, and usage-cap code. Putting
account-wide Mistral percentages there could throttle or reroute runs; the new
field cannot do that.

### 3. Desk display

- In the UI view layer only, merge `status.vibePlanUsage` into the displayed
  `engineUsage` collection for project summaries and working-now rows. Do not
  write it back to `status.engineUsage` and do not change runner inputs.
- The existing `railMeters.ts`, `EngineUsage.vue`, overview, and navigation
  components then render the readings like other engine windows. Add explicit
  `month` and `week` labels and tests.
- A stale reading remains visible with its original observation time and a stale
  indication in the detailed usage row and navigation tooltip. It must not be
  silently replaced with zero or presented as a fresh reading.
- No new browser API endpoint or direct Mistral request is introduced.

## Affected files

Expected implementation surface, to be confirmed during implementation:

- `internal/oidcbroker/broker.go`, `internal/oidcbroker/handler.go`, and broker
  tests; optionally a focused billing client file in the same package.
- `internal/controller/broker.go`, project reconciliation/sync code, and
  focused controller tests; `cmd/operator` only if configuration wiring needs
  an explicit client timeout or reader dependency.
- `api/v1alpha1/agentproject_types.go`, generated deepcopy/CRD/chart CRD files,
  and generated TypeScript views/types through the repository generators.
- `internal/ui` view/overview/cost mapping as needed, plus
  `web/src/format.ts`, `web/src/railMeters.ts`, usage components, and
  `web/test/format.test.mjs`, `web/test/railMeters.test.mjs`, and focused UI
  tests.
- `docs/guides/mistral-vibe.md`, the AgentProject status reference, the chart
  README, and this spec. No agent image or agent-pod layout change is expected.

## Risks and trade-offs

- Billing can deny `see_org_inference_usage` (403), omit budget windows, or
  return malformed data. The UI must degrade to absent/stale rather than show
  a fabricated zero.
- The account reading is repeated on each Vibe-opted project so the existing
  project-list UI can select the newest reading per engine. This is display
  duplication, not per-project accounting.
- A stale reading can be older than its reset. Existing reset/stale handling
  must remain truthful, and a failed refresh must not make it look current.
- Refreshing the ID token for Billing shares the broker's refresh serialization;
  it must not create a second refresh-token owner or a rotation race.
- Adding a status field requires generated CRD and TypeScript updates; these
  are part of the same MR, not a follow-up schema migration.

## Test plan

- Broker tests with a fake Mistral Billing server: ID-token and tenant headers,
  month/week mapping, flooring and reset timestamps, cache coalescing, 401
  rejection/retry, 403/404/malformed responses, no-allowance 204, stale cache,
  and operator versus pod/metrics authorization. Assert that tokens and raw
  provider bodies are absent from responses and logs.
- Controller tests: Vibe opt-in only, conversion to `vibePlanUsage`, clearing on
  opt-out/204, stale retention on failure, and proof that `status.engineUsage`,
  usage limits, fallback decisions, and research choices are unchanged.
- UI tests: `month`/`week` labels, newest-reading selection, reset and stale
  display, and no reading for projects without Vibe opt-in.
- Run focused Go tests for `internal/oidcbroker`, `internal/controller`, and
  `internal/ui`; run `go vet` on changed packages, `make docs-check` or the
  repository docs check, `make manifests`/`make generate` drift checks, and
  `cd web && npm test && npm run build`. Run chart lint if chart CRDs change.
  Do not claim the previously timing-out full `internal/runner` suite passes.
- After deployment, with separate approval, verify the broker endpoint and Desk
  rendering using the real account without printing any credential.

## MR list, dependencies, and delivery

| MR | Title | Status |
| --- | --- | --- |
| [ai-operator !1272](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1272) | Central OIDC broker | Merged |
| [ai-operator !1282](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1282) | One-shot Mistral Vibe engine | Merged |
| [ai-operator !1285](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1285) | Headless Vibe approval fix | Merged |
| [vibe-smoke !5](https://gitlab.com/jo.wiemers/vibe-smoke/-/merge_requests/5) | Disposable Vibe smoke test | Merged |
| [ai-operator !1286](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1286) | Weekly/monthly Mistral usage in the Desk | Open; CI green; awaiting review |

The new MR depends on the merged broker and Vibe engine MRs and is based on the
latest `origin/main` at implementation time. One MR should contain the broker,
operator status, generated schema/types, Desk display, tests, and docs. It must
not be merged or deployed without separate approval after review and green CI.

## Steers and why

- Use the ID token plus tenant headers for Mistral platform calls: Vibe's CLI
  credential implementation does this; the OAuth access token is not the Vibe
  provider credential.
- Keep Billing read-only and display-only: the request is for visibility, not a
  new usage-limit policy.
- Use the existing broker and operator signing key: creating another credential
  path would weaken the boundary established by MR 1 and MR 2.
- Use sealed secrets for any future Secret change: the cluster's existing
  delivery process requires it; this feature should not need a new Secret.

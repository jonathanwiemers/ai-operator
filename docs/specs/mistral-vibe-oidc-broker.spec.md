# Mistral Vibe on a Mistral subscription in ephemeral agent pods

Status: MR 1, MR 2, and the MR 2 headless-approval follow-up are merged. Weekly/monthly Desk usage is tracked separately in [Mistral Vibe weekly and monthly usage](mistral-vibe-usage-stats.spec.md).

## Goal

1. Add a `vibe` engine to ai-operator so AgentProject roles can run Mistral Vibe in the existing ephemeral task pods.
2. Let those roles use a Mistral account subscription through OIDC, without requiring an API key in the agent container.
3. Run one central OIDC broker that owns the refresh token, refreshes and rotates it, and issues short-lived bearer tokens to authenticated agent pods.
4. Give each Vibe session a fresh credential through the provider's `credential_command` mechanism. When Mistral rejects a token, Vibe runs the command again and receives a fresh token.
5. Do not share a writable `VIBE_HOME` between pods and do not put the long-lived refresh token or its encryption key in the agent container.
6. Preserve the existing trusted-runner/untrusted-agent security boundary and the existing pod lifecycle.

## Background

File references are at `origin/main` `c4403e2c`.

- ai-operator starts one pod per task, stops it after a run, and deletes the task, pod and volume when the task is done (`docs/concepts/how-it-works.md`).
- The engine API currently allows only `claude`, `claude-api` and `cursor` (`api/v1alpha1/agentproject_agents_types.go`).
- The agent container receives `credentialsSecretName` as environment variables. The runner container holds the GitLab token and the pod service-account token; the agent container holds the checkout and model credentials (`internal/controller/resources.go`, `docs/concepts/security.md`).
- Mistral Vibe supports headless `vibe -p`, streaming output, session resume, spending limits and provider `credential_command`. A credential command prints a bearer token and is run again when the provider rejects it (`docs/programmatic-mode.md` in `mistralai/mistral-vibe`).
- Vibe's CLI OIDC platform credential sends the OIDC **ID token** plus tenant headers to the Mistral platform gateway. The OAuth access token is used for the separate UserInfo probe, not as the CLI provider bearer credential (`_cli_oidc_platform_credentials.py` in `mistralai/mistral-vibe` at `62b3b08`).
- Vibe's normal Mistral-account sign-in uses stored OIDC tokens. A writable token store is needed for refresh and persistence. Sharing that store between concurrent pods creates refresh-rotation and file-locking problems.

## Decisions implemented in MR 1

These decisions were implemented and reviewed in MR 1; they are no longer open architecture choices.

1. **One central broker, initially one replica.** It owns the only refresh-token state and serializes every refresh. Rejected: a broker in each agent pod, because independent copies of one refresh token can rotate and invalidate one another; and a shared writable `VIBE_HOME`, because it requires RWX storage, coordinated writes and fragile file locks.
2. **Encrypted persistent broker state.** The broker keeps its current refresh token, ID token, expiry and tenant state in an encrypted file on its own PVC. The initial bootstrap secret is used only when no state exists. A rotated refresh token is written atomically immediately after the token exchange, before ID-token validation, so a failed validation cannot discard it.
3. **Broker-only bootstrap secret.** The initial OIDC refresh token, OIDC client configuration, tenant IDs, state-encryption key and dedicated metrics token live in a Kubernetes Secret mounted only into the broker. The agent container never receives this Secret or its keys.
4. **Signed, stateless pod credentials.** The trusted operator and broker share a separate HMAC signing key. The operator signs project-scoped credentials with an expiry and random nonce; the broker verifies them without an in-memory registry. This survives broker restarts and needs no expired-credential cleanup. The signing key is never given to an agent pod.
5. **Vibe uses `credential_command`, not its interactive sign-in.** The agent image helper will call the broker and print only the current ID token on stdout. The generated Vibe provider configuration contains the required organization/workspace headers. The refresh token never appears in Vibe configuration, environment, logs or command arguments.
6. **Rejected tokens are replaceable but rate-limited.** `POST /token/reject` accepts either the rejected token or its SHA-256 digest (`tokenSha256`) in a JSON body, invalidates it, and performs a fresh refresh. The helper stores only the digest of the last token it returned in a per-pod `0600` state file; Vibe does not tell the helper which token was rejected, so a matching digest forces a fresh token on the next invocation. Raw tokens are not placed in helper state, URLs or logs. Per-credential and per-project limits prevent an untrusted pod from forcing continuous provider rotation; limited callers receive `429` and retry later.
7. **Default Mistral SaaS only in the first release.** Custom issuers, private clouds and multiple Mistral tenants are follow-up work. The first release supports one installation-level subscription and one tenant.
8. **One-shot Vibe first; ACP next.** The first engine implementation uses `vibe -p`. Long-lived ACP sessions and Desk chat are a separate release after the broker and one-shot path are proven.
9. **Opt-in and disabled by default.** Existing engines, credentials, prompts and pod behaviour remain unchanged unless a project explicitly enables Vibe.

## MR 2 design decisions

These decisions reconcile the merged broker with the Vibe CLI and the existing pod builders. They are approved for MR 2 implementation.

1. **Opt-in API.** `agents.vibe` is a pointer block; its presence enables Vibe for the project and has no effect when omitted. The proposed shape is:

   ```go
   type VibeSpec struct {
       // Models are the aliases available to Vibe roles. Alias is passed to
       // vibe --model; Name is the Mistral model ID.
       // +optional
       Models []VibeModel `json:"models,omitempty"`
   }

   type VibeModel struct {
       // +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9.-]*$`
       Alias string `json:"alias"`
       // +kubebuilder:validation:MinLength=1
       Name  string `json:"name"`
   }
   ```

   `EngineVibe = "vibe"` is added to the existing engine enum. Existing `DefaultModels` and existing projects are unchanged. If `models` is empty, the generated provider uses Vibe's built-in Mistral models; otherwise the operator writes the listed `[[models]]` entries and selects the first alias as `active_model`.
2. **Helper rejection state.** Vibe reruns `credential_command` after a provider refusal but does not pass the rejected token to the helper. Each `VibeCLI.Run` gets a unique `AI_VIBE_RUN_ID`; the helper keeps only `sha256(lastReturnedIDToken)` in a per-run state file below the pod's private state directory (directory `0700`, file `0600`). A new run starts with no stored hash and simply fetches the current token. Within one run, if the broker returns the same token, the helper calls `/token/reject` with `tokenSha256`; the broker accepts that digest as well as the existing raw `token` field and refreshes only when the digest matches the current ID token. The helper honors `429` and `Retry-After`. Raw tokens are not placed in helper state, URLs or logs. Per-credential and per-project limits prevent an untrusted pod from forcing continuous provider rotation; limited callers receive `429` and retry later.
3. **Per-pod Vibe configuration.** Each pod gets its own `VIBE_HOME` below the agent user's home; it is never shared between pods. Before the first invocation, the agent-side runtime writes `config.toml` there atomically with `[[providers]]` (`backend = "mistral"`, the Mistral API base, `credential_command = ["ai-runner", "vibe-oidc-token"]`, and tenant headers) and any configured models. The helper state and Vibe session journal stay in that per-pod home. A per-run lock serializes helper invocations so concurrent calls in one Vibe process cannot both reject the same cached token.
4. **Environment boundary.** The agent container receives only `AI_OIDC_BROKER_URL`, `AI_OIDC_PROJECT`, `AI_OIDC_POD_CREDENTIAL`, `AI_OIDC_ORGANIZATION_ID`, `AI_OIDC_WORKSPACE_ID`, optionally `AI_OIDC_HELPER_STATE`, and the pod-private `VIBE_HOME`. Project `agents.env` cannot supply `AI_OIDC_*`; the operator adds the trusted values only for opted-in projects. `scrubEnv` preserves only this explicit allowlist from the `AI_OIDC_*` family; refresh tokens, encryption keys, signing keys, metrics tokens, GitLab tokens and Kubernetes tokens remain stripped. The runner container receives none of the pod credential environment.
5. **Trusted operator issuance.** The operator parses the existing broker signing key and broker/tenant settings, creates a `PodBroker` issuer, and injects a signed project-scoped credential into the agent container only when `agents.vibe` is present. Enabling the broker alone leaves projects without the opt-in unchanged. The TTL is explicit and defaults to 24 hours to cover warm/idle task pods and long jobs; it is not the broker's one-hour fallback. Task, plan, research and job builders share the same injection path. A broker configuration annotation includes a SHA-256 fingerprint of the signing key (never the key) and is compared by `podOutdated`; when broker settings or the key change, existing task, plan and pending job pods are replaced between runs rather than retaining stale credentials. Issuance failure stops pod creation and marks the pod outdated. The random credential itself is never placed in an annotation.
6. **Engine scope.** MR 2 implements only one-shot `vibe -p`/`--prompt-file`. It maps prompt and system-prompt files, text/streaming output, `export.json`, model and thinking selection, approval policy, enabled/disabled tools, spending/token/turn/time limits, session ID/resume, structured answers, errors, usage and cost. It does not implement `SessionEngine`, ACP, companions, MCP, subagents, read/step gates, web research or live chat. Claude-only invocation fields are cleared for non-Claude engines before the call; genuinely unsupported Vibe fields still fail explicitly rather than being silently ignored.

## MR 2 follow-up: headless approval handling (approved)

### Problem

The real Vibe 3.2.10 one-shot smoke test reached the implementer but stalled. MR 2 defaulted non-read-only calls to `accept-edits`; that policy auto-approves file edits only, while shell commands and other tools still request approval. Headless Vibe cannot ask the user and automatically denies those requests, so the run repeatedly receives denials instead of making progress.

### Decision

- When `Invocation.ApprovalPolicy` is empty and `Invocation.ReadOnly` is false, pass `auto-approve` to the one-shot Vibe process. This is required for non-interactive implementer calls that need shell commands.
- Preserve `ask` for read-only calls and preserve an explicitly supplied approval policy. Do not add interactive approval callbacks, ACP, or live-chat behavior to this follow-up.
- Keep auto-approval inside the existing ephemeral agent container and its network, filesystem and credential boundaries. It does not grant access to the broker's refresh token, signing key, runner credentials, or another pod.
- Update the runner tests and Vibe guide, then prove the fix with the real one-shot smoke test rather than only a fake CLI.

### Affected files and delivery

- `internal/runner/vibe.go`: default policy selection.
- `internal/runner/vibe_test.go`: regression coverage for non-read-only, read-only and explicit policies.
- `docs/guides/mistral-vibe.md`: document the headless approval behavior.
- One follow-up MR based on the latest `origin/main`; no merge without separate confirmation.

## Requirements

### R1 — API and chart

- Add `EngineVibe = "vibe"` to the engine API and regenerate the CRDs.
- Add the opt-in `agents.vibe` block and `VibeModel` API described above, then regenerate the CRDs, deepcopy code and TypeScript types. It must not contain the refresh token, encryption key, signing key or metrics token.
- Add installation-level Helm values for the broker, its bootstrap Secret reference, OIDC client configuration, tenant IDs and network access.
- Render validation errors for missing bootstrap configuration, invalid tenant IDs and incompatible engine settings.

### R2 — Central OIDC broker

- Run one broker deployment with one replica and an encrypted persistent state volume. Use `Recreate` so a rollout cannot have two writers on the `ReadWriteOnce` volume.
- Bootstrap from the broker-only Secret, then use the encrypted state file as the source of truth. The bootstrap refresh token is not consulted after state exists.
- Refresh before ID-token expiry with single-flight coordination and a short failure cooldown. Serialize refresh-token rotation and persist the rotated token immediately after the exchange, before validating the ID token.
- Cache only short-lived ID tokens in memory, keyed by ID-token expiry. Never log tokens, refresh tokens, encryption keys or authorization headers.
- Authenticate every token request with a signed, project-scoped pod credential. Enforce project and tenant scope on the server, not in the helper. Signed credentials survive broker restarts and expire without registry cleanup.
- Handle `invalid_grant`, revocation, provider outages, clock skew, missing ID tokens and expired bootstrap credentials without crashing the operator or leaking credentials.
- Expose status-only health/readiness probes and token-free refresh metrics authenticated by either the dedicated metrics token or an operator-scoped signed credential. Log stable refresh failure categories and retain them in health/metrics. Readiness reflects current token servability: a valid persisted cached token remains ready during a provider outage, and a successful pending state write clears a transient state error.
- Restrict broker ingress when network policy is enabled, allowing agent and operator pods plus explicitly configured node/monitoring CIDRs.
- Shut down gracefully on SIGTERM/SIGINT, waiting for in-flight refresh persistence.

### R3 — Agent pod and Vibe configuration

- Add a helper, `ai-runner vibe-oidc-token`, that calls the broker and prints only the current ID token on stdout. It stores only the SHA-256 digest of the last returned token in per-run state below the pod's private directory. When Vibe invokes it again in the same run after a refusal, a matching digest triggers `POST /token/reject` with `tokenSha256` and prints the replacement. A new run simply fetches and records the token; the helper honors broker `429`/`Retry-After` responses.
- The trusted operator signs each pod's project-scoped credential. MR 2 injects the credential, broker endpoint and required tenant headers into the agent container only. Do not give it the bootstrap Secret, broker state volume, encryption key or signing key.
- Generate the Vibe provider configuration in the pod's private `VIBE_HOME` with `backend = "mistral"`, the Mistral API base, `credential_command`, model aliases and the required `extra_headers` or `env_http_headers`. Never share that directory between pods.
- Update agent NetworkPolicy rules to allow the broker endpoint while preserving the existing metadata and private-network restrictions.
- Apply the same rules to task, plan, research and job pod builders wherever the Vibe engine can be used.

### R4 — Vibe engine

- Implement `VibeCLI` for one-shot `vibe -p` calls using prompt files, streaming output, output exports, model selection, approval policy, tool filters, spending limits and session ID/resume.
- Translate ai-operator `Invocation` and `Result` fields, including structured answers, errors, session IDs, token usage and reported cost.
- Keep read-only roles read-only through approval policy and tool filtering; reset the work tree as the existing engines do.
- Do not claim ACP or live-chat support until the follow-up release implements and tests it.

### R5 — Security and privacy

- The refresh token, state-encryption key and bootstrap Secret are readable only by the broker. The separate credential-signing key is readable only by the trusted operator and broker. The dedicated metrics token is readable only by the broker and trusted scrapers.
- The agent container receives only its short-lived signed pod credential and short-lived ID tokens returned by the helper.
- Tokens never appear in logs, status, events, prompts, command arguments, URLs or error messages. Helper output is restricted to the ID token.
- A pod cannot request a token for another project or tenant. Cross-project tests must prove this.
- The existing GitLab token and Kubernetes service-account token remain exclusively in the runner container.

### R6 — Tests and documentation

- Unit-test broker refresh, single-flight failure sharing, rotation persistence before JWKS/validation failures, missing ID tokens, expiry caching, rejection, failed saves, invalid grants, tenant changes and HTTP-client use.
- Test signed credential restart recovery, wrong keys, tampering, expiry and authorization scope.
- Test the helper's stdout contract, redaction, hash-only state, forced 401 refresh, `429` handling, Vibe argument mapping, result parsing, session resume and read-only behaviour with fake CLIs/providers.
- Test pod rendering and NetworkPolicy, including the absence of broker secrets and signing keys from the agent container.
- Run an end-to-end test with a fake OIDC provider and fake Mistral API: two concurrent pods share one broker, a refresh rotation survives broker and agent pod restarts, and a forced 401 causes Vibe to obtain a fresh token.
- Update the Agents and models, agent image, install, security and chart documentation, and add this spec to `docs/specs/README.md`.

## Constraints

- With Vibe disabled, behaviour and existing tests remain unchanged.
- No shared writable `VIBE_HOME` and no long-lived OIDC credential in the agent container.
- One central broker writer at a time. High availability is a later design, not an implicit requirement of this spec.
- Pod credentials are issued at pod creation and are not renewed in place. With the default 24-hour TTL, pods must be recreated before that bound; longer-lived pods need an expiry-aware lifecycle follow-up rather than silently retaining an expired credential.
- A hard crash between the provider exchange and the atomic state rename can still lose a newly rotated refresh token. Graceful shutdown reduces this window but cannot make the provider and filesystem transactions atomic; recovery requires a fresh OIDC session and explicit state reset.
- Reuse existing OIDC, HTTP, encryption and testing packages where possible. Any new dependency needs explicit approval.
- Follow the repository's test, formatting, Helm and CI gates. Security and concurrency changes receive their own review even when they are in the same release.

## Non-goals

- Copying `oidc_tokens.json` or `auth_mechanism.json` into every pod.
- Interactive browser or device-code sign-in inside an agent pod.
- Custom OIDC issuers, private-cloud consoles and multiple Mistral tenants in the first release.
- Desk UI, subscription management, billing accounting or automatic pay-as-you-go changes.
- A guarantee that a token remains valid after revocation, provider outage or a plan/workspace restriction.
- ACP/live-chat support in the first engine release.

## Test plan

1. **Broker unit tests:** ID-token response and expiry caching, refresh before expiry, concurrent single-flight success and failure, rotated-state persistence before validation, restart recovery, missing ID token, invalid grant, outage, failed save, tenant change and configured HTTP client.
2. **Authorization tests:** operator-issued signed credential, broker restart, wrong key, tampering, wrong project, wrong tenant, expired credential and missing credential.
3. **Rejection and health tests:** forced 401 obtains a fresh ID token through `tokenSha256`; raw-token rejection remains supported; a mismatched digest does not rotate; rejected token is not reused; per-credential/project limits return 429 and the helper honors `Retry-After`; health/readiness recover after state-write repair; metrics require an operator-scoped credential and contain no token material.
4. **Helper and engine tests:** token-only stdout, redaction, forced 401 refresh, streaming events, structured output, usage/cost export and session resume; non-read-only headless calls default to `auto-approve`, read-only calls remain `ask`, and explicit policies are preserved.
5. **Pod security tests:** broker Secret, state and signing key are absent from the agent container; GitLab and service-account tokens remain in the runner; NetworkPolicy permits only the required broker route.
6. **End-to-end journey:** two concurrent ephemeral pods, one central broker, token rotation across restarts, a successful Vibe run and a forced token rejection.
7. **Regression:** default install without Vibe has no broker, no new agent environment and no changed engine behaviour.

## Delivery plan

1. **Spec review:** MR 1, MR 2, and the headless approval follow-up are merged. The Desk usage-stats feature has its own approved spec.
2. **MR 1 — central broker:** [Add central Mistral OIDC broker](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1272) (merged) — bootstrap, encrypted state, refresh/rotation, signed authentication, rejection, health/metrics, graceful shutdown, chart and security tests.
3. **MR 2 — one-shot Vibe engine:** [One-shot Mistral Vibe engine](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1282) (merged) — helper, provider configuration, operator credential injection, pod wiring, engine implementation and end-to-end tests.
4. **MR 2 follow-up — headless approvals:** [Make headless Vibe approvals non-interactive](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1285) (merged) — default non-read-only calls to `auto-approve`, preserve read-only and explicit policies, and verify the real smoke test.
5. **Desk usage stats:** [Weekly and monthly Mistral usage](mistral-vibe-usage-stats.spec.md) — [MR !1286](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1286) is open with the broker Billing read, display-only project status, Desk meters, tests, and docs; not merged or deployed.
6. **MR 3 — ACP/live chat:** generalize the ACP session path for `vibe-acp`, with the same broker credential flow and additional tests; not started.

Merge order is MR 1 → MR 2 → MR 2 follow-up → Desk usage stats → MR 3. Each MR leaves `main` releasable; MR 1 alone does not enable Vibe in agent pods.

## Acceptance

- Two concurrent agent pods can use Vibe through one central broker without sharing a writable `VIBE_HOME`.
- A refresh-token rotation is persisted before validation and survives broker and agent pod restarts.
- The agent container cannot read the refresh token, bootstrap Secret, state-encryption key or credential-signing key.
- A forced Mistral 401 causes the credential helper to obtain a fresh ID token and Vibe to continue.
- A non-read-only one-shot run completes without repeated headless approval denials; read-only calls retain `ask`.
- A pod cannot obtain a token for another project or tenant.
- A default installation without Vibe has no broker and unchanged agent behaviour.

## Open decisions for approval

- High-availability broker storage and rollout strategy after the single-writer release is proven.

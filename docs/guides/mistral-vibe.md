# Mistral Vibe with a subscription

Mistral Vibe can use the same Mistral account subscription through ai-operator's
central OIDC broker. The broker owns the refresh token; agent pods receive only
short-lived ID tokens through a credential helper. Vibe is opt-in and the first
release supports one-shot `vibe -p` runs, not ACP or Desk live chat.

## 1. Enable the broker

Create the broker-only Secret in the operator namespace and set the Helm values
described in [Central OIDC broker](../../charts/ai-operator/README.md#central-oidc-broker).
The Secret contains the Mistral refresh token, two base64-encoded 32-byte keys,
and a separate metrics token. Set `oidcBroker.issuer`, `clientID`,
`organizationID`, `workspaceID`, and `bootstrapSecretName`.

```yaml
oidcBroker:
  enabled: true
  issuer: https://auth.mistral.ai
  clientID: your-client-id
  organizationID: your-organization-id
  workspaceID: your-workspace-id
  bootstrapSecretName: ai-operator-oidc-broker
```

The agent image includes Vibe `3.2.10`. The operator and broker receive the
signing key; agent containers receive neither that key nor the refresh token,
state-encryption key, or metrics token.

## 2. Opt in a project

Set `spec.agents.vibe` and use `engine: vibe` on the roles that should run
Vibe. Each entry maps the alias passed to `vibe --model` to a Mistral model ID:

```yaml
spec:
  agents:
    credentialsSecretName: agent-credentials
    vibe:
      models:
        - {alias: large, name: mistral-large-4-0}
        - {alias: medium, name: mistral-medium-3.5}
    implement:
      engine: vibe
      model: large
      maxBudgetUSD: "2.50"
    review:
      engine: vibe
      model: medium
```

If `vibe.models` is empty, Vibe's built-in Mistral models are used. Existing
projects and the default Claude model list do not change. A project can switch
to a configured Vibe alias with `/agent use vibe large`.

For projects with `agents.vibe`, the operator signs a project-scoped credential
for each pod and injects it only into the agent container; projects without the
opt-in do not receive broker environment or pod changes. The helper stores only
a SHA-256 digest of the last
returned token in a per-run state file below that pod's private `VIBE_HOME`;
it never stores the raw ID token. A new one-shot run starts with fresh helper
state, while a provider refusal within that run causes the next helper
invocation to request a fresh token through the broker's rate-limited
rejection endpoint. Pod credentials are not renewed in place: with the default
24-hour TTL, recreate pods before that bound.

## Tool rules

Role tool lists use the same engine-neutral names as Claude (`Read`, `Write`,
`Edit`, `Grep`, `Glob`, `Bash`, `TodoWrite`, and `Bash(command:*)`). At the Vibe
boundary ai-operator translates them to Vibe 3.2.10's `read_file`, `write_file`,
`edit`, `grep`, `bash`, and `todo` tools. Command-scoped bash rules become
Vibe's bash allowlist or denylist; they are not passed as tool names.

Read-only roles enable only read tools and a constrained bash tool. Vibe 3.2.10
has no separate Glob built-in, so Glob uses the read-only `ls` shell command
(`ls -R` when recursive enumeration is needed). Dangerous shell options still
require approval and are denied by headless Vibe.
Non-read-only command-scoped allowances require unrestricted `Bash`; unsupported
or ambiguous rules fail explicitly instead of silently granting a broader tool.
Calls with a custom bash policy use a per-invocation `VIBE_HOME` so concurrent
calls cannot overwrite each other's tool policy. `session_logging.save_dir`
keeps the session journal in the pod-private base home, preserving `--resume`
and `--session-id`.

## Usage in the Operator Desk

For projects with `agents.vibe`, the trusted operator reads the Mistral
account's Vibe Code budget through the broker and stores a sanitized reading in
`status.vibePlanUsage`. The Desk shows the monthly (`month`) and weekly (`week`)
percent used and reset time in the existing usage meters. The reading is
account-wide, not a per-project consumption report.

This field is display-only. It does not enter `status.engineUsage` and does not
create usage limits, fallback decisions, or research scheduling holds. If a
later Billing read fails, the last good reading remains visible as `stale`;
projects without the Vibe opt-in have no Vibe plan reading.

## Headless approvals

One-shot Vibe cannot ask an interactive user for permission. Vibe 3.2.10
therefore automatically denies approval prompts; `accept-edits` still prompts
for shell commands and can stall an implementer run. For a non-read-only call
with no explicit approval policy, ai-operator passes `auto-approve` so the
headless run can execute the commands it needs. Read-only calls retain `ask`,
and an explicitly supplied policy is preserved.

Auto-approval applies only inside the ephemeral agent container and its
existing network and filesystem restrictions. It does not expose the broker's
refresh token, signing keys, runner credentials, or another pod.

## Recovery and reauthentication

Routine ID-token expiry and refresh-token rotation need no user action. If
Mistral returns `invalid_grant`, revokes the session, or the broker loses its
rotated state, obtain a fresh OIDC refresh token by signing in to Mistral again.
Then follow the broker **Recovery** procedure in the chart README: stop the
broker, explicitly delete the old state/PVC, and recreate it with the updated
Secret. Editing `refreshToken` in the Secret while encrypted state exists does
not replace the session.

Agent pods never perform interactive browser or device-code sign-in. ACP/live
chat, companions, MCP, subagents, read/step gates, and web research are not
enabled by this one-shot release; unsupported invocation fields fail explicitly.

# Mistral Vibe reviews for AgentProjects

Status: approved for implementation; global review configuration has not been changed.
Base: `origin/main` `741dcd7d` (fetched before branching).
Branch: `feat/vibe-reviews`.

## Problem

The one-shot Vibe engine works for the existing implementer smoke test, but its
tool allowlist is written for Claude. Vibe 3.2.10 publishes tools as
`read_file`, `write_file`, `edit`, `grep`, `bash`, and `todo`; ai-operator passes
`Read`, `Write`, `Edit`, `Grep`, `Bash`, `TodoWrite`, and command patterns such
as `Bash(git diff:*)` directly to `--enabled-tools` and `--disabled-tools`.
Vibe filters by its own names, so the default review invocation leaves only
`grep` available. The implementer also lacks `read_file`, `write_file`, and
`todo` under the current mapping.

A global `agents.review.engine: vibe` switch would therefore produce reviewers
that cannot inspect the diff properly. It would also remove the existing
Claude review fallback behavior when Vibe is at its subscription limit.

## Goals

1. Translate the runner's engine-neutral tool rules to Vibe 3.2.10 without
   changing Claude or Cursor behavior.
2. Make read-only review calls able to inspect files and Git diffs while
   retaining headless read-only enforcement: write tools and mutating shell
   commands must not run.
3. Verify both `bugbot` and `security` review invocations, including the
   structured `reviewSchema`, against a real Vibe run in `jo.wiemers/vibe-smoke`.
4. After that proof, allow the inherited project template to use Vibe for both
   reviewers, with a Claude review fallback for subscription limits.
5. Keep planner/spec, implementer, and other roles unchanged unless a separate
   request explicitly includes them.

## Non-goals

- ACP, Desk live chat, companions, MCP, subagents, web research, or a new
  session engine.
- Changing the planner/spec agent or the implementer engine selection.
- A global rollout before the review-shaped smoke test passes.
- Sharing credentials or writable `VIBE_HOME` between pods.

## Constraints and security

- Preserve the trusted-runner/untrusted-agent boundary. Agent containers keep
  no long-lived OIDC refresh token, state-encryption key, credential-signing
  key, or metrics token. GitLab and Kubernetes service-account tokens remain
  only in the runner.
- Read-only calls retain `approval-policy ask`; mutating tools and commands
  must remain denied or require an approval that headless Vibe cannot grant.
- Do not translate a command-scoped denial such as `Bash(git push:*)` into
  disabling all of `bash`; that would break implementers and would not preserve
  the command restriction. Translate command rules into Vibe's bash
  allowlist/denylist configuration without removing Vibe's built-in safety
  defaults. The default denylist is pinned to Vibe 3.2.10 and must be updated
  with that version pin.
- Calls with a custom bash policy get a per-invocation `VIBE_HOME`; concurrent
  calls cannot overwrite each other's tool policy. Session logs and OIDC helper
  state stay in the pod-private base home so resume and token recovery continue
  to work.
- Projects without `agents.vibe` remain unchanged. A Vibe review role requires
  `agents.vibe` and `VibeValid=True`; when `agents.vibe.models` is listed, the
  role must name a configured alias. An empty list retains Vibe's documented
  built-in-model behavior.
- The global infra change is a separate MR and requires separate merge/deploy
  approval. The planner remains Claude-only for this work.

## Approach

### 1. Vibe tool translation

Add a focused translation layer in `internal/runner/vibe.go` (or a small
adjacent file) that converts the existing engine-neutral rules before they are
passed to Vibe:

- `Read` -> `read_file`
- `Write` -> `write_file`
- `Edit` -> `edit`
- `Grep` -> `grep`
- `TodoWrite` -> `todo`
- `Bash` and command-scoped `Bash(...)` rules -> `bash`, with command rules
  represented in Vibe's `[tools.bash]` configuration rather than as a tool
  disable.
- Preserve already-Vibe-specific names and reject unsupported or ambiguous
  rules instead of silently granting a broader tool.

For read-only invocations, enable only the translated read tools and a bash
tool whose command policy is limited to the requested read-only Git/shell
operations. Vibe's default safe command allowlist may be retained, with any
additional required read commands such as `git show` added explicitly. Write
tools must not be enabled for read-only calls. The translation must also handle
`DisallowedTools` without turning `Bash(git push:*)` into `--disabled-tools
bash`.

### 2. Tests

Add regression tests at the Vibe CLI boundary for:

- the default review tool set producing `read_file`, `grep`, and a constrained
  `bash` tool;
- implementer names producing `read_file`, `write_file`, `edit`, `grep`,
  `bash`, and `todo`;
- read-only calls not enabling write tools;
- command-scoped allow/deny rules becoming bash command policy, including
  `git push` remaining denied;
- preservation of Vibe's built-in bash safety defaults and no credential or
  tenant material in generated config;
- per-invocation bash-policy homes, with session logs and OIDC helper state
  retained in the base home;
- existing approval-policy, structured-output, resume, and unsupported-field
  behavior.

Run focused runner tests, the broader affected package tests where feasible,
`gofmt`, `go vet`, and the repository's required generated-file checks. Do not
claim the previously flaky full runner suite passes unless it actually does.

### 3. Real review smoke test

Use the existing disposable `jo.wiemers/vibe-smoke` project and its broker
credentials. Enable Vibe only for its review role, with a valid model alias,
and run a review-shaped invocation for both `bugbot` and `security`. The run
must demonstrate that the reviewer can read the changed file/diff and return
valid structured findings without modifying the work tree. Include a read-only
security probe for a mutating Git/shell command and verify that Vibe's built-in
`vim`/`gdb` denials and the custom `git push` denial still hold. Record the task,
model, tool behavior, result, and any performance observations in the spec or
a smoke-test document. If the real run fails, fix the runner before attempting
the global rollout.

### 4. Global rollout

After the smoke test passes and the ai-operator change is released, update the
`jo-wiemers` AgentProjectSet template in the infra repository:

- add the inherited `agents.vibe.models` block with the approved Mistral model
  alias(es);
- set `agents.review.engine: vibe` and a valid review model alias;
- preserve `reviewers: [bugbot, security]`, `maxIterations: 2`, and the other
  review policy;
- add a Claude review fallback (proposed: `engine: claude`, `model: sonnet`)
  so subscription limits do not pause reviews/autopilot;
- leave planner/spec and implementer settings unchanged.

Open an infra MR, wait for green CI, and obtain separate approval before merge
and deployment. Evaluate representative MRs and compare review quality,
latency, cost, and fallback behavior with Claude before calling the rollout
successful.

## Affected files

Expected implementation surface:

- `internal/runner/vibe.go`, `internal/runner/vibe_test.go`, and possibly a
  focused adjacent translation file/test;
- `docs/guides/mistral-vibe.md` and the AgentProject tool documentation where
  the current Vibe behavior is described;
- this spec;
- infra `clusters/netcup01/applications/ai-operator/projects/agentprojectset.yaml`
  in a later, separately approved MR.

## Risks and trade-offs

- Vibe's bash permission model differs from Claude's `Bash(command:*)` syntax;
  an incorrect translation could broaden or remove access. Tests must cover
  both directions and preserve built-in denylist protections.
- Vibe 3.2.10 has no separate built-in `glob` tool; file enumeration uses the
  constrained read-only `ls` command (`ls -R`), not `find`, whose `-exec` and
  `-delete` options are unsafe to allowlist. The default review path already
  includes bash for Git reads.
- A global Vibe review rollout increases subscription usage and can expose
  review quality/latency differences. The proposed Claude fallback limits that
  operational risk but means reviews are not exclusively Vibe during fallbacks.
- The existing `vibe-smoke` implementer configuration inherits review settings;
  changing it for the smoke test must be reverted or kept explicitly scoped
  after validation.

## Delivery plan

1. **Spec approval:** approve this design before production code.
2. **ai-operator MR:** tool translation, regression tests, documentation, and
   focused verification; merge only after green CI and review.
3. **Release/deploy:** publish the agent/operator images and roll out the fix.
4. **Review smoke:** prove both reviewer kinds in `vibe-smoke`.
5. **Infra MR:** global review rollout with fallback, followed by separate
   merge/deploy approval and a performance evaluation.

## Decisions for approval

- Approved: the translation and two-MR delivery sequence above.
- Approved: a Claude `sonnet` review fallback for subscription limits.
- Approved: only the review role changes globally; planner/spec and implementer
  selection remain as they are.

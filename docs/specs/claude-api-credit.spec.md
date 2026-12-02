# Claude API credit: chosen roles run on the monthly $100 while it lasts

The user docs are the
[API credit](../reference/agents-and-models.md#api-credit) section of
Agents and models, [`status.engineCredits`](../reference/agentproject.md#statusenginecredits)
and [Use a monthly API credit](../guides/budgets-and-spend.md#use-a-monthly-api-credit).
Where this spec and the docs disagree, the docs win.

## Goal

1. A role on the engine `claude-api` runs the Claude Code CLI on
   `ANTHROPIC_API_KEY`. A role on `claude` runs on
   `CLAUDE_CODE_OAUTH_TOKEN`. No run gets both.
2. With `agents.credits: [{engine: claude-api, usd: "100", resetDay: 1}]`
   the operator adds up what `claude-api` calls cost since the last reset
   day. When that reaches the credit, `claude-api` is usage-limited until the
   next reset day: roles with a fallback run on it, the others wait.
3. "Credit balance is too low" and a missing `ANTHROPIC_API_KEY` fall back
   the same way instead of failing the run.
4. The Desk's nav shows a meter per credit: "claude-api credit · $63 left ·
   resets Dec 1".
5. In our cluster the reviewers run on `claude-api` with Cursor as fallback.

## Decisions

1. **A new engine value, not a credential flag on the role.** Limits,
   fallbacks, meters and spend are keyed by engine.
2. **One helper decides "runs the claude CLI"** (`Engine.ClaudeCLI()`);
   checks about the credential keep the exact engine.
3. **One Claude credential per run.** A `claude-api` call without the key is
   a one-hour usage limit ("ANTHROPIC_API_KEY is not set").
4. **The credit is counted from the operator's own spend**, across all
   projects, since 00:00 UTC on `resetDay` (1–28, default 1). Spend made with
   the key elsewhere is not seen. Anthropic has no API for the balance; the
   Admin cost API needs another key, lags 4–24 hours and reports cost before
   credits.
5. **"Credit balance is too low" is a usage limit**, until the next reset
   day when a credit is configured. This also covers the day Anthropic stops
   letting the CLI use the credit.
6. **The cap is soft**: a running call finishes, the meter never shows a
   negative amount.
7. **Sessions do not move between `claude` and `claude-api`.**
8. **The meter is in the nav only**, under the usage bars.

## Requirements

- **R1** Engine `claude-api`, `Engine.ClaudeCLI()`, one credential per run.
- **R2** "Credit balance is too low" as a usage limit.
- **R3** `agents.credits` and `status.engineCredits`; the credit limit.
- **R4** The credit meter in the nav.
- **R5** Infra: the cluster's `ANTHROPIC_API_KEY` env entry, `credits` and
  the reviewers on `claude-api` (companion change).
- **R6** Docs and this spec.

## Steering log

- **R1** shipped as `110f9479` (engine `claude-api`, one Claude credential
  per run).
- **R3** shipped as `1b223c0f` (`agents.credits`, the count, the limit and
  `status.engineCredits`).
- **R4** shipped as `29592c40` (the nav meter, one row per credit).
- **R2** shipped as `9bedc2ff` (the pattern and the reset on the next
  credit reset day). It came after R3 so the reset could use the credit.
- **R5 is the companion change** in `jo.wiemers/infra/cluster`, merged only
  after a release that holds R1–R3 runs in the cluster. It is not part of
  this repository.
- **R6** is this spec and the docs, in one merge request after the code
  (D930-P1). Three pages were over the 400-line cap: the experiment fields
  moved to `reference/experiment.md` and the lines-of-code section to
  `guides/lines-of-code.md`, with their links updated.
- **No narrowing.** Every requirement shipped as written, so there is no
  follow-up issue.

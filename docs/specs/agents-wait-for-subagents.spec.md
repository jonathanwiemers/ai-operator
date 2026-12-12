# Agent calls wait for their subagents, so the plan chat answers every turn

Milestone: Agent calls wait for their subagents, so the plan chat answers
every turn. Ran on autopilot.

## Goal

1. In the Desk plan chat, a turn where the agent asks the `web` subagent
   ends with the agent's full answer: its reply, its open decisions and its
   drafts, after the web lookups have finished. It is never a "waiting for
   web" note, and never a later, emptier answer that replaced the real one.
2. A planner run with web research plans the milestone from the subagent's
   findings.
3. No claude call (any role, one-shot or session) runs subagents or shells
   in the background.
4. When a plan turn still ends without a structured answer, the chat says
   what happened and that the owner should send the message again.
5. The agent image installs an exact claude CLI version, and Renovate
   proposes updates as merge requests.

## Background

A plan turn runs claude with the plan turn's JSON schema and resumes the
plan's session. With `agents.spec.webResearch` set it gets the `web`
subagent; the planner run gets it too.

The runner reads the CLI's stream-json `result` lines. The last successful
result with structured output wins, and a 60 s grace after the first answer
ends the CLI. Without any structured output the plan turn failed with "the
agent's answer was not valid".

The agent image installed `@anthropic-ai/claude-code` unpinned. Since CLI
2.1.198, subagents run in the background by default
([sub-agents](https://code.claude.com/docs/en/sub-agents)). In `claude -p`
the CLI forces `StructuredOutput` at the end of the main turn while a
background subagent still runs. The subagent's notification then starts
another turn with another `result`
([#103157](https://github.com/anthropics/claude-code/issues/103157),
[headless](https://code.claude.com/docs/en/headless)). With `--resume`, a
stale notification can replay as an extra, empty turn
([#98170](https://github.com/anthropics/claude-code/issues/98170)). So a
turn ended on the early answer, on a later emptier answer, or with no
structured answer at all.

`CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1` removes `run_in_background` from
the subagent and Bash tools, so Claude waits for its subagents
([env vars](https://code.claude.com/docs/en/env-vars)).

## Locked decisions

1. **D1: Fix both symptoms.** The reply without questions and the turn
   without an answer have one cause.
2. **D2: The env var only.** No retry or resume of a turn without an
   answer. Rejected: a prompt change; direct `WebSearch`/`WebFetch` for the
   planner.
3. **D3: Every claude call gets the variable:** all roles, one-shot calls
   and sessions, with or without web research. Implementers and reviewers
   lose background shells; the call timeouts still apply. Cursor calls are
   unchanged.
4. **D4: The failure message names the cause.** "No answer after web
   research; send your message again." when the turn had the `web`
   subagent, "The agent gave no answer; send your message again."
   otherwise. The agent's last text stays in the reply.
5. **D5: Pin the CLI.** `Dockerfile.agent` installs an exact version set by
   a build argument, at least 2.1.198, kept current by Renovate.
6. **D6: "Last answer wins" stays,** and so does the 60 s grace. With no
   background turns nothing replaces a good answer, and the #504 wakeup
   case relies on the rule.

## Requirements

- **R1 Every claude call waits for its subagents.** The agent side adds
  `CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1` to the environment of every
  claude call, one-shot and session, on `claude` and `claude-api`, unless
  the variable is already set. Cursor's environment is unchanged.
- **R2 A plan turn without an answer says why.** D4's two messages, picked
  by whether the turn actually had the `web` subagent (claude engine and
  the subagent was added), not by the spec field alone.
- **R3 Pinned claude CLI with Renovate updates.** `ARG CLAUDE_CODE_VERSION`
  in `Dockerfile.agent` and a Renovate rule for the npm package.
- **R4 Docs.** The [web research guide](../guides/web-research.md#see-it-work),
  the engines section of the
  [design page](../contributing/design.md#engines-profiles-and-subscriptions),
  the image page for the pin, and this spec.

## Non-goals

- A retry or resume of a turn without an answer (D2).
- Changing how the runner picks among several result lines, or the grace
  (D6).
- Pinning the cursor agent CLI.
- Desk changes: the reply, its error and the sources show as today.

## Acceptance

1. On a plan with `agents.spec.webResearch: {}`, a question that needs a
   lookup gets its reply after the web lookups, with sources and open
   decisions. The pod log shows one `result` with structured output, after
   the subagent's calls.
2. A milestone planned with web research cites the web sources, and the
   run's log has no answer before the subagent's report.
3. An implementer run has `CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1` in the
   CLI's environment, and its subagent calls finish before its answer.
4. A plan turn forced to end without structured output shows "No answer
   after web research; send your message again."
5. `claude --version` in the new agent image prints the pinned version, and
   Renovate's dashboard lists the package.

## Steering log

- **R1, R2 and R4 in one merge request; R3 in its own.** The runner change,
  the two messages and the docs and spec landed together; the CLI pin and
  its Renovate rule (with the image docs) came in a parallel merge request,
  as the two touch disjoint files. The pin merged first (!1072), at CLI
  2.1.341. An explicitly set
  `CLAUDE_CODE_DISABLE_BACKGROUND_TASKS` is kept, so an operator or test can
  override it.

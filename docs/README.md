# Documentation

ai-operator turns GitLab milestones and issues into work for coding agents in
Kubernetes. The docs are in four sections for users, Getting started,
Guides, Reference and Concepts, plus a section for contributors and the
specs behind each feature. New here? Start with Getting started.

## Getting started

**[getting-started/](getting-started/README.md)**: [install](getting-started/install.md)
the operator, [turn on the Desk](getting-started/turn-on-the-desk.md) and
get [your first milestone](getting-started/first-milestone.md) planned.

## Guides

**[guides/](guides/README.md)**: one task per page.
[Write a milestone](guides/write-a-milestone.md) and [attach files to a plan](guides/attach-files-to-a-plan.md),
[answer and hand over](guides/answer-and-hand-over.md), follow it
[while the agent works](guides/while-the-agent-works.md), name the
[owners](guides/owners-and-pings.md),
[iterate and finish](guides/iterate-and-finish.md), run it
[on autopilot](guides/autopilot.md), handle
[pauses](guides/pauses.md), [red merge requests and stuck milestones](guides/stuck-ci-holds.md), work with [the pilot](guides/pilot.md), see
[when you are needed](guides/when-you-are-needed.md),
know what happens [when runs go wrong](guides/when-runs-go-wrong.md), use
[the Desk](guides/desk.md) and its [live map](guides/live-map.md), where you can also [plan](guides/plan-on-the-live-map.md) and look back on [a project's own map](guides/project-map.md), set up [access to it](guides/desk-access.md) and [steer from it](guides/steer-from-the-desk.md),
turn on [notifications and install the Desk](guides/notifications.md),
[order milestones and read the timeline](guides/milestone-order-and-timeline.md),
[read and revisit decisions](guides/decisions.md) there,
watch [budgets and spend](guides/budgets-and-spend.md), [the Metrics page](guides/metrics-page.md) and
[lines of code](guides/lines-of-code.md), try
[cost levers](guides/cost-levers.md),
[measure a prompt change](guides/prompt-versions.md), decide on weekly
[lessons](guides/lessons.md), ship
[releases](guides/releases.md), make
[cross-repo changes](guides/cross-repo-changes.md),
[loose issues](guides/loose-issues.md) without a milestone,
[watch from Kubernetes](guides/watch-from-kubernetes.md), assess
[dependency updates](guides/dependency-updates.md), cover a group with
[project sets](guides/project-sets.md), run
[research](guides/research.md), look things up with
[web research](guides/web-research.md), [run jobs from your
app](guides/run-jobs-from-your-app.md) and [upgrade](guides/upgrade.md) to a new
release.

## Reference

**[reference/](reference/README.md)**: every `/agent` command in
[commands](reference/commands.md), the [labels](reference/labels.md), the
[`AgentProject` fields](reference/agentproject.md), the
[`AgentProjectSet` fields](reference/agentprojectset.md) with
[agents and models](reference/agents-and-models.md),
[lifecycle and CI](reference/lifecycle-and-ci.md) and the
[agent image](reference/agent-image.md), the
[`AgentResearch` fields](reference/agentresearch.md), the
[status fields](reference/status-and-history.md), the
[problem status](reference/problem-status.md) and [history events](reference/history-events.md), the
[notification categories](reference/notifications.md) and the
[Desk API](reference/desk-api.md), its [project state](reference/project-state.md), the [Plans API](reference/plans-api.md) with the [`AgentPlan` status](reference/agentplan.md), [plan attachments](reference/plan-attachments.md), the [areas file](reference/areas-file.md) and [Push API](reference/push-api.md), the
[jobs API](reference/jobs-api.md) for other apps and the
[`AgentJob` fields](reference/agentjob.md), for looking things up.

## Concepts

**[concepts/](concepts/README.md)**: [how it works](concepts/how-it-works.md),
the [roles](concepts/roles.md) of the agents,
[security](concepts/security.md) and a [glossary](concepts/glossary.md).

## Contributing

**[contributing/](contributing/README.md)**: the [design](contributing/design.md),
[web UI development](contributing/web-ui.md),
[the live map's design system](contributing/live-map-design.md),
[accessibility](contributing/accessibility.md),
[plan decisions](contributing/plan-decisions.md),
[releasing](contributing/releasing.md),
[dependency updates internals](contributing/dependency-updates.md),
[lessons internals](contributing/lessons.md),
[research internals](contributing/research.md) and the
[sandbox test plan](contributing/sandbox-test-plan.md), for people who work
on ai-operator itself.

## Specs

**[specs/](specs/README.md)**: the specs behind each feature, with the
problem, the decisions and how it was split into merge requests. Read one
to learn why something works the way it does.

## Assets

**[assets/](assets/README.md)**: the logo, the architecture diagram and the
Desk screenshots used in these pages.

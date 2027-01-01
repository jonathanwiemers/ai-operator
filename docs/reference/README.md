# Reference

Look things up here while you work: every `/agent` command, the fields of
an `AgentProject`, the labels and the Desk API. Default values are stated
here once, and the guides link to them. The Helm chart values are in the
[chart README](../../charts/ai-operator/README.md).

## Pages

1. **[Commands](commands.md)**: every `/agent` and `/pilot` command, grouped
   by where you write it, and the marker lines of a milestone description.
2. **[Labels](labels.md)**: the `agent::` state labels and what moves an
   issue between them, the labels you may set, and the ones the operator
   sets.
3. **[AgentProject](agentproject.md)**: a complete example, then the GitLab,
   milestone, autopilot, house rules, workflow and release, notify, lessons, pilot,
   budget, webhook and cross-repo fields, each with its default.
4. **[Agents and models](agents-and-models.md)** and its [experiment](experiment.md): `spec.agents`, the roles,
   subagents, the read gate, model and effort per issue, profiles,
   fallbacks, engines and the API credit.
5. **[Lifecycle and CI](lifecycle-and-ci.md)**: pods and workspaces,
   retries, CI feedback, checkpoints and the default branch's health.
6. **[Agent image](agent-image.md)**: what the agents run in, how to extend
   it, and the network policy.
7. **[Desk API](desk-api.md)**: the endpoints of the Desk with what each is
   for and the grant it needs; those of plans are in the Plans API.
8. **[AgentProjectSet](agentprojectset.md)**: the fields, status, conditions,
   child labels and metric of a set that covers a GitLab group.
9. **[AgentResearch](agentresearch.md)**: the fields and status of a
   research, `spec.research` on a project, and the default candidates.
10. **[Status and history](status-and-history.md)**: the `mergedLines`
    status fields of tasks and companions, owner messages, the GitLab rate
    limit, the lessons runs, and a run's review findings with the prompt and guide versions.
11. **[Notifications](notifications.md)**: the Desk's notification
    categories with their defaults, the events behind them, and which
    browsers show what.
12. **[Push API](push-api.md)**: the three routes a device uses to subscribe to
    push notifications, with bodies and status codes.
13. **[Plan attachments](plan-attachments.md)**: the two upload routes of a
    plan message, the allowed types and the limits.
14. **[Areas file](areas-file.md)**: `.ai-operator/areas.yaml`, the areas a
    project offers on New plan, with its fields and limits.
15. **[History events](history-events.md)**: the events in the research
    database behind the Desk's streams, lines and pauses, with their `data`.
16. **[Jobs API](jobs-api.md)**: how a registered app logs in, starts, reads
    and cancels agent jobs, with fields, status codes and the callback.
17. **[Problem status](problem-status.md)**: the open problems with their
    explanation, whether the owners know, the pilot's tries and timed answers.
18. **[AgentJob](agentjob.md)**: the resource behind each job, with its
    fields, phases, the cancel annotation and how long it is kept.
19. **[Project state](project-state.md)**: what the Desk API says about what
    is going on in a project, what it waits for, and its running issues.
20. **[Plans API](plans-api.md)**: start a plan, edit its drafts, undo a
    change, create the milestones and answer decisions.
21. **[AgentPlan](agentplan.md)**: the status of a plan: its drafts with the
    version before, their milestones, and whom the agent answered.

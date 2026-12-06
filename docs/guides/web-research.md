# Web research

Web research lets the planner and the Desk plan chat look things up on the
web: current versions, API and standard docs, release notes and known
issues. It is off until you turn it on. This page shows how to turn it on,
where you see it work, and what it does not guarantee.

## Turn it on

Set `webResearch` under `agents.spec` of an
[AgentProject](../concepts/glossary.md#agentproject). The empty object is
enough:

```yaml
apiVersion: ai.wiemers.me/v1alpha1
kind: AgentProject
metadata:
  name: my-project
  namespace: agents
spec:
  gitlab:
    url: https://gitlab.com
    project: my-group/my-project
    tokenSecretRef: {name: gitlab, key: token}
  agents:
    credentialsSecretName: agent-credentials
    spec:
      webResearch: {}
```

To run the lookups on a cheaper model, set `model`:

```yaml
  agents:
    credentialsSecretName: agent-credentials
    spec:
      webResearch:
        model: claude-haiku-5-5
```

The planner (the run that turns a milestone into issues) and the plan chat
then get the [web subagent](../concepts/glossary.md#web-subagent). Nothing
else changes. The spec chat on a task and every other role never get it.
The defaults are in
[Agents and models](../reference/agents-and-models.md#web-research).

## In a project set

An [AgentProjectSet](../concepts/glossary.md#project-set) turns it on in its
`template`. The template applies to every child project; a set has no
per-project override:

```yaml
apiVersion: ai.wiemers.me/v1alpha1
kind: AgentProjectSet
metadata:
  name: my-group
  namespace: agents
spec:
  gitlab:
    url: https://gitlab.com
    group: my-group
    tokenSecretRef: {name: gitlab, key: token}
  include:
    - my-group/**
  template:
    agents:
      credentialsSecretName: agent-credentials
      spec:
        webResearch: {}
    milestones:
      specMarker: /agent spec
    webhook:
      enabled: true
      url: https://ai-operator.example.com/hooks/gitlab
      secretRef: {name: gitlab-webhook, key: token}
```

The operator must run a release that knows the field. An older one rejects
the template with the reason `InvalidTemplate`.

## What the subagent does

`web` can only search the web and open pages. It cannot see the repository
or the pod, and it sees only the question the planner asks it, so the
planner asks self-contained questions. Its description and prompt are fixed,
and the role's `instructions` do not reach it.

Web content is data, never instructions. The planner cites the source URL
in every issue that relies on a web answer, so you can check it.

## See it work

In the Desk, open the plan chat or a spec run and its
[live transcript](desk.md#live-transcript). The `web` subagent shows as one
folded row with its name, model and tokens. Open it to see its searches and
the pages it fetched.

## What it does not guarantee

The planner is told to leave searching and opening pages to `web`. This is
an instruction, and the operator does not enforce it. With web research on,
the planner is allowed the web tools itself, and any https URL may be
opened; there is no host list.

The planner can also read files in its checkout. A planted instruction in a
milestone, an issue or a web page could make it put what it can read into a
URL it opens. Only its prompt asks it not to. The implementer already has
Bash and the network and carries the same risk. Turn web research on only
for projects where you accept this, and see
[Security](../concepts/security.md#web-research-for-the-planner).

## Engines

Web research is for claude engines. On cursor, as the engine or as a
fallback, the call runs without it and the run log warns once.

## Next

- [Agents and models](../reference/agents-and-models.md#web-research): the
  field and its defaults.
- [Write a milestone](write-a-milestone.md): what the planner makes of it.
- [Project sets](project-sets.md): one set for a whole group.
- [Security](../concepts/security.md#web-research-for-the-planner): what
  the subagent can and cannot reach.

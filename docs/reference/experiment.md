# Experiment

`agents.implement.experiment` of an [AgentProject](agentproject.md) tries
settings of the implementer side by side. This page lists its fields and
rules; [Cost levers](../guides/cost-levers.md) shows how to run one and read
the results.

Each issue gets one arm, and every agent call of the issue records it:

```yaml
agents:
  implement:
    experiment:
      name: cost-levers
      arms:
        - name: baseline
        - name: fresh
          stepSession: fresh
        - name: medium
          effort: medium
        - name: sonnet
          profile: balanced
```

| Field | Meaning | Default |
|-------|---------|---------|
| `name` | The experiment's name, lowercase letters, digits and `-`, at most 40 characters. A new name starts a new experiment. | – |
| `arms` | 2 to 4 arms with unique names. | – |
| `arms[].stepSession` | Replaces `implement.stepSession` for the arm's issues. | the project's |
| `arms[].effort` | Replaces the profile's effort. Not above `maxEffort`. | the profile's |
| `arms[].profile` | Replaces the profile the planner chose. Must be one of the project's profiles. | the planner's |

At most one arm may set nothing: the baseline. An issue gets its arm when
its first implement run starts, from a stable hash of the project, the
experiment's name and the issue number, and keeps it for every later run
(fix, CI, conflict and review calls count for it too).

Labels win over the arm. An issue with a model label, or a profile or
effort label that a human or an `/agent` command set, gets no arm (the
planner's own profile label does not count). A label set later wins for that
one setting.

The condition `ExperimentValid` is `True` for a valid experiment and
`False`, naming the problems, for an invalid one: then no issue gets an
arm. Without an experiment it is absent. Rename the experiment or drop an
arm, and its issues run without arm overrides. How to run an experiment is
in [Cost levers](../guides/cost-levers.md).

## Next

- [Cost levers](../guides/cost-levers.md): run an experiment and compare the arms.
- [Agents and models](agents-and-models.md): the role fields an arm replaces.

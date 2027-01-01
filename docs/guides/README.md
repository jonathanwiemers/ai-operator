# Guides

Each guide shows how to do one task once ai-operator runs: write a milestone,
answer the agent, run a milestone on autopilot, handle a pause, steer from
the Desk, watch spend, try cost levers, release. Guides show the Desk first and the `/agent`
comment second.

## Pages

In the order you need them for a milestone:

1. [Write a milestone](write-a-milestone.md): the spec, its marker lines,
   what the planner makes of it, and the order of the issues.

2. [Answer and hand over](answer-and-hand-over.md): answer the agent's
   questions in the Desk or in GitLab, and hand an issue over by label.
3. [While the agent works](while-the-agent-works.md): the draft merge
   request, its steps and review, commit messages, toolchains, CI, the
   default branch's health and merge conflicts.
4. [Owners and pings](owners-and-pings.md): who gets mentioned when the
   agent needs a human, and who may give commands.
5. [Iterate and finish](iterate-and-finish.md): ask for changes, revisit
   decisions, also after the merge, and finish an issue.
6. [Run a milestone on autopilot](autopilot.md): from plan to last merge,
   several issues and milestones at once, the merge gate and the tracking
   issue.
7. [When autopilot pauses](pauses.md): pauses and holds, how they end, and
   each kind with its ways out.
   A held red merge request and a stuck milestone have their own page,
   [A red merge request and a stuck milestone](stuck-ci-holds.md).
8. [The pilot](pilot.md): ask it, let it act within limits, change the
   spec through it, and the retrospective.
9. [When runs go wrong](when-runs-go-wrong.md): cut-off runs, usage limits,
   a slow GitLab, and issues that wait.
10. [The Desk](desk.md): log in, who sees what, and what each view shows. To map
    your provider's claims and grant research, see [Desk access](desk-access.md).
11. [Steer from the Desk](steer-from-the-desk.md): chat with an agent, ask
    the pilot, answer prompts, revisit decisions, pause cards, the queue,
    the planner, costs and the Desk on a phone.
12. [Notifications and the Desk on your phone](notifications.md): turn on
    browser notifications, pick categories, and install the Desk on a
    computer, Android or iPhone.
13. [Order milestones and read the timeline](milestone-order-and-timeline.md):
    drag milestones into run order, `/agent move`, and the issue and
    Overview timelines.
14. [Read and revisit decisions](decisions.md): the Decisions tabs, search,
    the card, the chain of revisits and what Revisit does.
15. [Budgets and spend](budgets-and-spend.md): what counts as spend, a monthly API credit, budgets
    for a milestone and its issues, and the Metrics tab.
16. [The Metrics page](metrics-page.md): cost, speed and quality across
    projects: what each tab shows, how long the work takes, and the export.
17. [Cost levers](cost-levers.md): try fresh step sessions, a lower effort
    and a cheaper profile side by side in an experiment, and read the arm
    table and the Context panel.
18. [Releases](releases.md): release points in the plan, `/agent release`,
    the final release, the sweep and the version format.
19. [Cross-repo changes](cross-repo-changes.md): a change that spans a
    companion repository, and how its merge request lands.
20. [Watch from Kubernetes](watch-from-kubernetes.md): `kubectl` views of
    projects and tasks, run logs, and what happens when an agent container
    or a pod is lost.
21. [Research](research.md): news flashes and one-off reports, turning
    research on, choosing agents, retention and troubleshooting.
22. [Project sets](project-sets.md): one AgentProjectSet for a whole GitLab
    group, active and dormant projects, globs and the request budget.
23. [Upgrade](upgrade.md): move to a new release, and what each release
    removed from manifests and Helm values.
24. [Attach files to a plan](attach-files-to-a-plan.md): screenshots, PDFs and
    logs in a plan message, and where the files live.
25. [Loose issues](loose-issues.md): a queue that runs and merges the issues
    you pick without a milestone, what holds them and how flaky fixes join.
26. [Lines of code](lines-of-code.md): the written and merged lines next to the
    cost.
27. [Dependency updates](dependency-updates.md): assess Renovate merge
    requests, the four verdicts, the Dependencies page and tab, Check now and
    `/agent renovate`, and project sets.
28. [Web research](web-research.md): let the planner and the plan chat look
    things up on the web through a subagent, and what that risks.
29. [Measure a prompt change](prompt-versions.md): compare how issues went
    before and after you change a prompt or `CLAUDE.md`, and see what
    reviewers find most often.
30. [Lessons](lessons.md): weekly proposals to improve prompts and house
    rules, their evidence, what *Accept* does, and before and after.
31. [When you are needed](when-you-are-needed.md): the one message per problem,
    when it comes and what it says, what stays quiet, what the pilot solves
    alone, answers taken when nobody answers, and how to turn it off.
32. [Run jobs from your app](run-jobs-from-your-app.md): register another app,
    let it start small agent jobs through an API, and check the callback.
33. [The live map](live-map.md): everything that runs on one page you zoom
    into, what the shapes, colours and lines mean, and how to move around.
34. [Plan on the live map](plan-on-the-live-map.md): start a plan, see and undo
    what an answer changed, and create the milestone.
35. [A project's own map](project-map.md): what runs in one project, and all its
    finished milestones by month.

## Next

- [Commands](../reference/commands.md): every `/agent` command.
- [How it works](../concepts/how-it-works.md): what happens between spec
  and merge.

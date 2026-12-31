# Contributing

For people who work on ai-operator itself: the design and its internals,
developing and checking the web UI, how releases are built, and the sandbox
test plan that runs the operator against a real GitLab project. These pages
may name source files and functions, and they have no length cap.

## Pages

In reading order:

1. **[Design](design.md)**: architecture, CRDs, pod topology, token economy
   and security.
2. **[Web UI development](web-ui.md)**: run the Desk locally, its checks,
   the bundle budget, the UI kit and its conventions, and the roadmap.
3. **[The live map's design system](live-map-design.md)**: the one sign for
   each question about a card: outlines, states, lines and values.
4. **[Accessibility](accessibility.md)**: the WCAG 2.2 AA target, the axe
   gate and its known list, landmarks, headings, focus, motion, colour,
   charts, the announcer and the VoiceOver checklist.
5. **[Plan decisions](plan-decisions.md)**: how the runner versions a plan's
   decisions, who signs off, and how the controller keeps their history.
6. **[Releasing](releasing.md)**: calendar versions, who decides a release,
   the release pipelines, published images and chart.
7. **[Research internals](research.md)**: research runs in the operator and
   the pod, results and new items, the block schema, and the database with
   its logins and grants.
8. **[Sandbox test plan](sandbox-test-plan.md)**: an end-to-end run with a
   real GitLab project and the real agent CLIs.
9. **[Dependency updates internals](dependency-updates.md)**: the
   Dependencies task, the assess call, the note marker and the triggers.
10. **[Lessons internals](lessons.md)**: the weekly run, its digest and checks, the
   stored proposals, the accept and the metrics.

# Desk: start a plan from an area of the project

Milestone: Desk: start a plan from an area of the project. Ran on autopilot.

## Goal

1. On the Desk's **New plan** page, you can pick the area of the project a plan is about, or leave it at **General**. The **Area** field is optional and sits under **Project**. It lists the areas the picked project names in its own repo. Each one shows its name and its one-line description.
2. Any project can offer areas. It adds `.ai-operator/areas.yaml` to its default branch. Each area has a name, a one-line description and the paths it lives in. The operator does not need to know the project's language or layout.
3. The plan keeps the area it was started with. The plan agent is told the area's name, description and paths, so it reads those paths first and keeps the milestone inside the area. The plan page shows the area as a badge.
4. A project without the file still shows the field, with only **General** and a hint that links to the page on adding the file. A broken file never blocks starting a plan.
5. The planner keeps the file current: a milestone that adds a feature, or moves the code of one, gets a requirement that updates the file.
6. ai-operator, Bloop and lintel each ship an areas file as part of this milestone. ai-operator's paths are checked in CI. Bloop's and lintel's were checked with the same test when they were written.

## Decisions

1. **D1, where the list comes from.** A file in the project's repo on the default branch, `.ai-operator/areas.yaml`, read by the Desk through the GitLab API. Rejected: GitLab labels (no paths), guessing from folders or docs (noisy, layout-dependent), an agent scan (costs money, goes stale).
2. **D2, what picking does.** The area is stored on the plan as an immutable `spec.area`. The plan agent's prompt gets a `## Area` section with the name, description and paths. The plan page shows a badge. Rejected: pasting the area into the first message.
3. **D3, one area.** One area, or General. General is the default and stores no area. Rejected: several areas.
4. **D4, a project without the file.** The field shows only General, with a hint linking to the reference page. Rejected: hiding the field.
5. **D5, the planner keeps the file current.** When the checkout has the file and a milestone adds a user-visible feature or moves its code, the draft gets a requirement that updates the file. The planner never creates the file unless the owner asks.
6. **D6, the file format.** YAML with one key, `areas`, a list in display order. Each entry has `name` (required, 1–60 characters, unique without regard to case, not `General`), `description` (optional, one line, at most 200 characters) and `paths` (optional, at most 20, each at most 200 characters, repo-relative, no leading `/`, no `..`; a file or a folder; `*`, `?` and `[…]` within one segment as in `path.Match`; no `**`). At most 50 areas and 64 KiB. Unknown keys are an error. Any error means the whole file is ignored, and New plan offers General only with a warning that names the first error.
7. **D7, the plan keeps a snapshot.** `POST …/plans` takes the area as New plan sends it, checks it against D6 and stores it. The server does not read the file again on create. Changing the file later never changes an existing plan.
8. **D8, reading the file.** `GET /api/v1/projects/{namespace}/{name}/plans/areas` reads the file with the request user's own GitLab token at the default branch, each time New plan loads a project. No cache. Any failure means General only, with a one-line note.
9. **D9, ai-operator dogfoods it.** This repo has its own `.ai-operator/areas.yaml`; a Go test fails when it doesn't parse or a path matches nothing.
10. **D10, Bloop and lintel get their files in this milestone.** One companion merge request per repo adds only the file, checked with the D9 test pointed at the companion checkout.

## Requirements

- **R1.** `gitlab.API.GetRawFile` with fakes; the package `internal/planarea` (`Parse`, `Check`, `File`); the `GET …/plans/areas` endpoint (`PlanAreasView`).
- **R2.** `AgentPlanSpec.Area`, immutable; `createPlan` accepts and checks `area`; `PlanListItem.Area`.
- **R3.** The plan prompt's `## Area` section on the first turn of an engine session; one rule in `planSystemPrompt` to keep the file current.
- **R4.** The Area field on New plan and the badge on the plan page.
- **R5.** ai-operator's own areas file and `TestAreasFile`.
- **R6.** Docs: `docs/reference/areas-file.md`, guide section, Desk API rows, glossary term.
- **R7.** Bloop's and lintel's areas files, as two companion merge requests.

## Non-goals

- Several areas, or changing a plan's area after it starts.
- An agent or heuristic that finds areas, or a Desk editor for the file.
- Areas anywhere but New plan and the plan page.
- A `?area=` preset in the New plan URL.
- `**` globs, or checking a plan's area paths against the repo at plan time.
- An area check in Bloop's or lintel's own CI, and areas files for other projects.
- Changing the cluster's allow-list.

## Steering log

- 2026-12-13, R7 (#1114): companion merge requests in `jo.wiemers/bloop` and `jo.wiemers/lintel` add `.ai-operator/areas.yaml` and nothing else, each checked with `TestAreasFile` against its checkout. Bloop has 15 areas (one per game, plus the client, lobby and tables, protocol and networking, deployment and docs); lintel has 12, one per feature plus deployment and docs. The merge requests are opened with this issue, so their numbers are not known here.

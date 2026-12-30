# Desk: one bad area no longer empties the areas list, and New plan says why

Milestone: Desk: one bad area no longer empties the areas list, and New plan
says why. Ran on autopilot.

## Problem

`.ai-operator/areas.yaml` names the parts of a project a plan can be about.
One broken entry rejected the whole file ([plan-areas](plan-areas.spec.md),
D6): in Bloop, one description over 200 characters removed all 16 areas from
New plan. The reason showed as a small help line that named a position, not
the area. Agents that edit the file were never told its limits, and nothing
checked the file before a merge.

## Goals

1. New plan lists the valid areas of a file with a broken entry.
2. New plan says why areas are missing or changed: there is no file, nobody
   can read it, or which entry breaks which rule.
3. Agents know the limits, and a change that breaks the file goes back to the
   agent before it can be merged.
4. The input that caused this is a regression test.

## Decisions

1. **D1, a too-long description.** An area whose only fault is a description
   over 200 characters stays, with the description cut and a warning.
   Rejected: leaving the area out, and raising the limit.
2. **D2, which files are repaired.** Bloop's and lintel's, each in a companion
   merge request when its file breaks a rule.
3. **D3, prevention.** The plan agent and the implementing agent are told the
   limits, and the run checks a changed file. Rejected: only one of the two.
4. **D4, other broken rules.** The entry is left out and the rest stay. The
   first area offered under a repeated name stays. Of more than 50 entries the
   first 50 are read. An unknown key at the top level leaves out nothing. Every
   broken rule is reported.
5. **D5, a file nobody can read.** No areas and one reason: a YAML syntax
   error, a key written twice in one mapping, `areas` that is not a list, a top
   level that is not a mapping, or a file over 64 KiB. Rejected: guessing.
6. **D6, how New plan shows it.** A warning below the Area field, at most 10
   lines, then "and N more". It never blocks starting a plan.
7. **D7, the API.** `GET …/plans/areas` gets a list `problems`; `warning`
   stays for D5 only.
8. **D8, the check in the run.** Only when the change touches the file. Every
   broken rule is a blocking finding and uses the normal fix rounds. The
   findings are not stored as review findings.
9. **D9, the limits stay.** Starting a plan keeps checking the picked area
   strictly.
10. **D10, the regression input.** A made-up file with 16 areas, because this
    repository is mirrored to GitHub.
11. **D11, one release.** One merge request plus the two companions, which
    land after it and remove the warning.

## Requirements

- **R1.** `planarea.Parse` returns the areas to offer, the problems, and an
  error only for D5.
- **R2.** The endpoint returns `problems`, and `403` when GitLab hides the
  project from the user.
- **R3.** The alert on New plan.
- **R4.** `planarea.Rules` in the prompts of the plan agent and the
  implementing agent, for companions in their own section.
- **R5.** The check of a changed file in the review loop, also without
  reviewers, with its effect on the draft and the merge gate.
- **R6.** This repository's areas file lists the new files.
- **R7.** Bloop's and lintel's areas files are checked and repaired.
- **R8.** Docs.

## Non-goals

- Raising or removing a limit of the format.
- A CI job in other projects that checks the file. A change by hand is covered
  by the warning on New plan.
- Checking in the run or on New plan whether the paths of an area exist.
- Editing the file on the Desk, or repairing it automatically.
- Changing the area of an existing plan.

## Steering log

- 2026-12-30, R7: `TestAreasFile` on the unchanged files of both repositories.
  The old parser stopped at the first error, the new one lists every problem:
  - Bloop, old: `areas[11].description is longer than 200 characters`.
  - Bloop, new: `Client app (entry 12): description is longer than 200
    characters`, and `area "Client app": path
    packages/client/src/views/SettingsView.vue matches nothing`.
  - lintel, old: `areas[4].description is longer than 200 characters`.
  - lintel, new: `Finanzen (entry 5): description is longer than 200
    characters`.

  This confirms the cause in Bloop. lintel's list was empty for the same
  reason. Both files are repaired in their companion merge requests and pass.
  Bloop breaks no other rule of the format, so the regression input needs no
  further case.
- 2026-12-30, R1: the pinned results of the old parser confirmed that numbers
  and booleans are read as text and keys match without regard to case. The
  parser keeps that. It decodes the file once into generic values instead of
  going through JSON, which changes `1e8` and rejects `.inf`.
- 2026-12-30, R5: a file gives at most 50 findings, the last one counts the
  rest. A file of 64 KiB can break thousands of rules, too many for a prompt
  or a GitLab comment.
- 2026-12-30, R3: Chromium does not start in the agent's container (#1265), so
  the browser checks were written and type-checked, but not run there.

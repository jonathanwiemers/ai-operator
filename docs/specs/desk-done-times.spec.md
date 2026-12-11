# Desk: issue and milestone tables show when each was done

Status: the milestone's spec, run by autopilot. The milestone description in
GitLab holds the full text; this file keeps the goal, the decisions and the
requirements, and the [Steering log](#steering-log). The behaviour is in
[The Desk](../guides/desk.md#issues) and
[Web UI development](../contributing/web-ui.md#milestone-issues).

## Goal

1. On a milestone's **Issues** tab, every merged issue shows when it merged,
   in a new **Done** column: "just now", "10m ago", "3h ago" for the first 24
   hours, then the date ("8 Dec", or "8 Dec 2025" when it is not this year).
   Hovering shows the full local date and time with its zone.
2. The **Loose issues** tab's queue writes its *Merged* time the same way.
3. The tables of done milestones show when each milestone was done, in a new
   **Done** column: *Recently done* on the Overview and on a project's
   Milestones tab, and *Done* on a project's History tab.
4. A time crosses from "23h ago" to a date by itself while the page stays
   open, on `useNow`'s 15-second tick.

## Decisions

- **D1 Which tables.** The Issues tab gets **Done** right after *MR*. The
  Loose queue keeps *Merged* in the short form. The done milestone lists get
  **Done** right after *State*. *In progress* and the run-order queue get no
  column: nothing in them is done. Rejected: the spec task's plan table and
  the issue page.
- **D2 Done means merged.** An issue's done time is its merge time
  (`mergedAt` of the issue row, from the autopilot item or the history
  store). Skipped, closed, planned, pending and active issues show "—", as
  does a merged issue without a recorded time. A milestone's done time is
  `doneAt`; a done row without it shows "—". Rejected: times for skipped and
  closed issues, which are not recorded.
- **D3 Format.** Elapsed time is now − time. Under 60 seconds or in the
  future: `just now`. Under 60 minutes: `<m>m ago`, rounded down. Under 24
  hours: `<h>h ago`, rounded down. From 24 hours: the local date (day and
  short month), with the year when it differs from now's local year. The
  tooltip is `absTime`, the element stays `<time datetime>`. The suffixes
  are English, the date follows the browser's locale. Rejected: the time of
  day after 24 hours; Intl's long relative form.
- **D4 One formatter.** `doneTime(iso, now)` in the web UI's format module
  and a boolean `short` prop on `RelTime`. Every other Desk time keeps the
  long form, rows keep their order, and there is no new component or
  dependency.

## Requirements

- **R1** Issue rows carry their merge time (`mergedAt` on the milestone
  issue row view).
- **R2** The short done format: `doneTime` and `RelTime short`, with unit
  tests.
- **R3** The Done column on the Issues tab (a fixed 96 px track, labelled
  `done ` on phones) and the short *Merged* on the Loose queue.
- **R4** The Done column on the done milestone lists: `milestoneColumns`'
  `done` option and `MilestoneList`'s `done` prop, set only on done lists.
- **R5** Docs and this spec.

## Steering log

- The shared done milestone fixture of the browser checks moved from nine
  days to two hours ago, so the journey check reads the relative form.
- No requirement was narrowed and no follow-up issue was opened.

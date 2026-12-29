# Desk: the Metrics page in four tabs, with the time it takes to finish

Status: approved by the owner on 2026-12-29, with the design below.

## Problem

- The [Metrics page](metrics-page.spec.md) has 16 sections one below the
  other, about 14 screens on a desktop and 40 on a phone. To find a figure
  you scroll, and you must know that it exists.
- It does not say how fast the work gets done. Since an issue is
  [as large as a release](release-sized-issues.spec.md), the time per issue
  says little: the issues got bigger. The time per merged line and per
  milestone does not depend on how the work is cut.
- Every visit loads all sections, also those nobody looks at.

Moving the charts to Grafana was considered and refused: the figures are in
the operator's Postgres database, scoped to the projects a viewer may see.
Grafana has neither.

## Goals

- A figure is found in two steps at most: a tab and a link, or a word in ⌘K.
- The page draws the time per 100 merged production lines, and the time per
  milestone, over time.
- A tab loads only what it shows.
- Old links keep working, with their filters.

## Non-goals

- New cost, quality or pause figures, and new events in the history.
- Targets or alerts for the time.
- A layout each user can change.

## Decisions

1. **Four tabs in `?tab=`:** *Overview* (the default), *Cost*, *Speed* and
   *Quality*. Every section of the old page is on one of them. A link with
   `group`, `kind` or `engine` and without `tab` opens *Cost*; a link with
   a section's anchor opens its tab.
2. **Project and range are in the header** and apply everywhere. The
   grouping, kind and engine are only on *Cost*, the only tab they apply
   to. The other tabs keep them in the URL and do not send them. So the note
   "Kind and engine filter cost and tokens only" goes.
3. **Finding a section:** a row of links under the tabs, and an entry per
   section in ⌘K, also found by related words ("stuck" finds *Pauses*).
   *Find a figure* in the header opens ⌘K.
4. **Overview:** four tiles (known cost, time per 100 merged lines, merged
   issues, needed you), each with the period before and a small line, each
   linking to its tab; the time chart and the spend chart; plan usage and
   budgets.
5. **Time to finish** (*Speed*) has two lines per bucket: the elapsed time
   from the first run on a milestone's issues to its last merge, and the time
   agents worked, planning included, dashed. A switch shows them per 100 merged production lines (the
   default) or as the median per milestone.
   - Per 100 lines is the sum of the times over the sum of the lines, so a
     tiny milestone does not outweigh a big one.
   - A milestone counts in the bucket of its last merge, whole, with what
     came before the range.
   - Agents that run at the same time are added up. So the gap between the
     lines is less than the time spent waiting, and the page says so.
   - A milestone without a run start or without measured production lines
     is in no figure; the page counts these. One without calls counts for the
     elapsed time only.
   - The buckets are days up to 14 days, weeks up to 180 and months above: a
     day has too few finished milestones for a line.
6. **Long lists are short at first:** five rows and *Show all*. *Most
   expensive* and *Cost per 100 written lines* show one list at a time with a
   switch. *Prompt versions* and *Context* show one project at a time, with
   their own picker while the page shows all projects.
7. **A section that fails to load says so** in its place. Before, it was
   left out, and a link to it would have led nowhere.

## Approach

- `Store.PaceInRange` reads the merged events, the first run start and the
  agent calls per milestone in one statement, over the range and the period
  before. `GET /api/v1/metrics/pace` returns buckets, totals, the period
  before, the latest 50 milestones and the count left out.
- `GET /api/v1/metrics/flow` and `/metrics/cases` get `previous`, the totals
  of the period before. It is left out when the history does not reach back to
  that period's start, and the tiles then compare with nothing. For cases it
  is also left out when recording began later than that start: the time the
  migration that created `pilot_cases` ran. `mergedMilestones` counts from
  that time on.
- `metricsTabs.ts` has the tabs and sections; the page's links, the ⌘K
  entries and the tab of a URL come from it. `metricsParts.ts` loads the
  parts of a tab and keeps what another tab loaded for the same filters.
- *Cost*, *Speed* and *Quality* are chunks of their own.

## Risks

- **Bundle.** The Metrics route grows, see the steering log.
- **Few milestones in a bucket** make the line jump. The points and the
  milestones per bucket in the table view show how many there are.
- **Two ways to say time.** *Merged issues* keeps the median per issue. Its
  place below the milestones and its title keep them apart.

## Test plan

- Store: the figures on a real database, with a milestone without calls, one
  without lines, a companion merge and the period before; the plan uses the
  indexes.
- API: scope, parameters, buckets, rounding.
- Web unit tests: tab of a URL, loading and dropping of parts, chart, tiles.
- Browser: each tab at every width with axe; the switch; the links, the
  anchor and ⌘K; which requests a tab sends; old links.

## Delivery

One merge request with the backend, the page, its tests and docs, then a
release.

## Steering log

- 2026-12-29: The owner asked for a line with the time per 100 lines or per
  milestone, then for a page that is easier to search, and approved the
  mockup with *Overview* first and *Per 100 lines* as the default.
- 2026-12-29: Section headings stay above their cards, as on every other Desk
  page; the mockup had them inside.
- 2026-12-29: The *Review findings* tile shows all findings with the three
  most severe severities. The mockup had only the blocking ones, which the
  API does not return.
- 2026-12-29: From the review: no comparison with a period the history has
  partly removed (12 months), a tab never shows figures of another tab's
  filters, and a note counts the milestones whose
  lines were only partly counted.
- 2026-12-29: The bundle cap of the Metrics route rises, see
  [Bundle budget](../contributing/web-ui.md#bundle-budget).

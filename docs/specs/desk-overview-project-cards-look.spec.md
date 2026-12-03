# Desk: tidy project cards on the Overview's Projects tab

## Goal

1. Each card's title is the project's name in normal case, 15 px semibold, in `--text`, and still links to the project.
2. *Up next* shows each milestone's queue position once, as a muted number in its own column ("2", "3", "4"), with no browser markers.
3. The footer's links are 13 px, and cards in one row have the same height with their footers on the bottom edge.
4. The first card row starts 16 px below the tab row, not 44 px.

## Decisions

1. Scope is the Projects tab only; the sidebar, other tabs and global `h3` and `.section` rules stay.
2. The title stays an `h3` and overrides the global look with utilities.
3. The position is `queuePosition` without a trailing dot, in a `w-4` right-aligned `tabular-nums` column (`data-card-position`), aligned on the text baseline.
4. The footer keeps "N finishing" and drops to 13 px.
5. The card is a full-height column whose body takes the free height.
6. The section's top margin is removed on this tab with `!mt-0` (`.section` is unlayered CSS and beats utilities).

## Requirements

- **R1** Card title (Decision 2). Tests: `overview-projects.spec.ts`.
- **R2** Up next numbering (Decision 3).
- **R3** Footer and card height (Decisions 4 and 5). The fixture's second card (`team-b/api`) gained a planned milestone so it has a footer.
- **R4** Gap under the tabs (Decision 6).
- **R5** Docs: `docs/contributing/web-ui.md`, `docs/guides/desk.md`, this spec.

## Steering log

- 2026-12-03: implemented in one merge request (#975). No requirement was narrowed.

# Desk: a project's Milestones tab with one queue table, Issues, and a History tab

Status: archived. The milestone's spec, run by autopilot. The docs
requirement (R5, issue #925) wrote this file. Where this spec and the docs
disagree, the docs win: see [desk.md](../guides/desk.md) and
[web-ui.md](../contributing/web-ui.md#routes-and-tabs).

## Goal

1. A project's **Milestones** tab has one switch, *Queue | Issues*. Queue (the default) shows a summary line, one *In progress* table with the queue on top, and the newest done milestones. Issues is the former Board.
2. A new **History** tab, right after Milestones, shows the finishing milestones and then every done milestone.
3. Old links keep working: `?tab=board` and `?view=board` on a project open `?view=issues`.

## Decisions

1. **D1.** Only the project page changes; a milestone's Lanes | Board switch stays.
2. **D2.** Queue | Issues, Queue by default; Issues is `?view=issues`.
3. **D3.** *In progress* and *Recently done* stay on the Queue view.
4. **D4.** Tabs: Milestones · History · Cockpit · Loose issues · Decisions · Metrics · Plans.
5. **D5.** `?view=board` and `?tab=board` on a project become `?view=issues`, with the hash kept.
6. **D6.** Order on Queue: summary line, *In progress* table, *Recently done*.
7. **D7.** Finishing moves to History.
8. **D8.** The queue is merged into the *In progress* table.
9. **D9.** *Recently done* shows the newest 5 with *All in History*; History lists up to 200.
10. **D10.** A summary line with zero counts left out.
11. **D11.** History shows Finishing first.
12. **D12.** One `MilestoneList` grid with two row groups: *Queue* (draggable) and *Not queued*.

## Requirements

- **R1.** Tabs, Queue | Issues, History and the aliases.
- **R2.** The Overview card's finishing link opens History.
- **R3.** The merged table: `MilestoneList`/`MilestoneRow` slots, then the queue.
- **R4.** The summary line and *Recently done*.
- **R5.** Docs, and this spec.

## Steering log

- R3 was split into two merge requests: the `MilestoneList`/`MilestoneRow` slots, then the queue table.
- R2 was folded into R1's merge request.
- No requirement was narrowed, so there is no follow-up issue.
- 2026-12-05: the milestone "Desk: Recently done and the Cockpit stay still while the project updates live" ([desk-steady-lists.spec.md](desk-steady-lists.spec.md)) fixed the blinking *Recently done* list on the Queue view.

# Desk: the Loose issues tab has one view per job, and the queue is one list

Milestone: Desk: the Loose issues tab has one view per job, and the queue is
one list. Ran on autopilot. What was narrowed or decided on the way is in the
[Steering log](#steering-log).

## Goal

1. The tab opens on the queue: one list, one row per issue, what needs you on
   top, and nothing else.
2. Handing over issues, looking up finished ones and talking to the queue's
   pilot each have a view and a URL.
3. A row says in two lines what happens with the issue; the rest opens in it.
4. Every old link to the tab still opens the right row.
5. The Desk has a written rule for views, badges and details.

Before, the tab stacked all of this on one page
([the sections](desk-loose-issues-sections.spec.md)). With an empty queue, the
normal state, it showed old conversations and finished rows first. This
milestone replaces that layout and none of its data.

## Decisions

1. **Four views:** *Queue* (default), *Add issues*, *Done*, *Pilot*. Rejected:
   sections on one page; more tabs in the project's tab row; a detail pane,
   which is a second scroller and has no room on a phone.
2. **The view is in the URL**, `?view=add`, `done` or `pilot`, none for *Queue*.
3. **The state is a badge:** *Needs you*, *Left by an owner*, *Operator on it*,
   *Working*, *Next*, and the list has that order. Rejected: a heading per
   state; a board.
4. **Order inside a state:** the queue's own rows, then longest waiting, next
   hand-over, or queue order.
5. **Only rows with a problem or a question open.** *Needs you* rows start open;
   a row that needs you later moves but stays closed, so the page does not jump.
6. **What belongs to the queue is a row too:** a pause, its own problem, each
   proposal. Rejected: banners above the list.
7. **The status line stays in every view;** the pilot's round moves to *Pilot*.
8. **The conversation about one issue stays in its row;** *Pilot* is for the rest.
9. **After a hand-over you stay on *Add issues*;** the toast has *Show queue*.
10. **The rule for the Desk:** different jobs are views, different states of the
    same thing are badges in one list, more about one thing opens in its row.
    See [Views, badges and details](../contributing/web-ui.md#views-badges-and-details).

## Requirements

- **R1:** the frame with the view switch and the status line; a link without a
  view finds the row; each project tab keeps only its own `?view=`.
- **R2:** *Queue* as one list with badges, two lines per issue and details in
  the row; an empty state.
- **R3:** the queue's own rows, with *Resume the queue*, *Accept* and *Reject*.
- **R4:** *Add issues* with numbered ticks that survive a change of view, and a
  search that also finds queued issues.
- **R5:** *Done* and *Pilot*, 20 entries and *Show older*.
- **R6:** `GET …/loose-issues/open` leaves out what the queue always refuses, by
  one rule shared with the take.
- **R7:** docs, this spec and the rule of Decision 10.

Not part of it: applying the rule to other tabs, sorting the queue by hand, one
queue view across projects, and a search in *Queue* or *Done*.

## Steering log

Read from the merged code. All of R1 to R7 are built. The repository names no
follow-up issue of this milestone.

- **R1, built as written.** A view is mounted when it is first opened and then
  only hidden, which is how ticks, open rows and drafts survive a change of view.
- **The queue's own problem keeps its own badge (R3, Decision 6).** Its row comes
  first, but says *Operator on it* or *Left by an owner* when that is true. A
  plain pause and proposals always say *Needs you*.
- **A question of a finished issue has a row (R2).** It says *Needs you*, comes
  after the other issues that need you, and counts neither in *Queue*'s number
  nor in the tab's badge. A link to the issue opens *Done*, a link to the question
  its row in *Queue*.
- **Tries and the cause use the shared summary (R2).** An open row shows them
  with `ProblemSummary.vue`, as a milestone's problem does, not in a layout of
  its own.
- **A proposal has no merge request link (R3).** The mockup shows one, but the API
  gives only a proposal's number, summary and time.
- **`pausedAt` was added (R3, R6).** The row of a pause says since when, which the
  API did not tell.
- **R4 and R5, built as written.** *Show queue* appears only when the answer names
  at least one issue taken.
- **The shared rule needs label and marker (R6).** An issue with only the marker
  of a tracking issue stays in the list, because the queue takes it too.
- **Docs once, at the end (R7, D1247-P1).** The pages would otherwise have changed
  in issues that ran at the same time. The rule is not in `CLAUDE.md` (D1247-P2).
- **Checked after the release.** An empty live queue, a hand-over while you
  watch, an old notification, a pause and a real phone need a live install. They
  are owner checks on the last merge request.

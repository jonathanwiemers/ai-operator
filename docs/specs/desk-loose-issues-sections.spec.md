# Desk: the Loose issues tab shows what is worked on and where it is stuck

Milestone: Desk: the Loose issues tab shows what is worked on and where it is
stuck. Ran on autopilot. What was narrowed or decided on the way is in the
[Steering log](#steering-log).

## Goal

1. The tab answers at a glance which issues need you, which problems the
   operator is solving, what is being worked on, and what comes next.
2. Every issue in work shows its step, since when, its merge request, its
   pipeline and a link to the run.
3. When nothing starts, the tab says why.
4. The queue shows even when GitLab does not answer or your account is not
   connected.
5. You see from outside the tab whether loose issues need you.

Before, one table listed all items as *Active*, *Held* and so on, and one
request loaded the queue and the open issues, so a GitLab failure hid both. It
builds on [You are asked only when the operator is stuck](asked-only-when-stuck.spec.md).

## Decisions

- **D6, layout.** *Replaced by Decisions 1 and 3 of
  [one view per job, and the queue is one list](desk-loose-issues-views.spec.md).*
  One page with the sections *Needs you*, *The operator is on
  it*, *Working now*, *Up next*, *Finished*, and the issues to hand over below.
  Rejected: a board with columns, which has no room for the summary and is
  hard to use on a phone; the old table with more columns.
- **D14, the queue loads without GitLab.** The queue and the open issues come
  from two requests. Rejected: one request that fails as a whole.
- **D15, a held issue keeps its slot.** The tab says how many slots held issues
  use. Rejected for now: freeing the slot, because each held issue would add
  one more open merge request to rebase.

## Requirements

- **R1:** `title` on every item of the queue, by any way in, filled in for old
  items and updated after a rename.
- **R2:** `GET …/loose-issues` without GitLab, `GET …/loose-issues/open` for
  the open issues.
- **R3:** the server decides each issue's `section`, its step or wait, the
  tries and the hand-over time of a problem, the used slots and why nothing
  starts.
- **R4:** the head line, *Needs you* with cards, *The operator is on it* with
  rows that open. Links from the Inbox and notifications find the card.
- **R5:** *Working now*, *Up next*, and *Finished*, closed at first.
- **R6:** *Issues without a milestone* loads by itself and hides those in the
  queue; the pilot's conversation comes after *The operator is on it*.
- **R7:** a badge on the tab and a link on the Overview's project card.
- **R8, R9:** docs, this spec and the area "Loose issues".

Not part of it: freeing the slot of a held issue, changing `maxParallel` from
the tab, and sorting the queue by hand.

## Steering log

Read from the merged code. The repository names no follow-up issue of this
milestone; if a merge request opened one, it is linked there.

- **A problem's row has no step or pipeline (R3, R5, Goal 2).** The API gives
  `doing` for every active issue, but only *Working now* shows it. A row under
  *The operator is on it* shows the pilot's try instead, and its details show
  the pipeline and the last run.
- **Some waits have no start (R3).** The wait for the review, for the usage
  limit and for the operator's next check show none, since the operator does
  not record it. The usage limit shows its end.
- **Old finished titles come over several polls (R1).** A poll reads at most 5
  of them from GitLab, those without a task. Until then a row shows its number
  only.
- **Questions and proposals count too (R3, R7).** A question of no problem puts
  its issue in *Needs you*, or in *The operator is on it* while the operator
  will answer it itself. The badge counts such issues and the pilot's
  proposals, not only problems.
- **Shown but not counted (R4, R7).** The queue's pause without a problem, what an
  owner left, and questions of a finished issue have a card in *Needs you*
  but no part in the badge.
- **The open issues do not follow every event (R6, D1232-P1).** Each load reads up
  to 5 pages from GitLab, so they reload only when the queue changes, after a
  command and on a reconnect.
- **Docs once, at the end (D1238-P1).** The guide and the API page would
  otherwise have changed in issues that ran at the same time.
- **Checked after the release.** Titles of old items, a phone, a push
  notification, full slots and a disconnected GitLab account need a live
  install. They are owner checks on the last merge request.

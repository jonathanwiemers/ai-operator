# Desk: Back and Next stay in place while you review a plan's decisions

Status: the milestone's spec, run by autopilot (issue #1281). Narrowed
requirements and in-flight changes go into the [Steering log](#steering-log).
It changes the window of
[answer a plan's decisions step by step](plan-decisions.spec.md).

## Goal

1. In the window *Review decisions* (or *Answer N questions*), **Back** and
   **Next** are at the top and stay in the same place on every step, however
   long the question is.
2. The buttons stay visible while a long question scrolls, and every step
   starts at its top.
3. A double click on the last **Next** does not send the answers.
4. Phones, tablets and desktops have the same layout, on the plan page and on
   the live map.

## Background

The buttons were in the footer of a vertically centred window. Steps differ
in height, so the buttons moved away from under the pointer after each click.
Moving them to the top is not enough: the top edge of a centred window moves
too when its height changes.

## Decisions (locked)

1. **D1, the window stays still.** Its top edge keeps a fixed distance from
   the top of the screen, and the window only grows downwards. Rejected: one
   fixed height for every step (much empty space under short questions), and
   staying centred (the buttons would still move).
2. **D2, the place of Back and Next.** They have their own row under the
   title and above the step buttons, *Back* left and *Next* right. The row
   stays visible while the question scrolls. Rejected: in the title row
   (*Next* would sit beside the X that closes the window), and under the step
   buttons.
3. **D3, the place of Send.** On the Summary, *Send* takes the place of
   *Next*. Rejected: *Send* at the end of the Summary with *Next* greyed out.
4. **D4, phones.** The same layout on every screen size. Rejected: keeping
   the buttons at the bottom on phones.
5. **D5, no accidental send.** *Send* is off for the first half second after
   *Next* opened the Summary, because it appears where the pointer is.
   Rejected: ignoring the click without showing it, and asking for a
   confirmation before every send.

## Requirements

- **R1** The buttons are at the top and do not move.
- **R2** Every step starts at its top; an error on the same step is scrolled
  into view.
- **R3** A double click on *Next* does not send.
- **R4** Browser checks at 375, 768 and 1280 px, and one on the live map.
- **R5** The docs and this spec.

## Non-goals

- *Create milestone*, *Create all milestones* and buttons in other dialogs.
- The button that opens the window.
- Keyboard shortcuts, or going on by itself after a pick.
- Pinning or shortening the step buttons.

## Where it landed

| Requirement | Paths |
|-------------|-------|
| R1, R2, R3 | `web/src/components/PlanDecisionWizard.vue` |
| R4 | `web/e2e/plan-decision-wizard.spec.ts`, `web/e2e/map-panel.spec.ts` |
| R5 | [Write a milestone](../guides/write-a-milestone.md#answer-the-agents-decisions), [Web UI development](../contributing/web-ui.md#plans) |

## Steering log

- D1281-P1 (R1): the row is in the modal's `actions` slot, as a second line
  of the header. A sticky row in the body would need its own background, and
  the `#header` slot would replace the title and the X.
- D1281-P2 (R1): the maximum height is set on this window, because the
  theme's `sm:` class does nothing without that breakpoint.
- D1281-P3 (R1): the first focus is on the row's first enabled button, no
  longer on the X.
- D1281-P4 (R2): an error that comes with a new step does not scroll; the
  step starts at its top.
- R2: the growing text box shrinks while it measures itself, so the
  window's content keeps its height until the next frame after an input.
- R4: the new checks are not in the journey set, which is above its limit of
  25 tests.

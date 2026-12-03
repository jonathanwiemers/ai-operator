# Desk: a project set's name and counts start on the left in the sidebar

Status: archived. The milestone's spec, run by autopilot. Where this spec and
the docs disagree, the docs win: see
[web-ui.md](../contributing/web-ui.md).

## Goal

1. In the sidebar's *Projects* group, a project set's header shows its name and its sub-line (counts and "discovered …") starting on the left, right after the set's icon, like the project rows. This holds on desktop, in the phone sheet, in light and dark mode and in the warning tone.
2. Nothing else about the header changes: it still opens and closes the set, the sub-line still wraps, and the icon, chevron and tooltip stay.

## Background

A set is a `UNavigationMenu` item of type `trigger`, rendered as a `<button>`. The browser centres a button's text; project rows are links and start on the left. The global `button[data-slot]` rules in `style.css` do not set alignment, and other buttons rely on centred text.

## Decisions (locked)

1. A separate small milestone for the set header.
2. Only the alignment changes. The sub-line keeps wrapping. Rejected: truncating it, moving the icon, shortening the counts.
3. The fix sits on the set's label slot in `RailNav.vue`, not in a global `button` rule.

## Requirements

- **R1** In the `#set-label` slot, the name and sub-line are start-aligned (`text-start`) in normal and warning tone. The e2e set test checks the computed `text-align`, the left of the name's and the sub-line's text (DOM `Range`, at most 1 px apart), the icon-to-text gap against the `shop` row (within 1 px) and a tap target of at least 44 px under 760 px.
- **R2** `docs/contributing/web-ui.md` says the header is a button with start-aligned text and a wrapping sub-line; this spec and its README line.

## Constraints

- Tailwind utility on the slot only; no scoped CSS, no change to `style.css`, `railItems.ts` or `projectSets.ts`, no raw controls, no new dependencies.
- No Go code changes.

## Non-goals

- The Overview's Projects tab, the header's texts, the collapsed sidebar, other centred buttons.

## Acceptance

- At 1280 px and on a 375-390 px phone, in light and dark mode, the name and every line of the sub-line start at the same left edge after the icon; the tap target is at least 44 px high on a phone.
- A click still opens and closes the set; axe stays clean.

## Steering log

One line per change of plan or narrowed requirement: `- YYYY-MM-DD, Rn (#issue): what changed and why; follow-up #n`.

- 2026-12-03, R1, R2 (#976): shipped in one merge request; no requirement narrowed. The warning-tone variant is covered by the same class on the same element, not by its own e2e case.

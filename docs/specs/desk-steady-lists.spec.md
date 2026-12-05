# Desk: Recently done and the Cockpit stay still while the project updates live

Status: archived. The milestone's spec, run by autopilot. Where this spec and
the docs disagree, the docs win: see
[web-ui.md](../contributing/web-ui.md#development).

## Goal

1. On a project's **Milestones** tab, *Recently done* stays on screen while the project updates live. It does not blink to "Loading…" and back.
2. A milestone that becomes done replaces the rows in place, without "Loading…".
3. When you switch to another project, the list shows "Loading…" and then that project's rows, never the previous project's.
4. On a Cockpit, an opened decision step keeps its details while the page updates live.
5. Every Desk list and card that loads with `useResource` loads by a key compared by value.

## Background

`useResource` took a getter that returned a closure and treated every new
closure as a new request: it cleared `data` and showed "Loading…". On the
Queue view, `historyTo` (passed as `moreTo`) was rebuilt from the project on
every live `project` or `task` event, so *Recently done* blinked. The Cockpit
got an inline `scope` object on every render, which cleared its decisions the
same way.

## Decisions

1. **D1.** Its own milestone. The Cockpit step grouping is the milestone "Desk: Cockpit steps group what belongs together".
2. **D2.** `useResource(key, load, kinds?)` takes a key compared by value: a `ResourceKey` (a string, number, boolean or a flat array of them, with `null` and `undefined` entries), or `null` for nothing to load. `sameKey` compares keys. An equal key loads nothing again. The closure form is removed, so the type check rejects it.
3. **D8.** Nothing else changes: "Loading…" on the first load and on a real key change, and `error`, `notFound`, `reload()` and the event kinds behave as before.

## Requirements

- **R1.** `ResourceKey`, `sameKey` and the new `useResource`; every caller moved to it.
- **R2.** e2e checks: Recently done and the Cockpit's decisions stay still under live events, and a project switch shows "Loading…".
- **R3.** Docs: the key form in web-ui.md, this spec and its index line, and a line in the steering log of the Milestones tab spec.

## Non-goals

- Fewer requests, or changes to how events coalesce.
- Changes to `loadProject` or server-side caching.
- The Cockpit step grouping.
- Keeping old rows during a real key change (stale-while-revalidate) with a fade.

## Acceptance

1. *Recently done* shows no "Loading…" and does not jump while agents push and CI reports.
2. A new done milestone appears as the first row without blinking.
3. Switching projects shows "Loading…" and then only the second project's rows.
4. An opened decision step keeps its details while new steps arrive.
5. A closure or an object as a key fails `make ui`.

## Steering log

- 2026-12-05: R1 and R2 shipped together with the web-ui.md paragraph of R3, in the merge request of the issue `use-resource-key`. No requirement was narrowed and no follow-up issue was needed.

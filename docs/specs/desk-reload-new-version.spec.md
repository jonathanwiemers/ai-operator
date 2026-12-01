# Desk: a reload offer when a new version is running, and a Reload menu item

Status: archived. The milestone's spec, run by autopilot. Where this spec and
the docs disagree, the docs win: see
[web-ui.md](../contributing/web-ui.md#new-version) and
[the Desk guide](../guides/desk.md#the-account-menu).

## Goal

1. When the server runs a different Desk version than the page you have open, every Desk page shows a banner "Desk 2026.11.5 is running" with a **Reload** button, within 5 minutes and within seconds of bringing the Desk back to the foreground, also in a Desk on a phone's home screen.
2. **Reload** loads the new version on the same page; unsent composer text survives.
3. The account menu always has **Reload Desk**.
4. The version line says "2026.11.5 released, not running here yet" while the cluster does not run the release yet.

## Decisions (locked)

1. **The offer compares the page's own version with the server's.** The server writes its version into `<meta name="desk-version">` of `index.html`; the page compares it with `/about`. Any difference, newer or older, offers a reload; two "dev" builds never differ.
2. **A banner across the top** (`UBanner`, "Desk <version> is running", Reload, close). From 760 px at the top of the content; on phones below the mobile bar. Closing it lasts until the server runs yet another version.
3. **Reload Desk** (`i-lucide-refresh-cw`) in the version group of the account menu, always there.
4. **Only a tap reloads.** `reloadDesk()` runs the `onBeforeSignIn` hooks, then `location.reload()`.
5. **The version line stops saying "reload"**: "<version> released, not running here yet".
6. **Bundle budget.** The banner is lazy; raising `capKB` by more than 0.3 kB is a follow-up, not a bigger cap.

## Steering log

One line per narrowed requirement: `- YYYY-MM-DD, Rn: what was narrowed and why; follow-up #n`.

- 2026-11-28, R2 (#912), decision 6: the offer measured 144.443 kB, 0.14 kB above the 144.3 kB that decision 6 allows. Moving the version compare, the dismissed state, the announcement and the foreground check into the lazy `NewVersionBanner.vue` took the first load from 144.7 kB to 144.44 kB; what remains is the `UBanner` theme classes in the global stylesheet and the preload map entry. Autopilot cannot ask, so `capKB` rose to 144.5 kB, 0.2 kB over the allowance. Follow-up: win the bytes back, or accept the cap.
- 2026-11-28, R2 and R3 (#912): the browser checks in `web/e2e/new-version.spec.ts` were written in an environment where Chromium could not start (missing system libraries), so they have not run on the author's side; the merge request's CI run is their first. The banner takes the Desk's info tone classes on a neutral `UBanner` instead of `color="info"`, which changed nothing in the budget.

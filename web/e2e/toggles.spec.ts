// Toggles on a phone (milestone "Desk: on/off switches and pill switches
// that look right on phones"). At 375 px every on/off switch (USwitch) keeps
// the track it has at 1280 px, its thumb sits at the end of its state, its
// row is the 44 px hit area and its label flips it (style.css, the phone
// rules of the base layer). The Notifications dialog's categories have a
// divider above them and no box, at every width. Run with npm run e2e
// (built UI, Chromium). Not part of the journey set: phone regression checks.
import { join } from 'node:path'
import { expect, test, type Locator, type Page, type TestInfo } from '@playwright/test'
import { answer, now } from './fixtures'
import { features } from './fixtures/session'
import type { PlanDraftView } from '../src/generated/views'

type Box = { x: number; y: number; width: number; height: number }

type Opts = {
  // The Notifications dialog's answer about the history database: false
  // disables the event categories.
  history?: boolean
  // The drafts of plan-wait (its fixture has none).
  drafts?: PlanDraftView[]
  // Web Push is available and this device may subscribe.
  push?: boolean
}

const pushKey = 'BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4'
const phone = { width: 375, height: 812 }
const desktop = { width: 1280, height: 812 }

// openAt opens path at a width with the fixtures and returns the problems
// it saw: page errors and API paths without a fixture. Notification
// permission is granted, so the main notifications switch is usable.
async function openAt(page: Page, baseURL: string | undefined, path: string, width: number, opts: Opts = {}): Promise<string[]> {
  const problems: string[] = []
  const origin = new URL(baseURL ?? '').origin
  await page.addInitScript(() => {
    const w = window as unknown as { Notification?: { permission: string; requestPermission: () => Promise<string> } }
    if (!w.Notification) w.Notification = class {} as unknown as typeof w.Notification
    Object.defineProperty(w.Notification, 'permission', { configurable: true, get: () => 'granted' })
    w.Notification!.requestPermission = async () => 'granted'
  })
  await page.setViewportSize({ ...phone, width })
  // The thumb moves at once, so it is measured where it ends.
  await page.emulateMedia({ colorScheme: 'light', reducedMotion: 'reduce' })
  await page.clock.setFixedTime(now)
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/push' && opts.push) return r.fulfill({ status: 200, json: { available: true, publicKey: pushKey } })
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() === 'POST' && p.endsWith('/warm')) return r.fulfill({ status: 204 })
    if (p === '/features') return r.fulfill({ status: 200, json: { features: [...features.features, { name: 'plans' }] } })
    if (p.endsWith('/estimate')) return r.fulfill({ status: 200, json: { notEnoughHistory: true } })
    if (p === '/stream' && opts.history !== undefined && url.searchParams.get('kinds') === 'autopilot' && url.searchParams.get('limit') === '1') {
      return r.fulfill({ status: 200, json: { events: [], history: opts.history } })
    }
    let body = req.method() === 'GET' ? answer(p, url.searchParams) : undefined
    if (opts.drafts && p === planPath) body = { ...(body as object), drafts: opts.drafts }
    if (body === undefined) {
      problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  return problems
}

// phoneAt375 opens path on a phone, 375 × 812.
const phoneAt375 = (page: Page, baseURL: string | undefined, path: string, opts: Opts = {}) => openAt(page, baseURL, path, phone.width, opts)

// box is a locator's bounding box; it fails when the element is not rendered.
async function box(locator: Locator): Promise<Box> {
  const b = await locator.boundingBox()
  expect(b, 'rendered').not.toBeNull()
  return b!
}

// shot attaches a screenshot of the page, as the hit-area check does.
async function shot(page: Page, testInfo: TestInfo, name: string) {
  const path = join(testInfo.project.outputDir, '..', 'screenshots', `toggles-${name}.png`)
  await page.screenshot({ path, fullPage: true })
  await testInfo.attach(name, { path, contentType: 'image/png' })
}

// switchName is a switch's label text (its <label for>) or aria-label.
const switchName = (sw: Locator) =>
  sw.evaluate((e) => {
    const forLabel = e.id ? document.querySelector(`label[for="${CSS.escape(e.id)}"]`)?.textContent : ''
    return (forLabel || e.getAttribute('aria-label') || '').trim().replace(/\s+/g, ' ')
  })

// trackSizes measures every visible switch in scope at the given width, by
// name, and restores the phone width.
async function trackSizes(page: Page, scope: Locator, width: number): Promise<Map<string, Box>> {
  await page.setViewportSize({ ...phone, width })
  const sizes = new Map<string, Box>()
  for (const sw of await scope.locator('[role=switch]:visible').all()) sizes.set(await switchName(sw), await box(sw))
  await page.setViewportSize(phone)
  return sizes
}

// expectSwitchShape asserts that a switch looks like one: a track wider than
// tall and as large as at 1280 px, its thumb inside at the end of its state,
// and a row of at least 44 px.
async function expectSwitchShape(sw: Locator, name: string, wide: Box | undefined) {
  // In one go, as the page may still move between two measurements, and once
  // the thumb has arrived.
  const { track, thumb, row } = await sw.evaluate(async (e) => {
    await Promise.allSettled(e.getAnimations({ subtree: true }).map((a) => a.finished))
    const rect = (el: Element) => {
      const { x, y, width, height } = el.getBoundingClientRect()
      return { x, y, width, height }
    }
    return { track: rect(e), thumb: rect(e.querySelector("[data-slot='thumb']")!), row: rect(e.parentElement!.closest("[data-slot='root']")!) }
  })
  const on = (await sw.getAttribute('aria-checked')) === 'true'
  const what = `${name} (${on ? 'on' : 'off'}): track ${track.width}×${track.height}, thumb at ${thumb.x - track.x}`
  expect(track.width, `${what}: wider than tall`).toBeGreaterThan(track.height)
  expect(wide, `${name} measured at 1280 px`).toBeDefined()
  expect(Math.abs(track.width - wide!.width), `${what}: width as at 1280 px (${wide!.width})`).toBeLessThanOrEqual(1)
  expect(Math.abs(track.height - wide!.height), `${what}: height as at 1280 px (${wide!.height})`).toBeLessThanOrEqual(1)
  expect(thumb.y, `${what}: thumb inside the track`).toBeGreaterThanOrEqual(track.y - 0.5)
  expect(thumb.y + thumb.height, `${what}: thumb inside the track`).toBeLessThanOrEqual(track.y + track.height + 0.5)
  expect(thumb.x, `${what}: thumb inside the track`).toBeGreaterThanOrEqual(track.x - 0.5)
  expect(thumb.x + thumb.width, `${what}: thumb inside the track`).toBeLessThanOrEqual(track.x + track.width + 0.5)
  if (on) expect(track.x + track.width - (thumb.x + thumb.width), `${what}: thumb at the right end`).toBeLessThanOrEqual(4)
  else expect(thumb.x - track.x, `${what}: thumb at the left end`).toBeLessThanOrEqual(4)
  expect(row.height, `${what}: row at least 44 px`).toBeGreaterThanOrEqual(44)
}

// expectSwitches checks every visible switch in scope at 375 px against its
// size at 1280 px: its shape, then (unless disabled) its shape again after
// its label is tapped and flipped it. It returns how many were disabled.
// wide, when given, are the sizes at 1280 px measured beforehand: a dialog
// opened from the phone's rail sheet must not see the width change (the
// sheet closes and its back-close would close the dialog as well).
async function expectSwitches(page: Page, scope: Locator, wide?: Map<string, Box>): Promise<{ checked: number; disabled: number }> {
  wide ??= await trackSizes(page, scope, desktop.width)
  const switches = await scope.locator('[role=switch]:visible').all()
  let disabled = 0
  for (const sw of switches) {
    const name = await switchName(sw)
    expect(name, 'a switch has a label').not.toBe('')
    await expectSwitchShape(sw, name, wide.get(name))
    if (await sw.isDisabled()) {
      disabled++
      continue
    }
    const before = await sw.getAttribute('aria-checked')
    const id = await sw.getAttribute('id')
    await page.locator(`label[for="${id}"]`).click()
    await expect(sw, `${name}: tapping its label flips it`).toHaveAttribute('aria-checked', before === 'true' ? 'false' : 'true')
    await expectSwitchShape(sw, name, wide.get(name))
  }
  return { checked: switches.length, disabled }
}

// The Notifications dialog, from the account menu. On a phone the account
// button is in the rail sheet, which the bottom bar's Projects opens.
async function openNotifications(page: Page): Promise<Locator> {
  if (page.viewportSize()!.width < 760) {
    await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
    const sheet = page.getByRole('dialog')
    await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
    await sheet.locator('[data-account-button]').scrollIntoViewIfNeeded()
  }
  await page.locator('[data-account-button]:visible').click()
  await page.getByRole('menuitem', { name: 'Notifications' }).click()
  const dialog = page.getByRole('dialog', { name: 'Notifications' })
  await expect(dialog.locator('[data-notify-category]').first()).toBeVisible()
  return dialog
}

const planPath = '/projects/team-a/tools-foo/plans/plan-wait'
const drafts: PlanDraftView[] = [
  { key: 1, title: 'Export', revision: 1, draft: '# Export\n\nCSV export of the Metrics page.', companions: [], requirements: [], removed: [] },
  { key: 2, title: 'Import', revision: 1, draft: '# Import\n\nCSV import of the Metrics page.', companions: [], requirements: [], removed: [] },
]

test('Cockpit Expand all keeps its switch shape@375', async ({ page, baseURL }, testInfo) => {
  const problems = await phoneAt375(page, baseURL, '/projects/team-a/shop/milestones/14?tab=cockpit')
  await expect(page.locator('main').getByText('Split across captures').first()).toBeVisible()
  const toolbar = page.locator('[data-cockpit-stream] [data-tab-toolbar]')
  const { checked } = await expectSwitches(page, toolbar)
  expect(checked, 'Expand all').toBe(1)
  await shot(page, testInfo, 'cockpit-expand-all@375')
  expect(problems).toEqual([])
})

test('Notifications switches keep their shape, also a disabled one@375', async ({ page, baseURL }, testInfo) => {
  const problems = await openAt(page, baseURL, '/', desktop.width, { history: false })
  // The sizes at 1280 px first, then the dialog again on the phone, opened
  // through the rail sheet without a width change while it is open.
  // The dialog mounts before the sheet first does, so the label taps below
  // also prove it stacks above the sheet's overlay (NotifySettings.vue, z-50).
  const atDesktop = await openNotifications(page)
  await expect(atDesktop.locator('[role=switch]:disabled').first()).toBeVisible()
  const wide = await trackSizes(page, atDesktop, desktop.width)
  await page.keyboard.press('Escape')
  await expect(atDesktop).toBeHidden()
  await page.setViewportSize(phone)
  const dialog = await openNotifications(page)
  await expect(dialog.locator('[role=switch]:disabled').first()).toBeVisible()
  const { checked, disabled } = await expectSwitches(page, dialog, wide)
  expect(checked, 'main and category switches').toBeGreaterThan(5)
  expect(disabled, 'categories that need the history database').toBeGreaterThan(0)
  await shot(page, testInfo, 'notifications@375')
  expect(problems).toEqual([])
})

for (const width of [phone.width, desktop.width]) {
  test(`Notifications categories have a divider and no box@${width}`, async ({ page, baseURL }) => {
    const problems = await openAt(page, baseURL, '/', width)
    const dialog = await openNotifications(page)
    const fieldset = dialog.locator('fieldset')
    await expect(fieldset.locator('legend')).toHaveText('Categories')
    const borders = await fieldset.evaluate((e) => {
      const s = getComputedStyle(e)
      return { top: s.borderTopWidth, right: s.borderRightWidth, bottom: s.borderBottomWidth, left: s.borderLeftWidth }
    })
    expect(borders).toEqual({ top: '1px', right: '0px', bottom: '0px', left: '0px' })
    expect(problems).toEqual([])
  })
}

test('plan Create milestone switches keep their shape@375', async ({ page, baseURL }, testInfo) => {
  const problems = await phoneAt375(page, baseURL, `${planPath}?tab=draft`, { drafts })
  await page.locator('[data-plan-draft]').getByRole('button', { name: 'Create milestone' }).click()
  const dialog = page.getByRole('dialog', { name: 'Create milestone' })
  await expect(dialog.getByRole('switch', { name: 'Autopilot' })).toBeVisible()
  const { checked } = await expectSwitches(page, dialog)
  expect(checked, 'Spec and Autopilot').toBe(2)
  await shot(page, testInfo, 'plan-create@375')
  expect(problems).toEqual([])
})

test('plan Create all switches keep their shape@375', async ({ page, baseURL }, testInfo) => {
  const problems = await phoneAt375(page, baseURL, `${planPath}?tab=draft`, { drafts })
  await page.locator('[data-create-all]').click()
  const dialog = page.getByRole('dialog', { name: 'Create all milestones' })
  await expect(dialog.getByRole('switch', { name: 'Autopilot' })).toBeVisible()
  const { checked } = await expectSwitches(page, dialog)
  expect(checked, 'Spec and Autopilot').toBe(2)
  await shot(page, testInfo, 'plan-create-all@375')
  expect(problems).toEqual([])
})

// Dialog and sheet headers: the ✕ is a 44 px button in the header's top right
// corner, and the title and description wrap before it (style.css, the phone
// rule for [data-slot=header]).
const overlaps = (a: Box, b: Box) => a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height

async function expectHeaderClear(page: Page, testInfo: TestInfo, dialog: Locator, name: string, opts: { wraps?: boolean } = {}) {
  const header = dialog.locator("[data-slot='header']").first()
  await expect(header).toBeVisible()
  const close = header.locator("[data-slot='close']")
  const closeBox = await box(close)
  expect(closeBox.width, `${name}: close button width`).toBeGreaterThanOrEqual(44)
  expect(closeBox.height, `${name}: close button height`).toBeGreaterThanOrEqual(44)
  for (const slot of ['title', 'description']) {
    const el = header.locator(`[data-slot=${slot}]`)
    if ((await el.count()) === 0) continue
    const b = await el.boundingBox()
    // A description that is screen-reader-only (1 px) has no text to see.
    if (!b || (slot === 'description' && b.width <= 2)) continue
    expect(overlaps(closeBox, b), `${name}: close button ${JSON.stringify(closeBox)} overlaps the ${slot} ${JSON.stringify(b)}`).toBe(false)
    if (slot !== 'description') continue
    const m = await el.evaluate((e) => {
      const s = getComputedStyle(e)
      return {
        scrollWidth: e.scrollWidth,
        clientWidth: e.clientWidth,
        scrollHeight: e.scrollHeight,
        clientHeight: e.clientHeight,
        clipped: s.overflow !== 'visible' || s.webkitLineClamp !== 'none',
        lines: Math.round(e.getBoundingClientRect().height / parseFloat(s.lineHeight)),
      }
    })
    expect(m.scrollWidth, `${name}: description fits its width`).toBeLessThanOrEqual(m.clientWidth)
    if (m.clipped) expect(m.scrollHeight, `${name}: description text is fully visible`).toBeLessThanOrEqual(m.clientHeight)
    if (opts.wraps) expect(m.lines, `${name}: description wraps`).toBeGreaterThan(1)
  }
  await shot(page, testInfo, `header-${name}@375`)
}

test('Notifications dialog header clears the close button@375', async ({ page, baseURL }, testInfo) => {
  // The push state: a stub subscription and an available push, so the longer
  // description shows.
  await page.addInitScript(() => {
    PushManager.prototype.getSubscription = async () => null
  })
  const problems = await phoneAt375(page, baseURL, '/', { push: true })
  const dialog = await openNotifications(page)
  // The switches inside the body carry data-slot=description too: scope to the header.
  await expect(dialog.locator("[data-slot='header'] [data-slot=description]")).toContainText('also while the Desk is closed')
  await expectHeaderClear(page, testInfo, dialog, 'notifications', { wraps: true })
  expect(problems).toEqual([])
})

// The Search dialog has no header: it fills UModal's content slot with a
// command palette whose own ✕ sits in the search field, so the rule does not
// apply to it.

test('Metrics filter sheet header clears the close button@375', async ({ page, baseURL }, testInfo) => {
  const problems = await phoneAt375(page, baseURL, '/metrics?tab=cost')
  await page.getByRole('button', { name: /^Filters/ }).click()
  const dialog = page.getByRole('dialog', { name: 'Filters' })
  await expect(dialog).toBeVisible()
  await dialog.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
  await expectHeaderClear(page, testInfo, dialog, 'metrics-filters')
  expect(problems).toEqual([])
})

test('plan Create dialog header clears the close button@375', async ({ page, baseURL }, testInfo) => {
  const problems = await phoneAt375(page, baseURL, `${planPath}?tab=draft`, { drafts })
  await page.locator('[data-plan-draft]').getByRole('button', { name: 'Create milestone' }).click()
  const dialog = page.getByRole('dialog', { name: 'Create milestone' })
  await expect(dialog.getByRole('switch', { name: 'Autopilot' })).toBeVisible()
  await expectHeaderClear(page, testInfo, dialog, 'plan-create')
  expect(problems).toEqual([])
})

// Pill switches (UTabs variant="pill", pillTabsUi in pageHeader.ts): on a
// phone each is a 44 px row lined up with the controls beside it on its
// toolbar line, with whole labels, its highlight inset 4 px inside the
// selected pill, scrolling inside its toolbar instead of the page.
const pillRoutes: [string, string][] = [
  ['inbox', '/inbox'],
  ['overview-timeline', '/?tab=timeline'],
  ['stream-project-board', '/projects/team-a/shop?view=issues'],
  ['stream-milestone-lanes', '/projects/team-a/shop/milestones/14?tab=issues&view=lanes'],
  ['stream-project-decisions', '/projects/team-a/shop?tab=decisions'],
  ['stream-project-metrics', '/projects/team-a/shop?tab=metrics'],
  ['metrics-cost', '/metrics?range=30d&project=team-a/shop&tab=cost'],
  ['metrics-speed', '/metrics?range=30d&project=team-a/shop&tab=speed'],
  ['task-logs', '/projects/team-a/shop/tasks/shop-281-implement?tab=logs'],
]

// A pill list is a tablist with a highlight. RouteTabs are no tablist, and
// the plan drafts' link tabs are not on these routes.
const pillLists = (page: Page) => page.locator('main [role=tablist]:has(> [data-slot=indicator]):visible')

// expectPills asserts R2 of the milestone for one pill list.
async function expectPills(list: Locator, name: string) {
  // The highlight moves at once (reduced motion), after a frame.
  await list.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
  const m = await list.evaluate((l) => {
    const r = (e: Element) => e.getBoundingClientRect()
    const tabs = [...l.querySelectorAll<HTMLElement>('[role=tab]')]
    const sel = tabs.find((t) => t.getAttribute('aria-selected') === 'true')!
    const lb = r(l)
    const mid = lb.top + lb.height / 2
    // Other controls on the same toolbar line: their box overlaps the list's.
    const bar = l.closest('[data-slot=root]:has(> [data-slot=left])') ?? l.parentElement!
    const others = [...bar.querySelectorAll('button, input, [role=button]')]
      .filter((e) => !l.contains(e))
      .map((e) => ({ what: e.outerHTML.slice(0, 80), b: r(e) }))
      .filter(({ b }) => b.width > 0 && b.height > 0 && b.top < lb.bottom && b.bottom > lb.top)
      .map(({ what, b }) => ({ what, off: Math.abs(b.top + b.height / 2 - mid) }))
    return {
      list: lb.height,
      tabs: tabs.map((t) => ({ label: t.textContent!.trim(), h: r(t).height })),
      labels: [...l.querySelectorAll<HTMLElement>('[data-slot=label]')].map((e) => ({ label: e.textContent!.trim(), scroll: e.scrollWidth, client: e.clientWidth })),
      selLabel: sel.textContent!.trim(),
      sel: r(sel).toJSON() as DOMRect,
      ind: r(l.querySelector('[data-slot=indicator]')!).toJSON() as DOMRect,
      page: document.documentElement.scrollWidth - innerWidth,
      others,
    }
  })
  const what = `${name}, ${m.selLabel} selected`
  for (const t of m.tabs) expect(t.h, `${what}: pill ${t.label} at least 44 px`).toBeGreaterThanOrEqual(44)
  expect(Math.abs(m.list - 44), `${what}: the row is 44 px (${m.list})`).toBeLessThanOrEqual(1)
  for (const l of m.labels) expect(l.scroll, `${what}: label ${l.label} is whole`).toBeLessThanOrEqual(l.client)
  const { sel, ind } = m
  const inset = { left: ind.left - sel.left, right: sel.right - ind.right, top: ind.top - sel.top, bottom: sel.bottom - ind.bottom }
  for (const [side, d] of Object.entries(inset)) {
    expect(d, `${what}: highlight inside the pill on the ${side} (${JSON.stringify(inset)})`).toBeGreaterThanOrEqual(-0.5)
    expect(Math.abs(d - 4), `${what}: highlight inset 4 px on the ${side} (${JSON.stringify(inset)})`).toBeLessThanOrEqual(1)
  }
  expect(m.page, `${what}: the page does not scroll sideways`).toBeLessThanOrEqual(0)
  for (const o of m.others) expect(o.off, `${what}: lined up with ${o.what}`).toBeLessThanOrEqual(2)
}

for (const [name, path] of pillRoutes) {
  test(`${name} pill switches are a 44 px row@375`, async ({ page, baseURL }, testInfo) => {
    const problems = await phoneAt375(page, baseURL, path)
    const lists = pillLists(page)
    await expect(lists.first()).toBeVisible()
    // The screenshot first, so a failing check still shows the row.
    await shot(page, testInfo, `pills-${name}@375`)
    const count = await lists.count()
    for (let i = 0; i < count; i++) {
      const list = lists.nth(i)
      const label = (await list.locator('xpath=..').getAttribute('aria-label')) ?? `pills ${i}`
      await expectPills(list, `${name} ${label}`)
      // Tap another pill: the highlight follows it.
      // Pinned by its id: a locator on aria-selected=false would move on to
      // the pill the tap deselects.
      const id = await list.locator('[role=tab][aria-selected=false]').first().getAttribute('id')
      const other = list.locator(`[id="${id}"]`)
      await other.scrollIntoViewIfNeeded()
      await other.click()
      await expect(other).toHaveAttribute('aria-selected', 'true')
      await expectPills(list, `${name} ${label}`)
    }
    expect(problems).toEqual([])
  })
}

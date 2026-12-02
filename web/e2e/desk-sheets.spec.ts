// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): inbox rows, overview buttons,
// the rail sheet, the context sheet and the bottom bar.
// Shared routes and helpers are in e2e/desk.ts.
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { now } from './fixtures'
import { inbox } from './fixtures/rail'
import { features } from './fixtures/session'
import type { Feature } from '../src/types'
import { widths, edgeWidths, type Route, projectMilestonesReady, projectCockpitReady, routes, pilotRoute, type Problems, mockAPI, watch } from './desk'

// The Inbox's rows (views/Inbox.vue, R12): each row is at least 44 px high
// on a phone and opens its item on a tap anywhere but a clipped reason,
// which opens in place. No title attribute holds text of the list.
test.describe('inbox rows', () => {
  for (const { width, height } of [widths[0]!, widths[2]!]) {
    test(`rows navigate, a long reason opens in place@${width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'inbox')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width, height })
      // No fixed clock: Vue skips a bubbling handler attached at the event's
      // own Date.now(), which a frozen clock makes equal.
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      const list = page.locator('main ul').last()
      const rows = list.locator(':scope > li')
      await expect(rows).toHaveCount(inbox.items.length)
      if (width === 375) {
        for (const h of await rows.evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height))) {
          expect(h, 'row height').toBeGreaterThanOrEqual(44)
        }
        // A row's title link covers its row with ::after: its hit area is
        // the row. Every other link (the paused strip, Open) is 44 px itself.
        const links = await page.locator('main').evaluate((main) =>
          [...main.querySelectorAll('a')].map((a) => {
            const covers = getComputedStyle(a, '::after').position === 'absolute'
            const box = (covers ? a.closest('li')! : a).getBoundingClientRect()
            return { text: (a.textContent ?? '').trim().slice(0, 40), height: box.height }
          }),
        )
        expect(links.length, 'links').toBeGreaterThan(0)
        for (const l of links) expect(l.height, `link ${l.text}`).toBeGreaterThanOrEqual(44)
      }
      expect(await page.locator('main [title]:not(time)').count(), 'title attributes (RelTime keeps its absolute time)').toBe(0)

      // The task row's long reason is clipped at two lines: a tap opens it
      // in place and stays on the Inbox.
      const clipped = page.locator('main [role=button][aria-expanded]', { hasText: 'blocking review findings' })
      await expect(clipped).toHaveAttribute('aria-expanded', 'false')
      await clipped.click()
      await expect(clipped).toHaveAttribute('aria-expanded', 'true')
      await expect(page).toHaveURL(/\/inbox$/)

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `inbox-rows@${width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

      // A tap on the row's time opens the item, as the whole row did.
      const prompt = list.locator('li', { hasText: 'Support refunds' })
      const box = (await prompt.boundingBox())!
      await page.mouse.click(box.x + box.width - 8, box.y + box.height - 8)
      await expect(page).toHaveURL(/\/projects\/team-a\/shop\/milestones\/14\/problems\/issue-281$/)

      // The pause row's Open leads to the milestone's Needs you tab.
      await page.goBack()
      await route.ready(page)
      await list.locator('li', { hasText: 'Payment providers' }).getByRole('link', { name: 'Open' }).click()
      await expect(page).toHaveURL(/\/projects\/team-a\/shop\/milestones\/14\/problems\/issue-0$/)
    })
  }
})

// Desktop is unchanged: the phone rule stops below 760 px, so a plain button
// on the overview at 1280 px stays under 44 px.
test('overview buttons keep their desktop height@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'overview')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)
  const heights = await page.evaluate(() => {
    const b = document.createElement('button')
    b.textContent = 'probe'
    // Out of the flow: main is a flex column that stretches its children.
    b.style.position = 'absolute'
    document.querySelector('main')!.append(b)
    const h = b.getBoundingClientRect().height
    b.remove()
    return h
  })
  expect(heights, 'button at desktop width').toBeLessThan(44)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The rail sheet on a phone (App.vue, src/ui/useBackClose.ts, docs/contributing/web-ui.md
// "Sheets"): the menu opens the rail as a USlideover; scrim, close button,
// Escape and back each close it. Closing leaves the URL and the route as
// they were and no history entry behind, and the page does not load its data
// again: the API requests stay at their count.
test.describe('rail sheet', () => {
  const start = routes.find((r) => r.name === 'stream-project-cockpit')!

  // apiCount counts the API requests of the page but the event stream.
  function apiCount(page: Page): () => number {
    let n = 0
    page.on('request', (req) => {
      const url = new URL(req.url())
      if (url.pathname.startsWith('/api/v1/') && url.pathname !== '/api/v1/events') n++
    })
    return () => n
  }

  // keepRoute remembers vue-router's current route; sameRoute tells whether
  // it is still that object, that is the router did not navigate since (a
  // navigation to the same URL makes a new one).
  type Routed = { __vue_app__: { config: { globalProperties: { $router: { currentRoute: { value: object } } } } } }
  type Kept = { __keptRoute?: object }
  const keepRoute = (page: Page) =>
    page.evaluate(() => {
      const app = (document.querySelector('#app') as unknown as Routed).__vue_app__
      ;(window as unknown as Kept).__keptRoute = app.config.globalProperties.$router.currentRoute.value
    })
  const sameRoute = (page: Page) =>
    page.evaluate(() => {
      const app = (document.querySelector('#app') as unknown as Routed).__vue_app__
      return (window as unknown as Kept).__keptRoute === app.config.globalProperties.$router.currentRoute.value
    })

  async function openSheet(page: Page) {
    await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
    const sheet = page.getByRole('dialog')
    await expect(sheet).toBeVisible()
    // The slide-in has ended.
    await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
    await expect(sheet.getByRole('link', { name: /^shop/ })).toBeVisible()
    await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the sheet pushed its entry').toBeDefined()
    return sheet
  }

  const closes: { how: string; close: (page: Page) => Promise<void> }[] = [
    { how: 'scrim', close: (page) => page.mouse.click(360, 600) },
    { how: 'close button', close: (page) => page.getByRole('dialog').getByRole('button', { name: 'Close' }).click() },
    { how: 'Escape', close: (page) => page.keyboard.press('Escape') },
    { how: 'back', close: (page) => page.evaluate(() => history.back()) },
  ]

  for (const { how, close } of closes) {
    test(`closes by ${how} and keeps the route@375`, async ({ page, baseURL }, testInfo) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width: 375, height: 812 })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      const requests = apiCount(page)
      await page.goto(start.path)
      await start.ready(page)
      await page.waitForLoadState('networkidle')
      const url = page.url()
      const length = await page.evaluate(() => history.length)

      const sheet = await openSheet(page)
      // The sheet covers the bars: the mobile bar's brand and the bottom
      // bar's Projects are under it or its scrim.
      for (const sel of ['header.mobilebar .brand-m', 'nav.bottombar button']) {
        const box = (await page.locator(sel).boundingBox())!
        expect(
          await page.evaluate(([x, y, s]) => !!document.elementFromPoint(Number(x), Number(y))?.closest(String(s)), [box.x + box.width / 2, box.y + box.height / 2, sel]),
          `${sel} is under the sheet`,
        ).toBe(false)
      }
      if (how === 'scrim') {
        const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'rail-sheet@375.png')
        await page.screenshot({ path: shot })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      }
      const before = requests()
      await keepRoute(page)

      await close(page)
      await expect(sheet).toBeHidden()
      await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the entry is gone').toBeUndefined()
      expect(page.url(), 'the URL is unchanged').toBe(url)
      expect(await sameRoute(page), 'the router did not navigate').toBe(true)
      // The focus is back on the button that opened the sheet (Decision 6).
      await expect(page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' })).toBeFocused()
      await projectCockpitReady(page)
      // A reload of the page's data would come within this time.
      await page.waitForTimeout(500)
      await page.waitForLoadState('networkidle')
      expect(requests(), 'API requests after closing').toBe(before)
      // The pushed entry was popped; at most it stays as a forward entry.
      expect(await page.evaluate(() => history.length)).toBe(length + 1)

      problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  test('a project link navigates and closes the sheet, back returns@375', async ({ page, baseURL }) => {
    const inbox = routes.find((r) => r.name === 'inbox')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    // No fixed clock: Vue skips a bubbling handler (RailNav's click) attached
    // at the event's own Date.now(), which a frozen clock makes equal.
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, inbox, problems)
    await page.goto(inbox.path)
    await inbox.ready(page)

    // A link to the page the sheet is on closes it and stays.
    let sheet = await openSheet(page)
    await sheet.getByRole('link', { name: /^Inbox/ }).click()
    await expect(sheet).toBeHidden()
    await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet)).toBeUndefined()
    await expect(page).toHaveURL(/\/inbox$/)

    sheet = await openSheet(page)
    await sheet.getByRole('link', { name: /^shop/ }).click()
    // The sidebar's link has no ?tab=: the project opens on Milestones.
    await expect(page).toHaveURL(/\/projects\/team-a\/shop$/)
    await expect(sheet).toBeHidden()
    await projectMilestonesReady(page)
    expect(await page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet)).toBeUndefined()
    // The new page's h1 has the focus, not the button that opened the sheet.
    await expect(page.locator('main h1')).toBeFocused()
    await page.waitForTimeout(500)
    await expect(page.locator('main h1')).toBeFocused()

    // One back is the Inbox: the sheet's entry is not left in between.
    await page.goBack()
    await expect(page).toHaveURL(/\/inbox$/)
    await inbox.ready(page)
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // New plan (with the plans feature) is in the sheet too, and closes it.
  test('New plan in the sheet opens the New plan page@375', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const plans = routes.find((r) => r.name === 'all-plans')!
    await page.setViewportSize({ width: 375, height: 812 })
    // No fixed clock, as above: RailNav's click must run.
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, plans, problems)
    await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json: { features: plans.features } }))
    await page.goto(plans.path)
    await plans.ready(page)

    const sheet = await openSheet(page)
    await sheet.getByRole('link', { name: 'New plan' }).click()
    await expect(page).toHaveURL(/\/plans\/new$/)
    await expect(sheet).toBeHidden()
    await expect(page.locator('main [data-plan-new-form]')).toBeVisible()
    expect(problems.pageErrors, 'uncaught errors').toEqual([])
  })

  // Tablet and desktop keep the rail in the aside: no bottom bar, no sheet.
  for (const size of widths.filter((w) => w.width >= 760)) {
    test(`stays the aside@${size.width}`, async ({ page, baseURL }) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      await page.goto(start.path)
      await start.ready(page)
      await expect(page.locator('.rail').getByRole('link', { name: /^shop/ })).toBeVisible()
      await expect(page.locator('nav.bottombar')).toBeHidden()
      await expect(page.getByRole('dialog')).toHaveCount(0)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // The sidebar (App.vue, docs/contributing/web-ui.md "Navigation") collapses
  // to its icons and stays so over a reload: the state is in localStorage,
  // no cookie is set.
  for (const size of widths.filter((w) => w.width >= 760)) {
    test(`collapse survives a reload@${size.width}`, async ({ page, baseURL }) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      await page.goto(start.path)
      await start.ready(page)
      const rail = page.locator('.rail')
      await expect.poll(async () => (await rail.boundingBox())?.width).toBe(248)

      await rail.getByRole('button', { name: 'Collapse sidebar' }).click()
      await expect(rail).toHaveAttribute('data-collapsed', 'true')
      await expect.poll(async () => (await rail.boundingBox())?.width).toBe(64)
      await expect(rail.getByRole('link', { name: /^shop/ })).toBeHidden()
      await expect(rail.getByRole('link', { name: /^Inbox/ })).toBeVisible()
      // Icons only: the name shows as a tooltip.
      await rail.getByRole('link', { name: /^Overview/ }).hover()
      await expect(page.getByRole('tooltip')).toHaveText('Overview')

      await page.reload()
      await start.ready(page)
      await expect(rail).toHaveAttribute('data-collapsed', 'true')
      await expect.poll(async () => (await rail.boundingBox())?.width).toBe(64)
      expect(await page.evaluate(() => JSON.parse(localStorage.getItem('desk-sidebar-rail') ?? 'null')?.collapsed)).toBe(true)
      expect(await page.evaluate(() => document.cookie), 'no cookie holds the sidebar').not.toMatch(/sidebar|desk/)
      expect((await page.context().cookies()).map((c) => c.name).filter((n) => /sidebar|desk|dashboard/.test(n))).toEqual([])

      await rail.getByRole('button', { name: 'Expand sidebar' }).click()
      await expect(rail.getByRole('link', { name: /^shop/ })).toBeVisible()
      await expect.poll(async () => (await rail.boundingBox())?.width).toBe(248)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // Playwright's own back (not history.back()) closes the menu sheet and
  // stays on the page.
  test('page.goBack closes the sheet and stays@375', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, start, problems)
    await page.goto(start.path)
    await start.ready(page)
    const url = page.url()
    const sheet = await openSheet(page)
    await page.goBack()
    await expect(sheet).toBeHidden()
    expect(page.url()).toBe(url)
    await projectCockpitReady(page)
    await expect(page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' })).toHaveAttribute('aria-expanded', 'false')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

// The context layout (ContextLayout.vue, docs/contributing/web-ui.md "Sheets"): below
// 1180 px the panel is closed and the content has the full width; the Now
// strip under the header opens the project's Now & next sidebar from the
// right (R9 of "Desk: the Cockpit newest first by issue"; a milestone page's
// sidebar has a spec of its own, e2e/milestone-panel.spec.ts, and the
// project's e2e/project-cockpit.spec.ts). It shows Running, Up next and the
// milestones, and its History section the companions and the last 30 days;
// it fits the width, and back (or scrim, close button, Escape) closes it
// without leaving an entry. From 1180 px the project page keeps the sidebar
// at its side without a click, the Cockpit, Milestones and Board beside it
// do not scroll sideways, and the page has no button.
test.describe('context sheet', () => {
  const pages = [
    { page: 'project', route: routes.find((r) => r.name === 'stream-project-cockpit')!, milestone: /^Checkout without account/ },
  ]
  const sections = (_m: RegExp) => [/^Running/, /^Up next/, /^Milestones/, /^Companions/, /^Last 30 days/]
  const queueButton = (page: Page) => page.locator('main [data-stream-head] [data-now-strip]')
  // History, closed by default, holds the companions and the last 30 days.
  const openHistory = (scope: ReturnType<Page['locator']>) => scope.locator('[data-project-history-toggle]').click()
  const sheetEntry = (page: Page) => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet)

  async function load(page: Page, baseURL: string | undefined, route: Route, size: { width: number; height: number }) {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)
    await page.waitForLoadState('networkidle')
    return problems
  }

  async function openSheet(page: Page) {
    await queueButton(page).click()
    const sheet = page.getByRole('dialog', { name: 'Now & next' })
    await expect(sheet).toBeVisible()
    await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
    await expect.poll(() => sheetEntry(page), 'the sheet pushed its entry').toBeDefined()
    return sheet
  }

  for (const { page: name, route, milestone } of pages) {
    for (const size of edgeWidths.filter((w) => w.width < 1180)) {
      test(`${name} page opens it, back closes it@${size.width}`, async ({ page, baseURL }, testInfo) => {
        const problems = await load(page, baseURL, route, size)
        const url = page.url()
        await expect(page.locator('aside[data-project-panel]'), 'closed until the Now strip is clicked').toBeHidden()
        const full = await page.locator('[data-context-layout]').evaluate((l) => {
          const content = l.firstElementChild!.getBoundingClientRect()
          return Math.abs(content.width - l.getBoundingClientRect().width) < 1
        })
        expect(full, 'the content has the full width').toBe(true)
        const sheet = await openSheet(page)

        await openHistory(sheet)
        for (const heading of sections(milestone)) {
          await expect(sheet.getByRole('heading', { name: heading })).toBeVisible()
        }
        const shot = join(testInfo.project.outputDir, '..', 'screenshots', `context-sheet-${name}@${size.width}.png`)
        await page.screenshot({ path: shot })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

        // The page does not scroll sideways, the sheet lies within the
        // viewport, and nothing in it reaches past its edges. Content cut off
        // by an ancestor that clips (a truncated reason's text behind its
        // ellipsis) is not seen; the clipping ancestor itself is checked.
        // An ancestor that scrolls sideways does not count as clipping.
        const fit = await sheet.evaluate((e) => {
          const doc = document.scrollingElement ?? document.documentElement
          const r = e.getBoundingClientRect()
          const clipped = (c: Element) => {
            for (let p = c.parentElement; p && p !== e; p = p.parentElement) {
              if (['hidden', 'clip'].includes(getComputedStyle(p).overflowX)) return true
            }
            return false
          }
          const outside = [...e.querySelectorAll('*')]
            .filter((c) => {
              if (clipped(c)) return false
              const b = c.getBoundingClientRect()
              return b.width > 0 && (b.left < r.left - 0.5 || b.right > r.right + 0.5)
            })
            .map((c) => `${c.tagName.toLowerCase()}.${[...c.classList].join('.')}`)
          return { page: doc.scrollWidth - doc.clientWidth, inside: r.left >= 0 && r.right <= window.innerWidth, outside }
        })
        expect(fit, 'the page does not scroll sideways, the sheet fits the width').toEqual({ page: 0, inside: true, outside: [] })

        await page.evaluate(() => history.back())
        await expect(sheet).toBeHidden()
        await expect.poll(() => sheetEntry(page), 'the entry is gone').toBeUndefined()
        expect(page.url(), 'the URL is unchanged').toBe(url)

        problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }

  const closes: { how: string; close: (page: Page) => Promise<void> }[] = [
    { how: 'scrim', close: (page) => page.mouse.click(15, 400) },
    { how: 'close button', close: (page) => page.getByRole('dialog').getByRole('button', { name: 'Close' }).click() },
    { how: 'Escape', close: (page) => page.keyboard.press('Escape') },
  ]
  for (const { how, close } of closes) {
    test(`closes by ${how}@375`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, pages[0]!.route, widths[0]!)
      const sheet = await openSheet(page)
      await close(page)
      await expect(sheet).toBeHidden()
      await expect.poll(() => sheetEntry(page), 'the entry is gone').toBeUndefined()
      // The focus is back on the Now strip (Decision 6).
      await expect(queueButton(page)).toBeFocused()
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  for (const size of [edgeWidths[2]!, widths[2]!]) {
    for (const { page: name, route, milestone } of pages) {
      test(`${name} page keeps the side panel and no button@${size.width}`, async ({ page, baseURL }) => {
        const problems = await load(page, baseURL, route, size)
        await expect(page.locator('main [data-panel-open]')).toHaveCount(0)
        const panel = page.locator('aside[data-project-panel]')
        await openHistory(panel)
        for (const heading of sections(milestone)) await expect(panel.getByRole('heading', { name: heading })).toBeVisible()
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }

  // The project's Cockpit, Milestones and Board beside the open panel: neither the
  // content column nor a scroller in it scrolls sideways, and the panel
  // itself does not either.
  for (const tab of ['milestones', 'cockpit', 'board'] as const) {
    test(`project ${tab} beside the panel does not scroll sideways@1180`, async ({ page, baseURL }, testInfo) => {
      const problems = await load(page, baseURL, routes.find((r) => r.name === (tab === 'milestones' ? 'stream-project-dark' : `stream-project-${tab}`))!, edgeWidths[2]!)
      const panel = page.locator('aside[data-project-panel]')
      await expect(panel).toBeVisible()
      if (tab === 'milestones') {
        // The paused queue entry: a short badge, the reason on a line of its own.
        const paused = page.locator('[data-queue-entry]').filter({ hasText: 'Payment providers' })
        await expect(paused.getByText('Paused', { exact: true })).toBeVisible()
        await expect(paused.locator('[data-queue-reason]')).toContainText('partial refunds')
        await expect(paused.locator('[data-queue-reason]')).not.toContainText('**')
      }
      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `context-column-${tab}@1180.png`)
      await page.screenshot({ path: shot })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      const sideways = await page.locator('[data-context-layout]').evaluate((l) => {
        const over = (e: Element) => e.scrollWidth - e.clientWidth
        // What reaches past a box's content edge without a clipping box in
        // between: the innermost such elements, so a failure names them.
        const wide = (c: Element) => {
          const edge = c.getBoundingClientRect().left + c.clientLeft + c.clientWidth - parseFloat(getComputedStyle(c).paddingRight)
          const clipped = (e: Element) => {
            for (let p = e.parentElement; p && p !== c; p = p.parentElement) {
              if (getComputedStyle(p).overflowX !== 'visible') return true
            }
            return false
          }
          const hits = [...c.querySelectorAll('*')].filter((e) => !clipped(e) && e.getBoundingClientRect().right > edge + 0.5)
          return hits
            .filter((e) => !hits.some((h) => h !== e && e.contains(h)))
            .slice(0, 6)
            .map((e) => `${e.tagName.toLowerCase()}.${[...e.classList].join('.')} +${Math.round(e.getBoundingClientRect().right - edge)}px "${(e.textContent ?? '').trim().slice(0, 40)}"`)
        }
        const content = l.firstElementChild!
        const scrollers = [...content.querySelectorAll('.scroll')]
        const panel = l.querySelector('aside[data-project-panel]')!
        return {
          content: over(content),
          scrollers: scrollers.map(over).filter((d) => d > 0),
          panel: over(panel),
          wide: [content, ...scrollers, panel].filter((b) => over(b) > 0).flatMap(wide),
        }
      })
      expect(sideways, 'sideways scroll in px, and what is too wide').toEqual({ content: 0, scrollers: [], panel: 0, wide: [] })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The bottom bar on a phone (App.vue, docs/contributing/web-ui.md "Navigation"): Inbox with
// its count, Overview, Projects (the rail sheet) and Research with the
// feature on; aria-current on the section shown. It hides while a text field
// has the focus, and the pane's end stays above it. Tablet and desktop have
// none (`rail sheet stays the aside@…`).
test.describe('bottom bar', () => {
  const task = routes.find((r) => r.name === 'task')!
  const bar = (page: Page) => page.getByRole('navigation', { name: 'Sections' })

  async function open(page: Page, baseURL: string | undefined, route: Route, problems: Problems, features?: { features: Feature[] }) {
    await page.setViewportSize({ width: 375, height: 812 })
    // No fixed clock: Vue skips a bubbling handler attached at the event's
    // own Date.now(), which a frozen clock makes equal (rail sheet).
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    // Registered last, so it answers before the fixtures.
    if (features) await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json: features }))
    await page.goto(route.path)
    await route.ready(page)
  }

  test('items navigate and Projects opens the rail sheet@375', async ({ page, baseURL }, testInfo) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await open(page, baseURL, task, problems)
    const nav = bar(page)
    await expect(nav).toBeVisible()
    const count = String(inbox.items?.length ?? 0)
    expect(Number(count), 'the fixture has Inbox items').toBeGreaterThan(0)
    await expect(nav.getByRole('link', { name: `Inbox (${count})`, exact: true })).toBeVisible()
    // The task page is no section of the bar.
    await expect(nav.locator('[aria-current]')).toHaveCount(0)
    for (const item of await nav.locator('a, button').all()) {
      expect((await item.boundingBox())!.height, 'hit area').toBeGreaterThanOrEqual(44)
    }
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'bottom-bar@375.png')
    await page.screenshot({ path: shot })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

    for (const { name, url, route } of [
      { name: /^Inbox/, url: /\/inbox$/, route: 'inbox' },
      { name: 'Overview', url: /:\d+\/$/, route: 'overview' },
      { name: 'Metrics', url: /\/metrics$/, route: 'metrics' },
      { name: 'Research', url: /\/research$/, route: 'researches' },
    ]) {
      const link = nav.getByRole('link', { name })
      await link.click()
      await expect(page).toHaveURL(url)
      await routes.find((r) => r.name === route)!.ready(page)
      await expect(link).toHaveAttribute('aria-current', 'page')
      await expect(nav.locator('[aria-current]')).toHaveCount(1)
    }
    // A research's own page is in the Research section too.
    await page.locator('main').getByRole('link', { name: 'payments-news' }).first().click()
    await expect(page).toHaveURL(/\/research\/research\/payments-news$/)
    await expect(nav.getByRole('link', { name: 'Research' })).toHaveAttribute('aria-current', 'page')

    const projects = nav.getByRole('button', { name: 'Projects' })
    await expect(projects).toHaveAttribute('aria-expanded', 'false')
    await projects.click()
    const sheet = page.getByRole('dialog')
    await expect(sheet.getByRole('link', { name: /^shop/ })).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(sheet).toBeHidden()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('Research is absent without the feature@375', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const overview = routes.find((r) => r.name === 'overview')!
    await open(page, baseURL, overview, problems, { features: features.features.filter((f) => f.name !== 'research') })
    const nav = bar(page)
    await expect(nav.getByRole('link', { name: 'Overview' })).toHaveAttribute('aria-current', 'page')
    await expect(nav.getByRole('link')).toHaveText([/Inbox/, 'Overview', 'Metrics'])
    await expect(nav.getByRole('button')).toHaveText(['Projects'])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('Metrics is absent without the history feature@375', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const overview = routes.find((r) => r.name === 'overview')!
    await open(page, baseURL, overview, problems, { features: features.features.filter((f) => f.name !== 'history') })
    await expect(bar(page).getByRole('link')).toHaveText([/Inbox/, 'Overview', 'Research'])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('the end of a long page stays above the bar@375', async ({ page, baseURL }, testInfo) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    // The issue page: the task's Overview, then the issue's stream.
    await open(page, baseURL, routes.find((r) => r.name === 'issue')!, problems)
    await page.waitForLoadState('networkidle')
    await page.evaluate(() => window.scrollTo(0, document.scrollingElement!.scrollHeight))
    const seen = await page.evaluate(() => {
      const top = document.querySelector('nav.bottombar')!.getBoundingClientRect().top
      // The view's root, then down its last visible children to a leaf.
      const view = document.querySelector('main')!.lastElementChild!
      let last: Element = view
      for (;;) {
        const next = [...last.children].filter((c) => c.getBoundingClientRect().height > 0).at(-1)
        if (!next) break
        last = next
      }
      return {
        long: document.scrollingElement!.scrollHeight > 2 * innerHeight,
        view: view.getBoundingClientRect().bottom,
        last: last.getBoundingClientRect().bottom,
        top,
      }
    })
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'bottom-bar-end@375.png')
    await page.screenshot({ path: shot })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
    expect(seen.long, 'the page is long').toBe(true)
    expect(seen.view, 'the view ends above the bar').toBeLessThanOrEqual(seen.top + 0.5)
    expect(seen.last, 'its last element ends above the bar').toBeLessThanOrEqual(seen.top + 0.5)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('the issue page shows the tier and its reason as text@375', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await open(page, baseURL, routes.find((r) => r.name === 'issue')!, problems)
    const tier = page.locator('main [data-issue-tier]')
    await expect(tier.locator('[data-tier]')).toHaveText('Tier balanced · claude-sonnet-5-5 · high')
    await expect(tier).toContainText('New logic in one package with <b>some</b> edge cases.')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('hides while the pilot composer has the focus@375', async ({ page, baseURL }, testInfo) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await open(page, baseURL, pilotRoute, problems)
    const nav = bar(page)
    await expect(nav).toBeVisible()
    const composer = page.getByPlaceholder('Message the pilot…')
    await composer.focus()
    await expect(nav).toBeHidden()
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'bottom-bar-typing@375.png')
    await page.screenshot({ path: shot })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
    await composer.blur()
    await expect(nav).toBeVisible()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

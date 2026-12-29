// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): the shell: breadcrumbs,
// signing in again, old paths, the theme and the event stream.
// Shared routes and helpers are in e2e/desk.ts.
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { journeyAt } from './journey'
import { now } from './fixtures'
import { features } from './fixtures/session'
import { openAccountMenu, themeChoice } from './account'
import { widths, routes, pilotRoute, type Problems, mockAPI, watch, freshSignInMarker, recordAnnouncements, said } from './desk'

// Page headers and breadcrumbs (decisions 4 and 5): a top-level page opens
// with its UPageHeader title and shows no breadcrumb; a page below the top
// level shows one UBreadcrumb, whose links lead back up.
test.describe('breadcrumb only below the top level', () => {
  const topLevel: [string, string][] = [
    ['overview', 'Overview'],
    ['inbox', 'Inbox'],
    ['metrics', 'Metrics'],
    ['all-plans', 'Plans'],
    ['researches', 'Research'],
    ['not-found', 'Not found'],
  ]
  for (const size of [widths[0]!, widths[2]!]) {
    for (const [name, title] of topLevel) {
      test(`${name} has a page header and no breadcrumb@${size.width}`, async ({ page, baseURL }) => {
        const route = routes.find((r) => r.name === name)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize(size)
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        if (route.features) await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json: { features: route.features } }))
        await page.goto(route.path)
        await route.ready(page)
        await expect(page.locator('main h1[data-slot=title]')).toHaveText(title)
        await expect(page.getByRole('navigation', { name: 'breadcrumb' })).toHaveCount(0)
        expect(problems.csp, 'CSP violations').toEqual([])
        expect(problems.pageErrors, 'uncaught errors').toEqual([])
      })
    }

    test(`nested pages show one breadcrumb@${size.width}`, async ({ page, baseURL }) => {
      const phone = size.width < 760
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      const milestone = routes.find((r) => r.name === 'stream-milestone-issues')!
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      // The plan page needs the plans feature; its plan has no fixture,
      // the breadcrumb comes from the route alone.
      await mockAPI(page, { ...milestone, features: [...features.features, { name: 'plans' }] }, problems)
      await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json: { features: [...features.features, { name: 'plans' }] } }))
      const crumb = page.getByRole('navigation', { name: 'breadcrumb' })

      await page.goto(milestone.path)
      await milestone.ready(page)
      await expect(crumb).toHaveCount(1)
      // The milestone states its status once, as the header's eyebrow
      // (decision 4, D627-P2): no badge row on the Issues tab repeats it.
      await expect(page.locator('main [data-stream-head] [data-slot=headline]')).toHaveText('Autopilot paused')
      // The issue table's Paused column (paused time) is not a status.
      const statusText = page.locator('main').getByText(/^(autopilot )?paused$/i).and(page.locator(':not([role=columnheader])'))
      await expect(statusText).toHaveCount(1)
      await expect(page.locator('main [data-milestone-summary]')).toBeVisible()
      await expect(page.locator('main [data-milestone-summary]')).not.toContainText(/paused/i)
      // It links to the project; on a phone that middle crumb is hidden and
      // the trail is Overview › milestone, on one line.
      const projectLink = crumb.locator('a[href="/projects/team-a/shop"]')
      await expect(projectLink).toHaveText('shop')
      if (phone) await expect(projectLink).toBeHidden()
      else await expect(projectLink).toBeVisible()
      await expect(crumb.getByRole('link', { name: 'Overview' })).toBeVisible()
      await expect(crumb.locator('[aria-current=page]')).toHaveCount(1)
      await expect(crumb.locator('[aria-current=page]')).toBeVisible()
      if (phone) expect((await crumb.boundingBox())!.height, 'one line').toBeLessThan(32)

      const task = routes.find((r) => r.name === 'task')!
      await page.goto(task.path)
      await task.ready(page)
      await expect(crumb).toHaveCount(1)
      await expect(crumb.getByRole('link', { name: 'Overview' })).toHaveAttribute('href', '/')

      await page.goto('/projects/team-a/shop/plans/plan-guest')
      await expect(crumb).toHaveCount(1)
      await expect(crumb.getByRole('link', { name: 'Plans' })).toHaveAttribute('href', '/plans')
      await expect(crumb.getByRole('link', { name: 'Plans' })).toBeVisible()
      const planProject = crumb.locator('a[href="/projects/team-a/shop?tab=plans"]')
      await expect(planProject).toHaveText('shop')
      if (phone) await expect(planProject).toBeHidden()
      else await expect(planProject).toBeVisible()
      await expect(crumb.locator('[aria-current=page]')).toHaveText('plan-guest')
      await expect(crumb.locator('[aria-current=page]')).toBeVisible()
      if (phone) expect((await crumb.boundingBox())!.height, 'one line').toBeLessThan(32)
      expect(problems.csp, 'CSP violations').toEqual([])
    })
  }
})

// A 401 signs in again by itself, once, back to the same route; a recent
// attempt or a failed login shows the sign-in page instead.
test.describe('sign in again', () => {
  const path = '/projects/team-a/shop?view=issues'

  // open loads the page with /me answering 401 and a stand-in for the
  // provider at /oauth2/login; logins counts the visits there.
  async function open(page: Page, baseURL: string | undefined, to: string) {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const seen = { logins: 0 }
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, { name: 'sign-in-again', path: to, ready: async () => {} }, problems)
    await page.route('**/api/v1/me', (r) => r.fulfill({ status: 401, json: { error: 'login required' } }))
    await page.route(
      (u) => u.pathname === '/oauth2/login',
      (r) => {
        seen.logins++
        return r.fulfill({ contentType: 'text/html', body: '<p>The provider</p>' })
      },
    )
    await page.goto(to)
    return { problems, seen }
  }

  test('a 401 goes to the login with the current route@1280', journeyAt(1280), async ({ page, baseURL }) => {
    const { problems, seen } = await open(page, baseURL, path)
    await page.waitForURL((u) => u.pathname === '/oauth2/login')
    expect(new URL(page.url()).searchParams.get('return')).toBe(path)
    await expect(page.getByText('The provider')).toBeVisible()
    await page.waitForLoadState('networkidle')
    expect(seen.logins, 'one automatic sign-in').toBe(1)
    expect(problems.pageErrors).toEqual([])
  })

  test('a second 401 within 60s shows the sign-in page@1280', async ({ page, baseURL }) => {
    await freshSignInMarker(page)
    const { problems, seen } = await open(page, baseURL, path)
    await expect(page.getByRole('link', { name: 'Sign in with SSO' })).toBeVisible()
    expect(new URL(page.url()).pathname).toBe('/projects/team-a/shop')
    expect(seen.logins).toBe(0)
    expect(problems.pageErrors).toEqual([])
  })

  test('a failed login shows its error, no automatic sign-in@1280', async ({ page, baseURL }) => {
    const { problems, seen } = await open(page, baseURL, '/?login_error=refused')
    await expect(page.getByText('The identity provider refused the login.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Sign in with SSO' })).toBeVisible()
    expect(new URL(page.url()).pathname).toBe('/')
    expect(seen.logins).toBe(0)
    expect(problems.pageErrors).toEqual([])
  })

  // Unsent text survives the automatic sign-in (src/signInDraft.ts): the
  // event stream waits until the login expires and then answers 401, the
  // provider's stand-in sends the browser straight back to the route.
  for (const c of [
    { route: 'stream-milestone-pilot', composer: '.composer.chat', text: 'Half a thought for the pilot' },
  ]) {
    test(`unsent text in ${c.composer} survives the sign-in@1280`, journeyAt(1280), async ({ page, baseURL }) => {
      const route = [...routes, pilotRoute].find((r) => r.name === c.route)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      const seen = { logins: 0, back: '' }
      let phase: 'signed-in' | 'expired' | 'back' = 'signed-in'
      let expire!: () => void
      const expired = new Promise<void>((resolve) => (expire = resolve))
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.route('**/api/v1/**', async (r) => {
        if (phase === 'signed-in' && new URL(r.request().url()).pathname === '/api/v1/events') await expired
        if (phase === 'expired') return r.fulfill({ status: 401, json: { error: 'login required' } })
        return r.fallback()
      })
      await page.route(
        (u) => u.pathname === '/oauth2/login',
        (r) => {
          seen.logins++
          seen.back = new URL(r.request().url()).searchParams.get('return') ?? ''
          phase = 'back'
          return r.fulfill({ status: 302, headers: { location: seen.back } })
        },
      )
      await page.goto(route.path)
      await route.ready(page)

      const text = page.locator(c.composer).locator('textarea')
      await expect(text).toBeEnabled()
      await text.fill(c.text)
      phase = 'expired'
      expire()

      await expect.poll(() => seen.logins, 'one automatic sign-in').toBe(1)
      expect(seen.back).toBe(route.path)
      await page.waitForURL((u) => u.pathname + u.search === route.path)
      await route.ready(page)
      await expect(text).toHaveValue(c.text)
      const kept = await page.evaluate(() => Object.keys(sessionStorage).filter((k) => k.startsWith('desk-sign-in-draft:')))
      expect(kept, 'the kept copy is gone').toEqual([])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The old redirects are gone: their paths are Not found.
for (const path of ['/everything', '/projects/acme/shop/board', '/projects/acme/shop/milestones/3/detail']) {
  test(`old path ${path} renders Not found`, async ({ page, baseURL }) => {
    const origin = new URL(baseURL ?? '').origin
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await watch(page, origin, problems)
    await mockAPI(page, { name: 'not-found', path, ready: async () => {} }, problems)
    await page.goto(path)
    await expect(page.getByRole('heading', { name: 'Not found' })).toBeVisible()
  })
}

// The theme in the account menu at the bottom of the rail
// (src/colorScheme.ts, accountMenu.ts): Auto follows the system live, Light
// and Dark hold over a reload and ignore the system, Auto follows it again;
// the checked item is the stored choice. Only .dark on <html> changes, so
// the CSP is the same.
test('theme: auto follows the system, a choice holds over a reload@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'overview')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)

  const html = page.locator('html')
  const bodyBackground = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor)
  const stored = () => page.evaluate(() => localStorage.getItem('desk.theme'))
  const tab = (name: 'Light' | 'Dark' | 'Auto') => themeChoice(page, name)
  const csp = async () => problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))

  // A fresh browser: Auto, following the system live.
  expect(await stored()).toBeNull()
  await expect(await tab('Auto')).toHaveAttribute('aria-checked', 'true')
  await expect(await tab('Dark')).toHaveAttribute('aria-checked', 'false')
  await expect(html).not.toHaveClass(/\bdark\b/)
  expect(await bodyBackground(), '--bg light').toBe('rgb(255, 255, 255)')
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(html).toHaveClass(/\bdark\b/)
  expect(await bodyBackground(), '--bg dark').toBe('rgb(28, 28, 28)')
  await page.emulateMedia({ colorScheme: 'light' })
  await expect(html).not.toHaveClass(/\bdark\b/)

  // The menu fits the viewport, labels uncut.
  const fit = await (await openAccountMenu(page)).evaluate((e) => {
    const r = e.getBoundingClientRect()
    const cut = [...e.querySelectorAll<HTMLElement>('[role=menuitemcheckbox] span')].filter((s) => s.scrollWidth > s.clientWidth).length
    return { inside: r.left >= 0 && r.top >= 0 && r.right <= innerWidth && r.bottom <= innerHeight, cut }
  })
  expect(fit).toEqual({ inside: true, cut: 0 })

  // Dark holds over a reload and ignores a light system; the menu stays
  // open with Dark checked.
  await (await tab('Dark')).click()
  await expect(html).toHaveClass(/\bdark\b/)
  await expect(await tab('Dark')).toHaveAttribute('aria-checked', 'true')
  await expect(await tab('Auto')).toHaveAttribute('aria-checked', 'false')
  expect(await stored()).toBe('dark')
  await csp()
  await page.reload()
  await route.ready(page)
  await expect(html).toHaveClass(/\bdark\b/)
  await expect(await tab('Dark')).toHaveAttribute('aria-checked', 'true')
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.emulateMedia({ colorScheme: 'light' })
  await expect(html).toHaveClass(/\bdark\b/)

  // Light holds against a dark system.
  await page.emulateMedia({ colorScheme: 'dark' })
  await (await tab('Light')).click()
  await expect(html).not.toHaveClass(/\bdark\b/)
  await csp()
  await page.reload()
  await route.ready(page)
  await expect(html).not.toHaveClass(/\bdark\b/)
  expect(await bodyBackground(), '--bg light under a dark system').toBe('rgb(255, 255, 255)')

  // Auto follows the system again, at once.
  await (await tab('Auto')).click()
  await expect(html).toHaveClass(/\bdark\b/)
  expect(await stored()).toBe('auto')
  await page.emulateMedia({ colorScheme: 'light' })
  await expect(html).not.toHaveClass(/\bdark\b/)

  await csp()
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// On a phone the account button is at the bottom of the rail sheet: its
// menu opens above the sheet, fits the screen, its items are 44 px high,
// and a choice there holds over a reload.
test('theme in the rail sheet@375', async ({ page, baseURL }, testInfo) => {
  const route = routes.find((r) => r.name === 'overview')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)

  await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
  const sheet = page.getByRole('dialog')
  await expect(sheet).toBeVisible()
  await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
  await sheet.locator('[data-account-button]').scrollIntoViewIfNeeded()
  const menu = await openAccountMenu(page)
  const fit = await menu.evaluate((e) => {
    const r = e.getBoundingClientRect()
    const items = [...e.querySelectorAll<HTMLElement>('[role=menuitemcheckbox], [role=menuitem]')]
    return {
      inside: r.left >= 0 && r.right <= innerWidth && r.top >= 0 && r.bottom <= innerHeight,
      low: items.filter((t) => t.getBoundingClientRect().height < 44).length,
      cut: [...e.querySelectorAll<HTMLElement>('[role=menuitemcheckbox] span')].filter((s) => s.scrollWidth > s.clientWidth).length,
    }
  })
  expect(fit).toEqual({ inside: true, low: 0, cut: 0 })
  const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'account-menu-sheet@375.png')
  await page.screenshot({ path: shot })
  await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

  await menu.getByRole('menuitemcheckbox', { name: 'Dark' }).click()
  await expect(page.locator('html')).toHaveClass(/\bdark\b/)
  await page.reload()
  await route.ready(page)
  await expect(page.locator('html')).toHaveClass(/\bdark\b/)

  problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The event stream ends at the session's expiry and reconnects at once
// (src/live.ts): a reconnect within 5s keeps Live, a longer outage shows
// Offline and announces it once, assertively. A scripted EventSource stands in for the server's stream: the
// first opens and ends, the second opens and stays (or never opens).
for (const reopens of [true, false]) {
  test(`event stream ${reopens ? 'reopens quietly' : 'down shows Offline'}@1280`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'overview')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await recordAnnouncements(page)
    // Only the rail reads the project sets: how often it was loaded.
    let railLoads = 0
    page.on('request', (r) => {
      if (new URL(r.url()).pathname === '/api/v1/projectsets') railLoads++
    })
    await page.addInitScript((reopens) => {
      const w = window as unknown as { __streams: number; EventSource: unknown }
      w.__streams = 0
      class FakeEventSource extends EventTarget {
        static CONNECTING = 0
        static OPEN = 1
        static CLOSED = 2
        readyState = 0
        constructor() {
          super()
          const n = ++w.__streams
          if (n > 1 && !reopens) return
          setTimeout(() => {
            this.readyState = 1
            this.dispatchEvent(new Event('open'))
          }, 50)
          // The server closes with a retry hint: the browser would retry.
          if (n === 1)
            setTimeout(() => {
              this.readyState = 0
              this.dispatchEvent(new Event('error'))
            }, 1000)
        }
        close() {
          this.readyState = 2
        }
      }
      w.EventSource = FakeEventSource
    }, reopens)
    await page.goto(route.path)
    await route.ready(page)

    const indicator = page.locator('[data-account-button]:visible')
    await expect(indicator).toHaveAttribute('data-live', 'Live')
    // The first opening does not load the rail again; the reconnect does.
    await page.waitForTimeout(600)
    expect(railLoads, 'rail loads after the first opening').toBe(1)
    await expect.poll(() => page.evaluate(() => (window as unknown as { __streams: number }).__streams)).toBe(2)
    if (reopens) await expect.poll(() => railLoads, { message: 'rail loads after the reconnect' }).toBe(2)
    if (reopens) {
      for (let i = 0; i < 28; i++) {
        expect(await indicator.getAttribute('data-live'), `Live after ${i * 250}ms`).toBe('Live')
        await page.waitForTimeout(250)
      }
    } else {
      await page.waitForTimeout(3500)
      await expect(indicator).toHaveAttribute('data-live', 'Live')
      await expect(indicator).toHaveAttribute('data-live', 'Offline', { timeout: 5000 })
      await expect.poll(() => said(page)).toEqual(['assertive: Offline'])
      await page.waitForTimeout(1000)
    }
    expect(await said(page), 'announcements').toEqual(reopens ? [] : ['assertive: Offline'])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

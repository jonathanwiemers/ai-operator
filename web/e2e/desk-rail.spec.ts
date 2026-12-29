// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): the login lifetime and about
// lines, the search palette and project sets in the rail.
// Shared routes and helpers are in e2e/desk.ts.
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { journeyAt } from './journey'
import { now } from './fixtures'
import { withSet, withSetProjects } from './fixtures/rail'
import { projectStates, stateProjects } from './fixtures/projectStates'
import { openAccountMenu } from './account'
import { a11yViolations, routes, type Problems, mockAPI, watch } from './desk'

// The account menu says how long the login lasts (RailNav.vue,
// loginLasts): renewing, fixed, and nothing without idleUntil. At 375 px
// (the menu opened from the rail sheet) the line wraps on the screen, in
// both color schemes.
test.describe('login lifetime line', () => {
  const start = routes.find((r) => r.name === 'stream-project-cockpit')!
  const variants = [
    { name: 'renewing', me: { renewing: true, idleUntil: '2030-01-08T09:00:00Z' }, text: /^Signed in until .*\d.* unless you are away longer$/ },
    { name: 'fixed', me: { renewing: false, idleUntil: '2030-01-08T09:00:00Z' }, text: /^Signed in until .*\d/ },
    { name: 'none', me: { renewing: false, idleUntil: null }, text: null },
  ]
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const v of variants) {
      test(`${v.name} in ${colorScheme}@375`, async ({ page, baseURL }, testInfo) => {
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.emulateMedia({ colorScheme })
        await page.setViewportSize({ width: 375, height: 812 })
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, start, problems)
        await page.route('**/api/v1/me', (r) => r.fulfill({ status: 200, json: { username: 'jo', roles: ['owner'], authMode: 'oidc', ...v.me } }))
        await page.goto(start.path)
        await start.ready(page)
        await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
        const sheet = page.getByRole('dialog')
        await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
        const line = (await openAccountMenu(page)).locator('[data-login-lasts]')
        if (v.text) {
          await expect(line).toHaveText(v.text)
          await line.scrollIntoViewIfNeeded()
          const box = (await line.boundingBox())!
          expect(box.x + box.width, 'inside the viewport').toBeLessThanOrEqual(375)
          const shot = join(testInfo.project.outputDir, '..', 'screenshots', `login-lasts-${v.name}-${colorScheme}@375.png`)
          await page.screenshot({ path: shot })
          await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
        } else {
          await expect(line).toHaveCount(0)
        }
        expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
      })
    }
  }
})

// The account menu says which release runs and whether a newer one is on its
// way (RailNav.vue, aboutLine). At 375 px it opens from the rail sheet.
test.describe('about line', () => {
  const start = routes.find((r) => r.name === 'stream-project-cockpit')!
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`version and update note in ${colorScheme}@375`, async ({ page, baseURL }) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.emulateMedia({ colorScheme })
      await page.setViewportSize({ width: 375, height: 812 })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      await page.goto(start.path)
      await start.ready(page)
      await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
      const sheet = page.getByRole('dialog')
      await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
      const menu = await openAccountMenu(page)
      await expect(menu.locator('[data-about-version]')).toHaveText('ai-operator 2026.11.3')
      const note = menu.locator('[data-about-note]')
      await expect(note).toHaveText('Update to 2026.11.4 rolling out')
      await note.scrollIntoViewIfNeeded()
      const box = (await note.boundingBox())!
      expect(box.x + box.width, 'inside the viewport').toBeLessThanOrEqual(375)
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    })
  }
})

// The ⌘K palette (SearchPalette.vue): Ctrl+K opens it from any page, also
// inside a text field, the keyboard alone picks an item, Escape and back
// close it. Projects and milestones are filtered here, issues and merge
// requests come from GET /search.
test.describe('search palette', () => {
  const start = routes.find((r) => r.name === 'stream-project-cockpit')!
  const placeholder = 'Search projects, milestones, issues, !MR'

  // No fixed clock: Vue skips a handler attached at the event's own
  // Date.now(), which a frozen clock makes equal (see the rail sheet).
  async function open(page: Page, baseURL: string | undefined, width: number): Promise<Problems> {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height: width === 375 ? 812 : 800 })
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, start, problems)
    await page.goto(start.path)
    await start.ready(page)
    await page.keyboard.press('Control+K')
    await expect(page.getByPlaceholder(placeholder)).toBeFocused()
    return problems
  }

  async function noProblems(page: Page, problems: Problems): Promise<void> {
    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  }

  // The visible buttons: rail header on desktop, top bar on phones.
  for (const [width, name] of [[1280, /^Search \(/], [375, 'Search']] as const) {
    test(`the search button opens the palette@${width}`, journeyAt(width), async ({ page, baseURL }) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width, height: width === 375 ? 812 : 800 })
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      await page.goto(start.path)
      await start.ready(page)
      const button = page.getByRole('button', { name })
      await button.focus()
      await page.keyboard.press('Enter')
      await expect(page.getByRole('dialog')).toBeVisible()
      await expect(page.getByPlaceholder(placeholder)).toBeFocused()
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
      // Escape closes it and the focus is back on the button (Decision 6).
      await page.keyboard.press('Escape')
      await expect(page.getByRole('dialog')).toBeHidden()
      await expect(button).toBeFocused()
      await noProblems(page, problems)
    })
  }

  // Hints are UTooltip, not title (decision 7): they show on focus too.
  test('the search button shows its hint on focus@1280', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 1280, height: 800 })
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, start, problems)
    await page.goto(start.path)
    await start.ready(page)
    await page.getByRole('button', { name: /^Search \(/ }).focus()
    await expect(page.getByRole('tooltip')).toHaveText(/^Search \(/)
    await noProblems(page, problems)
  })

  const picks = [
    { what: 'a milestone', type: 'captures', option: /^%14 Payment providers/, url: /\/projects\/team-a\/shop\/milestones\/14$/ },
    { what: 'a merge request', type: '!298', option: /^#281 Support refunds/, url: /\/projects\/team-a\/shop\/tasks\/shop-281-implement$/ },
  ]
  for (const width of [375, 1280]) {
    for (const p of picks) {
      test(`the keyboard opens ${p.what}@${width}`, async ({ page, baseURL }) => {
        const problems = await open(page, baseURL, width)
        await page.keyboard.type(p.type)
        const options = page.getByRole('dialog').getByRole('option')
        await expect(options).toHaveCount(1)
        await expect(options.first()).toHaveText(p.option)
        await page.keyboard.press('ArrowDown')
        await page.keyboard.press('Enter')
        await expect(page).toHaveURL(p.url)
        await expect(page.getByRole('dialog')).toBeHidden()
        await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the entry is gone').toBeUndefined()
        // The route focus wins over the focus return (Decisions 4 and 6):
        // the h1 keeps it once the palette has gone.
        const h1 = page.locator('main h1')
        await expect(h1).toBeFocused({ timeout: 5000 })
        await page.waitForTimeout(500)
        await expect(h1).toBeFocused()
        await noProblems(page, problems)
      })
    }
  }

  const closes: { how: string; close: (page: Page) => Promise<void> }[] = [
    { how: 'Escape', close: (page) => page.keyboard.press('Escape') },
    { how: 'back', close: (page) => page.evaluate(() => history.back()) },
    { how: 'Control+K in its input', close: (page) => page.keyboard.press('Control+K') },
  ]
  for (const { how, close } of closes) {
    test(`closes by ${how} and keeps the route@1280`, async ({ page, baseURL }) => {
      const problems = await open(page, baseURL, 1280)
      const url = page.url()
      await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the palette pushed its entry').toBeDefined()
      await close(page)
      await expect(page.getByRole('dialog')).toBeHidden()
      await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the entry is gone').toBeUndefined()
      expect(page.url(), 'the URL is unchanged').toBe(url)
      await noProblems(page, problems)
    })
  }

  for (const colorScheme of ['light', 'dark'] as const) {
    test(`full screen on a phone in ${colorScheme}@375`, async ({ page, baseURL }, testInfo) => {
      await page.emulateMedia({ colorScheme })
      const problems = await open(page, baseURL, 375)
      await page.keyboard.type('shop')
      const dialog = page.getByRole('dialog')
      await expect(dialog.getByRole('option').first()).toHaveText(/^shop/)
      await dialog.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
      const box = (await dialog.boundingBox())!
      expect([box.x, box.y, box.width, box.height]).toEqual([0, 0, 375, 812])
      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `search-palette-${colorScheme}@375.png`)
      await page.screenshot({ path: shot })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
      await noProblems(page, problems)
    })
  }
})

// Set children grouped under their set in the rail (R8, src/projectSets.ts):
// explicit projects first, then the set's header with its counts and last
// discovery, then its three children. Screenshots light, dark and 375 px.
test.describe('project sets in the rail', () => {
  const start = routes.find((r) => r.name === 'overview')!
  const cases = [
    { id: 'light@1280', size: { width: 1280, height: 800 }, colorScheme: 'light' as const },
    { id: 'dark@1280', size: { width: 1280, height: 800 }, colorScheme: 'dark' as const },
    { id: 'light@375', size: { width: 375, height: 812 }, colorScheme: 'light' as const },
  ]
  for (const c of cases) {
    test(`groups the children under their set ${c.id}`, async ({ page, baseURL }, testInfo) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(c.size)
      await page.emulateMedia({ colorScheme: c.colorScheme })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      // Registered last, so they answer before the fixtures.
      await page.route((u) => u.pathname === '/api/v1/projects', (r) => r.fulfill({ status: 200, json: withSetProjects }))
      await page.route((u) => u.pathname === '/api/v1/projectsets', (r) => r.fulfill({ status: 200, json: withSet }))
      await page.goto(start.path)
      await start.ready(page)

      let rail = page.locator('.rail')
      if (c.size.width < 760) {
        await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
        rail = page.getByRole('dialog')
        await expect(rail).toBeVisible()
        await rail.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
      }
      // The set is closed outside its children; its header opens it.
      const head = rail.locator('[data-rail-set]')
      await expect(head).toHaveCount(1)
      const trigger = rail.getByRole('button', { name: /^team-a-group/ })
      await expect(trigger).toHaveAttribute('aria-expanded', 'false')
      await expect(rail.getByRole('link', { name: /^docs/ })).toHaveCount(0)
      await trigger.click()
      await expect(trigger).toHaveAttribute('aria-expanded', 'true')
      await expect(head).toContainText('team-a-group')
      await expect(head.locator('[data-set-counts]')).toHaveText('3 active · 12 dormant · 2 excluded · 1 explicit')
      await expect(head).toContainText('discovered')

      // The header is a button, which centres text by default: both lines
      // start on the left, after the icon, with the gap of a project row.
      expect(await head.evaluate((e) => getComputedStyle(e).textAlign)).toMatch(/^(start|left)$/)
      const geo = await rail.evaluate((root) => {
        const textLeft = (el: Element) => {
          const r = document.createRange()
          r.selectNodeContents(el)
          return Math.min(...Array.from(r.getClientRects()).map((x) => x.left))
        }
        const iconRight = (host: Element) => {
          const i = host.querySelector('[data-slot="linkLeadingIcon"]') ?? host.querySelector('svg')
          return i!.getBoundingClientRect().right
        }
        const h = root.querySelector('[data-rail-set]')!
        const btn = h.closest('button')!
        const [name, sub] = Array.from(h.children) as [Element, Element]
        const row = root.querySelector('a[href="/projects/team-a/shop"]')!
        const rowName = row.querySelector('[data-slot="linkLabel"]') ?? row
        return {
          nameLeft: textLeft(name),
          subLeft: textLeft(sub),
          setGap: textLeft(name) - iconRight(btn),
          rowGap: textLeft(rowName) - iconRight(row),
          height: btn.getBoundingClientRect().height,
        }
      })
      expect(Math.abs(geo.nameLeft - geo.subLeft)).toBeLessThanOrEqual(1)
      expect(Math.abs(geo.setGap - geo.rowGap)).toBeLessThanOrEqual(1)
      if (c.size.width < 760) expect(geo.height).toBeGreaterThanOrEqual(44)

      // The order: explicit projects, the header, the children running
      // first, then by last activity, the one that never ran last.
      const order = await rail
        .locator('nav')
        .locator('[data-rail-set], a[href^="/projects/"]')
        .evaluateAll((els) => els.map((e) => (e.hasAttribute('data-rail-set') ? 'set' : e.getAttribute('href'))))
      expect(order).toEqual([
        '/projects/team-a/shop',
        '/projects/team-b/a-project-with-a-rather-long-name.example',
        'set',
        '/projects/team-a/tools-pnpm',
        '/projects/team-a/infra-cluster',
        '/projects/team-a/docs',
      ])
      if (c.size.width < 760) {
        expect(await rail.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0)
      }

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `rail-sets-${c.id}.png`)
      await page.screenshot({ path: shot })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // A set opens by itself on a child's page, also after a reload, when the
  // projects arrive after the menu (src/railItems.ts, openSets). The child's
  // own page has no fixtures: only CSP and page errors count here.
  test('a set is open on the page of a child@1280', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, start, problems)
    await page.route((u) => u.pathname === '/api/v1/projects', (r) => r.fulfill({ status: 200, json: withSetProjects }))
    await page.route((u) => u.pathname === '/api/v1/projectsets', (r) => r.fulfill({ status: 200, json: withSet }))
    await page.goto(start.path)
    await start.ready(page)

    const rail = page.locator('.rail')
    const trigger = rail.getByRole('button', { name: /^team-a-group/ })
    await trigger.click()
    await rail.getByRole('link', { name: /^docs/ }).click()
    await expect(page).toHaveURL(/\/projects\/team-a\/docs$/)
    await expect(rail.getByRole('link', { name: /^docs/ })).toHaveAttribute('aria-current', 'page')

    await page.reload()
    await expect(trigger).toHaveAttribute('aria-expanded', 'true')
    await expect(rail.getByRole('link', { name: /^docs/ })).toHaveAttribute('aria-current', 'page')
    await expect(rail.getByRole('link', { name: /^shop/ })).not.toHaveAttribute('aria-current', 'page')
    expect({ csp: problems.csp, pageErrors: problems.pageErrors, otherOrigin: problems.otherOrigin }).toEqual({ csp: [], pageErrors: [], otherOrigin: [] })
  })
})

// Acceptance 7 of docs/specs/slow-or-hung-commands.spec.md: the sidebar alone
// tells what each project does, on which issue and for how long.
test.describe('project states in the rail', () => {
  const start = routes.find((r) => r.name === 'stream-project-cockpit')!
  for (const width of [1280, 375]) {
    for (const colorScheme of ['light', 'dark'] as const) {
      test(`one project in each state in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize({ width, height: 900 })
        await page.emulateMedia({ colorScheme })
        await page.clock.install({ time: now })
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, start, problems)
        let loads = 0
        await page.route((u) => u.pathname === '/api/v1/projects', (r) => {
          loads++
          return r.fulfill({ status: 200, json: stateProjects })
        })
        await page.goto(start.path)
        await start.ready(page)
        let rail = page.locator('.rail')
        if (width < 760) {
          await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
          rail = page.getByRole('dialog')
          await expect(rail).toBeVisible()
        }
        const row = (name: string) => rail.locator(`a[href="/projects/team-a/${name}"]`)
        for (const p of projectStates) await expect(row(p.name).locator('[data-rail-line="state"]')).toHaveText(p.line)
        await expect(row('builds').locator('[data-rail-line="milestone"]')).toHaveText('4 of 9 merged · 3 next')
        await expect(row('rests').locator('[data-rail-line="milestone"]')).toHaveCount(0)
        // The whole line can be read: it wraps.
        const cut = await rail.locator('[data-rail-line]').evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth).map((e) => e.textContent))
        expect(cut).toEqual([])
        expect(await a11yViolations(page, ['[data-rail-line]'])).toEqual([])

        // Times count up without a request.
        const before = loads
        await page.clock.runFor(61_000)
        await expect(row('builds').locator('[data-rail-line="state"]')).toHaveText('Working on #34 for 1h 53m')
        expect(loads).toBe(before)
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }
})

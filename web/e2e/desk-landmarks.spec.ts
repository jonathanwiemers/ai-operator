// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): landmarks, route focus and
// reduced motion.
// Shared routes and helpers are in e2e/desk.ts.
import { expect, test, type Page } from '@playwright/test'
import { journeyAt } from './journey'
import { now } from './fixtures'
import { inbox } from './fixtures/rail'
import { type Route, projectMilestonesReady, milestoneReady, routes, type Problems, mockAPI, watch } from './desk'

// Landmarks, the skip link, focus on the new page's h1 and the tab title
// (R2, Decisions 3 and 4 of docs/specs/desk-accessible.spec.md).
test.describe('landmarks and route focus', () => {
  const overview = routes.find((r) => r.name === 'overview')!
  const metrics = routes.find((r) => r.name === 'metrics')!
  const project = routes.find((r) => r.name === 'stream-project-cockpit')!
  const milestone = routes.find((r) => r.name === 'stream-milestone-issues')!
  const sizes = [
    { width: 375, height: 812 },
    { width: 1280, height: 800 },
  ]

  async function load(page: Page, baseURL: string | undefined, route: Route, size: { width: number; height: number }) {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)
    return problems
  }

  // Two frames: whatever useRouteFocus would do after a navigation is done.
  const frames = (page: Page) =>
    page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))

  // The h1 has focus and names the tab, after the Inbox count.
  async function landedOn(page: Page) {
    const h1 = page.locator('main h1')
    await expect(h1).toBeFocused()
    const text = await h1.evaluate((e) => e.textContent!.replace(/\s+/g, ' ').trim())
    expect(text).not.toBe('')
    await expect(page).toHaveTitle(`(${inbox.items.length}) ${text} · Desk`)
  }

  for (const size of sizes) {
    test(`the first Tab focuses Skip to content, Enter moves to main@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, overview, size)
      const url = page.url()
      await page.keyboard.press('Tab')
      const skip = page.getByRole('link', { name: 'Skip to content' })
      await expect(skip).toBeFocused()
      expect((await skip.boundingBox())!.height, 'shown while focused').toBeGreaterThanOrEqual(44)
      await page.keyboard.press('Enter')
      await expect(page.locator('main')).toBeFocused()
      expect(page.url(), 'no hash, no navigation').toBe(url)
      await expect(page.locator('#main')).toHaveCount(1)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`a tab switch keeps focus on the tab@${size.width}`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, milestone, size)
      const tab = page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link', { name: 'Metrics' })
      await tab.focus()
      await page.keyboard.press('Enter')
      await expect(page).toHaveURL(/\?tab=metrics$/)
      await expect(page.locator('main').getByText(milestoneReady.metrics).first()).toBeVisible()
      await frames(page)
      await expect(tab).toBeFocused()
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  test('a sidebar link lands on the new page h1@1280', async ({ page, baseURL }) => {
    const problems = await load(page, baseURL, overview, { width: 1280, height: 800 })
    await expect(page).toHaveTitle(/^\(\d+\) .+ · Desk$/)
    await page.locator('.rail').getByRole('link', { name: /^shop/ }).click()
    // No ?tab=: the project's first tab, Milestones.
    await expect(page).toHaveURL(/\/projects\/team-a\/shop$/)
    await projectMilestonesReady(page)
    await landedOn(page)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('a bottom bar link lands on the new page h1@375', async ({ page, baseURL }) => {
    const problems = await load(page, baseURL, overview, { width: 375, height: 812 })
    await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Metrics' }).click()
    await expect(page).toHaveURL(/\/metrics$/)
    await expect(page.locator('main').getByText('Time per 100 merged lines').first()).toBeVisible()
    await landedOn(page)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  for (const route of [project, milestone, metrics]) {
    test(`landmarks on ${route.name}@1280`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, route, { width: 1280, height: 800 })
      await expect(page.getByRole('navigation', { name: 'Main', exact: true })).toBeVisible()
      await expect(page.getByRole('main')).toHaveCount(1)
      await expect(page.getByRole('banner'), 'no top bar at desktop width').toHaveCount(0)
      await expect(page.getByRole('navigation', { name: 'Sections' })).toHaveCount(0)
      // A column on the project page; the milestone route is its Issues
      // tab, whose table takes the full width, so its panel is a sheet
      // (ContextLayout; the Cockpit's column: e2e/milestone-panel.spec.ts).
      await expect(page.getByRole('complementary', { name: 'Now & next', exact: true })).toHaveCount(route === project ? 1 : 0)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`landmarks on ${route.name}@375`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, route, { width: 375, height: 812 })
      await expect(page.getByRole('banner')).toHaveCount(1)
      await expect(page.getByRole('navigation', { name: 'Sections' })).toBeVisible()
      await expect(page.getByRole('main')).toHaveCount(1)
      await expect(page.getByRole('navigation', { name: 'Main', exact: true }), 'in the closed rail sheet').toHaveCount(0)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // The Now strip (#821) opens it, named "Now & next: <counts>".
  test('the milestone page panel sheet is the Now & next landmark@760', async ({ page, baseURL }) => {
    const problems = await load(page, baseURL, milestone, { width: 760, height: 1024 })
    await expect(page.getByRole('complementary', { name: 'Now & next' }), 'closed').toHaveCount(0)
    await page.locator('main').getByRole('button', { name: /^Now & next: / }).click()
    const sheet = page.getByRole('dialog', { name: 'Now & next' })
    await expect(sheet.getByRole('complementary', { name: 'Now & next' })).toBeVisible()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // The focus ring (Decision 6): Nuxt UI's controls draw theirs in --focus,
  // not in a tint of their own colour. Focus moved by script after a Tab
  // counts as keyboard focus, so :focus-visible matches.
  test('Nuxt UI controls show the --focus ring@1280', async ({ page, baseURL }) => {
    const problems = await load(page, baseURL, routes.find((r) => r.name === 'research-new')!, { width: 1280, height: 800 })
    const main = page.locator('main')
    const focus = await page.evaluate(() => {
      const probe = document.body.appendChild(document.createElement('span'))
      probe.style.color = 'var(--focus)'
      const c = getComputedStyle(probe).color
      probe.remove()
      return c
    })
    const controls = [
      { name: 'UButton', control: page.locator('.rail').getByRole('button', { name: /^Search/ }) },
      { name: 'UInput', control: main.getByRole('textbox', { name: 'Topics' }) },
      { name: 'UTextarea', control: main.getByRole('textbox', { name: 'Question' }) },
      { name: 'USelect', control: main.getByRole('combobox', { name: 'View' }) },
    ]
    for (const { name, control } of controls) {
      await page.keyboard.press('Tab')
      await control.focus()
      // After the colour transition: during it the colour is a mix.
      const ring = await control.evaluate(async (e) => {
        await Promise.all(e.getAnimations().map((a) => a.finished))
        const s = getComputedStyle(e)
        return { visible: e.matches(':focus-visible'), color: s.outlineColor, style: s.outlineStyle, width: parseFloat(s.outlineWidth) }
      })
      expect(ring, `${name} ring`).toEqual({ visible: true, color: focus, style: 'solid', width: expect.any(Number) })
      expect(ring.width, `${name} ring width`).toBeGreaterThanOrEqual(2)
    }
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // A dialog opened by v-model (Restart run): Escape closes it, the focus
  // goes back to its opener, and the history entry it pushed is gone.
  for (const size of sizes) {
    test(`a dialog closed by Escape gives the focus back to its opener@${size.width}`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, routes.find((r) => r.name === 'task')!, size)
      // By attribute: the open dialog hides the page from the accessibility tree.
      const opener = page.locator('main [data-restart-run]')
      await opener.focus()
      await page.keyboard.press('Enter')
      const dialog = page.getByRole('dialog', { name: 'Restart the run?' })
      await expect(dialog).toBeVisible()
      await expect(opener, 'the dialog has the focus').not.toBeFocused()
      await page.keyboard.press('Escape')
      await expect(dialog).toBeHidden()
      await expect(opener).toBeFocused()
      await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the entry is gone').toBeUndefined()
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// Reduced motion (Decision 10): with the system setting on, a sheet opens
// without a transition or a running animation, and still closes and
// unmounts (Reka's Presence waits for animationend, which a 0s animation
// fires).
test.describe('reduced motion', () => {
  test.use({ reducedMotion: 'reduce' })

  test('the context sheet opens without motion and still unmounts@375', async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'stream-project-cockpit')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)
    await page.locator('main [data-stream-head] [data-now-strip]').click()
    const sheet = page.getByRole('dialog', { name: 'Now & next' })
    await expect(sheet).toBeVisible()
    const motion = await sheet.evaluate((e) => ({
      transitions: [e, ...e.querySelectorAll('*')].flatMap((c) => getComputedStyle(c).transitionDuration.split(', ')).filter((d) => d !== '0s'),
      running: document.getAnimations().filter((a) => a.playState === 'running').length,
    }))
    expect(motion, 'transition durations other than 0s, running animations').toEqual({ transitions: [], running: 0 })
    await page.keyboard.press('Escape')
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

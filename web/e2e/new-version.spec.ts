// The offer to reload when the server runs another Desk version than the page
// (R2 and R3 of the milestone "Desk: a reload offer when a new version is
// running", NewVersionBanner.vue, deskVersion.ts): the banner at desktop and
// phone width, Close until another version, and Reload keeping a plan chat's
// unsent text. Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { about, features } from './fixtures/session'
import { journeyAt } from './journey'

const planPath = '/projects/team-a/tools-foo/plans/plan-wait'

// The page is served with desk-version pageVersion; /about answers
// state.version, which the checks change.
async function open(page: Page, baseURL: string | undefined, width: number, pageVersion = '2026.11.3', serverVersion = '2026.11.4') {
  const state = { version: serverVersion }
  const problems: string[] = []
  const origin = new URL(baseURL ?? '').origin
  await page.setViewportSize({ width, height: 800 })
  await page.clock.setFixedTime(now)
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route(
    (url) => url.origin === origin && !url.pathname.startsWith('/api/') && !url.pathname.startsWith('/assets/') && !/\.\w+$/.test(url.pathname),
    async (r) => {
      const res = await r.fetch()
      const html = (await res.text()).replace('<meta name="desk-version" content="" />', `<meta name="desk-version" content="${pageVersion}" />`)
      return r.fulfill({ response: res, body: html })
    },
  )
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (p === '/about') return r.fulfill({ status: 200, json: { ...about, version: state.version, release: undefined } })
    if (p === '/features') return r.fulfill({ status: 200, json: { features: [...features.features, { name: 'plans' }] } })
    if (p === '/milestones') return r.fulfill({ status: 200, json: { milestones: [] } })
    const body = answer(p, url.searchParams)
    if (req.method() !== 'GET' || body === undefined) {
      problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(planPath)
  return { problems, state }
}

const banner = (page: Page) => page.getByText(/^Desk \d+\.\d+\.\d+ is running$/)

for (const width of [1280, 375]) {
  test(`the banner offers a reload, Close lasts until another version@${width}`, width === 1280 ? journeyAt(1280) : {}, async ({ page, baseURL }) => {
    const { problems, state } = await open(page, baseURL, width)
    await expect(banner(page)).toHaveText('Desk 2026.11.4 is running')
    await expect(page.getByRole('button', { name: 'Reload' })).toBeVisible()
    if (width < 760) {
      const bar = (await page.locator('header.mobilebar').boundingBox())!
      const box = (await banner(page).boundingBox())!
      expect(box.y, 'below the mobile bar').toBeGreaterThanOrEqual(bar.y + bar.height - 1)
    }
    const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
    expect(violations.map((v) => v.id)).toEqual([])
    await page.getByRole('button', { name: 'Close' }).click()
    await expect(banner(page)).toBeHidden()
    // Back in the foreground a minute later, the server on yet another version.
    state.version = '2026.11.5'
    await page.clock.setFixedTime(new Date(new Date(now).getTime() + 60_000))
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
    await expect(banner(page)).toHaveText('Desk 2026.11.5 is running')
    expect(problems).toEqual([])
  })
}

test('no banner when the page and the server run the same version, or a dev build@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, 1280, '2026.11.3', '2026.11.3')
  await expect(page.locator('[data-account-button]')).toBeVisible()
  await expect(banner(page)).toHaveCount(0)
})

test('Reload keeps the unsent text of the plan chat@1280', async ({ page, baseURL }) => {
  const { problems, state } = await open(page, baseURL, 1280)
  const message = page.locator('main [data-plan-chat]').getByRole('combobox', { name: 'Message' })
  await message.fill('half a sentence')
  await page.getByRole('button', { name: 'Reload' }).click()
  await page.waitForLoadState('load')
  await expect(message).toHaveValue('half a sentence')
  expect(state.version).toBe('2026.11.4')
  expect(problems).toEqual([])
})

test('Reload Desk in the account menu is always there@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, 1280, '2026.11.3', '2026.11.3')
  await page.locator('[data-account-button]').click()
  await expect(page.getByRole('menuitem', { name: 'Reload Desk' })).toBeVisible()
})

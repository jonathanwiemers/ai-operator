// The Dependencies page (R8 of "Renovate merge requests get an assessment"):
// the rail item after Plans, the rows of two projects in the verdict order,
// the project filter in ?project=, an expanded Risky row with its reason,
// Check now for an owner and disabled with its tooltip for a non-owner, the
// phone width and axe in both colour schemes. Run with npm run e2e.
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { dependencies } from './fixtures/dependencies'
import { features } from './fixtures/session'
import { shopDetail } from './fixtures/stream'
import { journeyAt } from './journey'

const withDeps = { features: [...features.features, { name: 'plans' }, { name: 'dependencies' }] }

// open shows path with the API from the fixtures and the dependencies
// feature (unless off); posts are recorded.
async function open(page: Page, baseURL: string | undefined, path: string, opts: { width?: number; off?: boolean; tab?: boolean } = {}) {
  const origin = new URL(baseURL ?? '').origin
  const s = { problems: [] as string[], posts: [] as string[] }
  await page.setViewportSize({ width: opts.width ?? 1280, height: 900 })
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => s.problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() === 'POST') {
      s.posts.push(p)
      return r.fulfill({ status: 201, json: { id: 1 } })
    }
    const only = url.searchParams.get('project')
    const view = only ? { ...dependencies, rows: dependencies.rows.filter((x) => `${x.namespace}/${x.project}` === only) } : dependencies
    const body =
      p === '/features'
        ? opts.off
          ? features
          : withDeps
        : p === '/dependencies'
          ? view
          : p === '/projects/team-a/shop' && opts.tab
            ? { ...shopDetail, dependencies: true }
            : answer(p, url.searchParams)
    if (body === undefined) {
      s.problems.push(`${req.method()} ${url.pathname}${url.search}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  return s
}

const mrs = (page: Page) => page.locator('main [data-dependency-verdict]')
const mrOrder = async (page: Page) => (await mrs(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-dependency-verdict')))).join(',')

test('the page lists two projects in the verdict order, filters by project and expands a row@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/dependencies')
  await expect(page.getByRole('heading', { name: 'Dependencies', level: 1 })).toBeVisible()
  // The rail: Dependencies right after Plans, lit on its page.
  await expect(page.locator('[data-rail-dependencies]').first()).toHaveAttribute('aria-current', 'page')
  const rail = await page.locator('[data-rail-plans], [data-rail-dependencies]').evaluateAll((els) => els.map((e) => (e.hasAttribute('data-rail-plans') ? 'Plans' : 'Dependencies')))
  expect(rail.slice(0, 2)).toEqual(['Plans', 'Dependencies'])
  await expect(page.locator('main')).toContainText('4 open · 1 risky · checked 5 minutes ago')
  await expect(mrs(page)).toHaveCount(4)
  expect(await mrOrder(page)).toBe('12,46,13,45')
  await expect(mrs(page).first()).toHaveText('Risky')
  await expect(page.locator('main [data-dependency-verdict="46"]')).toHaveText('Pending')

  await page.locator('[data-dependency-expand="12"]').click()
  const details = page.locator('[data-dependency-details="12"]')
  await expect(details).toContainText('zod 4 changes the error API')
  await expect(details).toContainText('renovate-bot')
  await expect(details).toContainText('@hookform/resolvers 3.9.0 → 5.0.1')
  await expect(details.getByRole('link', { name: '!13' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/bloop/-/merge_requests/13')
  await expect(details).toContainText('180')

  await page.locator('[data-dependencies-project]').click()
  await page.getByRole('option', { name: 'bloop' }).click()
  await expect(page).toHaveURL(/\?project=team-a(%2F|\/)bloop$/)
  expect(await mrOrder(page)).toBe('12,13')
  expect(s.problems).toEqual([])
})

test('Check now: enabled for an owner with one project, else disabled with who may act@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/dependencies')
  const button = page.locator('[data-dependencies-check]')
  await expect(button).toBeDisabled()

  await page.goto('/dependencies?project=team-a%2Fbloop')
  await expect(button).toBeDisabled()
  await page.locator('[data-dependencies-check-wrap]').hover()
  await expect(page.getByRole('tooltip')).toContainText("Only the project's owners may check now: ada, bob.")

  await page.goto('/dependencies?project=team-a%2Fshop')
  await expect(button).toBeEnabled()
  await button.click()
  await expect(page.getByText('Check requested')).toBeVisible()
  expect(s.posts).toEqual(['/projects/team-a/shop/dependencies/check'])
  expect(s.problems).toEqual([])
})

test("a project's Dependencies tab lists only its merge requests and has Check now@1280", journeyAt(1280), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/projects/team-a/shop?tab=dependencies', { tab: true })
  await expect(page.locator('main').getByRole('link', { name: 'Dependencies', exact: true })).toBeVisible()
  const shop = dependencies.rows.filter((r) => r.project === 'shop').length
  await expect(mrs(page)).toHaveCount(shop)
  await expect(page.locator('[data-dependencies-check]')).toBeEnabled()
  expect(s.problems).toEqual([])
})

test('a project without the field has no Dependencies tab and ?tab=dependencies opens Milestones@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/projects/team-a/shop?tab=dependencies')
  await expect(page.locator('main').getByRole('link', { name: 'Milestones', exact: true })).toHaveAttribute('aria-current', 'page')
  await expect(page.locator('main').getByRole('link', { name: 'Dependencies', exact: true })).toHaveCount(0)
})

test('without the feature there is no rail item and the page is not found@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/dependencies', { off: true })
  await expect(page.getByRole('heading', { name: 'Not found' })).toBeVisible()
  await expect(page.locator('[data-rail-dependencies]')).toHaveCount(0)
})

for (const width of [375, 1280]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`fits and axe is green in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      const s = await open(page, baseURL, '/dependencies', { width })
      await page.emulateMedia({ colorScheme })
      await expect(mrs(page)).toHaveCount(4)
      await page.locator('[data-dependency-expand="12"]').click()
      await expect(page.locator('[data-dependency-details="12"]')).toBeVisible()
      const overflow = await page.evaluate(() => {
        const doc = document.scrollingElement ?? document.documentElement
        return doc.scrollWidth - doc.clientWidth
      })
      expect(overflow).toBe(0)
      const results = await new AxeBuilder({ page }).include('main').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
      expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
      expect(s.problems).toEqual([])
    })
  }
}

// The Jobs page (views/Jobs.vue): the apps' cards, the list with its filters
// and Show older, an opened row by click and by link, the rows of who is no
// owner, live updates, the empty and the history-less page, the phone width
// and axe in both colour schemes. Run with npm run e2e.
import { expect, test, type Page } from '@playwright/test'
import type { JobsView } from '../src/generated/views'
import { answer, now } from './fixtures'
import { jobApps, jobDetail, jobRows } from './fixtures/jobs'
import { features } from './fixtures/session'
import { axe, expectFits } from './lessons'
import { fakeEvents, sync } from './loose'

interface Opts {
  width?: number
  rows?: typeof jobRows
  apps?: JobsView['apps']
  history?: JobsView['history']
  off?: boolean
}

// open shows path with jobs that are filtered and paged like the server does.
async function open(page: Page, baseURL: string | undefined, path: string, opts: Opts = {}) {
  const origin = new URL(baseURL ?? '').origin
  const s = { rows: structuredClone(opts.rows ?? jobRows), problems: [] as string[], fail: '' }
  await page.setViewportSize({ width: opts.width ?? 1280, height: 900 })
  await page.clock.install({ time: now })
  await fakeEvents(page)
  page.on('pageerror', (err) => s.problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', (r) => {
    const url = new URL(r.request().url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/features') return r.fulfill({ json: opts.off ? features : { features: [...features.features, { name: 'jobs' }] } })
    if (p === '/jobs') {
      const q = url.searchParams
      const all = s.rows.filter((j) => (!q.get('state') || j.state === q.get('state')) && (!q.get('client') || j.client === q.get('client')))
      const from = Number(q.get('before') ?? 0)
      const next = all.length > from + 20 ? String(from + 20) : undefined
      return r.fulfill({ json: { apps: opts.apps ?? jobApps, jobs: all.slice(from, from + 20), next, history: opts.history ?? 'on' } satisfies JobsView })
    }
    if (p.startsWith('/jobs/')) {
      const row = s.rows.find((j) => j.uid === p.slice('/jobs/'.length))
      if (row && row.uid === s.fail) return r.fulfill({ status: 503, json: { error: 'the history database is not connected yet' } })
      return row ? r.fulfill({ json: jobDetail(row) }) : r.fulfill({ status: 404, json: { error: 'not found' } })
    }
    const body = answer(p, url.searchParams)
    if (body === undefined) s.problems.push(`${r.request().method()} ${url.pathname}${url.search}`)
    return body === undefined ? r.fulfill({ status: 404, json: { error: 'no fixture' } }) : r.fulfill({ json: body })
  })
  await page.goto(path)
  return s
}

const row = (page: Page, uid: string) => page.locator(`[data-job="${uid}"]`)
const rows = (page: Page) => page.getByRole('list', { name: 'Jobs', exact: true }).locator('[data-job]')

for (const width of [375, 768, 1280]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`the page fits and is green in axe in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      const s = await open(page, baseURL, '/jobs?job=failed01', { width })
      await expect(row(page, 'failed01').locator('[data-job-details]')).toContainText('get_page 9×, save_image 3×')
      await row(page, 'failed01').getByRole('button', { name: 'Instructions' }).click()
      await expect(row(page, 'failed01')).toContainText('Keep the <b>colours</b> warm.')
      await expectFits(page, width)
      await axe(page)
      await page.screenshot({ path: `e2e-results/jobs-${colorScheme}-${width}.png` })
      expect(s.problems).toEqual([])
    })
  }
}

test('the cards say what runs and what it cost, the list goes on with Show older@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/jobs')
  await expect(page.getByRole('heading', { name: 'Jobs', level: 1 })).toBeVisible()
  await expect(page.locator('[data-rail-jobs]').first()).toHaveAttribute('aria-current', 'page')
  const art = page.locator('[data-job-app="art"]')
  for (const text of ['1 of 3 running · 1 waiting', '12 jobs · $3.71, 1 of unknown cost', '25 jobs · $6.44', 'Last 3 jobs failed']) await expect(art).toContainText(text)
  await expect(art).toHaveAttribute('href', '/projects/agents/art')
  await expect(page.locator('[data-job-app="shop"] [data-job-app-failing]')).toHaveCount(0)

  await expect(rows(page)).toHaveCount(20)
  await expect(row(page, 'waiting1')).toContainText('waiting for a free slot (3 of 3 in use)')
  await expect(row(page, 'running1')).toContainText('Sketches for the garden party <b>invitation</b>')
  await expect(row(page, 'failed01').locator('[data-job-reason]')).toContainText('answered 503')
  await expect(row(page, 'failed01').locator('[data-job-line]')).toContainText('Art · sonnet · 1h ago · 1 min 18 s')
  await expect(row(page, 'cancel01').locator('[data-job-cost]')).toHaveText('Cost unknown')
  await page.locator('[data-list-older]').click()
  await expect(rows(page)).toHaveCount(26)
  await expect(page.locator('[data-list-older]')).toHaveCount(0)
  await expect(row(page, 'old15').locator('[data-job-toggle]')).toBeFocused()
  // A live event reads again all that are shown.
  s.rows[1] = { ...s.rows[1]!, state: 'succeeded', costUSD: 0.3, finishedAt: now.toISOString() }
  await sync(page, 'job')
  await expect(row(page, 'running1')).toHaveAttribute('data-job-state', 'succeeded')
  await expect(rows(page)).toHaveCount(26)
  expect(s.problems).toEqual([])
})

test('the filters are in the URL and close the open row@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/jobs?state=failed&job=failed01')
  await expect(rows(page)).toHaveCount(1)
  await page.locator('[data-jobs-state]').click()
  await page.getByRole('option', { name: 'Waiting' }).click()
  await expect(page).toHaveURL(/\/jobs\?state=waiting$/)
  await expect(rows(page)).toHaveCount(1)
  await expect(row(page, 'waiting1')).toBeVisible()
  await page.locator('[data-jobs-app]').click()
  await page.getByRole('option', { name: 'Shop' }).click()
  await expect(page).toHaveURL(/\/jobs\?state=waiting&client=shop$/)
  await expect(page.locator('[data-jobs-empty]')).toContainText('No jobs match the filter.')
  expect(s.problems).toEqual([])
})

test('a row opens by click and by link, also when the list does not reach it@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/jobs')
  await row(page, 'failed01').locator('[data-job-toggle]').click()
  await expect(page).toHaveURL(/\/jobs\?job=failed01$/)
  const details = row(page, 'failed01').locator('[data-job-details]')
  await expect(row(page, 'failed01').getByText('answered 503')).toHaveCount(1)
  for (const text of ['$1.40 of at most $1.50', '1 min 18 s of at most 10 min', 'art.example.com', 'Failed: HTTP 502']) await expect(details).toContainText(text)
  await expect(details.locator('[data-job-link] a, a[data-job-link]')).toHaveAttribute('href', 'https://art.example.com/projects/failed01')
  await row(page, 'failed01').locator('[data-job-toggle]').click()
  await expect(page).toHaveURL(/\/jobs$/)
  await expect(details).toHaveCount(0)

  await page.goto('/jobs?job=old20')
  await expect(page.getByRole('list', { name: 'Linked job' }).locator('[data-job="old20"]')).toContainText('The instructions are gone.')
  // Closed, it is gone: focus goes to the list.
  await row(page, 'old20').locator('[data-job-toggle]').click()
  await expect(row(page, 'old20')).toHaveCount(0)
  await expect(rows(page).first().locator('[data-job-toggle]')).toBeFocused()

  await page.goto('/jobs?job=nobody')
  await expect(page.locator('[data-job-missing]')).toContainText('no longer kept')
  await expect(rows(page)).toHaveCount(20)
  // Nothing of the last job is said about the next one, while it loads or after.
  let answerNow = () => {}
  const gate = new Promise<void>((resolve) => (answerNow = resolve))
  await page.route('**/api/v1/jobs/running1', async (r) => {
    await gate
    await r.fallback()
  })
  await row(page, 'running1').locator('[data-job-toggle]').click()
  await expect(row(page, 'running1').locator('[data-job-details]')).toHaveText('Loading…')
  await expect(page.locator('[data-job-missing]')).toHaveCount(0)
  answerNow()
  await expect(row(page, 'running1').locator('[data-job-details]')).toContainText('Tools—')

  s.fail = 'old20'
  await page.goto('/jobs?job=old20')
  await expect(page.locator('[data-job-missing]')).toContainText('not connected yet')
  expect(s.problems).toEqual([])
})

// Safari does not focus a clicked button: the click must not send focus elsewhere.
test('a click on a row does not move focus to another one@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/jobs')
  await expect(rows(page)).toHaveCount(20)
  await page.evaluate(() => document.addEventListener('mousedown', (e) => e.preventDefault(), true))
  await row(page, 'failed01').locator('[data-job-toggle]').click()
  await expect(row(page, 'failed01').locator('[data-job-details]')).toContainText('get_page 9×')
  await expect(page.locator('[data-job-toggle]:focus')).toHaveCount(0)
  // The error of one job is not said of the next, which does not exist.
  s.fail = 'cancel01'
  await row(page, 'cancel01').locator('[data-job-toggle]').click()
  await expect(row(page, 'cancel01').locator('[data-job-details]')).toContainText('not connected yet')
  await page.route('**/api/v1/jobs/old01', (r) => r.fulfill({ status: 404, json: { error: 'not found' } }))
  await row(page, 'old01').locator('[data-job-toggle]').click()
  await expect(row(page, 'old01').locator('[data-job-details]')).toHaveText('This job is no longer kept.')
  expect(s.problems).toEqual([])
})

test('who is no owner sees the job without its texts@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/jobs?job=0bd3ff71-9d4e')
  const shop = row(page, '0bd3ff71-9d4e')
  await expect(shop.locator('[data-job-toggle]')).toHaveText('Shop job 0bd3ff71')
  await expect(shop.locator('[data-job-no-prompt]')).toContainText("for the project's owners")
  await expect(shop.locator('[data-job-prompt], [data-job-message], [data-job-link]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('an app of an old link that is not registered can be left@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/jobs?client=gone', { apps: jobApps.slice(0, 1) })
  await expect(page.locator('[data-jobs-empty]')).toContainText('No jobs match the filter.')
  await page.locator('[data-jobs-app]').click()
  await page.getByRole('option', { name: 'All apps' }).click()
  await expect(page).toHaveURL(/\/jobs$/)
  await expect(rows(page)).toHaveCount(20)
  expect(s.problems).toEqual([])
})

test('without jobs, without a history and without the feature@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/jobs', { rows: [], apps: jobApps.slice(0, 1), history: 'off' })
  await expect(page.locator('[data-jobs-empty]')).toContainText('No jobs yet')
  await expect(page.locator('[data-jobs-empty] a')).toHaveAttribute('href', /run-jobs-from-your-app\.md$/)
  await expect(page.locator('[data-jobs-history]')).toContainText('Without a database')
  await expect(page.locator('[data-jobs-app]')).toHaveCount(0)
  await page.unrouteAll()
  await open(page, baseURL, '/jobs', { off: true })
  await expect(page.getByText('Not found').first()).toBeVisible()
  await expect(page.locator('[data-rail-jobs]')).toHaveCount(0)
  await expect(page.locator('[data-jobs-state]')).toHaveCount(0)
})

// Several companions per issue (R9 of "One issue can change several projects
// at once"): the task header links each companion merge request, the Issues
// tab lists both under their issue, and the Metrics row marks both projects.
// axe is green on them in light and dark at 375 px, and the page does not
// scroll sideways.
// Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { routes, type Problems, mockAPI, watch, taskPagePaths } from './desk'
import { answer, now } from './fixtures'
import type { CompanionView, MilestoneView, Spend, TaskResponse } from '../src/types'

const shop = '/projects/team-a/shop'
const sdk: CompanionView = {
  homeIssueIID: 281, project: 'team-a/payments-sdk', mrIID: 45,
  mrURL: 'https://gitlab.example.com/team-a/payments-sdk/-/merge_requests/45', chip: 'draft',
}
const api: CompanionView = {
  homeIssueIID: 281, project: 'team-a/payments-api', mrIID: 7,
  mrURL: 'https://gitlab.example.com/team-a/payments-api/-/merge_requests/7', chip: 'draft',
}

// open serves the fixtures with #281 changing two companions.
async function open(page: Page, baseURL: string | undefined, path: string, colorScheme: 'light' | 'dark') {
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, routes[0]!, problems)
  // Registered last, so it answers these paths first.
  await page.route('**/api/v1/**', async (r) => {
    const url = new URL(r.request().url())
    const p = url.pathname.slice('/api/v1'.length)
    if (r.request().method() !== 'GET') return r.fallback()
    if (p === `${shop}/tasks/shop-281-implement`) {
      const body = answer(p, url.searchParams) as TaskResponse
      return r.fulfill({ status: 200, json: { ...body, task: { ...body.task, companions: [sdk, api] } } })
    }
    if (p === `${shop}/milestones/14`) {
      const body = answer(p, url.searchParams) as MilestoneView
      return r.fulfill({ status: 200, json: { ...body, companions: [...body.companions, sdk, api] } })
    }
    if (p === '/spend') {
      const body = answer(p, url.searchParams) as Spend & { children: { key: string; companions?: string[] }[] }
      const children = body.children.map((c) => (c.key === '281' ? { ...c, companions: [sdk.project, api.project] } : c))
      return r.fulfill({ status: 200, json: { ...body, children } })
    }
    return r.fallback()
  })
  await page.goto(path)
  return problems
}

// axe checks what this change renders (the rest of these pages has its known
// findings at 375 px, e2e/known-a11y.ts). The home issue links of the
// Companions list are among R6's target-size findings, and the muted (draft)
// chip tone among its color-contrast findings in light; both are left to R6.
async function axe(page: Page, scope: string, known: string[] = []) {
  const results = await new AxeBuilder({ page }).include(scope).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).disableRules(known).analyze()
  expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
}

// sideways is how far the page scrolls sideways (0: the chips wrap).
const sideways = (page: Page) =>
  page.evaluate(() => {
    const doc = document.scrollingElement ?? document.documentElement
    return doc.scrollWidth - doc.clientWidth
  })

for (const scheme of ['light', 'dark'] as const) {
  test(`the task header links both companion merge requests (${scheme})@375`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, taskPagePaths.task, scheme)
    const line = page.locator('main [data-status-line]')
    await expect(line.getByRole('link', { name: /companion: team-a\/payments-sdk!45 · draft/ })).toHaveAttribute('href', sdk.mrURL!)
    await expect(line.getByRole('link', { name: /companion: team-a\/payments-api!7 · draft/ })).toHaveAttribute('href', api.mrURL!)
    expect(await sideways(page)).toBe(0)
    await axe(page, 'main [data-status-line] [data-companion-chip]', ['color-contrast'])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test(`the Issues tab lists both companions under their issue (${scheme})@375`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `${shop}/milestones/14?tab=issues`, scheme)
    const rows = page.locator('main [data-companions] > li').filter({ hasText: /team-a\/payments-(sdk!45|api!7)/ })
    await expect(rows).toHaveCount(2)
    for (const row of await rows.all()) await expect(row.getByRole('link', { name: '#281' })).toBeVisible()
    expect(await sideways(page)).toBe(0)
    await axe(page, 'main [data-companions]', ['target-size', 'color-contrast'])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test(`the Metrics row marks both companion projects (${scheme})@375`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `${shop}/milestones/14?tab=metrics`, scheme)
    const mark = page.locator('main [data-spend="children"]').getByText('2 companions')
    await expect(mark).toBeVisible()
    await expect(mark).toHaveAttribute('title', 'Also changes team-a/payments-sdk, team-a/payments-api: its calls count to this issue')
    // A single companion keeps today's marker.
    await expect(page.locator('main [data-spend="children"]').getByText('companion', { exact: true })).toHaveCount(1)
    await axe(page, 'main [data-spend="children"]')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

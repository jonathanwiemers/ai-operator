// A project's state is the same in the sidebar, on the Overview, on its page
// and on its milestone's page, with the running issues in the headers
// (Acceptance 8 and 9 of docs/specs/slow-or-hung-commands.spec.md). Run with
// npm run e2e (built UI, Chromium).
import { expect, test, type Page } from '@playwright/test'
import type { MilestoneView, ProjectDetail, ProjectState, ProjectSummary, WorkingNow } from '../src/generated/views'
import { a11yViolations, mockAPI, routes, watch, type Problems } from './desk'
import { answer, now } from './fixtures'
import { ago } from './fixtures/clock'

const shop = '/projects/team-a/shop'
const run = { issueIID: 277, milestoneIID: 12, task: 'shop-277-implement', command: true, progressAt: ago(1 / 3) }
const row: WorkingNow = {
  namespace: 'team-a',
  project: 'shop',
  issueIID: 277,
  title: 'Guest checkout: keep the cart',
  milestoneIID: 12,
  task: 'shop-277-implement',
  since: ago(112),
  step: '3 run implementer',
  stepSince: ago(100),
  progressAt: ago(1 / 3),
  restarts: 1,
  ci: 'Running',
}
const cases: { name: string; state: ProjectState; working: WorkingNow; line: string; facts: string }[] = [
  {
    name: 'a 12 minute command is slow',
    state: { state: 'slow', runs: 1, run: { ...run, state: 'slow', since: ago(12) } },
    working: { ...row, runState: 'slow', commandSince: ago(12) },
    line: 'Slow: one command for 12m on #277',
    facts: ' · Slow: one command for 12m · 3 run implementer · active 20s ago · run started 1h 52m ago · 1 restart · CI running',
  },
  {
    name: 'the pilot looks at an overdue command',
    state: { state: 'overdue', runs: 1, run: { ...run, state: 'overdue', since: ago(16), action: 'looks' } },
    working: { ...row, runState: 'overdue', commandSince: ago(16) },
    line: 'Overdue: one command for 16m on #277 · the pilot looks at it',
    facts: ' · Overdue: one command for 16m · 3 run implementer · active 20s ago · run started 1h 52m ago · 1 restart · CI running',
  },
]

async function mock(page: Page, baseURL: string | undefined, c: (typeof cases)[number], problems: Problems) {
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, routes.find((r) => r.name === 'stream-project-cockpit')!, problems)
  const none = new URLSearchParams()
  const json = (path: string, body: unknown) => page.route((u) => u.pathname === `/api/v1${path}`, (r) => r.fulfill({ status: 200, json: body }))
  const list = answer('/projects', none) as ProjectSummary[]
  await json('/projects', list.map((p) => (p.name === 'shop' ? { ...p, state: c.state } : p)))
  await json(shop, { ...(answer(shop, none) as ProjectDetail), state: c.state, working: [c.working] })
  await json(`${shop}/milestones/12`, { ...(answer(`${shop}/milestones/12`, none) as MilestoneView), projectState: c.state, working: [c.working] })
  await json(`${shop}/milestones/14`, { ...(answer(`${shop}/milestones/14`, none) as MilestoneView), projectState: c.state, working: [] })
}

for (const c of cases) {
  for (const width of [1280, 375]) {
    for (const colorScheme of ['light', 'dark'] as const) {
      test(`${c.name}, in all four places in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize({ width, height: 900 })
        await page.emulateMedia({ colorScheme })
        await mock(page, baseURL, c, problems)

        await page.goto('/')
        await expect(page.locator('main [data-project-card="team-a/shop"] [data-state-line]')).toHaveText(c.line)

        const head = page.locator('main [data-stream-head]')
        const issue = head.locator('[data-running-issue="277"]')
        for (const path of [shop, `${shop}/milestones/12?tab=cockpit`]) {
          await page.goto(path)
          await expect(head.locator('[data-state-line]')).toHaveText(c.line)
          await expect(head.locator('[data-running-issue]')).toHaveCount(1)
          await expect(issue.locator('[data-running-facts]')).toHaveText(c.facts)
          await expect(issue).toHaveAttribute('href', `${shop}/tasks/shop-277-implement`)
          expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
          expect(await a11yViolations(page, ['[data-stream-head] [data-project-state]', '[data-stream-head] [data-running-issues]'])).toEqual([])
        }
        let rail = page.locator('.rail')
        if (width < 760) {
          await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
          rail = page.getByRole('dialog')
        }
        await expect(rail.locator(`a[href="${shop}"] [data-rail-line="state"]`)).toHaveText(c.line)

        // Another milestone's page: the project's state, but not its issue.
        await page.goto(`${shop}/milestones/14`)
        await expect(head.locator('[data-state-line]')).toHaveText(c.line)
        await expect(head.locator('[data-running-issue]')).toHaveCount(0)
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }
}

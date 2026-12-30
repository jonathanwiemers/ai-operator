// A project's state is the same in the sidebar, on the Overview, on its page
// and on its milestone's page, with the running issues in the headers
// (Acceptance 8 and 9 of docs/specs/slow-or-hung-commands.spec.md); and its
// issue has the same state in every table and list (A2 and A3 of
// docs/specs/desk-one-state.spec.md). Run with
// npm run e2e (built UI, Chromium).
import { expect, test, type Locator, type Page } from '@playwright/test'
import type { IssueView, MapCard, MilestoneView, OverviewView, ProjectDetail, ProjectState, ProjectSummary, WorkingNow, WorkState } from '../src/generated/views'
import { a11yViolations, mockAPI, routes, toneOf, watch, type Problems } from './desk'
import { journeyAt } from './journey'
import { answer, now } from './fixtures'
import { ago } from './fixtures/clock'
import { map } from './fixtures/map'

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
const cases: { name: string; state: ProjectState; working: WorkingNow; line: string; facts: string; tone: string; word: string; issueLine: string }[] = [
  {
    name: 'a 12 minute command is slow',
    state: { state: 'slow', runs: 1, run: { ...run, state: 'slow', since: ago(12) } },
    working: { ...row, runState: 'slow', commandSince: ago(12) },
    line: 'Slow: one command for 12m on #277',
    tone: 'progress',
    word: 'Slow',
    issueLine: 'One command for 12m · active 20s ago',
    facts: ' · Slow: one command for 12m · active 20s ago · 1 restart · CI running',
  },
  {
    name: 'the pilot looks at an overdue command',
    state: { state: 'overdue', runs: 1, run: { ...run, state: 'overdue', since: ago(16), action: 'looks' } },
    working: { ...row, runState: 'overdue', commandSince: ago(16) },
    line: 'Overdue: one command for 16m on #277 · the pilot looks at it',
    tone: 'danger',
    word: 'Overdue',
    issueLine: 'One command for 16m · the pilot looks at it',
    facts: ' · Overdue: one command for 16m · the pilot looks at it · 1 restart · CI running',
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
  await json(shop, { ...(answer(shop, none) as ProjectDetail), state: c.state, working: [{ ...c.working, work: c.state as WorkState }] })
  await json(`${shop}/milestones/12`, { ...(answer(`${shop}/milestones/12`, none) as MilestoneView), projectState: c.state, working: [{ ...c.working, work: c.state as WorkState }] })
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

// everywhere: the project, its milestone and #277 with the case's state in each
// answer, as the server gives them.
async function everywhere(page: Page, work: WorkState) {
  const none = new URLSearchParams()
  const json = (path: string, body: unknown) => page.route((u) => u.pathname === `/api/v1${path}`, (r) => r.fulfill({ status: 200, json: body }))
  const detail = answer(shop, none) as ProjectDetail
  const m = answer(`${shop}/milestones/12`, none) as MilestoneView
  const overview = answer('/overview', none) as OverviewView
  const state = work as ProjectState
  const of277 = <T extends { iid: number }>(x: T) => (x.iid === 277 ? { ...x, work } : x)
  const tasks = m.tasks.map((t) => (t.issue?.iid === 277 ? { ...t, work } : t))
  const issue: IssueView = { ...m.issues.find((i) => i.iid === 277)!, task: undefined, work, namespace: 'team-a', project: 'shop', milestoneIID: 12, milestoneTitle: m.title, webURL: '' }
  await json(shop, { ...detail, state, working: [{ ...row, work }], queue: detail.queue?.map((e) => (e.iid === 12 ? { ...e, work } : e)), milestones: detail.milestones.map((x) => (x.iid === 12 ? { ...x, tasks, work } : x)) })
  await json(`${shop}/milestones/12`, { ...m, projectState: state, work, working: [{ ...row, work }], issues: m.issues.map(of277), autopilot: { ...m.autopilot!, items: m.autopilot!.items.map(of277) }, tasks })
  await json(`${shop}/milestones/12/issues/277`, issue)
  await json('/overview', { ...overview, working: [{ ...row, work }] })
  const cards = map.cards.filter((c) => c.id === 'team-a/shop').map((c): MapCard => ({ ...c, state: work.state as MapCard['state'], projectInfo: { ...c.projectInfo!, state } }))
  await page.route('**/api/v1/map/events', (r) => r.fulfill({ status: 200, contentType: 'text/event-stream', body: `retry: 3600000\n\nevent: map\ndata: ${JSON.stringify({ cards, links: [], problems: [] })}\n\n` }))
}

for (const c of cases) {
  for (const width of [1280, 375]) {
    test(`${c.name}, in every table and list@${width}`, journeyAt(c.word === 'Slow' ? width : 0), async ({ page, baseURL }) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width, height: 900 })
      await mock(page, baseURL, c, problems)
      await everywhere(page, c.state as WorkState)
      const main = page.locator('main')
      const badge = async (at: Locator) => {
        await expect(at.locator('[data-work-state]')).toHaveText(c.word)
        await expect(at.locator('[data-work-state]')).toHaveCSS('color', await toneOf(page, c.tone))
        await expect(at.locator('[data-work-line]')).toHaveText(c.issueLine)
      }
      // Now & next is a column from 1180 px, but not on a milestone's Issues tab.
      const nowNext = async () => {
        if (width < 1180) return
        const at = main.locator('[data-now-section="running"] [data-now-row="277"]')
        await expect(at).toContainText(`#277 ${c.word}: ${c.issueLine.charAt(0).toLowerCase()}${c.issueLine.slice(1)}`)
        await expect(at.locator(`[data-dot="${c.state.state}"]`)).toBeVisible()
      }

      await page.goto('/')
      await nowNext()
      await page.goto(`${shop}?tab=milestones`)
      await expect(main.locator('[data-queue-entry="12"] [data-milestone-line]')).toHaveText(c.line)
      await page.goto(`${shop}?tab=cockpit`)
      await nowNext()
      await page.goto(`${shop}/milestones/12?tab=issues`)
      await badge(main.locator('[data-issue]').filter({ hasText: '#277' }))
      await badge(main.locator('[data-queue-item]').filter({ hasText: '#277' }))
      await page.goto(`${shop}/milestones/12?tab=cockpit`)
      await nowNext()
      await page.goto(`${shop}/milestones/12?tab=issues&view=board`)
      await badge(main.locator('[data-board] [data-column="progress"] [data-task-card]').filter({ hasText: '#277' }))
      await page.goto(`${shop}/milestones/12/issues/277`)
      await expect(main.locator('[data-issue-state]')).toHaveText(c.word)
      await expect(main.locator('[data-issue-state]')).toHaveCSS('color', await toneOf(page, c.tone))
      await expect(main.locator('[data-issue-work]')).toHaveText(c.issueLine)
      await page.goto('/map?view=list')
      const onMap = main.locator('[data-map-row="team-a/shop"]')
      await expect(onMap).toContainText(c.line)
      await expect(onMap.getByText(c.word, { exact: true })).toHaveCSS('color', await toneOf(page, c.tone))
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
}

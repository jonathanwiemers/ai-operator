// The state of an issue has the same word, colour and line in every table and
// list: the issues table, the lanes, the Board, Now & next, the issue page,
// the In progress table and the loose issues queue (A1 and A4 to A8, A10 of
// docs/specs/desk-one-state.spec.md). project-state.spec.ts follows one issue
// through all places. Run with npm run e2e (built UI, Chromium).
import { expect, test, type Locator, type Page } from '@playwright/test'
import type { InboxResponse, IssueView, LooseIssues, MilestoneRow, OverviewView, ProjectDetail, ProjectSummary, QueueEntry, TaskResponse, WorkState } from '../src/generated/views'
import { a11yViolations, mockAPI, routes, toneOf, watch, widths, type Problems } from './desk'
import { answer, now } from './fixtures'
import { ago, cost } from './fixtures/clock'
import { limited, quiet, quietMilestone, workCases, workMilestone, fixedMilestone } from './fixtures/workStates'

const shop = '/projects/team-a/shop'
const none = new URLSearchParams()
const fixture = <T>(path: string) => answer(path, none) as T

// open shows path with the answers of overrides instead of the fixtures'.
async function open(page: Page, baseURL: string | undefined, path: string, size: { width: number; height: number }, colorScheme: 'light' | 'dark', overrides: Record<string, unknown>): Promise<Problems> {
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize(size)
  await page.emulateMedia({ colorScheme })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, routes.find((r) => r.name === 'stream-project-cockpit')!, problems)
  for (const [p, body] of Object.entries(overrides)) await page.route((u) => u.pathname === `/api/v1${p}`, (r) => r.fulfill({ status: 200, json: body }))
  await page.goto(path)
  return problems
}

async function expectWork(page: Page, at: Locator, c: { word: string; tone: string; line: string }) {
  const badge = at.locator('[data-work-state]')
  await expect(badge).toHaveText(c.word)
  await expect(badge).toHaveCSS('color', await toneOf(page, c.tone))
  await expect(at.locator('[data-work-line]')).toHaveText(c.line)
}

const noSideways = async (page: Page) =>
  expect(
    await page.evaluate(() => [document.documentElement, ...document.querySelectorAll('main [data-scroll="page"]')].map((e) => e.scrollWidth - e.clientWidth).filter((d) => d > 0)),
    'nothing scrolls sideways',
  ).toEqual([])

// below: the line starts under the title and stays inside the row (A10).
async function below(at: Locator, title: Locator, line: Locator) {
  const [row, t, l] = [await at.boundingBox(), await title.boundingBox(), await line.boundingBox()]
  expect(l!.y).toBeGreaterThanOrEqual(t!.y + t!.height - 1)
  expect(l!.x + l!.width).toBeLessThanOrEqual(row!.x + row!.width + 1)
}

// words: axe checks what this file is about; the pages have checks of their own.
const words = ['main [data-work-state]', 'main [data-work-line]']

const clean = (problems: Problems) => expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

for (const size of widths) {
  for (const colorScheme of ['light', 'dark'] as const) {
    const at = `in ${colorScheme}@${size.width}`

    test(`the issues table and the lanes say what each issue does ${at}`, async ({ page, baseURL }) => {
      const problems = await open(page, baseURL, `${shop}/milestones/12`, size, colorScheme, { [`${shop}/milestones/12`]: workMilestone })
      const row = (iid: number) => page.locator('main [data-issue]').filter({ has: page.locator('[data-iid]', { hasText: `#${iid}` }) })
      const lane = (iid: number) => page.locator('main [data-queue-item]').filter({ has: page.locator('[data-iid]', { hasText: `#${iid}` }) })
      for (const c of workCases) {
        await expectWork(page, row(c.iid), c)
        await expectWork(page, lane(c.iid), c)
        const to = c.word === 'Needs you' ? `${shop}/milestones/12?tab=cockpit#issue-${c.iid}` : `${shop}/tasks/shop-${c.iid}-implement`
        await expect(row(c.iid).locator('[data-work-line]')).toHaveAttribute('href', to)
        await below(row(c.iid), row(c.iid).locator('.row-link'), row(c.iid).locator('[data-work-line]'))
        // Once it is fixed, its line says what it was held for.
        if (c.work.held) await expect(lane(c.iid).locator('[data-hold]')).not.toContainText(c.hold!.reason)
        else if (c.hold) await expect(lane(c.iid).locator('[data-hold]')).toContainText(c.hold.reason)
      }
      for (const iid of quiet) {
        await expect(row(iid)).toHaveCount(1)
        await expect(row(iid).locator('[data-work-state], [data-work-line]')).toHaveCount(0)
      }
      await expect(lane(309).locator('[data-waiting]')).toHaveText('after #301')
      await expect(lane(limited.iid).locator('[data-work-line]')).toHaveText(limited.line)
      await expect(lane(limited.iid).locator('[data-waiting]')).toHaveCount(0)
      await noSideways(page)
      expect(await a11yViolations(page, words)).toEqual([])
      clean(problems)
    })

    // R5, R6 and R8 of "Desk: 'Needs you' only when an owner is needed": still held
    // and paused, but the fix is in CI.
    test(`a milestone whose fix is in CI needs nobody ${at}`, async ({ page, baseURL }) => {
      const problems = await open(page, baseURL, `${shop}/milestones/12?tab=cockpit`, size, colorScheme, { [`${shop}/milestones/12`]: fixedMilestone })
      const status = page.locator('main [data-stream-status]')
      await expect(status).toHaveText('In CI')
      await expect(status).toHaveCSS('color', await toneOf(page, 'progress'))
      const stands = page.locator('main [data-where-it-stands]')
      await expect(stands.locator('[data-where-line]')).toHaveText('In CI · 1/3 merged · #311 fixed, 9 of 12 jobs done, then #309')
      await expect(stands.locator('[data-need], [data-where-row], [data-pause-card]')).toHaveCount(0)
      // The tab has no number, also for a screen reader.
      await expect(page.locator('main').getByRole('link', { name: 'Cockpit', exact: true })).toHaveAttribute('aria-current', 'page')
      await expect(stands.getByText(/needs you/i)).toHaveCount(0)
      await noSideways(page)
      expect(await a11yViolations(page, ['main [data-stream-status]', 'main [data-where-it-stands]'])).toEqual([])
      clean(problems)
    })

    // R8 there: no pause card on the Issues tab and on the project's board either.
    test(`a milestone whose fix is in CI shows no pause card ${at}`, async ({ page, baseURL }) => {
      const detail = fixture<ProjectDetail>(shop)
      const boards: ProjectDetail = { ...detail, milestones: detail.milestones.map((m) => (m.iid === 12 ? { ...m, spec: { ...m.spec!, status: { ...m.spec!.status, autopilot: { ...m.spec!.status.autopilot!, phase: 'Paused', pauseKind: 'stuck', pausedReason: 'Every running issue is held' } } }, work: fixedMilestone.work } : m)) }
      const problems = await open(page, baseURL, `${shop}/milestones/12`, size, colorScheme, { [`${shop}/milestones/12`]: fixedMilestone, [shop]: boards })
      await expect(page.locator('main [data-stream-status]')).toHaveText('In CI')
      await expect(page.locator('main [data-issue]').first()).toBeVisible()
      await expect(page.getByText('Every running issue is held')).toHaveCount(0)
      await page.goto(`${shop}?tab=milestones&view=issues`)
      const board = page.locator('main [data-board-milestone]').filter({ hasText: '%12' })
      await expect(board.getByText('In CI', { exact: true }).first()).toHaveCSS('color', await toneOf(page, 'progress'))
      await expect(board.getByText('Autopilot paused')).toHaveCount(0)
      await expect(page.getByText('Every running issue is held')).toHaveCount(0)
      await noSideways(page)
      clean(problems)
    })

    test(`the Board's Needs you holds only what is in the Inbox ${at}`, async ({ page, baseURL }) => {
      const problems = await open(page, baseURL, `${shop}/milestones/12?tab=issues&view=board`, size, colorScheme, { [`${shop}/milestones/12`]: workMilestone })
      const board = page.locator('main [data-board]')
      for (const c of workCases) {
        const card = board.locator(`[data-column="${c.column}"] [data-task-card]`).filter({ hasText: `#${c.iid}` })
        await expectWork(page, card, c)
        await below(card, card.locator('[data-title]'), card.locator('[data-work-line]'))
        // The card stays one link.
        await expect(card.getByRole('link')).toHaveCount(0)
      }
      await expect(board.locator('[data-column="attention"] [data-task-card]')).toHaveCount(1)
      await noSideways(page)
      expect(await a11yViolations(page, words)).toEqual([])
      clean(problems)
    })

    test(`only the issue at work has a second line ${at}`, async ({ page, baseURL }) => {
      const problems = await open(page, baseURL, `${shop}/milestones/12`, size, colorScheme, { [`${shop}/milestones/12`]: quietMilestone })
      await expect(page.locator('main [data-issue]')).toHaveCount(21)
      await expect(page.locator('main [data-issue] [data-work-line]')).toHaveText([workCases[0]!.line])
      await expect(page.locator('main [data-queue-item] [data-work-line]')).toHaveText([workCases[0]!.line])
      clean(problems)
    })

    test(`the In progress table names the issue that needs attention ${at}`, async ({ page, baseURL }) => {
      const entry = (iid: number, title: string, state: QueueEntry['state'], work?: WorkState): QueueEntry => ({ ...cost('1.00', 1000), iid, title, task: `shop-m${iid}-spec`, state, done: 1, total: 4, work })
      const run = { state: 'overdue' as const, issueIID: 303, milestoneIID: 21, task: 'shop-303-implement', since: ago(16), command: true, action: 'looks' as const }
      const queue = [
        entry(21, 'Runs two issues', 'running', { state: 'overdue', runs: 2, run }),
        entry(22, 'Paused for nobody', 'paused', { state: 'waiting', wait: { kind: 'pause', milestoneIID: 22, since: ago(60) } }),
        entry(23, 'Paused with a question', 'paused', { state: 'needsYou', needs: { count: 1, issueIID: 307, milestoneIID: 23, since: ago(45) } }),
        entry(24, 'Waits for its turn', 'waiting', { state: 'waiting', wait: { kind: 'milestone', milestoneIID: 24, behindIID: 21 } }),
      ]
      const rest: MilestoneRow = { ...cost('0.00', 0), namespace: 'team-a', project: 'shop', iid: 25, title: 'Without a queue place', webURL: '', state: 'planned', progress: { merged: 0, total: 1, open: 1 }, followUpsOpen: 0, needsYou: true, stored: false }
      const detail = fixture<ProjectDetail>(shop)
      const problems = await open(page, baseURL, `${shop}?tab=milestones`, size, colorScheme, {
        [shop]: { ...detail, queue, milestones: [...detail.milestones, { ...detail.milestones[0]!, iid: 25, work: { state: 'needsYou', needs: { count: 1, milestoneIID: 25, since: ago(5) } } }] },
        '/milestones': { milestones: [rest], history: true },
      })
      const row = (iid: number) => page.locator(`main [data-queue-entry="${iid}"]`)
      const line = '[data-milestone-line]'
      await expect(row(21)).toContainText('Running')
      await expect(row(21).locator(line)).toHaveText('Overdue: one command for 16m on #303 · the pilot looks at it · 2 runs')
      await below(row(21), row(21).locator('.row-link'), row(21).locator(line))
      await expect(row(22)).toContainText('Paused')
      await expect(row(22).locator(line)).toHaveCount(0)
      await expect(row(22).getByText('Paused', { exact: true })).toHaveCSS('color', await toneOf(page, 'neutral'))
      await expect(row(23).locator(line)).toHaveText('Needs you: 1 · #307 for 45m')
      await expect(row(24).locator(line)).toHaveCount(0)
      const last = page.locator('main ul[aria-label="Not queued"] > li')
      await expect(last.locator(line)).toHaveText('Needs you: 1 · %25 for 5m')
      // Said once.
      await expect(last.getByText('needs you', { exact: true })).toHaveCount(0)
      await noSideways(page)
      expect(await a11yViolations(page, ['main [data-milestone-line]'])).toEqual([])
      clean(problems)
    })

    test(`the loose issues queue takes over the line of a row at work ${at}`, async ({ page, baseURL }) => {
      const loose = fixture<LooseIssues>(`${shop}/loose-issues`)
      const slow: WorkState = { state: 'slow', runs: 1, run: { state: 'slow', issueIID: 128, task: 'shop-128-implement', since: ago(12), command: true } }
      const problems = await open(page, baseURL, `${shop}?tab=loose`, size, colorScheme, {
        [shop]: { ...fixture<ProjectDetail>(shop), looseIssues: true },
        [`${shop}/loose-issues`]: { ...loose, items: loose.items.map((i) => (i.iid === 128 ? { ...i, work: slow } : i)) },
      })
      const row = (iid: number) => page.locator(`main [data-loose-row="${iid}"]`)
      await expect(row(128).locator('[data-loose-badge]')).toHaveText('Slow')
      await expect(row(128).locator('[data-loose-badge]')).toHaveCSS('color', await toneOf(page, 'progress'))
      await expect(row(128).locator('[data-loose-line]')).toHaveText('One command for 12m')
      // Without work a row keeps its own words.
      await expect(row(131).locator('[data-loose-line]')).toHaveText('In CI')
      await noSideways(page)
      expect(await a11yViolations(page, ['main [data-loose-badge]', 'main [data-loose-line]'])).toEqual([])
      clean(problems)
    })

    test(`the issue page says what goes on above and below the title ${at}`, async ({ page, baseURL }) => {
      const c = workCases[1]!
      const path = `${shop}/milestones/14/issues/281`
      const issue = fixture<IssueView>(path)
      const task = fixture<TaskResponse>(`${shop}/tasks/${issue.task}`)
      // The task's answer wins: it follows what the run does.
      const problems = await open(page, baseURL, path, size, colorScheme, {
        [path]: { ...issue, work: workCases[0]!.work },
        [`${shop}/tasks/${issue.task}`]: { ...task, task: { ...task.task, work: c.work } },
      })
      await expect(page.locator('main [data-issue-state]')).toHaveText(c.word)
      await expect(page.locator('main [data-issue-state]')).toHaveCSS('color', await toneOf(page, c.tone))
      await expect(page.locator('main [data-issue-work]')).toHaveText(c.line)
      await noSideways(page)
      expect(await a11yViolations(page, ['main [data-issue-work]'])).toEqual([])
      clean(problems)
    })
  }
}

// Now & next is a column from 1180 px, so it is checked there.
for (const colorScheme of ['light', 'dark'] as const) {
  test(`Now & next has the same words on its three pages in ${colorScheme}@1280`, async ({ page, baseURL }) => {
    const by = (iid: number) => workCases.find((c) => c.iid === iid)!
    const detail = fixture<ProjectDetail>(shop)
    const overview = fixture<OverviewView>('/overview')
    const base = { ...overview.working[0]!, namespace: 'team-a', project: 'shop', milestoneIID: 12 }
    const problems = await open(page, baseURL, `${shop}/milestones/12?tab=cockpit`, { width: 1280, height: 800 }, colorScheme, {
      [`${shop}/milestones/12`]: workMilestone,
      [shop]: { ...detail, milestones: detail.milestones.map((m) => (m.iid === 12 ? { ...m, tasks: workMilestone.tasks, spec: workMilestone.spec } : { ...m, tasks: [] })) },
      '/overview': {
        ...overview,
        working: [
          { ...base, issueIID: 302, title: 'Slow', task: 'shop-302-implement', work: by(302).work, ciWaits: [], held: [{ milestoneIID: 12, issueIID: 305, title: 'Held', reason: by(305).hold!.reason, work: by(305).work }] },
        ],
      },
    })
    const slow = '#302 Slow: one command for 12m · active 12m ago'
    const held = '#305 Waiting: held for 30m · An owner looks at the plan first.'
    for (const path of [`${shop}/milestones/12?tab=cockpit`, `${shop}?tab=cockpit`, '/']) {
      await page.goto(path)
      const panel = page.locator('main [data-now-next]').first()
      const row = (section: string, iid: number) => panel.locator(`[data-now-section="${section}"] [data-now-row="${iid}"]`)
      await expect(row('running', 302)).toContainText(slow)
      await expect(row('running', 302).locator('[data-dot="slow"]')).toBeVisible()
      await expect(row('waiting', 305)).toContainText(held)
      await expect(row('waiting', 305).locator('[data-dot="waiting"]')).toBeVisible()
      expect(await a11yViolations(page, ['main [data-now-row] .text'])).toEqual([])
    }
    clean(problems)
  })
}

// A5: orange means you. The pause waits for nobody, the issue has a question.
test('only what needs you is orange@1280', async ({ page, baseURL }) => {
  const asks = workCases.find((c) => c.word === 'Needs you')!
  const state: ProjectSummary['state'] = { state: 'needsYou', needs: { count: 1, issueIID: asks.iid, milestoneIID: 12, since: ago(45) } }
  const inbox = fixture<InboxResponse>('/inbox')
  const problems = await open(page, baseURL, `${shop}/milestones/12`, widths[2]!, 'light', {
    '/projects': fixture<ProjectSummary[]>('/projects').map((p) => (p.name === 'shop' ? { ...p, state } : p)),
    '/inbox': { ...inbox, items: inbox.items.filter((i) => i.project === 'shop').slice(0, 1) },
    [`${shop}/milestones/12`]: { ...workMilestone, state: 'paused', projectState: state },
  })
  const orange = await toneOf(page, 'warning')
  await expect(page.locator('main [data-issue] [data-work-state="needsYou"]')).toHaveCSS('color', orange)
  const others = page.locator('main [data-issue] [data-work-state]:not([data-work-state="needsYou"])')
  await expect(others).toHaveCount(workCases.length - 1)
  for (const b of await others.all()) await expect(b).not.toHaveCSS('color', orange)
  await expect(page.locator('main [data-stream-head] [data-dot="needsYou"]')).toBeVisible()
  await expect(page.locator('main').getByText('Autopilot paused', { exact: true }).first()).not.toHaveCSS('color', orange)
  clean(problems)
})

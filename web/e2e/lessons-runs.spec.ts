// Runs of the Lessons page (LessonRunList.vue, LessonRunNow.vue): each
// project's last run, outcome, cost, next run and Run now. Extra project
// data stays here so the shared fixtures can change on other issues.
// Run with npm run e2e.
import { expect, test, type Page } from '@playwright/test'
import { ago } from './fixtures/clock'
import { lessons, long } from './fixtures/lessons'
import { axe, expectFits, open, pickProject } from './lessons'

const day = 60 * 24
const shop = lessons.projects[1]!
const other = lessons.projects[0]!

// The shared fixtures still name an older outcome and give the long project a
// cost on a run that found too little. These rows match the Runs view.
const runs = {
  ...lessons,
  projects: [
    { ...other, lastOutcome: 'not enough evidence', lastCostUSD: undefined },
    { ...shop, lastOutcome: '1 proposal, 1 dropped: "Ask for a test": it has no evidence', lastCostUSD: 1.42 },
    {
      namespace: 'team-a',
      name: 'paused',
      enabled: false,
      running: false,
      lastRun: ago(3 * day),
      nextRun: ago(-4 * day),
      lastOutcome: '3 proposals',
      lastCostUSD: 0.5,
      canAct: true,
      canRun: true,
    },
  ],
}

const row = (page: Page, name: string) => page.locator('main tr', { has: page.locator(`[data-lesson-run="${name}"]`) })

for (const width of [375, 1280]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`Runs lists each project, fits and is green in axe in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      const s = await open(page, baseURL, '/lessons?view=runs', { width, view: runs })
      await expect(page.locator('[data-lesson-runs-line]')).toHaveText('Each project runs once a week. 2 of 3 had enough evidence last time.')
      await expect(page.locator('main [data-lesson-run]')).toHaveCount(3)

      await expect(row(page, 'shop')).toContainText('1 proposal, 1 dropped')
      await expect(row(page, 'shop')).toContainText('$1.42')
      await expect(row(page, 'shop').getByRole('button', { name: 'Run now of shop' })).toBeEnabled()

      await expect(row(page, long)).toContainText('Not enough evidence')
      await expect(row(page, long)).toContainText('No cost')
      await expect(row(page, long).getByRole('button', { name: `Run now of ${long}` })).toHaveCount(0)

      await expect(row(page, 'paused')).toContainText('Lessons are off')
      await expect(row(page, 'paused').getByRole('button', { name: 'Run now of paused' })).toBeDisabled()

      await expectFits(page, width)
      await axe(page)
      expect(s.problems).toEqual([])
    })
  }

  test(`open the dropped reasons, start a run, and follow the filter@${width}`, async ({ page, baseURL }) => {
    const s = await open(page, baseURL, '/lessons?view=runs', { width, view: runs })
    const reasons = page.getByRole('button', { name: 'Reasons of dropped proposals of shop' })
    await expect(reasons).toHaveAttribute('aria-expanded', 'false')
    await reasons.click()
    await expect(reasons).toHaveAttribute('aria-expanded', 'true')
    await expect(page.getByText('"Ask for a test": it has no evidence')).toBeVisible()

    const reads = s.reads.length
    await page.getByRole('button', { name: 'Run now of shop' }).click()
    await expect(page.getByText('Run requested', { exact: true })).toBeVisible()
    expect(s.posts).toEqual(['/projects/team-a/shop/lessons/run'])
    await expect.poll(() => s.reads.length).toBeGreaterThan(reads)

    await row(page, 'paused').locator('[data-lessons-run-wrap]').hover()
    await expect(page.getByRole('tooltip')).toContainText('Lessons are off for paused.')

    await pickProject(page, 'shop')
    await expect(page.locator('main [data-lesson-run]')).toHaveCount(1)
    await expect(page.locator('main [data-lesson-run="shop"]')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Run now of shop' })).toBeVisible()
    await page.goto(`/lessons?view=runs&project=team-a%2F${long}`)
    await expect(page.locator('main [data-lesson-run]')).toHaveCount(1)
    await expect(page.locator(`main [data-lesson-run="${long}"]`)).toBeVisible()
    await expect(page.locator('main [data-lessons-run]')).toHaveCount(0)
    await expectFits(page, width)
    expect(s.problems).toEqual([])
  })
}

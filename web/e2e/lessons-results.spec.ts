// Results of the Lessons page (LessonResults.vue): the order, Show older, the
// row of every verdict, opening rows and the empty state. Run with npm run e2e.
import { expect, test } from '@playwright/test'
import { ago } from './fixtures/clock'
import { change, lessons, long } from './fixtures/lessons'
import { axe, card, cards, expectFits, ids, open } from './lessons'
import { sync } from './loose'

test("the server's order, and Show older pages within the filter@1280", async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons?view=results&project=team-a%2Fshop')
  await expect(cards(page)).toHaveCount(20)
  expect((await ids(page)).slice(0, 7)).toEqual([59, 58, 61, 62, 63, 50, 49])
  const older = page.locator('main [data-list-older]')
  await older.click()
  await expect(cards(page)).toHaveCount(40)
  // A live update reads the shown pages again.
  const before = s.reads.length
  await sync(page)
  await expect.poll(() => s.reads.slice(before).filter((q) => q.includes('before=')).length).toBeGreaterThan(0)
  await expect(cards(page)).toHaveCount(40)
  await older.click()
  await expect(cards(page)).toHaveCount(47)
  await expect(older).toHaveCount(0)
  const shown = await ids(page)
  expect(new Set(shown).size).toBe(47)
  expect(shown.at(-1), 'the expired one is last').toBe(60)
  expect(s.reads.every((q) => q.includes('project=team-a%2Fshop'))).toBe(true)
  expect(s.problems).toEqual([])
})

const day = (daysAgo: number) => new Date(ago(daysAgo * 24 * 60)).toLocaleDateString('en-US', { day: 'numeric', month: 'short' })
// 64 has merged and waits for the operator's release.
const every = { ...lessons, rows: [...lessons.rows, { ...lessons.rows.find((r) => r.id === 63)!, id: 64, landedAt: ago(2 * 24 * 60) }] }

for (const width of [375, 1280]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`a row of every verdict, closed and open, in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      const s = await open(page, baseURL, '/lessons?view=results', { width, view: every })
      await expect(page.locator('[data-lessons-summary]')).toHaveText('1 lesson helped, 1 got worse. Each row counts how often its problem came back.')
      for (const [id, badge, shares, line] of [
        [59, 'Got worse', '9.8% → 28.9%', 'shop · came back in 11 of 38 issues, about 4 expected'],
        [58, 'Helped', '8.3% → 1.0%', 'shop · came back in 1 of 96 issues, about 8 expected'],
        [61, 'No clear change', '7.8% → 4.1%', 'shop · came back in 2 of 49 issues, about 4 expected'],
        [62, 'Too early', '14.6% → 15.0%', 'shop · came back in 3 of 20 issues, about 1 more needed'],
        [57, 'Too early', '25.0% → 50.0%', `${long} · found in 1 of 2 milestones by the weekly runs, about 10 more needed, next check on ${day(-4)}`],
        [64, 'Not live yet', '', `shop · merged on ${day(2)}, starts with the next operator release`],
        [63, 'Not live yet', '', 'shop · its issue #463 is open'],
        [50, 'Dismissed', '', `shop · dismissed by ada on ${day(30)}: We do this already.`],
      ] as const) {
        const row = card(page, id)
        await expect(row.locator('[data-lesson-badge]')).toHaveText(badge)
        await expect(row.locator('[data-lesson-line]')).toHaveText(line)
        if (shares) await expect(row.locator('[data-lesson-shares]')).toHaveText(`Before and after: ${shares}`)
        else await expect(row.locator('[data-lesson-shares]')).toHaveCount(0)
      }
      await expect(page.locator('main [data-lesson-toggle][aria-expanded=true]'), 'all rows start closed').toHaveCount(0)
      await expect(page.locator('main')).not.toContainText(/review findings/i)

      // Several can be open, also over a live reload.
      const toggle = (id: number) => card(page, id).locator('[data-lesson-toggle]')
      const details = (id: number) => card(page, id).locator('[data-lesson-details]')
      await toggle(59).click()
      await toggle(61).click()
      await expect(details(59).getByRole('link', { name: 'Issue #459' })).toBeVisible()
      await expect(details(61).locator('[data-lesson-change]')).toHaveCount(0)
      await details(61).locator('[data-lesson-show-change]').click()
      expect(await details(61).locator('[data-lesson-change]').textContent()).toBe(change)
      await details(61).locator('[data-lesson-show-why]').click()
      await expect(details(61).locator('[data-lesson-evidence]')).toBeVisible()
      await toggle(57).click()
      s.all.rows.find((r) => r.id === 61)!.title = 'Another title'
      await sync(page)
      await expect(toggle(61)).toHaveText('Another title')
      await expect(details(59)).toBeVisible()
      await expect(details(61)).toBeVisible()
      await expectFits(page, width)
      await axe(page)
      await page.screenshot({ path: `e2e-results/lessons-results-open-${colorScheme}-${width}.png` })
      await toggle(59).click()
      await expect(details(59)).toBeHidden()
      await expect(details(61)).toBeVisible()
      expect(s.problems).toEqual([])
    })
  }
}

test('on a phone the badge, the shares and the chevron are in the first line@375', async ({ page, baseURL }) => {
  await open(page, baseURL, '/lessons?view=results', { width: 375 })
  const box = async (at: string) => (await card(page, 59).locator(at).boundingBox())!
  const badge = await box('[data-lesson-badge]')
  const title = await box('[data-lesson-toggle]')
  const middle = (b: typeof badge) => b.y + b.height / 2
  for (const at of ['[data-lesson-shares]', '[data-lesson-toggle] > :last-child']) expect(Math.abs(middle(await box(at)) - middle(badge)), at).toBeLessThan(4)
  expect(title.y).toBeGreaterThanOrEqual(badge.y + badge.height)
  expect((await box('[data-lesson-line]')).y).toBeGreaterThanOrEqual(title.y + title.height)
})

test('a linked row that was closed stays closed over a live reload@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons#lesson-61')
  const toggle = card(page, 61).locator('[data-lesson-toggle]')
  await expect(card(page, 61)).toBeFocused()
  await toggle.click()
  s.all.rows.find((r) => r.id === 61)!.title = 'Another title'
  await sync(page)
  await expect(toggle).toHaveText('Another title')
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  expect(s.problems).toEqual([])
})

test('Show older goes on from one verdict to the next@1280', async ({ page, baseURL }) => {
  const helped = lessons.rows.find((r) => r.id === 58)!
  const many = Array.from({ length: 22 }, (_, i) => ({ ...helped, id: 200 + i }))
  const s = await open(page, baseURL, '/lessons?view=results', { view: { ...lessons, rows: [...lessons.rows, ...many] } })
  const badges = page.locator('main [data-lesson-badge]')
  await expect(badges).toHaveText(['Got worse', ...Array<string>(19).fill('Helped')])
  await expect(page.locator('[data-lessons-summary]')).toContainText('At least 19 lessons helped, 1 got worse.')
  await page.locator('main [data-list-older]').click()
  await expect(badges).toHaveCount(40)
  await expect(badges.nth(23)).toHaveText('Helped')
  await expect(badges.nth(24)).toHaveText('No clear change')
  await expect(page.locator('[data-lessons-summary]')).toContainText('23 lessons helped, 1 got worse.')
  expect(s.problems).toEqual([])
})

test('without proposals the page says when the first ones come@1280', async ({ page, baseURL }) => {
  const projects = lessons.projects.map((p) => ({ ...p, lastRun: undefined }))
  const s = await open(page, baseURL, '/lessons', { view: { projects, rows: [] } })
  await expect(page.locator('main [data-lessons-empty]')).toContainText('The first run comes within a day')
  expect(s.problems).toEqual([])
})

test('an open row says what is counted, how sure it is and what else changed@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons?view=results')
  const row = async (id: number) => {
    await card(page, id).locator('[data-lesson-toggle]').click()
    return card(page, id).locator('[data-lesson-details]')
  }
  const jobs = await row(61)
  await expect(jobs.locator('[data-lesson-counted]')).toHaveText('Counts issues where rust:test, rust:lint, node:lint, build:wasm or test:coverage went red.')
  await expect(jobs.locator('[data-lesson-figures]')).toHaveText(/Before\s*7\.8% 37 of 475 issues, 30 days\s*After\s*4\.1% 2 of 49 issues/)
  await expect(jobs.locator('[data-lesson-chance]')).toHaveText(/^About 4 were expected without the lesson\. 2 can still be chance\. The count goes on until .+\.$/)
  await expect(jobs.locator('[data-week-bar]')).toHaveCount(11)
  await expect(jobs.locator('[data-week-live]')).toHaveCount(1)
  await expect(jobs.getByRole('img', { name: /^Share of issues with the problem by week, from/ })).toBeVisible()
  await expect(jobs.getByRole('list', { name: 'The weeks' }).getByRole('listitem')).toHaveCount(11)
  await expect(jobs.getByRole('list', { name: 'Also changed around then' }).getByRole('listitem')).toHaveText([
    /^Lesson “Lesson 58” went live on/,
    /^The built-in prompt of implement changed on/,
    /^review first ran with claude-opus-5-5 on/,
    '2 more',
  ])
  await expect(jobs.locator('[data-lesson-changed]')).toContainText('not why')
  await expect(jobs).not.toContainText(/review findings/i)

  // By the weekly run: no chart, and the marked evidence with its links.
  const runs = await row(57)
  await expect(runs.locator('[data-lesson-counted]')).toContainText('found the same problem again: Reviewers find a path without a test in every milestone.')
  await expect(runs.locator('[data-lesson-weeks]')).toHaveCount(0)
  await expect(runs.locator('[data-lesson-changed]')).toContainText('Nothing else changed in the project.')
  await expect(runs.locator('[data-lesson-marked]')).toContainText('The new endpoint has no test (2 findings)')
  await expect(runs.locator('[data-lesson-marked]').getByRole('link', { name: '%21' })).toHaveAttribute('href', /\/milestones\/21$/)

  const dismissed = await row(50)
  await expect(dismissed.locator('[data-lesson-reason]')).toHaveText('Reason: We do this already.')
  await expect(dismissed.locator('[data-lesson-change]')).toBeVisible()
  await expect(dismissed.locator('[data-lesson-evidence]')).toBeVisible()
  await expect(dismissed.locator('[data-lesson-chance]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

for (const width of [375, 1280]) {
  test(`a lesson that got worse is undone once, by an owner@${width}`, async ({ page, baseURL }) => {
    let answered = () => {}
    const hold = new Promise<void>((resolve) => (answered = resolve))
    const s = await open(page, baseURL, '/lessons?view=results#lesson-59', { width, hold })
    const row = card(page, 59)
    const undo = row.locator('[data-lesson-undo]')
    await undo.click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText('take back exactly the change that issue #459 made')
    await expect(dialog).toContainText('This opens an issue in shop,')
    await expect(dialog).toContainText('there is no second approval')
    await expect(dialog.locator('[data-lesson-undo-confirm]')).toBeEnabled()
    // The dialog fades in; a colour half way is no finding.
    await dialog.evaluate((e) => Promise.allSettled(e.getAnimations({ subtree: true }).map((a) => a.finished)).then(() => undefined))
    await axe(page, '[role="dialog"]')
    expect(s.posts, 'nothing is sent before the confirmation').toEqual([])
    await dialog.locator('[data-lesson-undo-confirm]').dblclick()
    await expect(dialog.locator('[data-lesson-undo-confirm]')).toBeDisabled()
    answered()
    await expect(page.getByText('Undo: issue #513 is open', { exact: true })).toBeVisible()
    await expect(row.locator('[data-lesson-undo-issue]')).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/issues/513')
    await expect(undo).toHaveCount(0)
    await expect(row).toBeFocused()
    expect(s.posts).toEqual(['/projects/team-a/shop/lessons/59/undo'])
    await expectFits(page, width)
    expect(s.problems).toEqual([])
  })
}

test('no other verdict offers the undo@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons?view=results', { view: every })
  for (const id of [58, 61, 62, 63]) {
    await card(page, id).locator('[data-lesson-toggle]').click()
    await expect(card(page, id).locator('[data-lesson-counted]')).toBeVisible()
  }
  await expect(page.locator('[data-lesson-undo], [data-lesson-undo-who]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('who may not undo a lesson reads who may@1280', async ({ page, baseURL }) => {
  const rows = lessons.rows.map((r) => (r.id === 59 ? { ...r, project: long } : r))
  const s = await open(page, baseURL, '/lessons?view=results#lesson-59', { view: { ...lessons, rows } })
  await expect(card(page, 59).locator('[data-lesson-undo-who]')).toHaveText("Only the project's owners may undo a lesson: ada, bob.")
  await expect(card(page, 59).locator('[data-lesson-undo]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

for (const [name, refuse] of [
  ['shows the reason of the server', { status: 409, error: 'the lesson is already undone' }],
  ['without a GitLab connection offers to connect', { status: 409, error: 'connect your GitLab account first', login: '/oauth2/gitlab/login' }],
] as const) {
  test(`a refused undo ${name}@1280`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/lessons?view=results#lesson-59', { refuse })
    await card(page, 59).locator('[data-lesson-undo]').click()
    await page.locator('[data-lesson-undo-confirm]').click()
    await expect(page.getByText(refuse.error, { exact: true })).toBeVisible()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    if ('login' in refuse) await expect(page.getByRole('link', { name: 'Connect GitLab' })).toHaveAttribute('href', `/oauth2/gitlab/login?return=${encodeURIComponent('/lessons?view=results#lesson-59')}`)
  })
}

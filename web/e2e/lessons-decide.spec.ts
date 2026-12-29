// To decide of the Lessons page (LessonDecide.vue, LessonActions.vue): Accept
// and Dismiss with their dialogs, the non-owner's view, the plain text and the
// warning about hidden characters. Run with npm run e2e.
import { expect, test } from '@playwright/test'
import { change, hidden, lessons } from './fixtures/lessons'
import { journeyAt } from './journey'
import { axe, card, expectFits, expectNumbers, expectView, ids, open, tab, toggle } from './lessons'
import { sync } from './loose'

test('an owner accepts one proposal and dismisses another; both leave the Inbox@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  await expectNumbers(page, 'To decide 3', 'Results 48')
  const inboxLink = page.getByRole('link', { name: /^Inbox/ }).first()
  await expect(inboxLink).toContainText('3')

  await card(page, 103).locator('[data-lesson-accept]').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('This opens an issue in shop,')
  await expect(dialog).toContainText('there is no second approval')
  expect(s.posts, 'nothing is sent before the confirmation').toEqual([])
  await dialog.locator('[data-lesson-accept-confirm]').click()
  await expect(page.getByText('Accepted: issue #512 is open', { exact: true })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Open #512' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/issues/512')
  await expect(card(page, 103)).toHaveCount(0)
  await expect(card(page, 102), 'the focus moves on to the next one').toBeFocused()
  await expect(toggle(page, 102), 'which opens').toHaveAttribute('aria-expanded', 'true')

  await card(page, 102).locator('[data-lesson-dismiss]').click()
  await dialog.getByLabel('Reason (optional)').fill('We do this already.')
  await dialog.locator('[data-lesson-dismiss-confirm]').click()
  await expect(card(page, 102)).toHaveCount(0)
  expect(s.posts).toEqual(['/projects/team-a/shop/lessons/103/accept', '/projects/team-a/shop/lessons/102/dismiss'])
  expect(s.bodies).toEqual([{}, { reason: 'We do this already.' }])

  await expectNumbers(page, 'To decide 1', 'Results 50')
  await tab(page, 'Results').click()
  await expect(card(page, 103)).toHaveAttribute('data-lesson-state', 'accepted')
  await expect(card(page, 103).locator('[data-lesson-line]')).toHaveText('shop · its issue #512 is open')
  await expect(card(page, 103).locator('[data-lesson-accept]')).toHaveCount(0)
  await expect(card(page, 102)).toHaveAttribute('data-lesson-state', 'dismissed')
  await expect(card(page, 102).locator('[data-lesson-line]')).toHaveText(/^shop · dismissed by jo on .+: We do this already\.$/)

  // The rail's count follows without a live event; the Inbox has the last one.
  await expect(inboxLink).toContainText('1')
  await inboxLink.click()
  await expect(page.locator('main [data-inbox-kind="lesson"]')).toHaveCount(1)
  expect(s.problems).toEqual([])
})

test('the order, the plain text and the evidence links@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  await expect(card(page, 103)).toBeVisible()
  expect(await ids(page)).toEqual([103, 102, 101])

  const pre = card(page, 103).locator('[data-lesson-change]')
  expect(await pre.textContent()).toBe(change)
  await expect(pre.locator('img, strong, h2')).toHaveCount(0)
  expect(await pre.evaluate((e) => e.scrollWidth - e.clientWidth), 'the long line wraps').toBe(0)

  await expect(card(page, 103).getByRole('link', { name: '%13' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/milestones/13')
  await expect(card(page, 103).getByRole('link', { name: '#281' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/issues/281')
  expect(s.problems).toEqual([])
})

test("another project's proposals have no buttons but name who may act@1280", async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  await toggle(page, 101).click()
  await expect(card(page, 101).locator('[data-lesson-who]')).toHaveText("Only the project's owners may accept or dismiss: ada, bob.")
  await expect(card(page, 101).locator('[data-lesson-accept], [data-lesson-dismiss], [data-lesson-merge]')).toHaveCount(0)
  await expect(card(page, 103).locator('[data-lesson-accept], [data-lesson-dismiss]')).toHaveCount(2)
  expect(s.problems).toEqual([])
})

test('Accept with the queue off, and for the operator@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons', { take: false })
  const dialog = page.getByRole('dialog')
  await expect(card(page, 103).locator('[data-lesson-merge]')).toHaveText('The merge waits for a person.')
  await toggle(page, 102).click()
  await expect(card(page, 102).locator('[data-lesson-merge]'), "the operator's queue is not known").toHaveCount(0)
  await card(page, 102).locator('[data-lesson-accept]').click()
  await expect(dialog).toContainText("the operator's own project, not in shop")
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toHaveCount(0)
  await card(page, 103).locator('[data-lesson-accept]').click()
  await expect(dialog).toContainText('The merge then waits for a person.')
  await dialog.locator('[data-lesson-accept-confirm]').click()
  await expect(page.getByText("The project's loose issues queue is off.", { exact: true })).toBeVisible()
  expect(s.posts).toEqual(['/projects/team-a/shop/lessons/103/accept'])
  expect(s.problems).toEqual([])
})

test('a refused Accept shows the reason of the server@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/lessons', { refuse: { status: 409, error: 'the proposal is already decided' } })
  await card(page, 103).locator('[data-lesson-accept]').click()
  await page.locator('[data-lesson-accept-confirm]').click()
  await expect(page.getByText('the proposal is already decided', { exact: true })).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
})

test('Accept without a GitLab connection offers to connect@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/lessons', { refuse: { status: 409, error: 'connect your GitLab account first', login: '/oauth2/gitlab/login' } })
  await card(page, 103).locator('[data-lesson-accept]').click()
  await page.locator('[data-lesson-accept-confirm]').click()
  await expect(page.getByRole('link', { name: 'Connect GitLab' })).toHaveAttribute('href', '/oauth2/gitlab/login?return=%2Flessons%23lesson-103')
})

test('a reload during Accept keeps the dialog until the answer@1280', async ({ page, baseURL }) => {
  let answered = () => {}
  const hold = new Promise<void>((resolve) => (answered = resolve))
  const s = await open(page, baseURL, '/lessons', { hold })
  await card(page, 103).locator('[data-lesson-accept]').click()
  await page.locator('[data-lesson-accept-confirm]').click()
  await expect.poll(() => s.posts.length).toBe(1)
  // The live event reads the list again: the claim is in it, so To decide no
  // longer has the proposal, but its dialog waits for the answer.
  await sync(page)
  await expectNumbers(page, 'To decide 2', 'Results 49')
  await expect(page.getByRole('dialog')).toBeVisible()
  answered()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByText('Accepted: issue #512 is open', { exact: true })).toBeVisible()
  await expect(card(page, 103)).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('hidden characters of a proposal are written out with a warning@1280', async ({ page, baseURL }) => {
  const rows = lessons.rows.map((r) => (r.id === 103 ? { ...r, change: hidden } : r))
  const s = await open(page, baseURL, '/lessons', { view: { ...lessons, rows } })
  await expect(card(page, 103).locator('[data-lesson-change]')).toHaveText('Add a test.\\u{202E}\\u{E0041}')
  await expect(card(page, 103).locator('[data-lesson-hidden]')).toContainText('normally invisible')
  const [warning, accept] = await Promise.all(['hidden', 'accept'].map((at) => card(page, 103).locator(`[data-lesson-${at}]`).boundingBox()))
  expect(warning!.y, 'the warning comes before Accept').toBeLessThan(accept!.y)
  await toggle(page, 102).click()
  await expect(card(page, 102).locator('[data-lesson-change]')).toBeVisible()
  await expect(card(page, 102).locator('[data-lesson-hidden]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

for (const width of [375, 1280]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`the dialogs are green in axe in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      const s = await open(page, baseURL, '/lessons', { width })
      for (const action of ['accept', 'dismiss']) {
        await card(page, 103).locator(`[data-lesson-${action}]`).click()
        await expect(page.locator(`[data-lesson-${action}-confirm]`)).toBeEnabled()
        // The dialog fades in; a colour half way is no finding.
        await page.getByRole('dialog').evaluate((e) => Promise.allSettled(e.getAnimations({ subtree: true }).map((a) => a.finished)).then(() => undefined))
        await axe(page, '[role="dialog"]')
        if (action === 'accept') await page.screenshot({ path: `e2e-results/lessons-accept-${colorScheme}-${width}.png` })
        await page.getByRole('button', { name: 'Cancel' }).click()
        await expect(page.getByRole('dialog')).toHaveCount(0)
      }
      expect(s.problems).toEqual([])
    })
  }
}

for (const width of [375, 1280]) {
  test(`the first proposal is open with all it takes to decide@${width}`, async ({ page, baseURL }) => {
    const s = await open(page, baseURL, '/lessons', { width })
    const first = card(page, 103)
    await expect(first.locator('[data-lesson-badge]')).toHaveText('Project guide')
    await expect(first.locator('[data-lesson-line]')).toHaveText('shop · The job unit fails because a changed handler has no test.')
    await expect(first.locator('[data-lesson-left]')).toHaveText('28 days left')
    await expect(first.locator('[data-lesson-know]')).toHaveText('9 of 140 issues had the problem in the last 30 days (6.4%). It is counted by its CI job. A verdict takes about 47 issues.')
    await expect(first.locator('[data-lesson-merge]')).toHaveText('It merges by itself: the queue takes the issue.')
    await expect(first.locator('[data-lesson-accept]')).toBeVisible()
    await expect(first.locator('[data-lesson-dismiss]')).toBeVisible()
    await expect(card(page, 102).locator('[data-lesson-badge]')).toHaveText('Operator prompt')
    await expect(toggle(page, 102)).toHaveAttribute('aria-expanded', 'false')
    await expectFits(page, width)
    await axe(page)
    expect(s.problems).toEqual([])
  })

  test(`after Accept the toast leads to the lesson in Results@${width}`, async ({ page, baseURL }) => {
    const s = await open(page, baseURL, '/lessons', { width })
    await card(page, 103).locator('[data-lesson-accept]').click()
    await page.locator('[data-lesson-accept-confirm]').click()
    await page.getByRole('link', { name: 'See it in Results' }).click()
    await expect(page).toHaveURL(/\/lessons\?view=results#lesson-103$/)
    await expectView(page, 'Results')
    await expect(card(page, 103).locator('[data-lesson-badge]')).toHaveText('Not live yet')
    await expect(toggle(page, 103)).toHaveAttribute('aria-expanded', 'true')
    expect(s.problems).toEqual([])
  })

  test(`with nothing to decide the page names the next run and links to Results@${width}`, async ({ page, baseURL }) => {
    const view = { ...lessons, rows: lessons.rows.filter((r) => r.state !== 'open') }
    const s = await open(page, baseURL, '/lessons?view=decide', { width, view })
    const empty = page.locator('[data-lesson-view="decide"] [data-lessons-empty]')
    await expect(empty).toContainText('Nothing to decide.')
    await expect(empty).toContainText(/The next run is on .+, for .+\./)
    await expectFits(page, width)
    await axe(page)
    await empty.getByRole('link', { name: 'See the results' }).click()
    await expectView(page, 'Results')
    expect(s.problems).toEqual([])
  })
}

test('a live reload opens and closes nothing, and a decision leaves an open row alone@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  await toggle(page, 103).click()
  s.all.rows.unshift({ ...s.all.rows[0]!, id: 104, title: 'A new one' })
  await sync(page)
  await expect(card(page, 104)).toBeVisible()
  await expect(page.locator('main [data-lesson-toggle][aria-expanded=true]:visible')).toHaveCount(0)
  await toggle(page, 104).click()
  await toggle(page, 101).click()
  await card(page, 104).locator('[data-lesson-dismiss]').click()
  await page.locator('[data-lesson-dismiss-confirm]').click()
  await expect(card(page, 104)).toHaveCount(0)
  await expect(toggle(page, 101)).toHaveAttribute('aria-expanded', 'true')
  await expect(toggle(page, 103)).toHaveAttribute('aria-expanded', 'false')
  expect(s.problems).toEqual([])
})

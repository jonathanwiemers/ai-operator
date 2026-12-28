// The Add issues view of the Loose issues tab (LooseOpenIssues.vue): ticking
// issues without a milestone and handing them to autopilot posts one take
// command to the Queue task, its answer shows as a toast and Queue has them
// after the reload; the search; and when the issues are read from GitLab.
// Run with npm run e2e (built UI, Chromium).
import { expect, test, type Page } from '@playwright/test'
import { looseIssues, looseItems, looseOpenIssues, loosePilot } from './fixtures/loose'
import { journeyAt } from './journey'
import { axe, fitViewport, open, projectPath, row, server, settled, showView, sync, toast } from './loose'

const openSection = (page: Page) => page.locator('[data-loose-open]')
const issuesTable = (page: Page) => page.locator('[data-loose-issues]')
const issueRows = (page: Page) => issuesTable(page).locator('tbody tr')
const tickNumbers = (page: Page) => issuesTable(page).locator('[data-loose-tick]')
const search = (page: Page) => page.getByRole('textbox', { name: 'Search issues' })
const showQueue = (page: Page) => page.getByRole('button', { name: 'Show queue' })
const takeButton = (page: Page) => page.getByRole('button', { name: /^Hand to autopilot/ })

for (const width of [375, 1280]) {
  test(`an owner hands #350 and #421 to autopilot and drops one@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server()
    await open(page, baseURL, s, { width, view: 'add' })
    // The tab sits right after the Cockpit.
    const tabs = page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link')
    await expect(tabs).toHaveText(['Milestones', 'History', 'Cockpit', 'Loose issues', 'Decisions', 'Metrics'])

    await expect(takeButton(page)).toHaveText('Hand to autopilot (0)')
    await expect(takeButton(page)).toBeDisabled()
    // Issues in the queue are hidden; a search shows them, not to be ticked.
    await expect(issueRows(page)).toHaveCount(3)
    await expect(page.locator('[data-loose-in-queue]')).toHaveCount(0)
    await search(page).fill('#190')
    await expect(issueRows(page)).toHaveCount(1)
    await expect(issuesTable(page).getByRole('checkbox')).toHaveCount(0)
    await expect(issuesTable(page).locator('[data-loose-in-queue="190"]')).toHaveText('in queue')
    await search(page).fill('')
    // Ticked in this order: #350 first.
    await issuesTable(page).getByRole('checkbox', { name: 'Select #350' }).click()
    await issuesTable(page).getByRole('checkbox', { name: 'Select #421' }).click()
    await expect(takeButton(page)).toHaveText('Hand to autopilot (2)')
    await takeButton(page).click()
    await expect.poll(() => s.posts).toEqual(['{"cmd":"take","issues":[350,421]}'])
    await expect(takeButton(page)).toHaveText('Hand to autopilot (0)')

    // The operator takes both; the view reloads with them pending.
    s.replies[0] = 'Taken into the loose issues queue: #350, #421.'
    s.view = {
      ...looseIssues,
      items: [...looseItems, { iid: 350, title: 'Flaky helm-lint', webURL: '', state: 'Pending', section: 'next' }, { iid: 421, title: 'Runner timeout in the e2e job', webURL: '', state: 'Pending', section: 'next' }],
    }
    const reads = s.openReads
    await sync(page)
    await expect(toast(page, 'Taken into the loose issues queue: #350, #421.')).toBeVisible()
    // Both leave the list, although GitLab's answer still has them.
    await expect(issueRows(page)).toHaveCount(1)
    await expect(issueRows(page)).toContainText('Runner timeout in the lint job')
    await expect.poll(() => s.openReads).toBeGreaterThan(reads)
    // At 375 px nothing scrolls sideways.
    expect(await openSection(page).evaluate((e) => [e, ...e.querySelectorAll('*')].filter((x) => (x === e || /auto|scroll/.test(getComputedStyle(x).overflowX)) && x.scrollWidth > x.clientWidth).length)).toBe(0)

    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])

    // Queue has them in the order they were ticked.
    await showView(page, 'Queue')
    const next = page.locator('[data-loose-section="next"]')
    await expect(next.locator('tbody tr')).toHaveCount(3)
    await expect(next.locator('[data-loose-place]')).toHaveText(['1', '2', '3'])
    await expect(next.locator('tbody tr').nth(1).locator('#loose-350')).toBeVisible()
    await expect(next.locator('tbody tr').nth(2).locator('#loose-421')).toBeVisible()

    // Drop #190 from its ⋯ menu.
    await row(page, 190).getByRole('button', { name: 'Actions for #190' }).click()
    await expect(page.getByRole('menuitem')).toHaveText(['Drop'])
    await page.getByRole('menuitem', { name: 'Drop' }).click()
    await expect.poll(() => s.posts[1]).toBe('{"cmd":"drop","issue":190}')
    s.replies[1] = '#190 left the queue: dropped by @ada.'
    await sync(page)
    await expect(toast(page, '#190 left the queue: dropped by @ada.')).toBeVisible()
    // Only the hand-over's toast leads to the queue.
    await expect(page.locator('[data-slot="wrapper"]', { has: toast(page, '#190 left the queue: dropped by @ada.') }).getByRole('button')).toHaveCount(0)
    expect(s.problems).toEqual([])
  })
}

// #1230 is above #1147 in the list, so their order can only come from the ticks.
const three = [
  { ...looseOpenIssues[0]!, iid: 1230, title: 'Let the pilot read the operator log' },
  { ...looseOpenIssues[0]!, iid: 1147, title: 'Bump the Go toolchain' },
  { ...looseOpenIssues[0]!, iid: 1115, title: 'Flaky toolchain image' },
]

// Acceptance 5 of "the Loose issues tab has one view per job".
for (const width of [375, 1280]) {
  test(`ticks are numbered, stay over a look at Done, and the hand-over leads to Queue@${width}`, async ({ page, baseURL }) => {
    const s = server()
    s.open.json = { issues: three }
    await open(page, baseURL, s, { width, view: 'add' })
    const box = (iid: number) => issuesTable(page).getByRole('checkbox', { name: `Select #${iid}` })
    const number = (iid: number) => page.locator(`[data-loose-tick="${iid}"]`)
    await expect(openSection(page)).toContainText('They start in the order you tick them.')
    await expect(tickNumbers(page)).toHaveCount(0)
    await box(1147).click()
    await box(1230).click()
    await expect(number(1147)).toHaveText('1')
    await expect(number(1230)).toHaveText('2')
    await expect(box(1230)).toHaveAccessibleName('Select #1230, number 2')
    await box(1147).click()
    await expect(number(1147)).toHaveCount(0)
    await expect(number(1230)).toHaveText('1')
    // The number is part of the box's hit area, 44 px high on a phone.
    await number(1230).click()
    await expect(tickNumbers(page)).toHaveCount(0)
    if (width < 760) expect((await page.locator('label', { has: page.locator('[data-loose-select="1147"]') }).boundingBox())!.height).toBeGreaterThanOrEqual(44)
    await box(1147).click()
    await box(1230).click()

    await showView(page, 'Done')
    await showView(page, 'Add issues')
    await expect(number(1147)).toHaveText('1')
    await expect(number(1230)).toHaveText('2')
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])

    await takeButton(page).click()
    await expect.poll(() => s.posts).toEqual(['{"cmd":"take","issues":[1147,1230]}'])
    s.replies[0] = 'Taken into the loose issues queue: #1147, #1230.'
    s.view = { ...looseIssues, items: [...looseItems, ...[1147, 1230].map((iid) => ({ iid, title: `Issue ${iid}`, webURL: '', state: 'Pending' as const, section: 'next' as const }))] }
    await sync(page)
    await expect(showQueue(page)).toBeVisible()
    await expect(openSection(page)).toBeVisible()
    await showQueue(page).click()
    await expect(page).toHaveURL(`${projectPath}?tab=loose`)
    await expect(page.locator('#loose-1147')).toBeVisible()
    await expect(page.locator('#loose-1230')).toBeVisible()
    const ids = await page.locator('#loose-1147, #loose-1230').evaluateAll((els) => els.map((e) => e.id))
    expect(ids).toEqual(['loose-1147', 'loose-1230'])
    expect(s.problems).toEqual([])
  })
}

test('leaving the tab clears the ticks', async ({ page, baseURL }) => {
  const s = server()
  await open(page, baseURL, s, { view: 'add' })
  await issuesTable(page).getByRole('checkbox', { name: 'Select #350' }).click()
  await expect(tickNumbers(page)).toHaveCount(1)
  const tabs = page.locator('main').getByRole('navigation', { name: 'View' })
  await tabs.getByRole('link', { name: 'Milestones' }).click()
  await expect(openSection(page)).toHaveCount(0)
  await tabs.getByRole('link', { name: 'Loose issues' }).click()
  await showView(page, 'Add issues')
  await expect(issueRows(page)).toHaveCount(3)
  await expect(tickNumbers(page)).toHaveCount(0)
  await expect(takeButton(page)).toHaveText('Hand to autopilot (0)')
})

test('a take that is refused completely has no Show queue', async ({ page, baseURL }) => {
  const s = server()
  await open(page, baseURL, s, { view: 'add' })
  await issuesTable(page).getByRole('checkbox', { name: 'Select #350' }).click()
  await takeButton(page).click()
  await expect.poll(() => s.posts.length).toBe(1)
  s.replies[0] = 'Not taken: #350 is closed.'
  await sync(page)
  await expect(toast(page, 'Not taken: #350 is closed.')).toBeVisible()
  await expect(showQueue(page)).toHaveCount(0)
  expect(s.problems).toEqual([])
})

for (const width of [375, 1280]) {
  test(`a reader without the right to take gets no checkboxes and learns who may@${width}`, async ({ page, baseURL }) => {
    const s = server({ ...looseIssues, take: false })
    await open(page, baseURL, s, { width, view: 'add' })
    await expect(issueRows(page)).toHaveCount(3)
    await expect(openSection(page).getByRole('checkbox')).toHaveCount(0)
    await expect(takeButton(page)).toHaveCount(0)
    await expect(page.locator('[data-loose-order]')).toHaveCount(0)
    await expect(page.locator('[data-loose-owners]')).toContainText('Who may act: ada@example.com.')
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

test('the open issues are read when Add issues is first opened, once, and its ticks stay across views', async ({ page, baseURL }) => {
  const s = server()
  await open(page, baseURL, s)
  await expect(row(page, 128)).toBeVisible()
  await settled(page)
  expect(s.openReads).toBe(0)
  await showView(page, 'Add issues')
  await issuesTable(page).getByRole('checkbox', { name: 'Select #350' }).click()
  await expect(takeButton(page)).toHaveText('Hand to autopilot (1)')
  await showView(page, 'Done')
  await expect(takeButton(page)).toBeHidden()
  await showView(page, 'Add issues')
  await expect(takeButton(page)).toHaveText('Hand to autopilot (1)')
  await settled(page)
  expect(s.openReads).toBe(1)
  expect(s.problems).toEqual([])
})

test('the search filters by IID, title, label or author', async ({ page, baseURL }) => {
  const s = server()
  await open(page, baseURL, s, { view: 'add' })
  const rows = issueRows(page)
  await expect(rows).toHaveCount(3)
  await search(page).fill('flaky')
  await expect(rows).toHaveCount(3)
  await search(page).fill('#350')
  await expect(rows).toHaveCount(1)
  // ada wrote two issues, both in the queue.
  await search(page).fill('ada')
  await expect(page.locator('[data-loose-in-queue]')).toHaveCount(2)
  await expect(rows).toHaveCount(2)
  await search(page).fill('nothing like it')
  await expect(rows).toHaveCount(0)
  await expect(openSection(page)).toContainText('No issue matches the search.')
  expect(s.problems).toEqual([])
})

// Acceptance scenario 6 of "the Loose issues tab shows what is worked on".
for (const width of [375, 1280]) {
  test(`without GitLab only Add issues reports it, and the queue shows@${width}`, async ({ page, baseURL }) => {
    const s = server(loosePilot)
    s.open = { status: 502, json: { error: 'GitLab did not return the issues' } }
    await open(page, baseURL, s, { width, view: 'add' })
    await expect(openSection(page).getByRole('alert')).toContainText('GitLab did not return the issues')
    await expect(page.locator('main').getByRole('alert')).toHaveCount(1)
    await expect(page.getByRole('link', { name: 'Connect GitLab' })).toHaveCount(0)
    await expect(takeButton(page)).toHaveCount(0)

    s.open = { status: 409, json: { error: 'connect your GitLab account first', login: '/gitlab/login' } }
    await page.reload()
    await expect(openSection(page).getByRole('alert')).toContainText('connect your GitLab account first')
    await expect(openSection(page).getByRole('link', { name: 'Connect GitLab' })).toHaveAttribute('href', `/gitlab/login?return=${encodeURIComponent(`${projectPath}?tab=loose&view=add`)}`)
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])

    for (const view of ['Done', 'Pilot', 'Queue'] as const) {
      await showView(page, view)
      await expect(page.locator(`[data-loose-view="${view.toLowerCase()}"]`)).toBeVisible()
      await expect(page.locator('main').getByRole('alert')).toHaveCount(0)
    }
    await expect(row(page, 128)).toBeVisible()
    await expect(row(page, 190)).toBeVisible()
    expect(s.problems).toEqual([])
  })
}

test('a login path of another site gives no Connect GitLab', async ({ page, baseURL }) => {
  const s = server()
  s.open = { status: 409, json: { error: 'connect your GitLab account first', login: '//evil.example/login' } }
  await open(page, baseURL, s, { view: 'add' })
  await expect(openSection(page).getByRole('alert')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Connect GitLab' })).toHaveCount(0)
})

test('the open issues show 20 at a time, Select all ticks those, and task events do not reload them', async ({ page, baseURL }) => {
  const s = server()
  const issues = Array.from({ length: 25 }, (_, i) => ({ ...looseOpenIssues[0]!, iid: 1025 - i, title: `Issue ${i + 1}` }))
  s.open.json = { issues }
  await open(page, baseURL, s, { view: 'add' })
  await expect(issueRows(page)).toHaveCount(20)
  const all = openSection(page).getByRole('checkbox', { name: 'Select all' })
  await all.click()
  await expect(takeButton(page)).toHaveText('Hand to autopilot (20)')
  await openSection(page).getByRole('button', { name: 'Show older' }).click()
  await expect(issueRows(page)).toHaveCount(25)
  await expect(all).toHaveAttribute('aria-checked', 'mixed')
  // The search covers every loaded issue and keeps the ticks.
  await page.getByRole('textbox', { name: 'Search issues' }).fill('#1001')
  await expect(issueRows(page)).toHaveCount(1)
  await expect(takeButton(page)).toHaveText('Hand to autopilot (20)')

  // A task event reloads the queue only; a failed reload keeps its rows.
  await page.clock.runFor(1000)
  await settled(page)
  const reads = s.openReads
  s.viewStatus = 500
  await sync(page)
  await expect(page.locator('main').getByRole('alert')).toHaveText('the cluster does not answer')
  await settled(page)
  expect(s.openReads).toBe(reads)
  await showView(page, 'Queue')
  await expect(row(page, 128)).toBeVisible()
  expect(s.problems).toEqual([])
})

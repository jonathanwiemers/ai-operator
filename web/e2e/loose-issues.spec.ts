// The project's Loose issues tab (LooseIssues.vue): its views and their URLs,
// the status line, the links that lead to a row, and the Queue view: the
// problems and questions, the pilot's proposals, the issues in work and next,
// and their commands. The other views are in loose-add.spec.ts and
// loose-views.spec.ts. Run with npm run e2e (built UI, Chromium).
import { expect, test, type Locator, type Page } from '@playwright/test'
import { ago } from './fixtures/clock'
import { inbox } from './fixtures/rail'
import type { LooseIssues } from '../src/generated/views'
import { looseBoth, looseFinished, looseIssues, looseItems, loosePilot, looseThread421 } from './fixtures/loose'
import { journeyAt } from './journey'
import { axe, fitViewport, open, projectPath, row, serve, server, showView, sync, toast } from './loose'

const viewTabs = (page: Page) => page.locator('[data-loose-view-switch]').getByRole('tab')
const statusLine = (page: Page) => page.locator('[data-loose-head]')
// shown are the views on the page; a visited one stays, hidden.
const shown = (page: Page) => page.locator('[data-loose-view]').filter({ visible: true })
const menuOf = (page: Page, iid: number) => row(page, iid).getByRole('button', { name: `Actions for #${iid}` })
const takeButton = (page: Page) => page.getByRole('button', { name: /^Hand to autopilot/ })

const views = [
  { view: '', tab: 'Queue 5', shows: 'queue' },
  { view: 'add', tab: 'Add issues', shows: 'add' },
  { view: 'done', tab: 'Done', shows: 'done' },
  { view: 'pilot', tab: 'Pilot', shows: 'pilot' },
]

for (const width of [375, 1280]) {
  test(`every view opens by its URL, with the paused queue's status line@${width}`, async ({ page, baseURL }) => {
    const s = server({ ...loosePilot, queue: { ...loosePilot.queue!, phase: 'Paused', pausedReason: 'Paused by @ada.', blocked: 'Nothing starts while the queue is paused.' } })
    await open(page, baseURL, s, { width })
    for (const { view, tab, shows } of views) {
      await page.setViewportSize({ width, height: 900 })
      await page.goto(`${projectPath}?tab=loose${view && `&view=${view}`}`)
      await expect(shown(page)).toHaveCount(1)
      await expect(shown(page)).toHaveAttribute('data-loose-view', shows)
      await expect(viewTabs(page)).toHaveText(['Queue 5', 'Add issues', 'Done', 'Pilot'])
      await expect(page.getByRole('tab', { name: tab, exact: true })).toHaveAttribute('aria-selected', 'true')
      await expect(statusLine(page)).toHaveText('Paused. 4 of 4 slots used, 2 by held issues. Nothing starts while the queue is paused.')
      await expect(page.locator('[data-loose-round]')).toHaveCount(shows === 'pilot' ? 1 : 0)
      if (shows === 'add') await expect(page.locator('[data-loose-issues] tbody tr').first()).toBeVisible()
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
      if (width < 760) {
        expect((await viewTabs(page).first().boundingBox())!.height).toBeGreaterThanOrEqual(44)
        await fitViewport(page, width)
      }
      expect(await axe(page)).toEqual([])
    }
    expect(s.problems).toEqual([])
  })
}

test('an unknown view, and Pilot without a pilot, open Queue', async ({ page, baseURL }) => {
  const s = server()
  await open(page, baseURL, s, { view: 'pilot' })
  await expect(shown(page)).toHaveAttribute('data-loose-view', 'queue')
  await expect(viewTabs(page)).toHaveText(['Queue 4', 'Add issues', 'Done'])
  await page.goto(`${projectPath}?tab=loose&view=nothing`)
  await expect(shown(page)).toHaveAttribute('data-loose-view', 'queue')
  expect(s.problems).toEqual([])
})

// Acceptance 4 of "the Loose issues tab has one view per job".
test('a view stays on a reload, and each tab keeps only its own view', async ({ page, baseURL }) => {
  const s = server()
  await open(page, baseURL, s, { view: 'done' })
  await expect(shown(page)).toHaveAttribute('data-loose-view', 'done')
  await page.reload()
  await expect(shown(page)).toHaveAttribute('data-loose-view', 'done')
  const tabs = page.locator('main').getByRole('navigation', { name: 'View' })
  await tabs.getByRole('link', { name: 'Milestones' }).click()
  await expect(page).toHaveURL(new RegExp(`${projectPath}$`))
  await page.locator('[data-milestones-view-switch]').getByRole('tab', { name: 'Issues' }).click()
  await expect(page).toHaveURL(/\?view=issues$/)
  await tabs.getByRole('link', { name: /^Loose issues/ }).click()
  await expect(page).toHaveURL(/\?tab=loose$/)
  await expect(shown(page)).toHaveAttribute('data-loose-view', 'queue')
})

// Acceptance 6 of "the Loose issues tab has one view per job".
for (const width of [375, 1280]) {
  test(`an Inbox link to an issue that has finished opens Done at its row, and Back returns to the Inbox@${width}`, async ({ page, baseURL }) => {
    const s = server({ ...looseIssues, items: [...looseItems, ...looseFinished] })
    s.inbox = { ...inbox, items: [{ key: 'team-a/shop/622', namespace: 'team-a', project: 'shop', kind: 'problem', queue: true, issueIID: 622, title: 'Finished issue 23', reason: 'CI stays red', at: ago(60) }] }
    await serve(page, baseURL, s, width)
    await page.goto('/inbox')
    await page.locator('main a[href$="?tab=loose#loose-622"]').first().click()
    await expect(page).toHaveURL(/\?tab=loose&view=done#loose-622$/)
    await expect(shown(page)).toHaveAttribute('data-loose-view', 'done')
    await expect(row(page, 622)).toBeInViewport()
    await page.goBack()
    await expect(page).toHaveURL(/\/inbox$/)
    expect(s.problems).toEqual([])
  })
}

test('a link to an unfinished issue opens Queue, which stays when the issue finishes', async ({ page, baseURL }) => {
  const s = server()
  await open(page, baseURL, s, { hash: '#loose-128' })
  await expect(row(page, 128)).toBeInViewport()
  s.view = { ...s.view, items: s.view.items.map((it) => (it.iid === 128 ? { ...it, state: 'Merged' as const, section: 'finished' as const, mergedAt: ago(0) } : it)) }
  await sync(page)
  await expect(viewTabs(page).first()).toHaveText('Queue 3')
  await expect(row(page, 128)).toHaveCount(0)
  await expect(shown(page)).toHaveAttribute('data-loose-view', 'queue')
  await expect(page).toHaveURL(/\?tab=loose#loose-128$/)
  expect(s.problems).toEqual([])
})

// Acceptance scenario 4 of "the Loose issues tab shows what is worked on".
test('the head line says that held issues use every slot', async ({ page, baseURL }) => {
  const s = server({ ...looseIssues, queue: { phase: 'Running', maxParallel: 2, slotsUsed: 2, slotsHeld: 2, blockedBy: 'slots', blocked: 'Nothing starts until one is solved or dropped.' } })
  await open(page, baseURL, s, { width: 375 })
  await expect(page.locator('[data-loose-head]')).toHaveText('Running. 2 of 2 slots used, both by held issues. Nothing starts until one is solved or dropped.')
  expect(s.problems).toEqual([])
})

test('the ⋯ menu resumes a held issue and merges its head', async ({ page, baseURL }) => {
  const s = server()
  await open(page, baseURL, s)
  await menuOf(page, 46).click()
  await expect(page.getByRole('menuitem')).toHaveText(['Resume', 'Drop', 'Merge head'])
  await page.getByRole('menuitem', { name: 'Resume' }).click()
  await expect.poll(() => s.posts[0]).toBe('{"cmd":"resume","issue":46}')
  s.replies[0] = 'The hold on #46 is lifted.'
  await sync(page)
  await expect(toast(page, 'The hold on #46 is lifted.')).toBeVisible()
  await menuOf(page, 128).click()
  await expect(page.getByRole('menuitem')).toHaveText(['Drop', 'Merge head'])
  await page.getByRole('menuitem', { name: 'Merge head' }).click()
  await expect.poll(() => s.posts[1]).toBe('{"cmd":"merge","issue":128,"sha":"4f2a9c1e8b7d"}')
  expect(s.problems).toEqual([])
})

test('without the take permission no action shows and a note names who may act', async ({ page, baseURL }) => {
  const s = server({ ...looseIssues, take: false, ownerSubjects: [] })
  await open(page, baseURL, s)
  await expect(page.locator('[data-loose-owners]')).toHaveText(
    "Only the queue's owners may take, drop, resume or merge issues here. Who may act: nobody: the queue has no ownerSubjects.",
  )
  await expect(page.getByRole('checkbox')).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Actions for/ })).toHaveCount(0)
  await showView(page, 'Add issues')
  await expect(page.locator('[data-loose-owners]')).toBeVisible()
  await expect(page.locator('[data-loose-issues] tbody tr')).toHaveCount(3)
  await expect(page.getByRole('checkbox')).toHaveCount(0)
  await expect(takeButton(page)).toHaveCount(0)
  await showView(page, 'Done')
  await expect(page.locator('[data-loose-owners]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

// The Queue view: one list with a row per unfinished issue.
const rows = (page: Page) => page.locator('[data-loose-row]')
const titleOf = (page: Page, iid: number) => row(page, iid).locator('[data-loose-toggle]')
const line = (page: Page, iid: number) => row(page, iid).locator('[data-loose-line]')
const details = (page: Page, iid: number) => row(page, iid).locator('[data-loose-details]')
const tabBadge = (page: Page) => page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link', { name: /^Loose issues/ }).locator('[data-slot="linkTrailingBadge"]')
const top = async (l: Locator) => Math.round((await l.boundingBox())!.y)
// order is each row's issue and badge, from the top.
const order = (page: Page) => rows(page).evaluateAll((els) => els.map((e) => `#${e.getAttribute('data-loose-row')} ${e.querySelector('[data-loose-badge]')!.textContent!.trim()}`))
// wider are the elements of the view that reach over the page's right edge.
const wider = (page: Page) =>
  page.locator('[data-loose-view="queue"]').evaluate((v) => {
    const max = document.documentElement.clientWidth
    return [...v.querySelectorAll('*')].filter((e) => !e.closest('.sr-only') && e.getBoundingClientRect().right > max + 1).length + (document.documentElement.scrollWidth > max ? 1 : 0)
  })

// four is a handed-over, a held, a running and a pending issue.
const report46 = { ...looseIssues.reports[0]!, try: { used: 2, max: 3, action: 'rebase', at: ago(4), running: true }, next: 'The operator checks whether this try helped.', handOverAt: ago(-80) }
const four: LooseIssues = {
  ...loosePilot,
  items: loosePilot.items.filter((it) => it.iid !== 131),
  reports: [report46, loosePilot.reports[1]!],
  proposals: [],
}
// handedOver is v after #46 was handed over just now.
const handedOver = (v: LooseIssues): LooseIssues => ({
  ...v,
  items: v.items.map((it) => (it.iid === 46 ? { ...it, section: 'needsYou' as const } : it)),
  reports: v.reports.map((r) =>
    r.issueIID === 46
      ? { ...looseIssues.reports[0]!, section: 'needsYou' as const, prompts: r.prompts, report: { ...loosePilot.reports[1]!.report!, handedOverAt: ago(0), summary: { ...loosePilot.reports[1]!.report!.summary!, fixes: [{ text: 'Resume #46', command: '/agent resume #46' }] } } }
      : r,
  ),
})

// Acceptance 1 of "the Loose issues tab has one view per job".
for (const take of [true, false]) {
  for (const width of [375, 1280]) {
    test(`an empty queue says so and names the last finished issue, ${take ? 'with Add issues for an owner' : 'without a button for others'}@${width}`, async ({ page, baseURL }) => {
      const s = server({ ...loosePilot, take, items: looseItems.filter((it) => it.section === 'finished'), problems: [], reports: [], prompts: [], proposals: [] })
      await open(page, baseURL, s, { width })
      const empty = page.locator('[data-loose-empty]')
      await expect(empty).toContainText('The queue is empty')
      await expect(empty).toContainText('The last finished issue is #58 Flaky e2e: checkout timeout, merged 2 hours ago.')
      await expect(rows(page)).toHaveCount(0)
      await expect(page.locator('[data-loose-pilot-chat], [data-loose-view="done"], [data-proposal]')).toHaveCount(0)
      expect(await wider(page)).toBe(0)
      if (width < 760) await fitViewport(page, width)
      expect(await axe(page)).toEqual([])
      const add = empty.getByRole('link', { name: 'Add issues' })
      if (take) {
        await add.click()
        await expect(page).toHaveURL(/\?tab=loose&view=add$/)
        await expect(shown(page)).toHaveAttribute('data-loose-view', 'add')
      } else await expect(add).toHaveCount(0)
      expect(s.problems).toEqual([])
    })
  }
}

// Acceptance 2 and 9.
for (const width of [375, 1280]) {
  test(`one list: handed over, held, running and pending, the first open with its fixes@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server(four)
    s.needsYou = 1
    await open(page, baseURL, s, { width })
    await expect(rows(page)).toHaveCount(4)
    expect(await order(page)).toEqual(['#421 Needs you', '#46 Operator on it', '#128 Working', '#190 Next'])
    await expect(tabBadge(page)).toHaveText('1')
    await expect(viewTabs(page).first()).toHaveText('Queue 4')

    await expect(line(page, 421)).toHaveText('The job e2e of #421 runs into its 10 minute limit.')
    await expect(line(page, 46)).toHaveText('The job unit of #46 fails. Try 2 of 3: rebase, running for 4 min')
    await expect(line(page, 128)).toHaveText('Implementing')
    await expect(line(page, 190)).toHaveText('1st in line. Taken by ada, 30 min ago')
    await expect(row(page, 421).locator('time').first()).toHaveText('12 minutes ago')

    await expect(titleOf(page, 421)).toHaveAttribute('aria-expanded', 'true')
    await expect(titleOf(page, 46)).toHaveAttribute('aria-expanded', 'false')
    await expect(details(page, 46)).toHaveCount(0)
    await expect(page.locator('[data-loose-toggle]')).toHaveCount(2)
    await expect(details(page, 421)).toContainText('The new image takes 6 minutes to pull on every run.')
    await expect(details(page, 421)).toContainText('You are asked because the pilot has no tries left.')
    await expect(details(page, 421).locator('[data-tried]')).toContainText('Retried the job e2e of #421')

    // The number, the links, the menu and the fixes are not in the title's button.
    await expect(titleOf(page, 421).locator('a, button')).toHaveCount(0)
    await expect(titleOf(page, 421)).toHaveText('Runner timeout in the e2e job')
    expect(await wider(page)).toBe(0)
    const retry = details(page, 421).getByRole('button', { name: 'Retry the job' })
    if (width < 760) {
      for (const l of [retry, titleOf(page, 46), menuOf(page, 128), row(page, 128).getByRole('link', { name: 'Live run of #128' })]) expect((await l.boundingBox())!.height).toBeGreaterThanOrEqual(44)
      // The badge is above the title, the links are below line 2.
      expect(await top(row(page, 46).locator('[data-loose-badge]'))).toBeLessThan(await top(titleOf(page, 46)))
      expect(await top(row(page, 46).getByRole('link', { name: '!899' }))).toBeGreaterThan(await top(line(page, 46)))
      await fitViewport(page, width)
    }
    expect(await axe(page)).toEqual([])
    await retry.click()
    await expect.poll(() => s.pilotPosts.map((p) => JSON.parse(p.body))).toEqual([{ cmd: 'answer', prompt: 'Q9', option: 'retry' }])
    expect(s.problems).toEqual([])
  })
}

// Acceptance 3: #46 moves over the open #190 while its title has the focus.
for (const width of [375, 1280]) {
  test(`a row that is handed over moves up; the open rows, the focus and the page stay@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server({ ...looseBoth, reports: [looseBoth.reports[1]!, { ...report46, handOverAt: undefined }], proposals: [] })
    // #190 was taken before #46.
    s.view.items = [...s.view.items].sort((a, b) => Number(b.iid === 190) - Number(a.iid === 190))
    await open(page, baseURL, s, { width })
    await expect.poll(() => order(page)).toEqual(['#421 Needs you', '#190 Operator on it', '#46 Operator on it', '#128 Working', '#131 Working'])
    await titleOf(page, 190).click()
    await expect(details(page, 190)).toBeVisible()
    await titleOf(page, 46).focus()
    await page.setViewportSize({ width, height: 500 })
    await row(page, 190).evaluate((e) => e.scrollIntoView({ block: 'start' }))
    const before = await top(row(page, 190))
    await expect(row(page, 190)).toBeInViewport()

    s.needsYou = 2
    s.view = handedOver(s.view)
    await sync(page)
    await expect.poll(() => order(page)).toEqual(['#421 Needs you', '#46 Needs you', '#190 Operator on it', '#128 Working', '#131 Working'])
    await expect(tabBadge(page)).toHaveText('2')
    expect(Math.abs((await top(row(page, 190))) - before)).toBeLessThanOrEqual(1)
    await expect(titleOf(page, 46)).toBeFocused()
    // It does not open by itself; the open ones stay open, also over a view change.
    await expect(titleOf(page, 46)).toHaveAttribute('aria-expanded', 'false')
    await showView(page, 'Done')
    await showView(page, 'Queue')
    for (const iid of [421, 190]) await expect(details(page, iid)).toBeVisible()
    await titleOf(page, 46).click()
    await details(page, 46).getByRole('button', { name: 'Resume #46' }).click()
    await expect.poll(() => s.posts).toEqual(['{"cmd":"resume","issue":46}'])
    expect(s.problems).toEqual([])
  })
}

test('a half-written answer and its focus survive the move of its row', async ({ page, baseURL }) => {
  const revisit = { ...looseBoth.prompts[1]!, id: 'Q12', kind: 'revisit' as const, issueIID: 46, question: 'Rebase #46 by hand?' }
  const s = server({ ...looseBoth, proposals: [], prompts: [...looseBoth.prompts, revisit], reports: [looseBoth.reports[1]!, { ...report46, handOverAt: undefined, prompts: ['Q12'] }] })
  s.view.items = [...s.view.items].sort((a, b) => Number(b.iid === 190) - Number(a.iid === 190))
  await open(page, baseURL, s, { hash: '#prompt-Q12' })
  await expect(details(page, 46)).toBeInViewport()
  await details(page, 46).getByRole('button', { name: 'Answer in your own words' }).click()
  const box = details(page, 46).getByRole('textbox', { name: 'Answer Q12 in your words' })
  await expect(box).toBeFocused()
  await box.fill('Wait for the new runner')
  // Not the Home key: on macOS it does not move the cursor.
  await box.evaluate((e: HTMLTextAreaElement) => e.setSelectionRange(0, 0))
  s.view = handedOver(s.view)
  await sync(page)
  await expect.poll(async () => (await order(page)).slice(0, 3)).toEqual(['#421 Needs you', '#46 Needs you', '#190 Operator on it'])
  await expect(box).toBeFocused()
  await page.keyboard.type('No. ')
  await expect(box).toHaveValue('No. Wait for the new runner')
  // Closing the row keeps it too.
  await titleOf(page, 46).click()
  await expect(box).toBeHidden()
  await titleOf(page, 46).click()
  await expect(box).toHaveValue('No. Wait for the new runner')
  expect(s.problems).toEqual([])
})

test('a second line that a live update makes too long opens on a tap', async ({ page, baseURL }) => {
  const what = (n: number) => ({ ...four, reports: four.reports.map((r) => (r.issueIID === 421 ? { ...r, what: 'the job fails '.repeat(n) } : r)) })
  const s = server(what(5))
  await open(page, baseURL, s, { width: 375 })
  await expect(line(page, 421)).not.toHaveAttribute('role', 'button')
  // Two lines already, so only the text tells later that it is cut off.
  expect(await line(page, 421).evaluate((e) => Math.round(e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight)))).toBe(2)
  s.view = what(30)
  await sync(page)
  await expect(line(page, 421)).toHaveAttribute('aria-expanded', 'false')
  await line(page, 421).click()
  await expect(line(page, 421)).toHaveAttribute('aria-expanded', 'true')
  expect(s.problems).toEqual([])
})

for (const width of [375, 1280]) {
  test(`every unfinished issue is in the list once, with its links and a question to answer@${width}`, async ({ page, baseURL }) => {
    const s = server(looseBoth)
    await open(page, baseURL, s, { width })
    for (const it of s.view.items) await expect(row(page, it.iid)).toHaveCount(it.section === 'finished' ? 0 : 1)
    // And P3.
    await expect(rows(page)).toHaveCount(6)
    await expect(row(page, 131).getByRole('link', { name: 'Pipeline of #131: Running' })).toHaveAttribute('href', /pipelines\/7720$/)
    await expect(row(page, 131).getByRole('link', { name: '!903' })).toHaveAttribute('href', /merge_requests\/903$/)
    await expect(row(page, 131).getByRole('link', { name: '#131', exact: true })).toHaveAttribute('href', /issues\/131$/)
    await expect(row(page, 131).getByRole('link', { name: /^Live run/ })).toHaveCount(0)
    await expect(row(page, 128).getByRole('link', { name: 'Live run of #128' })).toHaveAttribute('href', `${projectPath}/tasks/shop-128-implement?tab=live`)
    await expect(page.locator('#loose-P3')).toContainText('Rebase !905 onto main')

    await expect(line(page, 190)).toHaveText('Is the install guide the right place for #190? The operator answers in 1 h 30 min')
    await titleOf(page, 190).click()
    expect(await wider(page)).toBe(0)
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    await details(page, 190).getByRole('button', { name: 'Yes, keep it there' }).click()
    await expect.poll(() => s.pilotPosts.map((p) => JSON.parse(p.body))).toEqual([{ cmd: 'answer', prompt: 'Q10', option: 'A' }])
    expect(s.problems).toEqual([])
  })
}

test('an open row says what the operator does next and when it hands over', async ({ page, baseURL }) => {
  const s = server(four)
  await open(page, baseURL, s)
  await titleOf(page, 46).click()
  await expect(details(page, 46)).toContainText('The operator checks whether this try helped.')
  await expect(details(page, 46).locator('[data-loose-hand-over]')).toHaveText('Handed over to you in 1 h 20 min if nothing moves')
  await titleOf(page, 46).press('Enter')
  await expect(details(page, 46)).toBeHidden()
  expect(s.problems).toEqual([])
})

test('links lead to a row of the list, and a link to a question opens it', async ({ page, baseURL }) => {
  const more = Array.from({ length: 24 }, (_, i) => ({ ...looseItems[0]!, iid: 500 + i }))
  const finished = { ...looseBoth.prompts[0]!, id: 'Q13', kind: 'revisit' as const, issueIID: 58, question: 'Open #58 again?' }
  const s = server({ ...looseBoth, items: [...more, ...looseBoth.items], prompts: [...looseBoth.prompts, finished], proposals: [] })
  await open(page, baseURL, s, { hash: '#loose-190' })
  await expect(rows(page)).toHaveCount(30)
  await expect(row(page, 190)).toBeInViewport()
  await expect(details(page, 190)).toHaveCount(0)
  for (const [hash, target] of [['#loose-46', '#loose-46'], ['#loose-523', '#loose-523'], ['#prompt-Q10', '#prompt-Q10'], ['#prompt-Q13', '#prompt-Q13'], ['#loose-0', '[data-loose-head]']] as const) {
    await page.goto(`${projectPath}?tab=loose${hash}`)
    await page.reload()
    await expect(page.locator(target)).toBeInViewport()
    await expect(shown(page)).toHaveAttribute('data-loose-view', 'queue')
  }
  // The question of the finished #58 is after the other row that needs you.
  expect((await order(page)).slice(0, 2)).toEqual(['#421 Needs you', '#58 Needs you'])
  expect(s.problems).toEqual([])
})

for (const take of [true, false]) {
  test(`a paused queue is the first row, before a left problem, ${take ? 'with Resume for an owner' : 'without a button for others'}`, async ({ page, baseURL }) => {
    const reports = loosePilot.reports.map((r) => (r.issueIID === 421 ? { ...r, prompts: [], report: { ...r.report!, leftByOwner: true } } : r))
    const queue = { ...loosePilot.queue!, phase: 'Paused' as const, pausedReason: 'Paused by @ada for the <b>release</b>.' }
    const s = server({ ...loosePilot, take, queue, reports, prompts: [], proposals: [] })
    await open(page, baseURL, s, { width: 375 })
    const card = page.locator('#loose-0')
    await expect(card).toContainText('The queue is paused')
    // Untrusted: the reason's tags stay text.
    await expect(card.locator('[data-loose-line]')).toHaveText('Paused by @ada for the <b>release</b>.')
    await expect(card.locator('[data-loose-toggle]')).toHaveCount(0)
    expect((await order(page)).slice(0, 2)).toEqual(['#pause Needs you', '#421 Left by an owner'])
    await expect(details(page, 421)).toHaveCount(0)
    const resume = card.getByRole('button', { name: 'Resume the queue' })
    if (take) {
      expect((await resume.boundingBox())!.height).toBeGreaterThanOrEqual(44)
      await resume.click()
      await expect.poll(() => s.posts).toEqual(['{"cmd":"resume"}'])
    } else {
      await expect(card.getByRole('button')).toHaveCount(0)
      await expect(page.locator('[data-loose-owners]')).toContainText('Who may act: ada@example.com.')
    }
    expect(s.problems).toEqual([])
  })
}

test("the queue's own problem is the first row, also while the operator works on it", async ({ page, baseURL }) => {
  const s = server({ ...four, reports: [{ ...report46, issueIID: 0, what: 'The pilot cannot start.' }, ...four.reports] })
  await open(page, baseURL, s, { hash: '#loose-0' })
  const card = page.locator('#loose-0')
  await expect(card).toBeInViewport()
  await expect(card).toContainText('Operator on it')
  await expect(card.locator('[data-loose-line]')).toHaveText('The pilot cannot start. Try 2 of 3: rebase, running for 4 min')
  // It opens like an issue's.
  await expect(card.locator('[data-loose-details]')).toHaveCount(0)
  await card.locator('[data-loose-toggle]').click()
  await expect(card).toContainText('The operator checks whether this try helped.')
  expect((await order(page))[0]).toBe('#0 Operator on it')
  await expect(rows(page)).toHaveCount(5)
  expect(s.problems).toEqual([])
})

// The queue's own rows: its pause and the pilot's proposals.
const pausedQueue = { ...loosePilot.queue!, phase: 'Paused' as const, pausedReason: 'Paused by @ada.', pausedAt: ago(120), blocked: 'Nothing starts while the queue is paused.' }
const own = (page: Page, id: string) => page.locator(`#loose-${id}`)
const primary = (l: Locator) => l.locator('button.bg-primary').filter({ visible: true })

// Acceptance 7 of "the Loose issues tab has one view per job".
for (const width of [375, 1280]) {
  test(`a paused queue starts with the pause and Resume, and every view says that nothing starts@${width}`, async ({ page, baseURL }) => {
    const s = server({ ...loosePilot, queue: pausedQueue, proposals: [] })
    await open(page, baseURL, s, { width })
    expect((await order(page))[0]).toBe('#pause Needs you')
    await expect(own(page, '0').locator('time')).toHaveText('2 hours ago')
    // An owner's own pause is not counted.
    await expect(tabBadge(page)).toHaveCount(0)
    expect(await wider(page)).toBe(0)
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    for (const name of ['Add issues', 'Done', 'Pilot', 'Queue'] as const) {
      await showView(page, name)
      await expect(statusLine(page)).toContainText('Paused.')
      await expect(statusLine(page)).toContainText('Nothing starts while the queue is paused.')
    }
    await own(page, '0').getByRole('button', { name: 'Resume the queue' }).click()
    await expect.poll(() => s.posts).toEqual(['{"cmd":"resume"}'])
    expect(s.problems).toEqual([])
  })

  test(`Accept in the row of P3 sends the command, and the row goes with the answer@${width}`, async ({ page, baseURL }) => {
    const s = server(loosePilot)
    s.needsYou = 2
    await open(page, baseURL, s, { width })
    await expect(tabBadge(page)).toHaveText('2')
    const p3 = own(page, 'P3')
    await expect(p3.locator('[data-loose-toggle]')).toHaveAttribute('aria-expanded', 'true')
    await expect(p3.getByRole('button', { name: 'P3 Pilot proposal' })).toBeVisible()
    await expect(primary(p3)).toHaveText(['Accept'])
    expect(await wider(page)).toBe(0)
    if (width < 760) {
      for (const name of ['Accept P3', 'Reject P3']) expect((await p3.getByRole('button', { name }).boundingBox())!.height).toBeGreaterThanOrEqual(44)
      await fitViewport(page, width)
    }
    expect(await axe(page)).toEqual([])
    await p3.getByRole('button', { name: 'Accept P3' }).click()
    await expect.poll(() => s.pilotPosts).toMatchObject([{ kind: 'command', body: '{"cmd":"accept","proposal":3}' }])
    await expect(p3.getByRole('button', { name: 'Reject P3' })).toBeDisabled()
    s.pilotChat.push({ id: 900, role: 'agent', kind: 'message', body: 'Proposal P3 accepted; the outcome follows.', replyTo: 801, at: ago(0) })
    s.view = { ...s.view, proposals: [] }
    await sync(page)
    await expect(p3).toHaveCount(0)
    expect(s.problems).toEqual([])
  })

  test(`a failed post, a failed command and a refusal each show in the row of their proposal@${width}`, async ({ page, baseURL }) => {
    const s = server({ ...loosePilot, proposals: [{ id: 4, summary: 'Drop #190.', postedAt: ago(2) }, ...loosePilot.proposals] })
    await open(page, baseURL, s, { width })
    expect((await order(page)).slice(0, 3)).toEqual(['#P3 Needs you', '#P4 Needs you', '#421 Needs you'])
    const [p3, p4] = [own(page, 'P3'), own(page, 'P4')]
    s.pilotStatus = 429
    await p3.getByRole('button', { name: 'Accept P3' }).click()
    await expect(p3.getByRole('alert')).toHaveText('Too many messages; try again in a minute.')
    await expect(p4.getByRole('alert')).toHaveCount(0)
    s.pilotStatus = 200
    await p4.getByRole('button', { name: 'Reject P4' }).click()
    await expect.poll(() => s.pilotPosts[1]?.body).toBe('{"cmd":"reject","proposal":4}')
    Object.assign(s.pilotChat[0]!, { state: 'failed', reason: 'the pilot was removed before an answer' })
    await sync(page)
    await expect(p4.getByRole('alert')).toHaveText('the pilot was removed before an answer')
    await expect(p3.getByRole('alert')).toHaveText('Too many messages; try again in a minute.')
    expect(await axe(page)).toEqual([])
    // The operator refuses with a reply; the proposal stays and can be tried again.
    await p3.getByRole('button', { name: 'Accept P3' }).click()
    await expect.poll(() => s.pilotChat.length).toBe(2)
    s.pilotChat.push({ id: 900, role: 'agent', kind: 'message', body: "Only the milestone's owners may answer proposals.", replyTo: s.pilotChat[1]!.id, at: ago(0) })
    await sync(page)
    await expect(p3.getByRole('status')).toHaveText("Only the milestone's owners may answer proposals.")
    await expect(p3.getByRole('alert')).toHaveCount(0)
    await expect(p3.getByRole('button', { name: 'Accept P3' })).toBeEnabled()
    expect(s.problems).toEqual([])
  })

  test(`an open row has one primary button, and takes an answer in your own words@${width}`, async ({ page, baseURL }) => {
    const second = { ...looseBoth.prompts[1]!, id: 'Q12', question: 'And the title?' }
    const s = server({ ...looseBoth, prompts: [...looseBoth.prompts, second] })
    await open(page, baseURL, s, { width })
    await titleOf(page, 190).click()
    await expect(details(page, 190).locator('[data-prompt]')).toHaveCount(2)
    await expect(primary(row(page, 421))).toHaveText(['Retry the job'])
    await expect(primary(row(page, 190))).toHaveText(['Yes, keep it there'])
    const q10 = details(page, 190).locator('#prompt-Q10')
    await expect(q10.getByRole('textbox')).toHaveCount(0)
    const write = q10.getByRole('button', { name: 'Answer in your own words' })
    if (width < 760) for (const b of [write, primary(row(page, 190))]) expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(44)
    await write.click()
    const box = q10.getByRole('textbox', { name: 'Answer Q10 in your words' })
    await expect(box).toBeFocused()
    await box.fill('Put it in both')
    await expect(primary(row(page, 190))).toHaveCount(1)
    expect(await wider(page)).toBe(0)
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    await q10.getByRole('button', { name: 'Send' }).click()
    await expect.poll(() => s.pilotPosts.map((p) => JSON.parse(p.body))).toEqual([{ cmd: 'answer', prompt: 'Q10', text: 'Put it in both' }])
    expect(s.problems).toEqual([])
  })
}

for (const paused of [true, false]) {
  test(`#loose-P3 and #loose-0 lead to their rows ${paused ? 'in a paused' : 'in a running'} queue`, async ({ page, baseURL }) => {
    const s = server(paused ? { ...loosePilot, queue: pausedQueue } : loosePilot)
    await open(page, baseURL, s, { width: 375, hash: '#loose-P3' })
    await expect(own(page, 'P3')).toBeInViewport()
    await expect(own(page, 'P3')).toHaveAttribute('data-loose-row', 'P3')
    await page.goto(`${projectPath}?tab=loose#loose-0`)
    await page.reload()
    await expect(own(page, '0')).toHaveCount(1)
    if (paused) await expect(own(page, '0')).toHaveAttribute('data-loose-row', 'pause')
    await expect(rows(page).first()).toBeInViewport()
    expect(s.problems).toEqual([])
  })
}

test('a paused queue with its own problem has one row for both, and keeps Resume; a later proposal is closed', async ({ page, baseURL }) => {
  const s = server({ ...four, queue: pausedQueue, reports: [{ ...report46, issueIID: 0, what: 'The pilot cannot start.' }], items: [], prompts: [] })
  await open(page, baseURL, s)
  expect(await order(page)).toEqual(['#0 Operator on it'])
  await expect(page.locator('[data-loose-empty]')).toContainText('The queue is empty')
  expect(await top(page.locator('[data-loose-empty]'))).toBeGreaterThan(await top(own(page, '0')))
  s.view = { ...s.view, proposals: loosePilot.proposals }
  await sync(page)
  await expect(own(page, 'P3').locator('[data-loose-toggle]')).toHaveAttribute('aria-expanded', 'false')
  await own(page, '0').locator('[data-loose-toggle]').click()
  await own(page, '0').getByRole('button', { name: 'Resume the queue' }).click()
  await expect.poll(() => s.posts).toEqual(['{"cmd":"resume"}'])
  expect(s.problems).toEqual([])
})

test('without the right to answer the rows keep their text and have no buttons to act', async ({ page, baseURL }) => {
  const prompts = looseBoth.prompts.map((p) => ({ ...p, canAnswer: false }))
  const s = server({ ...looseBoth, take: false, prompts: prompts.slice(1), proposals: [] })
  await open(page, baseURL, s)
  await expect(details(page, 421).locator('[data-fixes]')).toContainText('/agent resume #421')
  await expect(details(page, 421).locator('[data-fixes]').getByRole('button')).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Actions for/ })).toHaveCount(0)
  await titleOf(page, 190).click()
  await expect(details(page, 190).locator('#prompt-Q10')).toContainText('Yes, keep it there')
  await expect(details(page, 190).locator('[data-prompt-option]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

// R6 of "see your conversation with the queue's pilot": History and chat in
// #421's row opens its thread there: the hold, the pilot's act and the
// "problem: #421" exchange, newest first, without the row's question. An
// owner's message goes to the queue's pilot prefixed; others read only.
test("History and chat in #421's row shows its hold and the pilot's reply, and writes to the pilot", journeyAt(1280), async ({ page, baseURL }) => {
  const s = server(loosePilot)
  await open(page, baseURL, s)
  const card = row(page, 421)
  const toggle = card.getByRole('button', { name: 'History and chat of #421' })
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await expect(card.getByRole('log', { name: 'History of #421' })).toHaveCount(0)
  await toggle.click()
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  const log = card.getByRole('log', { name: 'History of #421' })
  const entries = log.locator('[data-entry-key]')
  await expect(entries.first()).toContainText('The e2e job times out on the runner; a retry is worth it.')
  await expect(log.locator('[data-entry-key="hold.set:1"]')).toBeVisible()
  await expect(log).toContainText('why is it held?')
  await expect(log).not.toContainText('Retry the')
  await expect(card.locator('#prompt-Q9')).toHaveCount(1)

  const history = card.locator('[data-loose-history="421"]')
  const box = history.getByPlaceholder('Write to the pilot about this issue…')
  await box.fill('Retry it once more?')
  await box.press('Enter')
  await expect.poll(() => s.pilotPosts.map((p) => [p.kind, p.body])).toEqual([['message', 'problem: #421\n\nRetry it once more?']])
  await expect(log).toContainText('Retry it once more?')

  expect(await axe(page)).toEqual([])
  await toggle.click()
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await expect(log).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test("a non-owner reads #421's History and chat without a text box; without history it says so", async ({ page, baseURL }) => {
  const s = server({ ...loosePilot, take: false })
  s.thread421 = looseThread421(false, false)
  await open(page, baseURL, s)
  const card = row(page, 421)
  await card.getByRole('button', { name: 'History and chat of #421' }).click()
  await expect(card.locator('[data-history-off]')).toHaveText('History is not available: the history database is not set up.')
  await expect(card.locator('[data-loose-history="421"]').getByRole('textbox')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

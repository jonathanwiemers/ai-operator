// The project's Loose issues tab (LooseIssues.vue): its views and their URLs,
// the status line, the links that lead to a row, and the Queue view: the
// problems and questions, the pilot's proposals, the issues in work and next,
// and their commands. The other views are in loose-add.spec.ts and
// loose-views.spec.ts. Run with npm run e2e (built UI, Chromium).
import { expect, test, type Page } from '@playwright/test'
import { ago } from './fixtures/clock'
import { inbox } from './fixtures/rail'
import { looseBoth, looseFinished, looseIssues, looseItems, loosePilot, looseThread421 } from './fixtures/loose'
import { journeyAt } from './journey'
import { axe, fitViewport, open, projectPath, row, serve, server, showView, sync, toast } from './loose'

const sectionRows = (page: Page, name: 'working' | 'next') => page.locator(`[data-loose-section="${name}"] tbody tr`)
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

// R6 of "a pilot for the queue": #421's hold is a problem card on top,
// with its facts and question, the pilot's proposal, the head line and
// the composer to the queue's pilot.
const problemCard = (page: Page, iid: number) => page.locator(`[data-loose-problem="${iid}"]`)

for (const width of [375, 1280]) {
  test(`the queue's pilot: #421's card and the pilot's proposal@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server(loosePilot)
    await open(page, baseURL, s, { width })
    await expect(page.locator('[data-loose-head]')).toHaveText(/^Running\. 4 of 4 slots used, 2 by held issues\. The next issue starts when .+ dropped\.$/)
    const card = problemCard(page, 421)
    await expect(card).toHaveAttribute('id', 'loose-421')
    await expect(card).toContainText('Runner timeout in the e2e job')
    await expect(card.locator('[data-loose-cause]')).toHaveText('The job e2e of #421 runs into its 10 minute limit.')
    await expect(card.locator('[data-fact="pipeline"]')).toContainText('pipeline #7712 failed')
    // Without a card of the queue's own, the top of the tab is its anchor.
    await expect(page.locator('[data-loose-needs]')).toHaveAttribute('id', 'loose-0')
    // On a phone the card's links are at least 24 px high and wide (target-size).
    if (width < 760) {
      const links = await card.locator('[data-problem-facts] a, a[href$="/issues/421"]').all()
      expect(links.length).toBeGreaterThan(3)
      for (const link of links) {
        const box = await link.boundingBox()
        expect(Math.min(box?.width ?? 0, box?.height ?? 0)).toBeGreaterThanOrEqual(24)
      }
    }
    await expect(card.locator('#prompt-Q9')).toContainText('Retry the')
    await expect(page.locator('#loose-P3')).toContainText('Rebase !905 onto main')

    // On a phone the fixed bottom bar covers what scrolled under it, which
    // axe's target-size counts as obscured (as in project-cockpit.spec.ts).
    // The tab scrolls in its panel, not the document: the viewport grows
    // until no scroll container overflows, so nothing lies under the bar.
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

test("an Inbox entry of #421's hold opens the tab with its card in view", journeyAt(1280), async ({ page, baseURL }) => {
  const s = server(loosePilot)
  // The route inboxRoute gives a queue problem of #421 (inboxRoute.test.mjs).
  await open(page, baseURL, s, { width: 1280, hash: '#loose-421' })
  await expect(problemCard(page, 421)).toBeInViewport()
  expect(s.problems).toEqual([])
})

const handling = (page: Page) => page.locator('[data-loose-handling]')
// Acceptance scenarios 1 and 5 of "the Loose issues tab shows what is worked on".
for (const width of [375, 1280]) {
  test(`each issue is in one section, a running one with its step, one that waits for CI with its pipeline@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server(loosePilot)
    await open(page, baseURL, s, { width })
    await expect(page.locator('[data-loose-view="queue"] h2')).toHaveText(['Needs you (2)', 'The operator is on it (1)', 'Working now', 'Up next'])
    for (const it of s.view.items) await expect(row(page, it.iid)).toHaveCount(it.section === 'finished' ? 0 : 1)
    await expect(sectionRows(page, 'working')).toHaveCount(2)
    await expect(row(page, 128).locator('[data-loose-doing]')).toHaveText('Implementing')
    await expect(row(page, 128).locator('time')).toHaveText('4 minutes ago')
    await expect(row(page, 128).getByRole('link', { name: 'Live run of #128' })).toHaveAttribute('href', `${projectPath}/tasks/shop-128-implement?tab=live`)
    await expect(row(page, 131).locator('[data-loose-doing]')).toHaveText('Waits for CI')
    await expect(row(page, 131).getByRole('link', { name: 'Pipeline of #131: Running' })).toHaveAttribute('href', /pipelines\/7720$/)
    await expect(row(page, 131).getByRole('link', { name: /^Live run/ })).toHaveCount(0)
    await expect(sectionRows(page, 'next')).toHaveCount(1)
    await expect(row(page, 190)).toContainText('@ada')

    if (width < 760) {
      const wide = await page.locator('[data-loose-work]').evaluate((e) =>
        [document.documentElement, e, ...e.querySelectorAll('*')].filter((x) => (x === e || x === document.documentElement || /auto|scroll/.test(getComputedStyle(x).overflowX)) && x.scrollWidth > x.clientWidth).length)
      expect(wide).toBe(0)
      await fitViewport(page, width)
    }
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

for (const width of [375, 1280]) {
  test(`both groups: what is handed over needs you, the rest is a list with a timed question to answer@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server(looseBoth)
    await open(page, baseURL, s, { width })
    await expect(page.getByRole('heading', { name: 'Needs you (2)' })).toBeVisible()
    await expect(page.locator('[data-loose-problem]')).toHaveCount(1)
    const card = problemCard(page, 421)
    await expect(card).toContainText('The new image takes 6 minutes to pull on every run.')
    await expect(card.locator('[data-confidence]')).toHaveText('This is the likely cause. It is not certain.')
    await expect(card.locator('[data-tried]')).toContainText('Retried the job e2e of #421')
    await expect(card).toContainText('You are asked because the pilot has no tries left.')
    const option = card.getByRole('button', { name: 'Retry the job' })
    await expect(option).toBeVisible()
    if (width < 760) expect((await option.boundingBox())!.height).toBeGreaterThanOrEqual(44)

    await expect(handling(page).getByRole('heading')).toHaveText('The operator is on it (2)')
    const rows = handling(page).locator('[data-loose-row]')
    await expect(rows.nth(0)).toContainText('Is the install guide the right place for #190?')
    await expect(rows.nth(0).locator('[data-handling-countdown]')).toHaveText(/^The operator answers in 1\s?h/)
    await expect(rows.nth(1)).toContainText('The job unit of #46 fails.')
    await expect(rows.nth(1)).toContainText('The pilot looks into it')
    await expect(rows.nth(1).getByRole('button', { name: /^(Answer now|Show the question)/ })).toHaveCount(0)

    await rows.nth(0).getByRole('button', { name: /^Answer now/ }).click()
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    await rows.nth(0).getByRole('button', { name: 'Yes, keep it there' }).click()
    await expect.poll(() => s.pilotPosts.map((p) => JSON.parse(p.body))).toEqual([{ cmd: 'answer', prompt: 'Q10', option: 'A' }])
    expect(s.problems).toEqual([])
  })
}

// Acceptance scenarios 2, 3 and 9 of "the Loose issues tab shows what is worked
// on": #46 is on its second try, then handed over while its row is open.
for (const width of [375, 1280]) {
  test(`a problem in work shows its try, then needs you once it is handed over@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const row46 = { ...looseIssues.reports[0]!, try: { used: 2, max: 3, action: 'rebase', at: ago(4), running: true }, next: 'The operator checks whether this try helped.', handOverAt: ago(-80) }
    const s = server({ ...looseIssues, reports: [row46] })
    await open(page, baseURL, s, { width, hash: '#loose-46' })
    const badge = page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link', { name: /^Loose issues/ }).locator('[data-slot="linkTrailingBadge"]')
    const row = handling(page).locator('[data-loose-row="46"]')
    await expect(row).toBeInViewport()
    await expect(row.locator('[data-loose-try]')).toHaveText('try 2 of 3: rebase, running for 4 min')
    await expect(row).toContainText('The operator checks whether this try helped.')
    await expect(row.locator('[data-loose-hand-over]')).toHaveText('Handed over to you in 1 h 20 min if nothing moves')
    await expect(page.locator('[data-loose-nothing]')).toHaveText('Nothing needs you.')
    await expect(badge).toHaveCount(0)

    // An opened row stays open on a live update.
    await row.getByRole('button', { name: /^Details/ }).click()
    await expect(row.locator('[data-loose-details]')).toBeVisible()
    s.view = { ...s.view, reports: [{ ...row46, try: { ...row46.try, running: false } }] }
    await sync(page)
    await expect(row.locator('[data-loose-try]')).toHaveText('try 2 of 3: rebase, 4 min ago')
    await expect(row.locator('[data-loose-details]')).toBeVisible()
    await expect(row.getByRole('button', { name: 'History of #46' })).toBeVisible()

    const over = { ...loosePilot.reports[1]!.report!, summary: { ...loosePilot.reports[1]!.report!.summary!, fixes: [{ text: 'Resume #46', command: '/agent resume #46' }] } }
    s.needsYou = 1
    s.view = {
      ...s.view,
      items: s.view.items.map((it) => (it.iid === 46 ? { ...it, section: 'needsYou' as const } : it)),
      reports: [{ ...looseIssues.reports[0]!, section: 'needsYou', report: over }],
    }
    await sync(page)
    const card = problemCard(page, 46)
    await expect(card).toContainText('The new image takes 6 minutes to pull on every run.')
    await expect(page.getByRole('heading', { name: 'Needs you (1)' })).toBeVisible()
    await expect(handling(page)).toHaveCount(0)
    await expect(badge).toHaveText('1')
    // The link from before the hand-over leads to the card now.
    await page.reload()
    await expect(card).toBeInViewport()

    // One tap on a fix, and nothing is wider than the page.
    const fix = card.getByRole('button', { name: 'Resume #46' })
    if (width < 760) {
      expect((await fix.boundingBox())!.height).toBeGreaterThanOrEqual(44)
      const wide = await page.locator('main').evaluate((e) => [document.documentElement, e, ...e.querySelectorAll('[data-loose-needs], [data-loose-needs] *')]
        .filter((x) => x.getBoundingClientRect().right > document.documentElement.clientWidth + 1 || x === document.documentElement && x.scrollWidth > x.clientWidth).length)
      expect(wide).toBe(0)
    }
    await fix.click()
    await expect.poll(() => s.posts).toEqual(['{"cmd":"resume","issue":46}'])
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

test('links lead to a row of the second group, past the first 20, and open a linked question', async ({ page, baseURL }) => {
  const more = Array.from({ length: 24 }, (_, i) => ({ ...looseBoth.reports[0]!, issueIID: 500 + i }))
  const s = server({ ...looseBoth, reports: [...more, ...looseBoth.reports].map((r) => (r.issueIID === 46 ? { ...r, openedAt: '2020-01-01T00:00:00Z' } : r)) })
  await open(page, baseURL, s)
  await expect(handling(page).locator('[data-loose-row]')).toHaveCount(20)
  await handling(page).getByRole('button', { name: 'Show older' }).click()
  await expect(handling(page).locator('[data-loose-row]')).toHaveCount(26)
  await page.goto(`${projectPath}?tab=loose#loose-46`)
  await page.reload()
  await expect(page.locator('#loose-46')).toBeInViewport()
  await page.goto(`${projectPath}?tab=loose#prompt-Q10`)
  await page.reload()
  await expect(page.locator('#prompt-Q10')).toBeInViewport()
  expect(s.problems).toEqual([])
})

test('a fix goes to the Queue task; only the second group leaves no Needs you', async ({ page, baseURL }) => {
  const s = server({ ...looseBoth, prompts: [], proposals: [] })
  await open(page, baseURL, s)
  const fixes = problemCard(page, 421).locator('[data-fixes]')
  await expect(fixes).toContainText('Raise the limit of the job in')
  await fixes.getByRole('button', { name: 'Resume #421' }).click()
  await expect.poll(() => s.posts.map((b) => JSON.parse(b))).toEqual([{ cmd: 'resume', issue: 421 }])
  s.view = { ...s.view, reports: [looseBoth.reports[0]!] }
  await sync(page)
  await expect(page.getByRole('heading', { name: /Needs you/ })).toHaveCount(0)
  await expect(page.locator('[data-loose-nothing]')).toHaveText('Nothing needs you.')
  await expect(handling(page).getByRole('heading')).toHaveText('The operator is on it (1)')
  expect(s.problems).toEqual([])
})

for (const take of [true, false]) {
  test(`a paused queue and a left problem show uncounted, ${take ? 'with Resume for an owner' : 'without a button for others'}`, async ({ page, baseURL }) => {
    const reports = loosePilot.reports.map((r) => (r.issueIID === 421 ? { ...r, prompts: [], report: { ...r.report!, leftByOwner: true } } : r))
    const queue = { ...loosePilot.queue!, phase: 'Paused' as const, pausedReason: 'Paused by @ada for the <b>release</b>.' }
    const s = server({ ...loosePilot, take, queue, reports, prompts: [], proposals: [] })
    await open(page, baseURL, s, { width: 375 })
    await expect(page.getByRole('heading', { name: /^Needs you/ })).toHaveText('Needs you')
    await expect(page.locator('[data-loose-problem]')).toHaveCount(2)
    const card = page.locator('[data-loose-problem]').first()
    await expect(card).toHaveAttribute('id', 'loose-0')
    await expect(card).toContainText('The queue is paused')
    // Untrusted: the reason has no element of its own.
    await expect(card.locator('[data-loose-cause] b')).toHaveCount(0)
    await expect(problemCard(page, 421)).toContainText('Left by an owner')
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

test('the card and the row of a held issue have its ⋯ menu', async ({ page, baseURL }) => {
  const s = server(looseBoth)
  await open(page, baseURL, s)
  await problemCard(page, 421).getByRole('button', { name: 'Actions for #421' }).click()
  await expect(page.getByRole('menuitem')).toHaveText(['Resume', 'Drop', 'Merge head'])
  await page.getByRole('menuitem', { name: 'Drop' }).click()
  await expect.poll(() => s.posts).toEqual(['{"cmd":"drop","issue":421}'])
  await expect(handling(page).getByRole('button', { name: 'Actions for #46' })).toBeVisible()
  expect(s.problems).toEqual([])
})

test('without the right to answer both groups keep their text and have no buttons to act', async ({ page, baseURL }) => {
  const prompts = looseBoth.prompts.map((p) => ({ ...p, canAnswer: false }))
  const s = server({ ...looseBoth, take: false, prompts: prompts.slice(1), proposals: [] })
  await open(page, baseURL, s)
  const card = problemCard(page, 421)
  await expect(card.locator('[data-fixes]')).toContainText('/agent resume #421')
  await expect(card.locator('[data-fixes]').getByRole('button')).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Actions for/ })).toHaveCount(0)
  const row = handling(page).locator('[data-loose-row="Q10"]')
  await row.getByRole('button', { name: /^Show the question/ }).click()
  await expect(row.locator('#prompt-Q10')).toContainText('Yes, keep it there')
  await expect(row.locator('[data-prompt-option]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

// R6 of "see your conversation with the queue's pilot": History on #421's
// card opens its thread in the card: the hold, the pilot's act and the
// "problem: #421" exchange, newest first, without the card's question. An
// owner's message goes to the queue's pilot prefixed; others read only.
test("History on #421's card shows its hold and the pilot's reply, and writes to the pilot", journeyAt(1280), async ({ page, baseURL }) => {
  const s = server(loosePilot)
  await open(page, baseURL, s)
  const card = problemCard(page, 421)
  const toggle = card.getByRole('button', { name: 'History of #421' })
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

test("a non-owner reads #421's History without a text box; without history it says so", async ({ page, baseURL }) => {
  const s = server({ ...loosePilot, take: false })
  s.thread421 = looseThread421(false, false)
  await open(page, baseURL, s)
  const card = problemCard(page, 421)
  await card.getByRole('button', { name: 'History of #421' }).click()
  await expect(card.locator('[data-history-off]')).toHaveText('History is not available: the history database is not set up.')
  await expect(card.locator('[data-loose-history="421"]').getByRole('textbox')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

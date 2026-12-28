// The Done and Pilot views of the Loose issues tab: the finished issues
// (LooseDone.vue), and the pilot's round and conversation
// (LoosePilotChat.vue). Run with npm run e2e (built UI, Chromium).
import { expect, test, type Locator, type Page } from '@playwright/test'
import { now } from './fixtures'
import { looseFinished, looseIssues, looseItems, loosePilot } from './fixtures/loose'
import { journeyAt } from './journey'
import { axe, fitViewport, open, row, server, showView, sync } from './loose'

const doneRows = (page: Page) => page.locator('[data-loose-view="done"] tbody tr')
// sideways: the elements of a view that scroll sideways.
const sideways = (page: Page, view: string) =>
  page.locator(`[data-loose-view="${view}"]`).evaluate((e) => [document.documentElement, e, ...e.querySelectorAll('*')].filter((x) => (x === e || x === document.documentElement || /auto|scroll/.test(getComputedStyle(x).overflowX)) && x.scrollWidth > x.clientWidth).length)

for (const width of [375, 1280]) {
  test(`Done reads without sideways scrolling, 20 finished issues and then the rest@${width}`, async ({ page, baseURL }) => {
    const long = { ...looseItems.find((it) => it.iid === 677)!, leftReason: `<b>closed</b> as a duplicate of ${'x'.repeat(80)}` }
    const s = server({ ...looseIssues, items: [...looseItems.filter((it) => it.iid !== 677), long, ...looseFinished] })
    await open(page, baseURL, s, { width, view: 'done' })
    await expect(doneRows(page)).toHaveCount(20)
    if (width >= 760) await expect(page.locator('[data-loose-view="done"] thead th')).toHaveText(['Issue', 'Title', 'MR', 'Outcome', 'When'])
    // The reason is text, never HTML.
    await expect(row(page, 677).locator('[data-loose-outcome]')).toContainText('<b>closed</b> as a duplicate')
    if (width < 760) {
      const link = (await row(page, 58).getByRole('link', { name: '!880' }).boundingBox())!
      expect(link.height).toBeGreaterThanOrEqual(44)
    }
    await page.getByRole('button', { name: 'Show older' }).click()
    await expect(doneRows(page)).toHaveCount(25)
    await expect(page.getByRole('button', { name: 'Show older' })).toHaveCount(0)
    expect(await sideways(page, 'done')).toBe(0)
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })

  test(`Pilot shows the round, the task link, the text box and 20 of 25 messages@${width}`, async ({ page, baseURL }) => {
    const s = server(loosePilot)
    for (let i = 1; i <= 25; i++) s.pilotChat.push({ id: i, role: i % 2 ? 'user' : 'agent', kind: 'message', body: `Message ${i}`, at: new Date(now.getTime() - (26 - i) * 60_000).toISOString() })
    await open(page, baseURL, s, { width, view: 'pilot' })
    const entries = page.locator('[data-loose-pilot-chat] [data-entry-key]')
    await expect(entries).toHaveCount(20)
    // From top to bottom: the round, the text box, the newest message.
    const top = async (l: Locator) => (await l.boundingBox())!.y
    const text = page.getByPlaceholder("Message the queue's pilot…")
    const round = await top(page.locator('[data-loose-round]'))
    expect(round).toBeLessThan(await top(text))
    expect(await top(text)).toBeLessThan(await top(entries.first()))
    await expect(entries.first()).toContainText('Message 25')
    await expect(page.getByRole('link', { name: 'Pilot task' })).toBeVisible()
    expect(await sideways(page, 'pilot')).toBe(0)
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })

  test(`a queue without a pilot has no Pilot view@${width}`, async ({ page, baseURL }) => {
    const s = server()
    await open(page, baseURL, s, { width, view: 'pilot' })
    await expect(page.locator('[data-loose-view-switch]').getByRole('tab')).toHaveText([/^Queue/, 'Add issues', 'Done'])
    await expect(page.locator('[data-loose-view="queue"]')).toBeVisible()
    await expect(page.locator('[data-loose-pilot-chat]')).toHaveCount(0)
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

test('before the first round Pilot shows only the task link', async ({ page, baseURL }) => {
  const s = server({ ...loosePilot, round: undefined })
  await open(page, baseURL, s, { view: 'pilot' })
  await expect(page.getByRole('link', { name: 'Pilot task' })).toBeVisible()
  await expect(page.locator('[data-loose-round]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('Done shows what came out of each issue, without a menu', async ({ page, baseURL }) => {
  const s = server(loosePilot)
  await open(page, baseURL, s, { view: 'done' })
  await expect(doneRows(page)).toHaveCount(2)
  // Merged in the short done form: #58 merged 95 minutes ago.
  await expect(row(page, 58).locator('[data-loose-outcome]')).toHaveText('Merged')
  await expect(row(page, 58).locator('time')).toHaveText('1h ago')
  await expect(row(page, 677).locator('[data-loose-outcome]')).toHaveText('Left dropped by @ada')
  await expect(row(page, 677).locator('time')).toHaveText('3h ago')
  // Only Left has a badge.
  await expect(page.locator('[data-loose-outcome] [data-slot="base"]')).toHaveText(['Left'])
  await expect(page.getByRole('button', { name: /^Actions for/ })).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('Done without a finished issue says so', async ({ page, baseURL }) => {
  const s = server({ ...looseIssues, items: looseItems.filter((it) => it.section !== 'finished') })
  await open(page, baseURL, s, { view: 'done' })
  await expect(page.locator('[data-loose-done-empty]')).toContainText('No issue is finished yet.')
  expect(s.problems).toEqual([])
})

test('Done shows 20 at a time, and a live update keeps its rows and the page in place', async ({ page, baseURL }) => {
  const s = server({ ...looseIssues, items: [...looseItems, ...looseFinished] })
  await open(page, baseURL, s, { view: 'done' })
  await expect(doneRows(page)).toHaveCount(20)
  await expect(doneRows(page).first().locator('#loose-58')).toBeVisible()
  await page.getByRole('button', { name: 'Show older' }).click()
  await expect(doneRows(page)).toHaveCount(25)

  await row(page, 610).scrollIntoViewIfNeeded()
  await expect(row(page, 610)).toBeInViewport()
  const top = async () => Math.round((await row(page, 610).boundingBox())!.y)
  const before = await top()
  s.view = { ...s.view, queue: { ...s.view.queue!, slotsUsed: 2 } }
  await sync(page)
  await expect(page.locator('[data-loose-head]')).toContainText('2 of 3 slots used')
  await expect(doneRows(page)).toHaveCount(25)
  expect(Math.abs((await top()) - before)).toBeLessThanOrEqual(1)
  expect(s.problems).toEqual([])
})

for (const width of [375, 1280]) {
  test(`the pilot's round, a message to the pilot and an accepted proposal@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server(loosePilot)
    await open(page, baseURL, s, { width, view: 'pilot' })
    await expect(page.locator('[data-loose-round]')).toHaveText(/^Round 2, started .+\. 1 of 5 issues, \$0\.85\.$/)
    await expect(page.getByRole('link', { name: 'Pilot task' })).toHaveAttribute('href', /\/tasks\/shop-loose-pilot$/)

    // A message goes to the queue pilot's chat and shows under the
    // composer, with the typing indicator until the pilot's reply.
    const chat = page.locator('[data-loose-pilot-chat]')
    const log = chat.getByRole('log', { name: "Conversation with the queue's pilot" })
    const text = page.getByPlaceholder("Message the queue's pilot…")
    await text.fill('Why is #421 held?')
    await chat.getByRole('button', { name: 'Send' }).click()
    await expect.poll(() => s.pilotPosts.map((p) => [p.kind, p.body])).toEqual([['message', 'Why is #421 held?']])
    await expect(text).toHaveValue('')
    await expect(log).toContainText('Why is #421 held?')
    await expect(chat.locator('[data-chat-typing]')).toBeVisible()
    s.pilotChat.push({ id: 900, role: 'agent', kind: 'message', body: '#421 is held: CI stays red after 3 fix rounds.', replyTo: 801, at: new Date(now).toISOString() })
    await page.clock.runFor(5000)
    await expect(chat.locator('[data-chat-typing]')).toHaveCount(0)
    await expect(log.locator('[data-entry-key]').first()).toContainText('#421 is held: CI stays red after 3 fix rounds.')
    await expect(chat).not.toContainText('task page')

    // Accept sends the proposal command to the pilot; the
    // conversation follows by its live reload and shows it as one line.
    await showView(page, 'Queue')
    await page.locator('#loose-P3').getByRole('button', { name: 'Accept' }).click()
    await expect.poll(() => s.pilotPosts[1]).toMatchObject({ kind: 'command', body: '{"cmd":"accept","proposal":3}' })
    await showView(page, 'Pilot')
    await sync(page)
    const accepted = log.locator('[data-entry-key="chat:802"]')
    await expect(accepted).toContainText('You accepted P3')
    await expect(accepted).not.toContainText('"cmd"')

    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

test('the conversation shows the newest 20 messages and Show older the rest', async ({ page, baseURL }) => {
  const s = server(loosePilot)
  for (let i = 1; i <= 25; i++) s.pilotChat.push({ id: i, role: 'user', kind: 'message', body: `Message ${i}`, at: new Date(now.getTime() - (26 - i) * 60_000).toISOString() })
  await open(page, baseURL, s, { view: 'pilot' })
  const entries = page.locator('[data-loose-pilot-chat] [data-entry-key]')
  await expect(entries).toHaveCount(20)
  await expect(entries.first()).toContainText('Message 25')
  await page.locator('[data-loose-pilot-chat]').getByRole('button', { name: 'Show older' }).click()
  await expect(entries).toHaveCount(25)
  await expect(entries.last()).toContainText('Message 1')
  expect(s.problems).toEqual([])
})

test('without the take permission the pilot has no composer and no Accept', async ({ page, baseURL }) => {
  const s = server({ ...loosePilot, take: false })
  s.pilotChat.push({ id: 1, role: 'user', kind: 'message', body: 'Why is #421 held?', at: new Date(now).toISOString() })
  await open(page, baseURL, s, { view: 'pilot' })
  await expect(page.locator('[data-loose-pilot-chat]').getByRole('log')).toContainText('Why is #421 held?')
  await expect(page.locator('[data-loose-pilot-chat]').getByRole('textbox')).toHaveCount(0)
  await expect(page.locator('[data-loose-pilot-hint]')).toHaveText("Read-only: only the queue's owners can message the pilot.")
  await expect(page.getByPlaceholder("Message the queue's pilot…")).toHaveCount(0)
  await showView(page, 'Queue')
  await expect(page.locator('#loose-P3')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Accept' })).toHaveCount(0)
  expect(s.problems).toEqual([])
})

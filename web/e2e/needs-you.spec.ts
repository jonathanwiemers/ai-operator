// The Cockpit's Where it stands card (R8 of desk-chat-feed) and the problem
// page (spec desk-problem-thread, D945-P1): the state line, the top need's
// remedies, the other needs, hash redirects, the thread in the page flow,
// one bar, optimistic chat, 60 s note, history off.
// Run with npm run e2e (built UI, Chromium).
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { innerScrollers } from './desk'
import { journeyAt } from './journey'
import { answer, answerProblems, now } from './fixtures'
import { incident558, incident558Dirty, incidentError } from './fixtures/problem'
import { served } from './fixtures/inbox'
import { paymentsMilestone } from './fixtures/stream'
import type { InboxItem, MilestoneView, PromptView } from '../src/types'

const widths = [
  { width: 375, height: 812 },
  { width: 1280, height: 800 },
]
const milestonePath = '/projects/team-a/shop/milestones/14'
// The Cockpit is a milestone's second tab (D1 of "Desk: Milestones and
// Issues first").
const cockpitPath = `${milestonePath}?tab=cockpit`
// problemPath: a problem's page, the card then its thread (D945-P1).
const problemPath = (iid: number) => `${milestonePath}/problems/issue-${iid}`
const milestoneAPI = '/projects/team-a/shop/milestones/14'
const pilotPath = '/projects/team-a/shop/tasks/shop-m14-pilot'
const pilotChatPath = `${pilotPath}/chat`
const q3 = paymentsMilestone.prompts!.find((p) => p.id === 'Q3')!

const openQ3: PromptView = {
  ...q3, state: 'open', answer: undefined, closedAt: undefined,
  closedReason: undefined, closedBy: undefined, canAnswer: true,
}
const running: MilestoneView = {
  ...paymentsMilestone, state: 'running',
  autopilot: { ...paymentsMilestone.autopilot!, phase: 'Running', holds: [], pauseKind: undefined, pausedFor: undefined, pausedReason: undefined, exits: [] },
  pilot: { ...paymentsMilestone.pilot!, proposals: [], acted: [], interventions: [] }, prompts: [openQ3], pauses: undefined,
}
const q5: PromptView = {
  id: 'Q5', kind: 'mainHealth', question: 'Main is red since `d4e5f6a`. Revert it?',
  options: [
    { id: 'revert', label: 'Revert d4e5f6a', actions: ['Opens a revert MR'], recommended: true, fromAnswer: false },
    { id: 'wait', label: 'Wait for a fix', actions: [], recommended: false, fromAnswer: false },
  ],
  allowFreeText: false, state: 'open', postedAt: q3.postedAt, canAnswer: true,
  target: { namespace: 'team-a', task: 'shop-m14-pilot' },
}
const mainRed: MilestoneView = {
  ...paymentsMilestone,
  autopilot: { ...paymentsMilestone.autopilot!, holds: [], pauseKind: 'mainRed', pausedFor: undefined, pauseIssue: undefined, exits: [] },
  pilot: { ...paymentsMilestone.pilot!, proposals: [], acted: [], interventions: [] }, prompts: [q5, openQ3], pauses: undefined,
}
const stuckPrompt = (id: string): PromptView => ({ ...openQ3, id, issueIID: 281, kind: 'assessment', question: `${id}: rerun #281?` })
const stuck: MilestoneView = {
  ...paymentsMilestone,
  autopilot: {
    ...paymentsMilestone.autopilot!, pauseKind: 'stuck', pausedFor: undefined, pauseIssue: 281,
    holds: [{ ...paymentsMilestone.autopilot!.holds![0]!, iid: 281, title: 'Support refunds', kind: 'needsInput' }],
  },
  pilot: { ...paymentsMilestone.pilot!, proposals: [], acted: [], interventions: [] }, prompts: [stuckPrompt('Q8'), stuckPrompt('Q9')], pauses: undefined,
}
const budget: MilestoneView = {
  ...paymentsMilestone,
  autopilot: { ...paymentsMilestone.autopilot!, pauseKind: 'budget', pausedFor: undefined, pauseIssue: undefined },
  pilot: { ...paymentsMilestone.pilot!, proposals: [], acted: [], interventions: [] }, prompts: [], pauses: undefined,
}
const stored: MilestoneView = { ...paymentsMilestone, state: 'done', stored: true, autopilot: undefined, pilot: undefined, prompts: [] }
// redCI: paused on #919's red CI, 3 of 4 merged (the acceptance's example).
const redCI: MilestoneView = {
  ...paymentsMilestone, state: 'paused',
  autopilot: {
    ...paymentsMilestone.autopilot!, phase: 'Paused', pauseKind: 'ciRed', pausedFor: 919, pauseIssue: 919,
    pausedReason: 'CI is red on web', head: 'abc1234def5678', exits: [], holds: [],
    items: [
      ...paymentsMilestone.autopilot!.items.filter((i) => i.state === 'Merged'),
      { iid: 918, title: 'Web settings', state: 'Merged', lane: 'done' },
      { iid: 919, title: 'Web checkout', state: 'Active', lane: 'held' },
    ],
  },
  pilot: { ...paymentsMilestone.pilot!, proposals: [], acted: [], interventions: [] }, prompts: [], pauses: undefined,
}
const quiet: MilestoneView = { ...running, prompts: [], pilot: { ...running.pilot!, acted: [], interventions: [] }, pauses: undefined }

type OpenOpts = { milestone?: MilestoneView; history?: boolean; warms?: string[] }

async function open(page: Page, baseURL: string | undefined, path: string, size: { width: number; height: number }, opts: OpenOpts = {}) {
  const origin = new URL(baseURL ?? '').origin
  const problems: string[] = []
  const warms = opts.warms ?? []
  // A second open on the same page: unload the old document first, so its
  // late fetches (a thread reload after a chat POST) never reach the new
  // route handler and its fixture (#646).
  if (page.url() !== 'about:blank') await page.goto('about:blank')
  await page.setViewportSize(size)
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events' && req.method() === 'GET') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() === 'POST' && p.endsWith('/warm')) { warms.push(p); return r.fulfill({ status: 204 }) }
    if (req.method() !== 'GET') { problems.push(`${req.method()} ${url.pathname}`); return r.fulfill({ status: 404, json: { error: 'no fixture' } }) }
    const m = opts.milestone
    const pref = `${milestoneAPI}/problems`
    let body: unknown
    if (m && p === milestoneAPI) body = served(m)
    else if (m && p === pref) body = answerProblems(m, undefined, { history: opts.history })
    else if (m && p.startsWith(`${pref}/`)) body = answerProblems(m, p.slice(pref.length + 1), { history: opts.history })
    else body = answer(p, url.searchParams)
    if (body === undefined) { problems.push(`GET ${url.pathname}`); return r.fulfill({ status: 404, json: { error: 'no fixture' } }) }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  return problems
}

const tab = (page: Page, name: RegExp) => page.getByRole('navigation', { name: 'View' }).getByRole('link', { name })
// badge: the Needs you count (RouteTabs badges, D674-P2), on the Cockpit tab
// where the cards are pinned; the label stays "Cockpit".
const badge = (page: Page) => tab(page, /^Cockpit/).locator('[data-slot="linkTrailingBadge"]')
const card = (page: Page) => page.locator('main [data-cockpit-pinned] [data-where-it-stands]')
const thread = (page: Page, iid: number) =>
  page.locator(`[data-problem-thread="issue-${iid}"], [data-problem-thread="${1000 + iid}"], [data-problem-thread="${2000 + iid}"]`)
const row = (page: Page, key: string) => card(page).locator(`[data-where-row="${key}"]`)
const overflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
const pilotPOST = async (page: Page, posts: unknown[]) => {
  await page.route((url) => url.pathname === `/api/v1${pilotChatPath}`, async (r) => {
    if (r.request().method() !== 'POST') return r.fallback()
    posts.push(r.request().postDataJSON())
    return r.fulfill({ status: 200, json: { id: 530 } })
  })
}

for (const size of widths) {
  test(`a prompt link redirects to its problem thread in the Cockpit@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `${milestonePath}#prompt-Q3`, size)
    await expect(page).toHaveURL(/\/milestones\/14\/problems\/issue-0$/)
    await expect(tab(page, /^Cockpit/)).toHaveAttribute('aria-current', 'page')
    await expect(card(page)).toBeVisible()
    await expect(thread(page, 0)).toBeVisible()
    await expect(page.locator('[data-problem-back]')).toHaveAttribute('href', /\/milestones\/14\?tab=cockpit$/)
    expect(problems).toEqual([])
  })

  test(`Where it stands: a problem's question comes first, then what it blocks@${size.width}`, async ({ page, baseURL }) => {
    const inbox: InboxItem[] = [{
      namespace: 'team-a', project: 'shop', milestoneIID: 14, kind: 'problem', issueIID: 281, hold: true, title: 'Support refunds',
      reason: 'The run failed', question: 'Q8: rerun #281?', questionID: 'Q8', blocks: [282, 283], at: new Date(now.getTime() - 150 * 60_000).toISOString(), key: 'problem-281',
    }]
    const problems = await open(page, baseURL, cockpitPath, size, { milestone: { ...stuck, inbox } })
    await expect(card(page).locator('[data-where-line]')).toHaveText('Paused · 2/6 merged · #281 needs you: Q8: rerun #281?')
    await expect(card(page).locator('[data-need-rest]')).toHaveText('Blocks #282 and #283 · Waiting for you for 2 h')
    const parts = card(page).locator('[data-need-rest], [data-prompt], [data-pause-card]')
    await expect.poll(() => parts.evaluateAll((all) => all.map((e) => ('needRest' in e.dataset ? 'rest' : (e.dataset.prompt ?? 'pause'))).join())).toMatch(/^rest,Q\d,Q\d,pause$/)
    expect(await overflow(page)).toBeLessThanOrEqual(0)
    expect(problems).toEqual([])
  })

  test(`Where it stands: the line and the top question, no thread on the Cockpit@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, cockpitPath, size, { milestone: running })
    await expect(tab(page, /^Cockpit/)).toHaveAttribute('aria-current', 'page')
    await expect(badge(page)).toHaveText('1')
    await expect(card(page).locator('[data-where-line]')).toHaveText(/^Running · 2\/6 merged · The milestone needs you: /)
    await expect(card(page).locator('[data-prompt="Q3"]')).toHaveCount(1)
    await expect(card(page).locator('[data-where-row]')).toHaveCount(0)
    await expect(page.locator('[data-problem-thread]')).toHaveCount(0)
    await expect(card(page).getByRole('button', { name: 'Release SDK 4 first', exact: true })).toBeVisible()
    expect(await overflow(page)).toBeLessThanOrEqual(0)
    expect(problems).toEqual([])
  })

  test(`one bar only for pause+prompts@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, problemPath(281), size, { milestone: stuck })
    const t = thread(page, 281)
    await expect(t.locator('[data-prompt]')).toHaveCount(1)
    await expect(t.locator('[data-pause-card]')).toHaveCount(0)
    expect(problems).toEqual([])
  })

  test(`mainRed pause prompt once in the bar@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, problemPath(0), size, { milestone: mainRed })
    const t = thread(page, 0)
    await expect(t.locator('[data-prompt]')).toHaveCount(1)
    await expect(t.locator('[data-pause-card]')).toHaveCount(0)
    expect(problems).toEqual([])
  })

  test(`#558 cause + facts in the thread header@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, problemPath(558), size, { milestone: incident558 })
    const t = thread(page, 558)
    await expect(t.locator('[data-problem-cause]')).toHaveText(`the run failed: ${incidentError}`)
    const facts = t.locator('[data-problem-facts]')
    await expect(facts.getByRole('link', { name: '!583' })).toBeVisible()
    await expect(facts).toContainText('run 1 failed')
    await expect(facts.getByRole('link', { name: 'log' })).toBeVisible()
    await expect(facts).toContainText('348 lines saved')
    await expect(facts).toContainText('#559, #560 wait for it')
    expect(await overflow(page)).toBeLessThanOrEqual(0)
    expect(problems).toEqual([])
  })

  test(`#558 consequences and retry warning@${size.width}`, async ({ page, baseURL }) => {
    let problems = await open(page, baseURL, problemPath(558), size, { milestone: incident558 })
    await expect(thread(page, 558).locator('[data-consequence]').first()).toContainText('starts a new run')
    await expect(thread(page, 558).locator('[data-retry-warning]')).toHaveCount(0)
    expect(problems).toEqual([])
    problems = await open(page, baseURL, problemPath(558), size, { milestone: incident558Dirty })
    await expect(thread(page, 558).locator('[data-retry-warning]').first()).toBeVisible()
    expect(await overflow(page)).toBeLessThanOrEqual(0)
    expect(problems).toEqual([])
  })

  test(`composer posts problem: #558 and shows sent@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const warms: string[] = [], posts: unknown[] = []
    const problems = await open(page, baseURL, problemPath(558), size, { milestone: incident558, warms })
    await pilotPOST(page, posts)
    const t = thread(page, 558)
    await t.getByRole('textbox').fill('retry with the saved WIP')
    await t.getByRole('textbox').press('Enter')
    await expect.poll(() => posts).toEqual([{ body: 'problem: #558\n\nretry with the saved WIP', clientKey: expect.any(String), kind: 'message' }])
    await expect(t.getByText('sent')).toBeVisible()
    expect(warms).toEqual([`${pilotPath}/warm`])
    expect(await overflow(page)).toBeLessThanOrEqual(0)
    expect(problems).toEqual([])
  })

  test(`milestone problem prefix and no-chat rights@${size.width}`, async ({ page, baseURL }) => {
    const posts: unknown[] = []
    let problems = await open(page, baseURL, problemPath(0), size, { milestone: mainRed })
    await pilotPOST(page, posts)
    await thread(page, 0).getByRole('textbox').fill('revert it')
    await thread(page, 0).getByRole('textbox').press('Enter')
    await expect.poll(() => posts).toEqual([{ body: 'problem: milestone\n\nrevert it', clientKey: expect.any(String), kind: 'message' }])
    expect(problems).toEqual([])
    const warms: string[] = []
    const noChat: MilestoneView = { ...incident558, permissions: { ...incident558.permissions!, chat: false } }
    problems = await open(page, baseURL, problemPath(558), size, { milestone: noChat, warms })
    await expect(thread(page, 558).getByRole('textbox')).toHaveCount(0)
    expect(warms).toEqual([])
    expect(problems).toEqual([])
  })

  // R14 of "Desk: the Cockpit": the Needs you count is the Cockpit tab's
  // badge, its cards are pinned there; Issues keeps the compact pause card
  // as the way in.
  test(`Needs you: the Cockpit's badge and pinned cards, no tab of its own@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    // The page opens on Issues, with the Cockpit as the second tab.
    // quiet has a retrospective; without it the row is the five tabs, the
    // Timeline with the fixture's history feature.
    let problems = await open(page, baseURL, milestonePath, size, { milestone: { ...quiet, retrospective: undefined } })
    const view = page.getByRole('navigation', { name: 'View' })
    await expect(view.getByRole('link')).toHaveText(['Issues', 'Timeline', 'Cockpit', 'Decisions', 'Metrics'])
    await expect(tab(page, /^Issues/)).toHaveAttribute('aria-current', 'page')
    await expect(page).toHaveURL(/\/milestones\/14$/)
    expect(problems).toEqual([])
    // The compact pause card is on the Issues tab.
    problems = await open(page, baseURL, `${milestonePath}?tab=issues`, size, { milestone: budget })
    await expect(view.getByRole('link')).toHaveText(['Issues', 'Timeline', /^Cockpit\s*2$/, 'Decisions', 'Metrics', 'Retrospective'])
    await expect(badge(page)).toHaveText('2')
    const pause = page.locator('main .pause')
    await expect(pause).toBeVisible()
    await pause.getByRole('link', { name: 'Open', exact: true }).click()
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit$/)
    await expect(tab(page, /^Cockpit/)).toHaveAttribute('aria-current', 'page')
    await expect(card(page)).toBeVisible()
    await expect(page.locator('main [data-cockpit-pinned] [data-needs-problems]')).toHaveCount(0)
    expect(problems).toEqual([])
  })

  test(`budget pause on top; the hold on #284 a row that opens its problem@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, cockpitPath, size, { milestone: budget })
    await expect(badge(page)).toHaveText('2')
    await expect(card(page).locator('[data-where-line]')).toHaveText(/^Paused · 2\/6 merged · The milestone needs you: /)
    await expect(card(page).locator('[data-pause-card]')).toHaveCount(1)
    await row(page, 'issue-284').getByRole('button').first().click()
    await expect(row(page, 'issue-284').locator('[data-pause-card][data-hold="284"]')).toHaveCount(1)
    await row(page, 'issue-284').getByRole('link', { name: 'Open its problem' }).click()
    await expect(page).toHaveURL(/\/problems\/issue-284$/)
    await expect(thread(page, 284).locator('[data-pause-card][data-hold="284"]')).toHaveCount(1)
    expect(problems).toEqual([])
  })

  test(`an old ?tab=pilot link opens the Cockpit with the composer to the pilot; proposals Accept/Reject@${size.width}`, async ({ page, baseURL }) => {
    let problems = await open(page, baseURL, `${milestonePath}?tab=pilot`, size)
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit$/)
    await expect(page.locator('main nav[aria-label="View"] a[aria-current="page"]')).toHaveText(/^Cockpit/)
    const composer = page.locator('main [data-cockpit-composer]')
    await expect(composer.getByRole('textbox')).toBeVisible()
    await expect(composer.locator('[data-prompt]')).toHaveCount(0)
    await expect(composer.locator('[data-pauses]')).toHaveCount(0)
    expect(problems).toEqual([])
    problems = await open(page, baseURL, cockpitPath, size)
    await row(page, 'P7').getByRole('button').first().click()
    const p7 = row(page, 'P7').locator('[data-proposal="7"]')
    await expect(p7.getByRole('button', { name: 'Accept', exact: true })).toBeVisible()
    await expect(p7.getByRole('button', { name: 'Reject', exact: true })).toBeVisible()
    await expect(page.locator('[data-pauses]')).toBeVisible()
    expect(problems).toEqual([])
  })

  test(`hash links, stored, empty, history off@${size.width}`, async ({ page, baseURL }) => {
    let problems = await open(page, baseURL, `${milestonePath}#problem-280`, size)
    await expect(page).toHaveURL(/\/problems\/issue-280$/)
    await expect(thread(page, 280)).toBeVisible()
    expect(problems).toEqual([])
    problems = await open(page, baseURL, `${milestonePath}#prompt-Q6`, size)
    await expect(page).toHaveURL(/\/problems\/issue-280$/)
    expect(problems).toEqual([])
    // Nothing open: an old ?tab=needs link opens the Cockpit at its address
    // (R14), its pinned cards say so; a problem link still opens its
    // thread there.
    for (const milestone of [stored, quiet]) {
      problems = await open(page, baseURL, `${milestonePath}?tab=needs`, size, { milestone })
      await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit$/)
      await expect(tab(page, /^Cockpit/)).toHaveAttribute('aria-current', 'page')
      await expect(tab(page, /^Needs you/)).toHaveCount(0)
      await expect(page.locator('main [data-cockpit-pinned]')).toBeVisible()
      expect(problems).toEqual([])
    }
    problems = await open(page, baseURL, `${milestonePath}#problem-280`, size, { milestone: stored })
    await expect(page).toHaveURL(/\/problems\/issue-280$/)
    await expect(tab(page, /^Cockpit/)).toHaveAttribute('aria-current', 'page')
    await expect(card(page).locator('[data-where-line]')).toHaveText(/^Done/)
    await expect(thread(page, 280)).toBeVisible()
    expect(problems).toEqual([])
    problems = await open(page, baseURL, problemPath(0), size, { milestone: running, history: false })
    await expect(thread(page, 0).locator('[data-history-off]')).toContainText('History is off')
    expect(problems).toEqual([])
  })

  test(`no reaction after 60 s with Task logs@${size.width}`, async ({ page, baseURL }) => {
    const posts: unknown[] = []
    const problems = await open(page, baseURL, problemPath(558), size, { milestone: incident558, history: false })
    await pilotPOST(page, posts)
    const t = thread(page, 558)
    await t.getByRole('textbox').fill('ping')
    await t.getByRole('textbox').press('Enter')
    await expect(t.getByText('sent')).toBeVisible()
    await page.clock.fastForward(60_000)
    await page.evaluate(() => undefined)
    await expect(t.getByText('No reaction from the operator yet.')).toBeVisible({ timeout: 10_000 })
    await expect(t.getByRole('link', { name: 'Task logs' })).toBeVisible()
    expect(problems).toEqual([])
  })

  // The thread is a chat read from the top: the text box first, then one
  // entry per message, newest first, so the reply sits directly above the
  // owner's message it answers, without a quote; no scroll of its own.
  test(`thread reads like a chat@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, problemPath(558), size, { milestone: incident558 })
    const t = thread(page, 558)
    const log = t.getByRole('log')
    const entries = log.locator('[data-entry-key]')
    const mine = log.getByText('retry with a JSON hint', { exact: true })
    const reply = log.getByText('I can retry #558 with a hint to answer in JSON.')
    await expect(reply).toBeVisible()
    await expect(entries.first()).toContainText('I can retry #558 with a hint to answer in JSON.')
    await expect(entries.first().locator('[data-chat-quote]')).toHaveCount(0)
    await expect(entries.nth(1)).toContainText('retry with a JSON hint')
    const y = async (l: typeof log) => (await l.boundingBox())!.y
    expect(await y(reply), 'the reply above the owner\'s message').toBeLessThan(await y(mine))
    expect(await log.evaluate((e) => e.scrollHeight - e.clientHeight), 'no scroll of its own').toBeLessThanOrEqual(1)
    const box = (await t.getByRole('textbox').boundingBox())!
    expect(box.y, 'text box above the history').toBeLessThan(await y(log))
    expect(problems).toEqual([])
  })

  test(`problem page: the card, then the thread in the page flow, no inner scroll@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, problemPath(558), size, { milestone: incident558 })
    await expect(thread(page, 558)).toBeVisible()
    await expect(card(page)).toBeVisible()
    const top = async (sel: string) => (await page.locator(sel).first().boundingBox())!.y
    expect(await top('[data-where-it-stands]')).toBeLessThan(await top('[data-problem-thread]'))
    expect(await innerScrollers(page)).toEqual([])
    expect(await overflow(page)).toBeLessThanOrEqual(0)
    expect(problems).toEqual([])
  })

  test(`paused on red CI: the line and a remedy that posts its command@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, cockpitPath, size, { milestone: redCI })
    const posts: unknown[] = []
    await page.route((url) => url.pathname.endsWith('/chat') && url.pathname.includes('/tasks/'), async (r) => {
      // GET: the pause card looks for the command's answer.
      if (r.request().method() !== 'POST') return r.fulfill({ status: 200, json: { messages: [] } })
      posts.push(r.request().postDataJSON())
      return r.fulfill({ status: 200, json: { id: 531 } })
    })
    await expect(card(page).locator('[data-where-line]')).toHaveText('Paused · 3/4 merged · #919 needs you: CI is red on web')
    await card(page).getByRole('button', { name: 'Skip', exact: true }).click()
    await expect.poll(() => posts.length).toBe(1)
    expect(JSON.stringify(posts[0])).toContain('skip')
    expect(await overflow(page)).toBeLessThanOrEqual(0)
    expect(problems).toEqual([])
  })
}

for (const shot of [
  { name: 'needs-you-problem', size: widths[1]!, colorScheme: 'light' as const },
  { name: 'needs-you-problem-dark', size: widths[1]!, colorScheme: 'dark' as const },
  { name: 'needs-you-problem-375', size: widths[0]!, colorScheme: 'light' as const },
]) {
  test(`screenshot ${shot.name}`, async ({ page, baseURL }, testInfo) => {
    await page.emulateMedia({ colorScheme: shot.colorScheme })
    const problems = await open(page, baseURL, problemPath(558), shot.size, { milestone: incident558Dirty })
    const t = thread(page, 558)
    await expect(t.locator('[data-retry-warning]').first()).toBeVisible()
    const path = join(testInfo.project.outputDir, '..', 'screenshots', `${shot.name}.png`)
    await t.screenshot({ path })
    await testInfo.attach('screenshot', { path, contentType: 'image/png' })
    expect(problems).toEqual([])
  })
}

// A needsInput hold the operator refuses to resume (no new push or
// instruction, R5 of the companion-plan-gap milestone): its Resume is
// disabled with the reason as visible text; without the reason it works.
// A companionMissing hold shows its open prompt with the answers.
const heldOn284 = (hold: Partial<NonNullable<MilestoneView['autopilot']>['holds'][number]>, prompts: PromptView[] = []): MilestoneView => ({
  ...quiet,
  autopilot: {
    ...quiet.autopilot!,
    holds: [{ ...paymentsMilestone.autopilot!.holds![0]!, iid: 284, kind: 'needsInput', reason: 'The agent asks which file to edit.', exits: [], ...hold }],
  },
  prompts,
})
const refusal = '#284 has no new push or instruction since it was held: answer it with `/agent instruct`, skip it, or close it with agent::done.'
const companionQ: PromptView = {
  id: 'Q6', kind: 'companionMissing', issueIID: 284, question: '#284 needs jo.wiemers/infra/cluster, which the milestone lacks. What now?',
  options: [
    { id: 'add', label: 'Add /agent repo jo.wiemers/infra/cluster and re-plan', actions: [], recommended: true, fromAnswer: false },
    { id: 'byHand', label: 'Do it by hand', actions: [], recommended: false, fromAnswer: false },
    { id: 'drop', label: 'Drop the issue', actions: [], recommended: false, fromAnswer: false },
  ],
  allowFreeText: false, state: 'open', postedAt: q3.postedAt, canAnswer: true,
  target: { namespace: 'team-a', task: 'shop-m14-pilot' },
}

for (const refused of [true, false]) {
  test(`a needsInput hold's Resume is ${refused ? 'disabled with the refusal' : 'enabled'}@375`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, problemPath(284), widths[0]!, { milestone: heldOn284(refused ? { resumeRefused: refusal } : {}) })
    const held = thread(page, 284).locator('[data-pause-card][data-hold="284"]')
    const resume = held.getByRole('button', { name: 'Resume', exact: true })
    if (refused) {
      await expect(resume).toBeDisabled()
      await expect(held.locator('[data-resume-refused]')).toContainText('has no new push or instruction since it was held')
      await expect(resume).toHaveAttribute('aria-describedby', (await held.locator('[data-resume-refused]').getAttribute('id'))!)
    } else {
      await expect(resume).toBeEnabled()
      await expect(held.locator('[data-resume-refused]')).toHaveCount(0)
    }
    expect(await overflow(page)).toBeLessThanOrEqual(0)
    expect(problems).toEqual([])
  })
}

test('a companionMissing hold shows its prompt with the answers@375', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, problemPath(284), widths[0]!, { milestone: heldOn284({ kind: 'companionMissing', reason: 'The plan gives #284 a companion the milestone lacks.' }, [companionQ]) })
  // The thread's bar shows the open prompt (its own card, or the hold's).
  const t = thread(page, 284)
  for (const label of ['Add /agent repo jo.wiemers/infra/cluster and re-plan', 'Do it by hand', 'Drop the issue']) await expect(t).toContainText(label)
  await expect(t.locator('[data-pause-actions]')).toHaveCount(0)
  expect(problems).toEqual([])
})

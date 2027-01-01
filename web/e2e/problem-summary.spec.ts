// What is wrong, why and how to fix it (#1227): a milestone where nothing can
// start names the waiting issues and the skipped one and offers to unskip it
// or to start the others; a fix by hand shows its steps; a viewer without the
// chat right reads it all without a button.
// Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { innerScrollers } from './desk'
import { journeyAt } from './journey'
import { answer, answerProblems, now } from './fixtures'
import { ago } from './fixtures/clock'
import { served } from './fixtures/inbox'
import { paymentsMilestone } from './fixtures/stream'
import type { ExitView, MilestoneView, PromptView } from '../src/types'

const widths = [
  { width: 375, height: 812 },
  { width: 1280, height: 800 },
]
const milestonePath = '/projects/team-a/shop/milestones/14'
const what = '#14 and #15 wait for #12, which was skipped.'
const ap = paymentsMilestone.autopilot!

const exits: ExitView[] = [
  { id: 'somethingCanStart', auto: true, when: 'an issue can start', does: 'autopilot continues with it', status: 'waiting' },
  { id: 'unskip', command: 'unskip', target: 'spec', does: 'the skipped issue goes back to pending' },
  { id: 'startAnyway', command: 'startAnyway', target: 'spec', does: 'the waiting issue may start' },
  { id: 'skip', command: 'skip', target: 'spec', does: 'the waiting issue is skipped', allowed: true },
]
// stuck: scenario 3 of the milestone, with the operator's own summary.
const stuck: MilestoneView = {
  ...paymentsMilestone,
  state: 'paused',
  autopilot: {
    ...ap,
    phase: 'Paused',
    pauseKind: 'stuck',
    pausedFor: undefined,
    pauseIssue: undefined,
    head: undefined,
    pausedReason: 'stuck: #14 waits for the skipped #12',
    holds: [],
    exits,
    items: [
      { iid: 12, title: 'Payment tokens', state: 'Skipped', lane: 'done' },
      { iid: 14, title: 'Refund form', state: 'Pending', lane: 'waiting' },
      { iid: 15, title: 'Refund mail', state: 'Pending', lane: 'waiting' },
    ],
    report: {
      handedOverAt: ago(10),
      handedOverFor: 'triesUsed',
      tried: [{ at: ago(20), what: 'Looked for another issue to start', result: 'failed' }],
      summary: {
        what,
        why: 'No other issue of the milestone is left to start. <img src=x> An issue does not start by itself.',
        confidence: 'likely',
        evidence: [{ text: 'The comment that skipped #12', url: 'https://gitlab.example.com/team-a/shop/-/issues/12#note_1' }],
        fixes: [
          { text: 'Unskip #12, so that it is done first', command: '/agent unskip #12' },
          { text: 'Start #14 anyway, without #12', command: '/agent startAnyway #14' },
          { text: 'Do #12 by hand, then close it with the label `agent::done`' },
        ],
        by: 'operator',
        at: ago(10),
        limits: "The pilot's budget is used up.",
      },
    },
  },
  pilot: { ...paymentsMilestone.pilot!, proposals: [], acted: [], interventions: [] },
  prompts: [],
  problems: [],
  pauses: undefined,
}
// working: #14 is held and the operator's fix waits for a slot.
const working: MilestoneView = {
  ...stuck,
  state: 'running',
  autopilot: {
    ...stuck.autopilot!,
    phase: 'Running',
    pauseKind: undefined,
    pausedReason: undefined,
    report: undefined,
    exits: undefined,
    items: [{ iid: 14, title: 'Refund form', state: 'Active', lane: 'running', hold: { kind: 'ciRed', reason: 'CI is red', since: ago(30) } }],
    holds: [
      {
        iid: 14,
        title: 'Refund form',
        kind: 'ciRed',
        reason: 'CI is red on !11',
        since: ago(30),
        exits: [{ id: 'skip', command: 'skip', target: 'spec', does: 'the issue is skipped', allowed: true }],
        report: {
          summary: { what: 'The header of #14 moves up when the page has loaded.', by: 'pilot', at: ago(20), confidence: 'known' },
          progress: { text: 'A new run waits for a free slot.', since: ago(12), used: 1, max: 3 },
          tried: [
            { at: ago(12), what: 'Fix the header', steps: ['**instruct** #14: `ci-fix`, keep the height'], result: 'running' },
            { at: ago(25), what: 'Open a follow-up', result: 'done' },
          ],
        },
      },
    ],
  },
}
const noChat = (m: MilestoneView): MilestoneView => ({
  ...m,
  permissions: { ...m.permissions!, chat: false, merge: false, parallel: false },
  autopilot: { ...m.autopilot!, exits: m.autopilot!.exits?.map((e) => ({ ...e, allowed: false })) },
  prompts: m.prompts?.map((p) => ({ ...p, canAnswer: false })),
})
// byHand: the pilot's question, whose first option is a fix by hand.
const question: PromptView = {
  ...paymentsMilestone.prompts!.find((p) => p.id === 'Q3')!,
  id: 'Q8',
  kind: 'assessment',
  issueIID: undefined,
  question: 'How does the milestone go on?',
  context: undefined,
  options: [
    { id: 'A', label: 'Publish the image', steps: '1. Run `make image`\n2. Push it', actions: [], recommended: true, fromAnswer: false },
    { id: 'B', label: 'Unskip #12', actions: ['unskip #12'], recommended: false, fromAnswer: false },
  ],
  state: 'open',
  answer: undefined,
  closedAt: undefined,
  closedReason: undefined,
  closedBy: undefined,
  canAnswer: true,
}
const byHand: MilestoneView = { ...stuck, prompts: [question] }
// textEdit: an option that changes an issue's description.
const textEdit: MilestoneView = {
  ...stuck,
  prompts: [
    {
      ...question,
      options: [
        {
          id: 'A',
          label: 'Drop the dependency',
          actions: ['editIssue #14: a new description replaces its text'],
          changes: '--- #14\n+++ proposed\n@@ -1,3 +1,3 @@\n Keep the header.\n-- depends on: #12\n+- works without #12, as a long line that a narrow screen has to break or to cut somewhere\n',
          recommended: true,
          fromAnswer: false,
        },
        question.options![1]!,
      ],
    },
  ],
}
// toDo: an owner chose the fix by hand and has not said yet that it is done.
const toDo: MilestoneView = {
  ...stuck,
  prompts: [{ ...question, state: 'answered', toDo: true, answer: { optionID: 'A', by: 'ada', at: now.toISOString(), via: 'desk' } }],
}

async function open(page: Page, baseURL: string | undefined, path: string, size: { width: number; height: number }, m: MilestoneView, posts: unknown[] = []) {
  const origin = new URL(baseURL ?? '').origin
  const problems: string[] = []
  await page.setViewportSize(size)
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() === 'POST' && p.endsWith('/warm')) return r.fulfill({ status: 204 })
    if (req.method() === 'POST' && p.endsWith('/chat')) {
      posts.push([p, JSON.parse(req.postDataJSON().body)])
      return r.fulfill({ status: 200, json: { id: 530 } })
    }
    if (p.endsWith(`/tasks/${m.spec.name}/chat`)) return r.fulfill({ status: 200, json: { messages: [] } })
    const list = `${milestonePath}/problems`
    const body = p === milestonePath ? served(m) : p === list ? answerProblems(m, undefined) : p.startsWith(`${list}/`) ? answerProblems(m, p.slice(list.length + 1)) : answer(p, url.searchParams)
    if (body === undefined) {
      problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  return problems
}

const card = (page: Page) => page.locator('main [data-where-it-stands] [data-pause-card]')
const thread = (page: Page) => page.locator('[data-problem-thread]')

for (const size of widths) {
  test(`nothing can start: the card names the issues and offers the fixes@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const posts: unknown[] = []
    const problems = await open(page, baseURL, `${milestonePath}?tab=cockpit`, size, stuck, posts)
    await expect(card(page).getByRole('heading', { level: 2 })).toHaveText(what)
    await expect(card(page).locator('[data-kind]')).toHaveText('Nothing can start yet')
    await expect(card(page).locator('[data-confidence]')).toContainText('not certain')
    await expect(card(page)).toContainText('You are asked because the pilot has no tries left.')
    await expect(card(page)).toContainText("The pilot's budget is used up.")
    await expect(card(page)).toContainText('<img src=x>') // untrusted: no HTML
    await expect(card(page).getByRole('link', { name: 'The comment that skipped #12' })).toHaveAttribute('rel', /nofollow/)
    await expect(page.locator('body')).not.toContainText('No issue can start')
    // Each action once: the generic ways out without an issue are gone.
    await expect(card(page).getByRole('button', { name: /start #14 anyway/i })).toHaveCount(1)
    await expect(card(page).getByText('/agent unskip')).toHaveCount(0)
    // The Way out's muted badge has the Desk-wide low contrast of #641
    // (e2e/known-a11y.ts): the colours are checked on the summary alone.
    const failed = (r: Awaited<ReturnType<AxeBuilder['analyze']>>) => r.violations.flatMap((v) => v.nodes.map((n) => `${v.id}: ${n.html}`))
    const rules = new AxeBuilder({ page }).include('[data-where-it-stands]').withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
    expect(failed(await rules.disableRules(['color-contrast']).analyze())).toEqual([])
    expect(failed(await new AxeBuilder({ page }).include('[data-problem-summary]').withRules(['color-contrast']).analyze())).toEqual([])
    expect(await innerScrollers(page)).toEqual([])
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
    await card(page).getByRole('button', { name: 'Unskip #12, so that it is done first' }).click()
    await expect(card(page).getByRole('status')).toContainText('sent…')
    expect(posts).toEqual([[`/projects/team-a/shop/tasks/${stuck.spec.name}/chat`, { cmd: 'unskip', issue: 12 }]])
    expect(problems).toEqual([])
  })

  test(`the thread says it once, above its one bar@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `${milestonePath}/problems/issue-0`, size, stuck)
    await expect(thread(page).locator('[data-problem-cause]')).toHaveText(what)
    await expect(thread(page).getByText(what)).toHaveCount(1)
    await expect(thread(page).locator('[data-problem-summary]')).toHaveCount(1)
    await expect(thread(page).getByRole('button', { name: /^Unskip #12/ })).toHaveCount(1)
    // One list of ways to act, how long it waits and how the try ended.
    await expect(thread(page).getByRole('heading', { name: 'What you can do' })).toHaveCount(1)
    await expect(thread(page).locator('[data-stuck-for]')).toContainText('Stuck for')
    await expect(thread(page).locator('[data-try-result]')).toHaveText(['did not help'])
    expect(problems).toEqual([])
  })

  test(`what the operator works on shows its progress and no way to act in sight@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `${milestonePath}/problems/issue-14`, size, working)
    const t = thread(page)
    await expect(t.locator('[data-problem-status]')).toHaveText('Operator acting')
    await expect(t.locator('[data-problem-progress]')).toHaveCount(1)
    await expect(t.locator('[data-problem-progress]')).toContainText('A new run waits for a free slot.')
    await expect(t.locator('[data-problem-progress]')).toContainText('1 of 3 tries used.')
    await expect(t.locator('[data-stuck-for]')).toHaveCount(0)
    await expect(t.locator('[data-try-result]')).toHaveText(['running', 'done'])
    await expect(t.locator('[data-tried]')).toContainText('keep the height')
    const skip = t.locator('[data-pause-card]').getByRole('button', { name: 'Skip' })
    await expect(skip).toBeHidden()
    await t.getByText('Step in yourself').click()
    await expect(skip).toBeVisible()
    const rules = new AxeBuilder({ page }).include('[data-problem-thread]').withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
    expect((await rules.disableRules(['color-contrast']).analyze()).violations.map((v) => v.id)).toEqual([])
    expect(await innerScrollers(page)).toEqual([])
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
    expect(problems).toEqual([])
  })

  test(`a fix by hand shows its steps, in the question only@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `${milestonePath}/problems/issue-0`, size, byHand)
    await expect(thread(page).locator('[data-steps]')).toContainText('Run make image')
    await expect(thread(page).locator('[data-problem-summary]')).toContainText('No other issue of the milestone')
    await expect(thread(page).locator('[data-fixes]')).toHaveCount(0)
    await expect(thread(page).getByRole('button', { name: 'Unskip #12' })).toHaveCount(1)
    expect(problems).toEqual([])
  })

  test(`an option that changes a text shows the diff before the choice@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `${milestonePath}/problems/issue-0`, size, textEdit)
    const diff = thread(page).locator('[data-changes]')
    await expect(diff.locator('pre')).toContainText('-- depends on: #12')
    await expect(diff.locator('pre')).toBeVisible()
    const rules = new AxeBuilder({ page }).include('[data-prompt]').withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
    expect((await rules.analyze()).violations.map((v) => v.id)).toEqual([])
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
    if (process.env.SHOT_DIR) await page.screenshot({ path: `${process.env.SHOT_DIR}/diff-${size.width}.png` })
    expect(problems).toEqual([])
  })

  test(`a fix by hand stays as the to-do until its owner ends it@${size.width}`, async ({ page, baseURL }) => {
    const posts: unknown[] = []
    await open(page, baseURL, `${milestonePath}/problems/issue-0`, size, byHand, posts)
    const q = thread(page).locator('[data-prompt]')
    // It is the recommended option and still no button of its own name.
    await expect(q.getByText('By hand', { exact: true })).toBeVisible()
    await expect(q.getByRole('button', { name: 'Publish the image', exact: true })).toHaveCount(0)
    await q.getByRole('button', { name: "I'll do this myself: Publish the image" }).click()
    await expect(q.getByRole('status')).toContainText('Publish the image')
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await page.goto('about:blank')

    const problems = await open(page, baseURL, `${milestonePath}/problems/issue-0`, size, toDo, posts)
    await expect(q.locator('[data-steps]')).toContainText('Run make image')
    await expect(q.getByText('To do by hand', { exact: false })).toBeVisible()
    await expect(q.getByRole('button', { name: 'Choose another answer' })).toBeVisible()
    const rules = new AxeBuilder({ page }).include('[data-prompt]').withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
    expect((await rules.analyze()).violations.map((v) => v.id)).toEqual([])
    expect(await innerScrollers(page)).toEqual([])
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
    await q.getByRole('button', { name: 'Done, check again' }).click()
    await expect(q.getByRole('status')).toContainText('Done, check again')
    const chat = `/projects/team-a/shop/tasks/${question.target.task}/chat`
    expect(posts).toEqual([
      [chat, { cmd: 'answer', prompt: 'Q8', option: 'A' }],
      [chat, { cmd: 'done', prompt: 'Q8' }],
    ])
    expect(problems).toEqual([])
  })

  test(`without the chat right the text and steps stay, no button@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `${milestonePath}?tab=cockpit`, size, noChat(stuck))
    await expect(card(page).getByRole('heading', { level: 2 })).toHaveText(what)
    await expect(card(page).locator('[data-fixes]')).toContainText('/agent unskip #12')
    await expect(card(page).getByRole('button')).toHaveCount(0)
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await page.goto('about:blank')
    await open(page, baseURL, `${milestonePath}/problems/issue-0`, size, noChat(byHand))
    await expect(thread(page).locator('[data-steps]')).toContainText('Run make image')
    await expect(thread(page).locator('[data-prompt]').getByRole('button')).toHaveCount(0)
  })

  test(`the compact card has the sentence as its title@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `${milestonePath}?tab=issues`, size, stuck)
    const compact = page.locator('main .pause')
    await expect(compact.locator('strong')).toHaveText(what)
    await expect(compact.locator('[data-kind]')).toHaveText('Nothing can start yet')
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
  })
}

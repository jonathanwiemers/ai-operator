// Timed answers on the Desk (#1185): an open prompt says which option the
// operator takes and when, in the viewer's zone; a timeout names the
// operator on the card, in Handled and in the problem thread. An owner's
// answer stays as it was. Run with npm run e2e (built UI, Chromium).
import { expect, test, type Page } from '@playwright/test'
import { expectA11y } from './desk'
import { answer, answerProblems, now } from './fixtures'
import { served } from './fixtures/inbox'
import { inbox } from './fixtures/rail'
import { paymentsMilestone } from './fixtures/stream'
import { refundsPrompt, refundsResponse, refundsTask } from './fixtures/task'
import type { MilestoneView, PromptView, TaskResponse } from '../src/types'
import type { InboxResponse } from '../src/generated/views'

test.use({ timezoneId: 'Europe/Berlin' })

const size = { width: 1280, height: 800 }
const milestoneAPI = '/projects/team-a/shop/milestones/14'
const problemPage = '/projects/team-a/shop/milestones/14/problems/issue-281'
const taskPage = `/projects/team-a/shop/tasks/${refundsTask}`
const answerAt = new Date(now.getTime() + 2 * 3600_000).toISOString()
const taken = 'taken by the operator, no owner answered within 2 h'

const announced: PromptView = { ...refundsPrompt, answerAt }
const timedOut: PromptView = {
  id: 'p-281-t',
  kind: 'needsInput',
  question: 'May a refund wait until the next capture?',
  options: [
    { id: 'wait', label: 'Wait for the next capture', actions: ['Answers the agent'], recommended: true, fromAnswer: false },
    { id: 'now', label: 'Refund now', actions: ['Answers the agent'], recommended: false, fromAnswer: false },
  ],
  allowFreeText: false,
  state: 'answered',
  answer: { optionID: 'wait', by: '', at: new Date(now.getTime() - 5 * 60_000).toISOString(), via: 'timeout', after: '2h0m0s' },
  issueIID: 281,
  task: refundsTask,
  postedAt: new Date(now.getTime() - 125 * 60_000).toISOString(),
  closedAt: new Date(now.getTime() - 5 * 60_000).toISOString(),
  closedReason: 'answered',
  closedBy: 'operator',
  canAnswer: false,
  target: { namespace: 'team-a', task: refundsTask },
}
const ownerAnswered: PromptView = {
  id: 'p-281-0',
  kind: 'needsInput',
  question: 'Which currency do refunds use when the order was paid in a foreign currency?',
  options: [{ id: 'order', label: 'The order currency', actions: ['Answers the agent'], recommended: true, fromAnswer: false }],
  allowFreeText: false,
  state: 'answered',
  answer: { optionID: 'order', by: 'jo', at: new Date(now.getTime() - 20 * 3600_000).toISOString(), via: 'desk' },
  issueIID: 281,
  task: refundsTask,
  postedAt: new Date(now.getTime() - 22 * 3600_000).toISOString(),
  closedAt: new Date(now.getTime() - 20 * 3600_000).toISOString(),
  closedReason: 'answered',
  closedBy: 'owner',
  canAnswer: false,
  target: { namespace: 'team-a', task: refundsTask },
}

const others = (paymentsMilestone.prompts ?? []).filter((p) => p.id !== refundsPrompt.id)
const milestone: MilestoneView = { ...paymentsMilestone, prompts: [announced, timedOut, ownerAnswered, ...others] }
const task: TaskResponse = {
  ...refundsResponse,
  prompts: [announced, timedOut, ...(refundsResponse.prompts ?? []).filter((p) => p.id !== refundsPrompt.id)],
}
const handled: InboxResponse = {
  ...inbox,
  handled: [
    {
      namespace: 'team-a',
      project: 'shop',
      milestoneIID: 14,
      issueIID: 281,
      kind: 'prompt',
      promptID: timedOut.id,
      title: timedOut.question,
      closedReason: 'answered',
      closedBy: 'operator',
      via: 'timeout',
      after: '2h0m0s',
      at: timedOut.closedAt!,
    },
    ...inbox.handled,
  ],
}

async function open(page: Page, baseURL: string | undefined, path: string) {
  const origin = new URL(baseURL ?? '').origin
  const problems: string[] = []
  if (page.url() !== 'about:blank') await page.goto('about:blank')
  await page.setViewportSize(size)
  await page.clock.setFixedTime(now)
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events' && req.method() === 'GET') {
      return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    }
    if (req.method() === 'POST' && p.endsWith('/warm')) return r.fulfill({ status: 204 })
    if (req.method() !== 'GET') {
      problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    const pref = `${milestoneAPI}/problems`
    let body: unknown
    if (p === milestoneAPI) body = served(milestone)
    else if (p === pref) body = answerProblems(milestone, undefined, { history: false })
    else if (p.startsWith(`${pref}/`)) body = answerProblems(milestone, p.slice(pref.length + 1), { history: false })
    else if (p === `/projects/team-a/shop/tasks/${refundsTask}`) body = task
    else if (p === '/inbox') body = handled
    else body = answer(p, url.searchParams)
    if (body === undefined) {
      problems.push(`GET ${url.pathname}${url.search}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  return problems
}

test('announced and timed-out prompts name the option, the local time and the operator@1280', async ({ page, baseURL }) => {
  const clock = (iso: string, timeZone?: string) =>
    page.evaluate(
      ({ iso, timeZone }) =>
        new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', ...(timeZone ? { timeZone } : {}) }).format(new Date(iso)),
      { iso, timeZone },
    )

  let problems = await open(page, baseURL, problemPage)
  const card = page.locator(`#prompt-${announced.id}`)
  await expect(card).toBeVisible()
  const local = await clock(answerAt)
  const utc = await clock(answerAt, 'UTC')
  expect(local).not.toBe(utc)
  await expect(card.getByText(`If nobody answers, Split across captures is taken at ${local}.`)).toBeVisible()
  await expect(card.getByText(utc)).toHaveCount(0)

  const thread = page.locator('[data-problem-thread]')
  await expect(thread).toContainText(`Wait for the next capture (${taken})`)
  await expect(thread.getByText(`Wait for the next capture (${taken})`).getByText('@')).toHaveCount(0)
  await expect(thread).toContainText('The order currency (@jo)')
  await expectA11y(page, 'timed-answers-problem@1280')
  expect(problems).toEqual([])

  problems = await open(page, baseURL, taskPage)
  await expect(page.locator(`#prompt-${announced.id}`).getByText(`If nobody answers, Split across captures is taken at ${local}.`)).toBeVisible()
  const closed = page.locator(`#prompt-${timedOut.id}`)
  await expect(closed.getByText(taken)).toBeVisible()
  await expect(closed.getByText('@')).toHaveCount(0)
  expect(problems).toEqual([])

  problems = await open(page, baseURL, '/inbox?view=handled')
  const rows = page.locator('main [data-handled] > li')
  await expect(rows.nth(0)).toContainText(taken)
  await expect(rows.nth(0).getByText('@')).toHaveCount(0)
  await expect(rows.nth(1)).toContainText('Answered by jo')
  expect(problems).toEqual([])
})

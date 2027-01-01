// The notice of a plan chat's failed turn (PlanFailedTurn.vue,
// docs/specs/desk-answers-take-effect.spec.md, D8): it says why, that the
// answers were not applied, and sends the same message again on one click.
import { expect, test, type Page } from '@playwright/test'
import type { PlanDecision } from '../src/generated/api'
import type { ChatMessageView, PlanView } from '../src/generated/views'
import { expectA11y, openRoute, widths, type Route } from './desk'
import { ago } from './fixtures/clock'
import { createdPlan } from './fixtures/plans'
import { features } from './fixtures/session'

const base = '/projects/team-a/shop/plans/plan-failed'
const decision = (id: string, version = 1): PlanDecision => ({
  id, title: `Title ${id}`, question: 'Which one?', options: ['First', 'Second'], recommended: 0, state: 'open', version, decidedBy: 'agent', decidedAt: ago(5),
})
const answers = [{ id: 'D1', version: 1, keep: true }, { id: 'D2', version: 1, option: 1 }]
const asked: ChatMessageView = { id: 10, role: 'user', kind: 'message', author: 'jo', authorName: 'Jo', body: 'Go on', state: 'answered', at: ago(4), decisions: answers }
const failure: ChatMessageView = { id: 11, role: 'system', kind: 'message', body: "error: this turn reached the plan's budget of $5", replyTo: 10, at: ago(3) }
const route: Route = {
  name: 'plan-failed', path: base, features: [...features.features, { name: 'plans' }],
  ready: (page) => expect(page.locator('[data-plan-failed]')).toBeVisible(),
}

// open shows the plan with a failed turn and records what the page posts;
// changed answers the send with a 409 and a new version of D1.
async function open(page: Page, baseURL: string | undefined, size: { width: number; height: number }, spendUSD: string, changed = false, query = '') {
  const posts: { path: string; body: unknown }[] = []
  let messages = [asked, failure]
  let plan: PlanView = {
    ...createdPlan('shop', 'plan-failed', { message: 'x', title: 'Loyalty points' }), phase: 'Ready', spendUSD,
    budgetUSD: '5', budgetLimitUSD: '20', decisions: [decision('D1'), decision('D2')], decisionsPending: 2,
  }
  const problems = await openRoute(page, baseURL, { ...route, path: '/', ready: () => Promise.resolve() }, size)
  await page.route(`**/api/v1${base}`, (r) => r.fulfill({ json: plan }))
  await page.route(`**/api/v1${base}/budget`, (r) => {
    const body = r.request().postDataJSON() as { maxBudgetUSD: string }
    posts.push({ path: 'budget', body })
    plan = { ...plan, budgetUSD: body.maxBudgetUSD }
    return r.fulfill({ json: plan })
  })
  await page.route(`**/api/v1${base}/chat*`, (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ json: { messages } })
    posts.push({ path: 'chat', body: r.request().postDataJSON() })
    if (changed) {
      plan = { ...plan, decisions: [decision('D1', 2), decision('D2')] }
      return r.fulfill({ status: 409, json: { error: 'the decisions changed' } })
    }
    messages = [...messages, { ...asked, id: 12, state: 'queued', at: ago(0) }]
    return r.fulfill({ status: 201, json: { id: 12 } })
  })
  await page.goto(route.path + query)
  await route.ready(page)
  return { posts, problems }
}

const notice = (page: Page) => page.locator('[data-plan-failed]')

for (const size of widths) {
  test(`a failed turn says why and sends the answers again@${size.width}`, async ({ page, baseURL }) => {
    const { posts, problems } = await open(page, baseURL, size, '1')
    await expect(notice(page)).toContainText("This turn reached the plan's budget of $5. Your 2 answers were not applied.")
    await expectA11y(page, `plan-failed@${size.width}`)
    await notice(page).getByRole('button', { name: 'Send again' }).click()
    await expect(notice(page)).toHaveCount(0)
    expect(posts).toEqual([{ path: 'chat', body: { body: 'Go on', clientKey: 'again-10', kind: 'message', decisions: answers } }])
    expect(problems.pageErrors).toEqual([])
  })

  test(`a used budget is raised before the message goes again@${size.width}`, async ({ page, baseURL }) => {
    const { posts } = await open(page, baseURL, size, '5.18')
    await notice(page).getByRole('button', { name: 'Raise to $10 and send again' }).click()
    await expect(notice(page)).toHaveCount(0)
    expect(posts.map((p) => p.path)).toEqual(['budget', 'chat'])
    expect(posts[0]!.body).toEqual({ maxBudgetUSD: '10' })
  })

  test(`changed decisions open the window with the old answers@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, size, '1', true)
    await notice(page).getByRole('button', { name: 'Send again' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toBeVisible()
    await dialog.getByRole('navigation', { name: 'Steps' }).getByRole('button', { name: 'D2', exact: true }).click()
    await expect(dialog.getByRole('radio', { name: 'Second' })).toBeChecked()
  })

  // The live map leads here when the decisions changed (planReviewTo).
  test(`a link opens the decision window once@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, size, '1', false, '?review=1')
    await expect(page.getByRole('dialog')).toBeVisible()
    await expect(page).toHaveURL((url) => !url.searchParams.has('review'))
  })
}

// The window that reviews a plan's decisions (PlanDecisionWizard.vue,
// docs/specs/plan-decision-buttons.spec.md): Back and Next stay in one place
// on every step, each step starts at its top, and a double click on the last
// Next does not send. Opened on the plan page; e2e/map-panel.spec.ts opens it
// on the live map.
import { expect, test, type Locator, type Page } from '@playwright/test'
import type { PlanDecision } from '../src/generated/api'
import type { PlanView } from '../src/generated/views'
import { expectA11y, fadedIn, openRoute, widths, type Route } from './desk'
import { ago } from './fixtures/clock'
import { createdPlan } from './fixtures/plans'
import { features } from './fixtures/session'

const decision = (id: string, title: string, question: string, options: string[]): PlanDecision => ({
  id, title, question, options, recommended: 0, state: 'open', version: 1, decidedBy: 'agent', decidedAt: ago(5),
})
const sentence = 'Points that never expire stay a liability in the books, and points that do expire need a reminder mail before the date. '
const long = Array.from({ length: 12 }, () => sentence.repeat(3)).join('\n\n')
const decisions = [
  decision('D1', 'Expiry', 'Do points expire?', ['Never', 'After a year']),
  // D2 and D3 are longer than the window at every width, D3 with long options.
  decision('D2', 'Reminder', long, ['One mail', 'No mail']),
  decision('D3', 'Refunds', long, [sentence.repeat(3), sentence.repeat(2), 'averyveryverylongword'.repeat(12)]),
  decision('D4', 'Name', 'What are they called?', ['Points', 'Stars']),
]
const base = '/projects/team-a/shop/plans/plan-steps'
const route: Route = {
  name: 'plan-steps',
  path: `${base}?tab=decisions`,
  features: [...features.features, { name: 'plans' }],
  ready: (page) => expect(page.locator('[data-wizard-open]:visible').first()).toBeEnabled(),
}

const dialog = (page: Page) => page.getByRole('dialog')
const back = (page: Page) => dialog(page).getByRole('button', { name: 'Back', exact: true })
const next = (page: Page) => dialog(page).getByRole('button', { name: 'Next', exact: true })
const send = (page: Page) => dialog(page).locator('[data-wizard-send]')
const summary = (page: Page) => dialog(page).locator('[data-wizard-summary]')
const stepButton = (page: Page, name: string) => dialog(page).getByRole('navigation', { name: 'Steps' }).getByRole('button', { name, exact: true })
const scroller = (page: Page) => dialog(page).locator('[data-plan-wizard]').locator('..')
const scrollTop = (page: Page) => scroller(page).evaluate((e) => e.scrollTop)
const toEnd = (page: Page) => scroller(page).evaluate((e) => {
  e.scrollTop = e.scrollHeight
  return e.scrollTop
})

interface Box { x: number; y: number; width: number; height: number }
const box = async (l: Locator): Promise<Box> => (await l.boundingBox())!
const near = (a: number, b: number, what: string) => expect(Math.abs(a - b), `${what}: ${a} and ${b}`).toBeLessThanOrEqual(1)

// openWizard opens the window on the plan page; it returns the posts to the
// plan's chat. fail answers them with an error, changed with a 409 after
// which the plan has these decisions.
async function openWizard(page: Page, baseURL: string | undefined, size: { width: number; height: number }, fail = false, changed?: PlanDecision[]) {
  const posts: unknown[] = []
  let plan: PlanView = { ...createdPlan('shop', 'plan-steps', { message: 'x', title: 'Loyalty points' }), phase: 'Ready', decisions, decisionsPending: decisions.length }
  // The plan's answers have to be registered after the fixtures', so the page
  // opens elsewhere first.
  const problems = await openRoute(page, baseURL, { ...route, path: '/' }, size)
  await page.route(`**/api/v1${base}`, (r) => r.fulfill({ json: plan }))
  await page.route(`**/api/v1${base}/chat*`, (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ json: { messages: [] } })
    posts.push(r.request().postDataJSON())
    if (changed) {
      plan = { ...plan, decisions: changed, decisionsPending: changed.length }
      return r.fulfill({ status: 409, json: { error: 'the decisions changed' } })
    }
    return fail ? r.fulfill({ status: 500, json: { error: 'the store is down' } }) : r.fulfill({ status: 201, json: { id: 9001, createdAt: ago(0) } })
  })
  await page.goto(route.path)
  await route.ready(page)
  await page.locator('[data-wizard-open]:visible').first().click()
  await expect(dialog(page).locator('[data-wizard-decision]')).toBeVisible()
  await fadedIn(page)
  return { posts, problems }
}

// layout is what must not move from step to step.
async function layout(page: Page) {
  const right = (await next(page).count()) ? next(page) : send(page)
  const [win, title, close, b, n] = await Promise.all([
    dialog(page), dialog(page).getByRole('heading', { name: 'Answer 4 questions' }), dialog(page).getByRole('button', { name: 'Close' }), back(page), right,
  ].map(box))
  return { win: win!, title: title!, close: close!, back: b!, next: n! }
}

async function expectStill(page: Page, first: Awaited<ReturnType<typeof layout>>, size: { width: number; height: number }) {
  const l = await layout(page)
  near(l.back.y, first.back.y, 'top of Back')
  near(l.back.x, first.back.x, 'left of Back')
  near(l.next.y, l.back.y, 'top of Next or Send')
  near(l.next.x + l.next.width, first.next.x + first.next.width, 'right of Next or Send')
  for (const part of ['title', 'close'] as const) {
    near(l[part].x, first[part].x, `left of ${part}`)
    near(l[part].y, first[part].y, `top of ${part}`)
  }
  expect(l.back.height).toBeGreaterThanOrEqual(44)
  // Title, then the row, then the step buttons.
  expect(l.back.y).toBeGreaterThanOrEqual(l.title.y + l.title.height)
  expect(l.close.y + l.close.height).toBeLessThanOrEqual(l.back.y)
  if (size.width < 760) expect(l.win).toEqual({ x: 0, y: 0, ...size })
  else {
    near(l.win.y, 32, 'top of the window')
    near(l.win.x * 2 + l.win.width, size.width, 'centred')
    expect(l.win.height).toBeLessThanOrEqual(size.height - 64 + 1)
  }
  for (const part of [scroller(page), page.locator('html')]) {
    expect(await part.evaluate((e) => e.scrollWidth - e.clientWidth), 'sideways scroll').toBeLessThanOrEqual(0)
  }
}

// sendOffAfter clicks a button and says whether Send is off in the first
// frame that shows it, before a timer of half a second can end.
const sendOffAfter = (button: Locator) => button.evaluate(async (e: HTMLElement) => {
  e.click()
  await new Promise(requestAnimationFrame)
  return document.querySelector<HTMLButtonElement>('[data-wizard-send]')!.disabled
})

for (const size of widths) {
  test(`Back and Next stay in place on every step@${size.width}`, async ({ page, baseURL }) => {
    const { problems } = await openWizard(page, baseURL, size)
    const first = await layout(page)
    await expect(back(page)).toBeDisabled()
    expect((await box(stepButton(page, 'D1'))).y).toBeGreaterThanOrEqual(first.back.y + first.back.height)
    // The mouse stays on one spot up to the summary.
    const spot = [first.next.x + first.next.width / 2, first.next.y + first.next.height / 2] as const
    const under = () => page.evaluate(([x, y]) => document.elementFromPoint(x, y)?.closest('button')?.textContent?.trim(), spot)
    await page.mouse.move(...spot)
    for (let i = 0; i < decisions.length; i++) {
      await expect(dialog(page).locator('[data-wizard-position]')).toHaveText(`${i + 1} of 4`)
      await expectStill(page, first, size)
      expect(await under()).toBe('Next')
      await page.mouse.click(...spot)
    }
    await expect(summary(page)).toBeVisible()
    await expectStill(page, first, size)
    expect(await under()).toBe('Send')
    await expect(send(page)).toBeEnabled()
    // Without the pointer: a hovered solid button is lighter everywhere in the
    // Desk, below 4.5:1.
    await page.mouse.move(1, 1)
    await expectA11y(page, `plan-wizard-summary@${size.width}`)
    for (let i = decisions.length; i > 0; i--) {
      await back(page).click()
      await expect(dialog(page).locator('[data-wizard-position]')).toHaveText(`${i} of 4`)
      await expectStill(page, first, size)
    }
    // A growing answer under Other moves only the bottom edge.
    const before = (await layout(page)).win.height
    await dialog(page).getByRole('radio', { name: 'Other' }).click()
    await dialog(page).getByRole('textbox', { name: 'Your answer' }).click()
    for (let i = 0; i < 6; i++) {
      await page.keyboard.type(`line ${i}`)
      await page.keyboard.press('Enter')
    }
    await expectStill(page, first, size)
    if (size.width >= 760) expect((await layout(page)).win.height).toBeGreaterThan(before)
    await expectA11y(page, `plan-wizard-question@${size.width}`)
    expect(problems.pageErrors).toEqual([])
  })

  test(`a long question scrolls under the buttons and the next step starts at its top@${size.width}`, async ({ page, baseURL }) => {
    await openWizard(page, baseURL, size)
    await next(page).click()
    await expect(dialog(page).locator('[data-wizard-position]')).toHaveText('2 of 4')
    expect(await toEnd(page)).toBeGreaterThan(100)
    // The question must not squeeze the header and slide under the row.
    const row = await box(dialog(page).locator('[data-wizard-buttons]'))
    expect((await box(scroller(page))).y).toBeGreaterThanOrEqual(row.y + row.height)
    for (const b of [back(page), next(page)]) {
      await expect(b).toBeInViewport({ ratio: 1 })
      expect(await b.evaluate((e) => {
        const r = e.getBoundingClientRect()
        return e.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2))
      }), 'nothing covers the button').toBe(true)
    }
    await next(page).click()
    await expect(dialog(page).locator('[data-wizard-position]')).toHaveText('3 of 4')
    expect(await scrollTop(page)).toBe(0)
    expect(await toEnd(page)).toBeGreaterThan(100)
    await back(page).click()
    await expect(dialog(page).locator('[data-wizard-position]')).toHaveText('2 of 4')
    expect(await scrollTop(page)).toBe(0)
  })

  test(`picking and typing at the end of a long question do not scroll@${size.width}`, async ({ page, baseURL }) => {
    await openWizard(page, baseURL, size)
    await stepButton(page, 'D2').click()
    let top = await toEnd(page)
    await dialog(page).getByRole('radio', { name: 'No mail' }).click()
    expect(await scrollTop(page)).toBe(top)
    await dialog(page).getByRole('radio', { name: 'Other' }).click()
    const text = dialog(page).getByRole('textbox', { name: 'Your answer' })
    await text.fill(Array.from({ length: 9 }, (_, i) => `line ${i}`).join('\n'))
    await expect.poll(() => text.evaluate((e: HTMLTextAreaElement) => e.rows)).toBeGreaterThan(8)
    await text.press('ControlOrMeta+End')
    top = await toEnd(page)
    for (const key of 'abc') {
      await page.keyboard.press(key)
      await page.evaluate(() => new Promise(requestAnimationFrame))
      near(await scrollTop(page), top, `scroll position after ${key}`)
    }
  })

  test(`typing above the visible part scrolls to the caret@${size.width}`, async ({ page, baseURL }) => {
    await openWizard(page, baseURL, { width: size.width, height: 360 })
    await dialog(page).getByRole('radio', { name: 'Other' }).click()
    const text = dialog(page).getByRole('textbox', { name: 'Your answer' })
    await text.fill(Array.from({ length: 30 }, (_, i) => `line ${i}`).join('\n'))
    await expect.poll(() => text.evaluate((e: HTMLTextAreaElement) => e.rows)).toBeGreaterThan(29)
    await text.press('ControlOrMeta+Home')
    const end = await toEnd(page)
    await page.keyboard.press('a')
    await expect(text).toHaveValue(/^aline 0/)
    await expect.poll(() => scrollTop(page)).toBeLessThan(end - 100)
    // It stays there once the frame is painted.
    await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))))
    expect(await scrollTop(page)).toBeLessThan(end - 100)
  })

  test(`a failed send shows its error@${size.width}`, async ({ page, baseURL }) => {
    // Low enough that the summary scrolls.
    const { posts } = await openWizard(page, baseURL, { width: size.width, height: 360 }, true)
    await stepButton(page, 'Summary').click()
    for (let n = 1; n <= 2; n++) {
      expect(await toEnd(page)).toBeGreaterThan(0)
      await send(page).click()
      await expect.poll(() => posts.length).toBe(n)
      await expect(send(page)).toBeFocused()
      await expect(dialog(page).locator('[data-wizard-error]')).toBeInViewport({ ratio: 0.9 })
    }
  })

  // The new decision gets the summary's index, so the step's number stays.
  test(`a decision added meanwhile opens from its top@${size.width}`, async ({ page, baseURL }) => {
    const added = [...decisions, decision('D5', 'Start', long, ['Now', 'Later'])]
    await openWizard(page, baseURL, { width: size.width, height: 360 }, false, added)
    await stepButton(page, 'Summary').click()
    expect(await toEnd(page)).toBeGreaterThan(0)
    await send(page).click()
    await expect(dialog(page).locator('[data-wizard-position]')).toHaveText('5 of 5')
    await expect(dialog(page).locator('[data-wizard-error]')).toContainText('The decisions changed')
    expect(await scrollTop(page)).toBe(0)
  })

  test(`a double click on the last Next does not send@${size.width}`, async ({ page, baseURL }) => {
    const { posts } = await openWizard(page, baseURL, size)
    await stepButton(page, 'D4').click()
    const n = await box(next(page))
    const spot = [n.x + n.width / 2, n.y + n.height / 2] as const
    await page.mouse.dblclick(...spot)
    await expect(summary(page)).toBeVisible()
    await page.waitForTimeout(700)
    await expect(summary(page)).toBeVisible()
    expect(posts).toEqual([])
    await expect(send(page)).toBeEnabled()
    await page.mouse.click(...spot)
    await expect(dialog(page)).toHaveCount(0)
    expect(posts).toHaveLength(1)
    expect(posts[0]).toMatchObject({ decisions: decisions.map((d) => ({ id: d.id, version: 1, keep: true })) })
  })

  test(`Send is off only right after Next@${size.width}`, async ({ page, baseURL }) => {
    await openWizard(page, baseURL, size)
    expect(await sendOffAfter(stepButton(page, 'Summary'))).toBe(false)
    await back(page).click()
    expect(await sendOffAfter(next(page))).toBe(true)
    // Another way to the summary ends the wait.
    await back(page).click()
    expect(await sendOffAfter(stepButton(page, 'Summary'))).toBe(false)
  })
}

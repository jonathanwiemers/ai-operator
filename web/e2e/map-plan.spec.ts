// A plan on the live map (docs/specs/desk-live-map.spec.md, "B. Plan on the map"): one
// starts it, sees and undoes what an answer changed, and creates its milestone. Nothing
// leaves the machine: a fake planner answers every request and counts the changes.
import { expect, test, type Locator, type Page } from '@playwright/test'
import type { MapSnapshot, PlanDraftView, PlanOverview, PlanView } from '../src/generated/views'
import { a11yViolations, innerScrollers, widths } from './desk'
import { added, before, changed, changeTo, created, draftID, first, milestone118, overviewOf, placeTaken, planID, planOf, withPlan } from './fixtures/mapPlan'
import { features } from './fixtures/session'
import { journeyAt } from './journey'
import { at, card, change, covers, live, open } from './live-map'

const shop = '/projects/team-a/shop'
const plan = `${shop}/plans/payments`
const m14 = 'team-a/shop/m14'
const desktop = { width: 1280, height: 800 }
type Size = { width: number; height: number }

// Planner answers the requests about plans. other is the version of a draft that Undo
// brings back, fail what the next change answers instead, null for no answer at all.
interface Planner {
  view: PlanView | null
  overview: PlanOverview
  // slow is how long the plan takes to answer, in ms.
  slow?: number
  sent: { method: string; path: string; body: Record<string, unknown> }[]
  other: Map<number, PlanDraftView>
  fail?: { status: number; json: unknown } | null
}
const planner = (view: PlanView | null = null, overview = overviewOf('shop', 'docs')): Planner => ({ view, overview, sent: [], other: new Map([[1, first]]) })
const swap = (p: Planner, d: PlanDraftView): PlanDraftView => {
  const back = p.other.get(d.key)!
  p.other.set(d.key, d)
  return { ...back, revision: d.revision + 1, canUndo: true, undone: !d.undone }
}

function answer(p: Planner, method: string, path: string, body: Record<string, unknown>): { status: number; json: unknown } | undefined {
  if (path === '/features') return { status: 200, json: { features: [...features.features, { name: 'plans' }] } }
  if (path.endsWith('/estimate')) return { status: 200, json: { notEnoughHistory: true } }
  if (path === `${plan}/chat`) return { status: 200, json: { messages: [] } }
  if (path === `${shop}/plans/areas`) return { status: 200, json: { areas: [], found: true } }
  if (method === 'GET') {
    if (path === '/plans') return { status: 200, json: p.overview }
    return path === plan && p.view ? { status: 200, json: p.view } : undefined
  }
  if (path === `${shop}/plans`) return { status: 201, json: (p.view = planOf([], { phase: 'Starting' })) }
  const d = p.view!.drafts.find((x) => x.key === Number(body.key ?? path.split('/').at(-1)))!
  if (path === `${plan}/milestone`) {
    p.view = planOf(p.view!.drafts.map((x) => (x === d ? created(d) : x)))
    return { status: 201, json: { iid: 118, webURL: 'https://gitlab.example.com/team-a/shop/-/milestones/118', filledIn: [] } }
  }
  if (method === 'DELETE') p.view = planOf(p.view!.drafts.filter((x) => x !== d))
  else if (body.baseRevision !== d.revision) return { status: 409, json: p.view }
  else p.view = planOf(p.view!.drafts.map((x) => (x === d ? swap(p, d) : x)))
  return { status: 200, json: p.view }
}

const start = (page: Page, baseURL: string | undefined, path: string, size: Size, p: Planner, snap: MapSnapshot = p.view ? withPlan(p.view) : before) =>
  open(page, baseURL, path, size, snap, async (pg) => {
    await pg.route('**/api/v1/**', async (r) => {
      const [path, method] = [new URL(r.request().url()).pathname.slice('/api/v1'.length), r.request().method()]
      if (path.endsWith('/warm')) return r.fallback()
      const body = method === 'GET' ? {} : ((r.request().postDataJSON() ?? {}) as Record<string, unknown>)
      if (method !== 'GET') {
        p.sent.push({ method, path, body })
        const { fail } = p
        delete p.fail
        if (fail === null) return r.abort('failed')
        if (fail) return r.fulfill(fail)
      }
      if (p.slow && path === plan) await new Promise((done) => setTimeout(done, p.slow))
      const a = answer(p, method, path, body)
      return a ? r.fulfill(a) : r.fallback()
    })
  })
// answers is the planner's next answer: the map and the views that show the plan get it.
async function answers(page: Page, p: Planner, view: PlanView) {
  p.view = view
  await change(page, changeTo(view))
  await live(page, 'plan')
}

const panel = (page: Page) => page.locator('[data-map-panel]')
const box = (page: Page) => panel(page).locator('[data-map-box] textarea')
const send = (page: Page) => panel(page).locator('[data-map-box]').getByRole('button', { name: 'Send' })
const draft = (page: Page, n: number) => page.locator('[data-map-page-draft]').nth(n)
const marks = (of: Locator) => of.locator('[data-map-change]')
// talks opens the panel after a page load: T does nothing before the map is there.
const talks = async (page: Page) => {
  await expect(page.locator('[data-map-card]:visible, [data-map-row]:visible').first()).toBeVisible()
  await page.keyboard.press('t')
}
const pick = async (page: Page, project: string) => {
  await page.locator('[data-map-pick-project]').click()
  await page.getByRole('option', { name: `A new plan in ${project}` }).click()
}
const settled = async (page: Page, p: Planner, n: number) => {
  await expect.poll(() => p.sent.length).toBe(n)
  await page.waitForTimeout(300)
  expect(p.sent).toHaveLength(n)
}

for (const size of widths) {
  test(`a new plan starts on the whole map, once, and takes shape@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const p = planner()
    const problems = await start(page, baseURL, '/map', size, p)
    await page.keyboard.press('t')
    await box(page).fill('A page with all payments')
    await expect(send(page)).toBeDisabled()
    await pick(page, 'shop')
    await expect(box(page)).toHaveValue('A page with all payments')
    await send(page).dblclick()
    await settled(page, p, 1)
    expect(p.sent[0]).toMatchObject({ method: 'POST', path: `${shop}/plans`, body: { message: 'A page with all payments' } })
    await expect(box(page)).toHaveValue('')
    // The camera goes to the card once it is there, and the panel to its planner.
    await change(page, changeTo(p.view!))
    await expect.poll(() => at(page)).toBe(planID)
    await expect(panel(page)).toHaveAttribute('data-map-panel-card', planID)
    await expect(panel(page)).toContainText('Planner of Payments')
    await covers(page, planID)
    await answers(page, p, planOf([first]))
    await page.keyboard.press('Escape')
    await expect(panel(page)).toHaveCount(0)
    await card(page, draftID(1)).locator('[data-map-link]').click()
    await expect.poll(() => at(page)).toBe(draftID(1))
    await covers(page, draftID(1))
    await expect(card(page, draftID(1))).toContainText('Filter by provider')
    await expect(marks(card(page, draftID(1)))).toHaveCount(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test(`an answer marks what it changed, and Undo and Redo go back and forth@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const p = planner(planOf([first]))
    await start(page, baseURL, `/map?at=${planID}&page=1`, size, p)
    await expect(marks(page.locator('[data-map-page]'))).toHaveCount(0)
    await answers(page, p, planOf([changed, added]))
    await expect(marks(draft(page, 0)).first()).toHaveText('Changed')
    await expect(draft(page, 0)).toContainText('Filter by provider and by day')
    await expect(draft(page, 0).locator('[data-map-draft-removed]')).toHaveText('Removed: R3 Export as CSV')
    await expect(marks(draft(page, 1))).toHaveText('New')
    // One request, also for a double click, which would else undo the undo.
    await draft(page, 0).getByRole('button', { name: 'Undo the change of Payments page' }).dblclick()
    await settled(page, p, 1)
    expect(p.sent[0]).toEqual({ method: 'PUT', path: `${plan}/draft`, body: { key: 1, baseRevision: 2, undo: true } })
    await expect(draft(page, 0)).toContainText('The last change is undone.')
    await expect(draft(page, 0)).toContainText('Export as CSV')
    await expect(marks(draft(page, 0))).toHaveCount(0)
    const redo = draft(page, 0).getByRole('button', { name: 'Redo the change of Payments page' })
    await expect(redo).toBeFocused()
    await page.keyboard.press('Enter')
    await settled(page, p, 2)
    expect(p.sent[1]!.body).toEqual({ key: 1, baseRevision: 3, undo: true })
    await expect(draft(page, 0)).toContainText('Filter by provider and by day')
  })

  test(`Keep takes the marks away until the next change, Remove asks first@${size.width}`, async ({ page, baseURL }) => {
    const p = planner(planOf([changed, added]))
    await start(page, baseURL, `/map?at=${planID}&page=1`, size, p)
    await draft(page, 0).getByRole('button', { name: 'Keep the change of Payments page' }).click()
    await expect(marks(draft(page, 0))).toHaveCount(0)
    await expect(draft(page, 0).locator('[data-map-draft-change]')).toBeFocused()
    await page.reload()
    await expect(marks(draft(page, 1))).toHaveText('New')
    await expect(marks(draft(page, 0))).toHaveCount(0)
    await expect(draft(page, 0).getByRole('button', { name: /^Undo/ })).toBeVisible()
    await answers(page, p, planOf([{ ...changed, revision: 3 }, added]))
    await expect(marks(draft(page, 0)).first()).toHaveText('Changed')
    // No is no.
    const remove = draft(page, 1).getByRole('button', { name: 'Remove CSV export' })
    page.once('dialog', (d) => d.dismiss())
    await remove.click()
    expect(p.sent).toEqual([])
    page.once('dialog', (d) => d.accept())
    await remove.click()
    await settled(page, p, 1)
    expect(p.sent[0]).toMatchObject({ method: 'DELETE', path: `${plan}/drafts/2` })
    await expect(page.locator('[data-map-page-draft]')).toHaveCount(1)
    await expect(page.locator('[data-map-page] [data-map-drafts]')).toBeFocused()
  })

  test(`Create opens the dialog, sends once and says the milestone@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const p = planner(planOf([first, added], { decisionsPending: 1 }))
    await start(page, baseURL, `/map?at=${planID}&page=1`, size, p)
    await expect(page.locator('[data-map-page-create]')).toHaveCount(1)
    await draft(page, 0).getByRole('button', { name: 'Create the milestone Payments page' }).click()
    const dialog = page.getByRole('dialog', { name: 'Create milestone' })
    await expect(dialog.getByRole('link', { name: 'Review them' })).toHaveAttribute('href', `${plan}?tab=decisions`)
    await expect(dialog.locator('[data-estimate]')).toContainText('not enough history')
    expect(p.sent).toEqual([])
    await dialog.getByRole('button', { name: 'Create milestone' }).dblclick()
    await settled(page, p, 1)
    expect(p.sent[0]).toMatchObject({ method: 'POST', path: `${plan}/milestone`, body: { key: 1, title: 'Payments page' } })
    await expect(dialog.locator('[data-plan-created]')).toContainText('%118')
    await dialog.getByRole('button', { name: 'Close' }).first().click()
    await expect(draft(page, 0).locator('[data-map-page-created]')).toContainText('Created as %118. Its card comes once the operator plans it')
    await expect(draft(page, 1).locator('[data-map-page-create]')).toHaveCount(1)
  })

  for (const colorScheme of ['light', 'dark'] as const)
    test(`a plan with its drafts is accessible, and nothing scrolls on its own, ${colorScheme}@${size.width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      await start(page, baseURL, `/map?at=${planID}`, size, planner(planOf([changed, added, { ...first, key: 3 }])))
      for (const path of [`at=${planID}`, `at=${draftID(1)}`, `at=${planID}&page=1`, `view=list&at=${planID}`]) {
        await page.goto(`/map?${path}`)
        await expect(page.locator('[data-map-change]:visible').first()).toBeVisible()
        expect(await a11yViolations(page), path).toEqual([])
      }
      await page.goto(`/map?at=${planID}&page=1`)
      await expect(draft(page, 0)).toContainText('Filter by provider and by day')
      expect(await innerScrollers(page)).toEqual([])
      await page.goto(`/map?at=${draftID(1)}`)
      await talks(page)
      await expect(panel(page).locator('[data-map-drafts]')).toContainText('Filter by provider and by day')
      expect(await a11yViolations(page)).toEqual([])
    })
}

test('a text that was not answered stays over a reload, and goes again with the same key', async ({ page, baseURL }) => {
  const p = planner()
  p.fail = null
  await start(page, baseURL, '/map?at=team-a/shop', desktop, p)
  await page.keyboard.press('t')
  await expect(panel(page).locator('[data-map-to]')).toContainText('A new plan in shop')
  await box(page).fill('A page with all payments')
  await send(page).click()
  await expect(panel(page)).toContainText('it starts only one plan')
  await expect(panel(page)).toContainText('That starts a second plan if yours has started already.')
  await page.reload()
  await talks(page)
  await expect(box(page)).toHaveValue('A page with all payments')
  await expect(panel(page).locator('[data-map-second]')).toBeVisible()
  await send(page).click()
  await settled(page, p, 2)
  await expect(box(page)).toHaveValue('')
  await expect(panel(page).locator('[data-map-second]')).toHaveCount(0)
  await box(page).fill('A page with all payments')
  await send(page).click()
  await settled(page, p, 3)
  const keys = p.sent.map((s) => s.body.clientKey)
  expect(keys[1]).toBe(keys[0])
  expect(keys[2]).not.toBe(keys[1])
})

test('the camera stays when one went on, or writes again, before the card of the new plan is there', async ({ page, baseURL }) => {
  const p = planner()
  await start(page, baseURL, '/map?at=team-a/shop', desktop, p)
  await page.keyboard.press('t')
  await box(page).fill('A page with all payments')
  await send(page).click()
  await settled(page, p, 1)
  await box(page).fill('And another one')
  await change(page, changeTo(p.view!))
  await page.waitForTimeout(600)
  expect(at(page)).toBe('team-a/shop')
  await expect(box(page)).toHaveValue('And another one')
})

test('a link takes the text and the project along to the New plan page', async ({ page, baseURL }) => {
  const p = planner()
  await start(page, baseURL, '/map?at=team-a/shop', desktop, p)
  await page.keyboard.press('t')
  await box(page).fill('A page with all payments')
  await panel(page).locator('[data-map-new-plan]').click()
  await expect(page).toHaveURL(/\/plans\/new\?project=team-a\/shop$/)
  const text = page.getByRole('textbox', { name: /What do you want to plan/ })
  await expect(text).toHaveValue('A page with all payments')
  await expect(page.locator('[data-plan-project]')).toContainText('team-a/shop')
  // It is used once, and the map keeps its own.
  await page.reload()
  await expect(text).toHaveValue('')
  await page.goto('/map?at=team-a/shop')
  await talks(page)
  await expect(box(page)).toHaveValue('A page with all payments')
})

test('without a project to start a plan in, or with the chat off, there is no box but the reason', async ({ page, baseURL }) => {
  const p = planner(null, overviewOf('shop'))
  await start(page, baseURL, '/map?at=team-a/docs', desktop, p)
  await page.keyboard.press('t')
  await expect(panel(page).locator('[data-map-nobody]')).toContainText('Your roles may not start a plan in docs.')
  await expect(box(page)).toHaveCount(0)
  // With only one project the whole map has nothing to pick.
  await page.goto('/map')
  await talks(page)
  await expect(panel(page).locator('[data-map-to]')).toContainText('A new plan in shop')
  await expect(page.locator('[data-map-pick-project]')).toHaveCount(0)
  p.overview = overviewOf()
  await page.reload()
  await talks(page)
  await expect(panel(page).locator('[data-map-nobody]')).toContainText('The New plan page has projects that are not on the map yet.')
  await page.route('**/api/v1/plans', (r) => r.fulfill({ status: 404, json: { error: 'not found' } }))
  await page.reload()
  await talks(page)
  await expect(panel(page).locator('[data-map-nobody]')).toContainText('Desk chat is off')
})

test('a milestone created without Spec is not said to get a card', async ({ page, baseURL }) => {
  const p = planner(planOf([first, added]))
  await start(page, baseURL, `/map?at=${planID}&page=1`, desktop, p)
  await draft(page, 0).getByRole('button', { name: 'Create the milestone Payments page' }).click()
  const dialog = page.getByRole('dialog', { name: 'Create milestone' })
  await dialog.getByRole('switch', { name: 'Spec' }).click()
  await dialog.getByRole('button', { name: 'Create milestone' }).click()
  await settled(page, p, 1)
  expect(p.sent[0]!.body).toMatchObject({ spec: false })
  await dialog.getByRole('button', { name: 'Close' }).first().click()
  const line = draft(page, 0).locator('[data-map-page-created]')
  await expect(line).toHaveText(/Created as %118\.\s*$/)
  // After a reload nobody knows whether Spec was on.
  await page.reload()
  await expect(line).toContainText('With Spec on, its card comes once the operator plans it')
})

test('a draft that changed meanwhile is not undone, and shows its current version', async ({ page, baseURL }) => {
  const p = planner(planOf([changed]))
  await start(page, baseURL, `/map?at=${draftID(1)}`, desktop, p)
  await page.keyboard.press('t')
  const drafts = panel(page).locator('[data-map-drafts]')
  await expect(drafts).toContainText('Filter by provider and by day')
  const newer: PlanDraftView = { ...changed, revision: 3, requirements: [{ number: '1', title: 'A chart of every payment', change: 'new' }] }
  p.view = planOf([newer])
  await drafts.getByRole('button', { name: /^Undo/ }).click()
  await expect(drafts.getByRole('alert')).toContainText('Nothing was undone')
  await expect(drafts).toContainText('A chart of every payment')
  expect(p.view.drafts[0]!.revision).toBe(3)
  // The next one is for the version one sees.
  await drafts.getByRole('button', { name: /^Undo/ }).click()
  await settled(page, p, 2)
  expect(p.sent[1]!.body).toMatchObject({ baseRevision: 3 })
  await expect(drafts).toContainText('The last change is undone.')
})

test('the changes wait while one writes to the planner', async ({ page, baseURL }) => {
  const p = planner(planOf([first]))
  await start(page, baseURL, `/map?at=${planID}`, desktop, p)
  await page.keyboard.press('t')
  await box(page).fill('Make the export')
  await answers(page, p, planOf([changed, added]))
  await expect(panel(page).locator('[data-map-drafts]')).toHaveCount(0)
  await expect(box(page)).toHaveValue('Make the export')
  await box(page).fill('')
  await expect(panel(page).locator('[data-map-drafts]')).toContainText('CSV export')
})

test('the milestone takes the place of its draft, and the camera goes there', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${draftID(1)}`, desktop, planner(planOf([first])))
  await covers(page, draftID(1))
  await change(page, changeTo(planOf([created(first)])))
  await expect(card(page, draftID(1))).toContainText('Created as %118')
  await change(page, placeTaken)
  await expect.poll(() => at(page)).toBe(milestone118.id)
  await covers(page, milestone118.id)
  await expect(card(page, milestone118.id)).toContainText('Its issues come later')
})

for (const size of widths)
  test(`Find leads from a requirement to its draft@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, '/map', size, planner(planOf([changed, added])))
    for (const from of [null, draftID(2)]) {
      if (from) await page.goto(`/map?at=${from}`)
      await page.getByRole('button', { name: 'Find on the map' }).click()
      await page.getByRole('textbox', { name: 'Find on the map' }).fill('Filter by provider')
      await page.getByRole('option', { name: /R2 Filter by provider/ }).click()
      await expect.poll(() => at(page)).toBe(draftID(1))
      await covers(page, draftID(1))
    }
  })

test('the camera stays while one types about the draft, and after one went elsewhere', async ({ page, baseURL }) => {
  const p = planner(planOf([created(first), added]))
  await start(page, baseURL, `/map?at=${draftID(1)}`, desktop, p)
  await page.keyboard.press('t')
  await box(page).fill('Is this one done?')
  await change(page, placeTaken)
  await page.waitForTimeout(800)
  expect(at(page)).not.toBe(milestone118.id)
  await expect(box(page)).toHaveValue('Is this one done?')
  await page.goto(`/map?at=${m14}`)
  await covers(page, m14)
  await change(page, placeTaken)
  await page.waitForTimeout(800)
  expect(at(page)).toBe(m14)
})

test('an old address of a draft, or of a requirement in it, leads to its milestone', async ({ page, baseURL }) => {
  const p = { ...planner(planOf([created(first)], { phase: 'Created' })), slow: 500 }
  await start(page, baseURL, `/map?at=${draftID(1)}`, desktop, p, { ...before, cards: [...before.cards, milestone118] })
  await expect.poll(() => at(page)).toBe(milestone118.id)
  await page.goto(`/map?at=${draftID(1)}/r2`)
  await expect.poll(() => at(page)).toBe(milestone118.id)
})

test('a plan from before the update has no marks, and its first change can be undone', async ({ page, baseURL }) => {
  const p = planner(planOf([first]))
  await start(page, baseURL, `/map?at=${planID}`, desktop, p)
  await page.keyboard.press('t')
  await expect(panel(page)).toContainText('Planner of Payments')
  await expect(page.locator('[data-map-change], [data-map-drafts]')).toHaveCount(0)
  await answers(page, p, planOf([changed]))
  await panel(page).getByRole('button', { name: 'Undo the change of Payments page' }).click()
  await settled(page, p, 1)
  await expect(panel(page).locator('[data-map-drafts]')).toContainText('The last change is undone.')
})

test('the list has the drafts with their requirements, in order, and leads to the planner', async ({ page, baseURL }) => {
  await start(page, baseURL, '/map?view=list', desktop, planner(planOf([changed, added])))
  const row = (id: string) => page.locator(`[data-map-row="${id}"]`)
  await expect(row(planID).locator('[data-map-row]').nth(0)).toHaveAttribute('data-map-row', draftID(1))
  await expect(row(draftID(1))).toContainText('Removed: R3 Export as CSV')
  await expect(row(`${draftID(1)}/r2`)).toContainText('Filter by provider and by day')
  await expect(marks(row(`${draftID(1)}/r2`))).toHaveText('Changed')
  await row(draftID(2)).locator('[data-map-row-talk]').first().focus()
  await page.keyboard.press('Enter')
  await expect(panel(page)).toHaveAttribute('data-map-panel-card', draftID(2))
  await expect(panel(page)).toContainText('Planner of Payments')
})

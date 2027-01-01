// Create from a plan (Decision 9 of "Agents change any allowed project"):
// the dialogs offer no companion checkboxes and send no repos; the draft tab
// still shows the draft's companions as badges. axe is green on the dialog in
// light and dark at 375 px.
// Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { features } from './fixtures/session'
import type { PlanDraftView } from '../src/generated/views'

const planPath = '/projects/team-a/tools-foo/plans/plan-wait'
const infra = 'jo.wiemers/infra/cluster'
const drafts: PlanDraftView[] = [
  { key: 1, title: 'Web lookups', revision: 1, draft: '# Web lookups\n\nR5 edits the AgentProjectSet.', companions: [infra], requirements: [], removed: [] },
  { key: 2, title: 'Docs', revision: 1, draft: '# Docs\n\nNo companion.', companions: [], requirements: [], removed: [] },
]

// open shows the plan with drafts (and targets) and records the bodies of
// the create requests, which answer with a new milestone each.
async function open(page: Page, baseURL: string | undefined, withTargets: boolean, colorScheme: 'light' | 'dark' = 'light') {
  const origin = new URL(baseURL ?? '').origin
  const problems: string[] = []
  const sent: Record<string, unknown>[] = []
  await page.setViewportSize({ width: 375, height: 812 })
  await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
  await page.clock.setFixedTime(now)
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() === 'POST' && p.endsWith('/warm')) return r.fulfill({ status: 204 })
    if (p === '/features') return r.fulfill({ status: 200, json: { features: [...features.features, { name: 'plans' }] } })
    if (p.endsWith('/estimate')) return r.fulfill({ status: 200, json: { notEnoughHistory: true } })
    if (req.method() === 'POST' && p === `${planPath}/milestone`) {
      sent.push(req.postDataJSON() as Record<string, unknown>)
      return r.fulfill({ status: 201, json: { iid: 90 + sent.length, webURL: `https://gitlab.example.com/m/${90 + sent.length}`, filledIn: [] } })
    }
    let body = req.method() === 'GET' ? answer(p, url.searchParams) : undefined
    if (p === planPath) body = { ...(body as object), drafts, companionProjects: withTargets ? [infra, "acme/docs"] : [] }
    if (body === undefined) {
      problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  // On a phone the draft pane is its own tab.
  await page.goto(`${planPath}?tab=draft`)
  return { problems, sent }
}

async function openCreate(page: Page) {
  await page.locator('[data-plan-draft]').getByRole('button', { name: 'Create milestone' }).click()
  const dialog = page.getByRole('dialog', { name: 'Create milestone' })
  await expect(dialog.locator('[data-plan-create]')).toBeVisible()
  return dialog
}

test('the draft tab shows its companions as badges@375', async ({ page, baseURL }) => {
  const { problems } = await open(page, baseURL, true)
  await expect(page.locator('[data-plan-draft-key="1"] [data-draft-companions]')).toHaveText(infra)
  expect(problems).toEqual([])
})

test('the create dialog has no companion checkboxes and sends no repos@375', async ({ page, baseURL }) => {
  const { problems, sent } = await open(page, baseURL, true)
  const dialog = await openCreate(page)
  await expect(dialog.locator('[data-plan-companions]')).toHaveCount(0)
  await expect(dialog.getByRole('checkbox')).toHaveCount(0)
  await expect(dialog.getByLabel('Lines the operator appends')).not.toContainText('/agent repo')
  await dialog.getByRole('button', { name: 'Create milestone' }).click()
  await expect(dialog.locator('[data-plan-created]')).toBeVisible()
  expect(Object.keys(sent[0]!).sort()).toEqual(['autopilot', 'description', 'key', 'spec', 'title'])
  expect(problems).toEqual([])
})

test('create all lists no companion lines and sends no repos@375', async ({ page, baseURL }) => {
  const { problems, sent } = await open(page, baseURL, true)
  await page.locator('[data-create-all]').click()
  const dialog = page.getByRole('dialog', { name: 'Create all milestones' })
  await expect(dialog.locator('[data-create-all-repos]')).toHaveCount(0)
  await dialog.getByRole('button', { name: 'Create all' }).click()
  await expect(dialog.locator('[data-slot="footer"]').getByRole('button', { name: 'Close' })).toBeVisible()
  expect(sent.map((b) => 'repos' in b)).toEqual([false, false])
  expect(problems).toEqual([])
})

for (const colorScheme of ['light', 'dark'] as const) {
  test(`axe is green on the create dialog in ${colorScheme}@375`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, true, colorScheme)
    const dialog = await openCreate(page)
    const width = await dialog.evaluate((e) => e.scrollWidth - e.clientWidth)
    expect(width, 'no sideways scroll at 375 px').toBeLessThanOrEqual(0)
    // The footer's primary button has the theme's known dark contrast
    // finding (known-a11y.ts, R6 #641); the rest of the dialog is checked.
    let axe = new AxeBuilder({ page }).include('[role=dialog]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
    if (colorScheme === 'dark') axe = axe.exclude('[role=dialog] [data-slot="footer"]')
    const results = await axe.analyze()
    expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
    expect(problems).toEqual([])
  })
}

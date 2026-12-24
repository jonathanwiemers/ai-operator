// The Dependencies page (R8 of "Renovate merge requests get an assessment"):
// the rail item after Plans, the rows of two projects in the verdict order,
// the project filter in ?project=, an expanded Risky row with its reason,
// Check now for an owner and disabled with its tooltip for a non-owner, the
// phone width and axe in both colour schemes. Run with npm run e2e.
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { chatOff, dependencies, handedOver, queueOff } from './fixtures/dependencies'
import { chatOffNotice } from '../src/dependencies'
import { ago } from './fixtures/clock'
import type { DependenciesView, PlanView } from '../src/generated/views'
import { planAPI, webPath } from './fixtures/plans'
import { inbox } from './fixtures/rail'
import { features } from './fixtures/session'
import { shopDetail } from './fixtures/stream'
import { journeyAt } from './journey'

// waitingItem is the Inbox item of shop's Risky !47.
const waitingItem = {
  namespace: 'team-a',
  project: 'shop',
  kind: 'dependency' as const,
  task: 'shop-dependencies',
  mr: 47,
  title: 'Update dependency react to v20',
  reason: 'React 20 drops the legacy context API.',
  url: 'https://gitlab.example.com/team-a/shop/-/merge_requests/47',
  key: 'team-a/shop/dependency/47',
  notify: 'problem' as const,
}

// createdPlan is the plan Start plan creates from shop's !47.
const createdPlan: PlanView = {
  ...(planAPI[webPath] as PlanView),
  name: 'plan-react',
  project: 'shop',
  title: 'Plan react update (Renovate !47)',
  source: { dependencyUpdate: { mr: 47, title: 'Update dependency react to v20', url: 'https://gitlab.example.com/team-a/shop/-/merge_requests/47' } },
}

const withDeps = { features: [...features.features, { name: 'plans' }, { name: 'dependencies' }] }

// open shows path with the API from the fixtures and the dependencies
// feature (unless off); posts are recorded. view replaces the dependencies
// fixture; Go ahead on one of its rows queues it as #80. waiting adds an
// Inbox item for shop's !47.
async function open(page: Page, baseURL: string | undefined, path: string, opts: { width?: number; off?: boolean; tab?: boolean; chatOff?: boolean; view?: DependenciesView; waiting?: boolean } = {}) {
  const origin = new URL(baseURL ?? '').origin
  const s = { problems: [] as string[], posts: [] as string[], bodies: [] as unknown[] }
  let deps = structuredClone(opts.view ?? dependencies)
  await page.setViewportSize({ width: opts.width ?? 1280, height: 900 })
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => s.problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() === 'POST') {
      s.posts.push(p)
      if (p === '/projects/team-a/shop/plans') {
        s.bodies.push(req.postDataJSON())
        return r.fulfill({ status: 201, json: createdPlan })
      }
      const go = /^\/projects\/([^/]+)\/([^/]+)\/dependencies\/(\d+)\/go$/.exec(p)
      if (go) deps = { ...deps, rows: deps.rows.map((x) => (x.project === go[2] && x.mr === Number(go[3]) ? { ...x, handover: 'queued', issue: 80, waitingReason: undefined } : x)) }
      return r.fulfill({ status: 201, json: { id: 1 } })
    }
    // GET one merge request: its row and project, 404 without an entry.
    const one = /^\/projects\/([^/]+)\/([^/]+)\/dependencies\/([^/]+)$/.exec(p)
    if (one) {
      const row = deps.rows.find((x) => x.namespace === one[1] && x.project === one[2] && String(x.mr) === one[3])
      const project = deps.projects.find((x) => x.namespace === one[1] && x.name === one[2])
      return row && project ? r.fulfill({ status: 200, json: { row, project } }) : r.fulfill({ status: 404, json: { error: 'not found' } })
    }
    const only = url.searchParams.get('project')
    const view = only ? { ...deps, rows: deps.rows.filter((x) => `${x.namespace}/${x.project}` === only) } : deps
    const body =
      p === '/features'
        ? opts.off
          ? features
          : withDeps
        : p === '/dependencies'
          ? view
          : p === '/inbox' && opts.waiting
            ? { ...inbox, items: [...inbox.items, waitingItem] }
            : p === `/projects/team-a/shop/plans/${createdPlan.name}`
              ? createdPlan
              : p === `/projects/team-a/shop/plans/${createdPlan.name}/chat`
                ? planAPI[`${webPath}/chat`]
            : p === '/projects/team-a/shop' && opts.tab
            ? { ...shopDetail, dependencies: true, chatOff: !!opts.chatOff, queueCommands: !opts.chatOff }
            : answer(p, url.searchParams)
    if (body === undefined) {
      s.problems.push(`${req.method()} ${url.pathname}${url.search}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  return s
}

const mrs = (page: Page) => page.locator('main [data-dependency-verdict]')
const mrOrder = async (page: Page) => (await mrs(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-dependency-verdict')))).join(',')

test('the page lists two projects in the verdict order, filters by project and a title opens its page@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/dependencies')
  await expect(page.getByRole('heading', { name: 'Dependencies', level: 1 })).toBeVisible()
  // The rail: Dependencies right after Plans, lit on its page.
  await expect(page.locator('[data-rail-dependencies]').first()).toHaveAttribute('aria-current', 'page')
  const rail = await page.locator('[data-rail-plans], [data-rail-dependencies]').evaluateAll((els) => els.map((e) => (e.hasAttribute('data-rail-plans') ? 'Plans' : 'Dependencies')))
  expect(rail.slice(0, 2)).toEqual(['Plans', 'Dependencies'])
  await expect(page.locator('main')).toContainText('4 open · 1 risky · checked 5 minutes ago')
  await expect(mrs(page)).toHaveCount(4)
  expect(await mrOrder(page)).toBe('12,46,13,45')
  await expect(mrs(page).first()).toHaveText('Risky')
  await expect(page.locator('main [data-dependency-verdict="46"]')).toHaveText('Pending')

  await expect(page.locator('main [data-dependency-expand]')).toHaveCount(0)
  await expect(page.getByRole('columnheader', { name: 'Cost' })).toHaveCount(0)
  await expect(page.locator('main [data-dependency-open="12"]')).toHaveAttribute('href', '/projects/team-a/bloop/dependencies/12')

  await page.locator('[data-dependencies-project]').click()
  await page.getByRole('option', { name: 'bloop' }).click()
  await expect(page).toHaveURL(/\?project=team-a(%2F|\/)bloop$/)
  expect(await mrOrder(page)).toBe('12,13')
  await page.locator('main [data-dependency-open="12"]').click()
  await expect(page).toHaveURL(/\/projects\/team-a\/bloop\/dependencies\/12$/)
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Update dependency zod to v4')
  expect(s.problems).toEqual([])
})

test('Check now: enabled for an owner with one project, else disabled with who may act@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/dependencies')
  const button = page.locator('[data-dependencies-check]')
  await expect(button).toBeDisabled()

  await page.goto('/dependencies?project=team-a%2Fbloop')
  await expect(button).toBeDisabled()
  await page.locator('[data-dependencies-check-wrap]').hover()
  await expect(page.getByRole('tooltip')).toContainText("Only the project's owners may check now: ada, bob.")

  await page.goto('/dependencies?project=team-a%2Fshop')
  await expect(button).toBeEnabled()
  await button.click()
  await expect(page.getByText('Check requested', { exact: true })).toBeVisible()
  expect(s.posts).toEqual(['/projects/team-a/shop/dependencies/check'])
  expect(s.problems).toEqual([])
})

test("a project's Dependencies tab lists only its merge requests and has Check now@1280", journeyAt(1280), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/projects/team-a/shop?tab=dependencies', { tab: true })
  await expect(page.locator('main').getByRole('link', { name: 'Dependencies', exact: true })).toBeVisible()
  const shop = dependencies.rows.filter((r) => r.project === 'shop').length
  await expect(mrs(page)).toHaveCount(shop)
  await expect(page.locator('[data-dependencies-check]')).toBeEnabled()
  expect(s.problems).toEqual([])
})

test('a project with agents.chat: false says so on its page and its Dependencies tab@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/projects/team-a/shop', { tab: true, chatOff: true, view: chatOff })
  const alert = page.locator('main [data-chat-off]')
  await expect(alert).toHaveText(chatOffNotice)
  await page.goto('/projects/team-a/shop?tab=dependencies')
  await expect(alert).toHaveText(chatOffNotice)
  await expect(page.locator('[data-dependencies-check]')).toBeDisabled()
  const results = await new AxeBuilder({ page }).include('main').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
  expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
  expect(s.problems).toEqual([])
})

test('a project with chat on shows no chat-off alert on its page or its Dependencies tab@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/projects/team-a/shop', { tab: true })
  const alert = page.locator('main [data-chat-off]')
  await expect(page.locator('main').getByRole('link', { name: 'Milestones', exact: true })).toHaveAttribute('aria-current', 'page')
  await expect(page.locator('main .milestones')).toBeAttached()
  await expect(alert).toHaveCount(0)
  await page.goto('/projects/team-a/shop?tab=dependencies')
  await expect(mrs(page).first()).toBeVisible()
  await expect(alert).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('a project without the field has no Dependencies tab and ?tab=dependencies opens Milestones@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/projects/team-a/shop?tab=dependencies')
  await expect(page.locator('main').getByRole('link', { name: 'Milestones', exact: true })).toHaveAttribute('aria-current', 'page')
  await expect(page.locator('main').getByRole('link', { name: 'Dependencies', exact: true })).toHaveCount(0)
})

test('without the feature there is no rail item and the page is not found@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/dependencies', { off: true })
  await expect(page.getByRole('heading', { name: 'Not found' })).toBeVisible()
  await expect(page.locator('[data-rail-dependencies]')).toHaveCount(0)
})

for (const width of [375, 1280]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`fits and axe is green in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      const s = await open(page, baseURL, '/dependencies', { width })
      await page.emulateMedia({ colorScheme })
      await expect(mrs(page)).toHaveCount(4)
      await expect(page.locator('main [data-dependency-open="12"]')).toBeVisible()
      const overflow = await page.evaluate(() => {
        const doc = document.scrollingElement ?? document.documentElement
        return doc.scrollWidth - doc.clientWidth
      })
      expect(overflow).toBe(0)
      const results = await new AxeBuilder({ page }).include('main').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
      expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
      expect(s.problems).toEqual([])
    })
  }
}

const state = (page: Page, mr: number) => page.locator(`main [data-dependency-state="${mr}"]`)

test('the State column shows each handover with its link@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/dependencies', { view: handedOver })
  await expect(state(page, 47)).toContainText('Waiting for you')
  await expect(state(page, 45)).toContainText('Queued')
  await expect(state(page, 45).getByRole('link', { name: '#81' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/issues/81')
  await expect(state(page, 44)).toContainText('Merged')
  await expect(state(page, 44).getByRole('link', { name: '!90' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/merge_requests/90')
  await expect(state(page, 43)).toContainText('Closed')
  await expect(state(page, 42)).toContainText('Superseded')
  await expect(state(page, 41)).toContainText('Planned')
  await expect(state(page, 41).getByRole('link', { name: 'plan' })).toHaveAttribute('href', '/projects/team-a/shop/plans/plan-ts')
  await expect(state(page, 40)).toContainText('Planned')
  await expect(state(page, 40).getByRole('link', { name: '%7' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/milestones/7')
  await expect(state(page, 39).getByRole('link', { name: '%6' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/milestones/6')
  await expect(state(page, 38)).toHaveText('Merged by itself')
  await expect(state(page, 38).getByRole('link')).toHaveCount(0)
  await expect(state(page, 37)).toHaveText('Closed')
  await expect(state(page, 43).locator('xpath=..')).toContainText('Closed by jo')
  await expect(state(page, 37).locator('xpath=..')).not.toContainText('Closed by')
  expect(s.problems).toEqual([])
})

for (const colorScheme of ['light', 'dark'] as const) {
  for (const [where, path] of [
    ['the State column', '/dependencies'],
    ["a project's tab", '/projects/team-a/shop?tab=dependencies'],
    ["the merge request's page", '/projects/team-a/shop/dependencies/38'],
  ] as const) {
    test(`Merged by itself fits in ${where} in ${colorScheme}@375`, async ({ page, baseURL }) => {
      const s = await open(page, baseURL, path, { width: 375, tab: true, view: handedOver })
      await page.emulateMedia({ colorScheme })
      await expect(state(page, 38)).toHaveText('Merged by itself')
      const overflow = await page.evaluate(() => {
        const doc = document.scrollingElement ?? document.documentElement
        return doc.scrollWidth - doc.clientWidth
      })
      expect(overflow).toBe(0)
      // The label stays inside its cell or header line, not only the page.
      const past = await state(page, 38).evaluate((el) => el.getBoundingClientRect().right - el.parentElement!.getBoundingClientRect().right)
      expect(past).toBeLessThanOrEqual(0)
      // The muted badges in light and the primary button in dark have the
      // Desk-wide contrast gap (known-a11y.ts, #641 R6): contrast is checked
      // on the label itself, every other rule on the whole page.
      const page38 = await new AxeBuilder({ page }).include('main').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).disableRules(['color-contrast']).analyze()
      const label38 = await new AxeBuilder({ page }).include('main [data-dependency-state="38"]').withRules(['color-contrast']).analyze()
      expect([...page38.violations, ...label38.violations].map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
      expect(s.problems).toEqual([])
    })
  }
}

test('an owner hands a Risky row over with Go ahead, which then shows Queued with the issue@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/dependencies', { view: handedOver })
  // Rows handed over or ended have no menu, nor has bloop, whose owners are others.
  await expect(page.locator('main [data-dependency-menu]')).toHaveCount(1)
  await expect(page.locator('[data-dependency-menu="12"]')).toHaveCount(0)
  await page.locator('[data-dependency-menu="47"]').click()
  await page.getByRole('menuitem', { name: 'Go ahead' }).click()
  await expect(page.getByText('Go ahead sent', { exact: true })).toBeVisible()
  expect(s.posts).toEqual(['/projects/team-a/shop/dependencies/47/go'])
  await expect(state(page, 47)).toContainText('Queued')
  await expect(state(page, 47).getByRole('link', { name: '#80' })).toBeVisible()
  await expect(page.locator('[data-dependency-menu="47"]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('Close MR asks first in a dialog@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/dependencies', { view: handedOver })
  await page.locator('[data-dependency-menu="47"]').click()
  await page.getByRole('menuitem', { name: 'Close MR' }).click()
  const dialog = page.getByRole('dialog', { name: "Close Renovate's !47?" })
  await expect(dialog).toContainText('Renovate will ignore this version.')
  expect(s.posts).toEqual([])
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toHaveCount(0)
  expect(s.posts).toEqual([])

  await page.locator('[data-dependency-menu="47"]').click()
  await page.getByRole('menuitem', { name: 'Close MR' }).click()
  await page.locator('[data-dependency-close-confirm]').click()
  await expect(page.getByText('Close MR sent', { exact: true })).toBeVisible()
  expect(s.posts).toEqual(['/projects/team-a/shop/dependencies/47/close'])
  expect(s.problems).toEqual([])
})

test('a caller who may neither act nor plan sees no row menu@1280', async ({ page, baseURL }) => {
  const view = { ...handedOver, projects: handedOver.projects.map((p) => ({ ...p, canAct: false, canPlan: false })) }
  await open(page, baseURL, '/dependencies', { view })
  await expect(state(page, 47)).toContainText('Waiting for you')
  await expect(page.locator('main [data-dependency-menu]')).toHaveCount(0)
  await expect(page.getByRole('columnheader', { name: 'Actions' })).toHaveCount(0)
})

test('with the queue off the note shows and Go ahead is disabled with the reason@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/projects/team-a/shop?tab=dependencies', { tab: true, view: queueOff })
  await expect(page.locator('[data-dependencies-needs-queue]')).toContainText('Fixing and merging needs the loose issues queue')
  await expect(state(page, 47)).toContainText('Not handed over')
  await page.locator('[data-dependency-menu="47"]').click()
  const go = page.getByRole('menuitem', { name: /Go ahead/ })
  await expect(go).toContainText('Fixing and merging needs the loose issues queue')
  await expect(go).toHaveAttribute('data-disabled', '')
  await expect(page.getByRole('menuitem', { name: 'Close MR' })).toBeVisible()
  expect(s.posts).toEqual([])
})

test('an Inbox item of a waiting merge request counts on the rail, has Dismiss and opens its page@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/inbox', { tab: true, view: handedOver, waiting: true })
  await expect(page.locator('[data-rail-dependencies]').first()).toContainText('1')
  const item = page.locator('main [data-inbox-kind="dependency"]')
  await expect(item).toContainText('Renovate !47')
  await item.locator('[data-inbox-dismiss="47"]').click()
  await expect(page.getByText('Dismiss sent', { exact: true })).toBeVisible()
  expect(s.posts).toEqual(['/projects/team-a/shop/dependencies/47/dismiss'])

  await item.getByRole('link', { name: /Renovate !47/ }).click()
  await expect(page).toHaveURL(/\/projects\/team-a\/shop\/dependencies\/47$/)
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Update dependency react to v20')
  expect(s.problems).toEqual([])
})

test('Plan a milestone opens New plan prefilled with the source chip, and Start plan sends the source@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/dependencies', { view: handedOver })
  await page.locator('[data-dependency-menu="47"]').click()
  await page.getByRole('menuitem', { name: 'Plan a milestone' }).click()
  await expect(page).toHaveURL(/\/plans\/new\?project=team-a(%2F|\/)shop&dependency=47$/)
  const chip = page.locator('[data-plan-source-chip]')
  await expect(chip).toContainText('Renovate !47 · Update dependency react to v20')
  await expect(chip.getByRole('link')).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/merge_requests/47')
  await expect(page.getByLabel('Title')).toHaveValue('Plan react update (Renovate !47)')
  const message = page.getByLabel('What do you want to plan?')
  await expect(message).toHaveValue(/^Renovate's !47: Update dependency react to v20\n/)
  await expect(message).toHaveValue(/\nAssessment: Risky\n/)
  await expect(message).toHaveValue(/\nCI: none\n\n$/)
  await expect(page.locator('[data-plan-project]')).toContainText('shop')
  const { violations } = await new AxeBuilder({ page }).include('main [data-plan-new-form]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
  expect(violations.map((v) => v.id)).toEqual([])

  await message.fill(`${await message.inputValue()}Keep React 19 support until June.`)
  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page).toHaveURL(/\/projects\/team-a\/shop\/plans\/plan-react$/)
  expect(s.bodies).toHaveLength(1)
  expect(s.bodies[0]).toMatchObject({ title: 'Plan react update (Renovate !47)', source: { dependencyUpdate: { mr: 47 } } })
  expect((s.bodies[0] as { message: string }).message).toMatch(/\n\nKeep React 19 support until June\.$/)
  await expect(page.locator('main [data-plan-from]')).toContainText('From Renovate !47')
  expect(s.problems).toEqual([])
})

test('removing the source chip keeps the text and sends no source; a row no longer plannable shows a note@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/plans/new?project=team-a/shop&dependency=47', { view: handedOver })
  await expect(page.getByLabel('Title')).toHaveValue('Plan react update (Renovate !47)')
  await page.locator('[data-plan-source-remove]').click()
  await expect(page.locator('[data-plan-source-chip]')).toHaveCount(0)
  await expect(page.getByLabel('Title')).toHaveValue('Plan react update (Renovate !47)')
  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page).toHaveURL(/\/plans\/plan-react$/)
  expect(s.bodies[0]).not.toHaveProperty('source')

  await page.goto('/plans/new?project=team-a/shop&dependency=41')
  await expect(page.locator('[data-plan-source-note]')).toContainText('Renovate !41 can no longer start a plan')
  await expect(page.locator('[data-plan-source-chip]')).toHaveCount(0)
  await expect(page.getByLabel('Title')).toHaveValue('')
  expect(s.problems).toEqual([])
})

// The merge request's page (R3 of "Desk: each Renovate merge request gets
// its own page under Dependencies").
const shopLeft = {
  ...handedOver,
  rows: [...handedOver.rows, { ...handedOver.rows[0]!, mr: 48, title: 'Update dependency eslint to v10', handover: undefined, waitingReason: undefined, state: 'left', leftAt: ago(60) }],
}

test("a Risky merge request's page shows the header, the answers, the details and the breadcrumb@1280", journeyAt(1280), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/projects/team-a/bloop/dependencies/12')
  const main = page.locator('main')
  await expect(main.locator('[data-dependency-eyebrow]')).toHaveText('Renovate · bloop')
  await expect(main.getByRole('heading', { level: 1 })).toHaveText('Update dependency zod to v4')
  const meta = main.locator('[data-dependency-meta]')
  await expect(meta.getByRole('link', { name: '!12' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/bloop/-/merge_requests/12')
  await expect(meta).toContainText('Risky')
  await expect(meta).toContainText('CI failed')
  await expect(meta).toContainText('assessed 1 hour ago')
  await expect(meta).toContainText('0.87')
  await expect(main.locator('[data-dependency-notes]')).toContainText('zod 4 changes the error API that 14 call sites use.')
  for (const q of ['Does it make sense?', 'Harmless, or a change that keeps the behaviour?', 'Other dependencies feasible?']) {
    await expect(main.getByRole('heading', { level: 2, name: q })).toBeVisible()
  }
  await expect(main.locator('[data-dependency-answers]')).toContainText('Error messages change.')
  const details = main.locator('[data-dependency-details]')
  await expect(details).toContainText('renovate-bot')
  await expect(details).toContainText('@hookform/resolvers 3.9.0 → 5.0.1')
  await expect(details.getByRole('link', { name: '!13' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/bloop/-/merge_requests/13')
  await expect(details.locator('[data-dependency-stale]')).toHaveText('older than the head')
  await expect(details.locator('[data-dependency-note]')).toHaveAttribute('href', 'https://gitlab.example.com/team-a/bloop/-/merge_requests/12#note_9001')
  await expect(details).toContainText('180')
  // bloop's owners are others: no menu.
  await expect(main.locator('[data-dependency-menu]')).toHaveCount(0)
  await expect(main.getByRole('link', { name: 'Open on GitLab' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/bloop/-/merge_requests/12')

  const crumb = page.getByRole('navigation', { name: 'breadcrumb' })
  await expect(crumb).not.toContainText('Overview')
  await expect(crumb).toContainText('!12')
  await expect(crumb.getByRole('link', { name: 'Dependencies' })).toHaveAttribute('href', '/dependencies')
  await expect(crumb.getByRole('link', { name: 'bloop' })).toHaveAttribute('href', '/projects/team-a/bloop?tab=dependencies')
  expect(s.problems).toEqual([])
})

test("a merge request's breadcrumb on a phone leads back to Dependencies on one line@375", journeyAt(375), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/projects/team-a/bloop/dependencies/12', { width: 375 })
  const crumb = page.getByRole('navigation', { name: 'breadcrumb' })
  await expect(crumb.getByRole('link', { name: 'Dependencies' })).toBeVisible()
  await expect(crumb.locator('[aria-current=page]')).toHaveText('!12')
  await expect(crumb.locator('a[href="/projects/team-a/bloop?tab=dependencies"]')).toBeHidden()
  expect((await crumb.boundingBox())!.height, 'one line').toBeLessThan(32)
  expect(s.problems).toEqual([])
})

test("a waiting merge request's page writes the reason out, and Go ahead from its header shows Queued with the issue@1280", journeyAt(1280), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/projects/team-a/shop/dependencies/47', { view: handedOver })
  await expect(page.locator('main [data-dependency-state-hint]')).toHaveText('React 20 drops the legacy context API.')
  await expect(state(page, 47)).toContainText('Waiting for you')
  await page.locator('main [data-dependency-menu="47"]').click()
  await expect(page.getByRole('menuitem', { name: 'Close MR' })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Plan a milestone' })).toBeVisible()
  await page.getByRole('menuitem', { name: 'Go ahead' }).click()
  await expect(page.getByText('Go ahead sent', { exact: true })).toBeVisible()
  expect(s.posts).toEqual(['/projects/team-a/shop/dependencies/47/go'])
  await expect(state(page, 47)).toContainText('Queued')
  await expect(state(page, 47).getByRole('link', { name: '#80' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/issues/80')
  await expect(page.locator('main [data-dependency-menu="47"]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('a left merge request shows Left without a menu; an MR without an entry is not found@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/projects/team-a/shop/dependencies/48', { view: shopLeft })
  await expect(state(page, 48)).toContainText('Left')
  await expect(page.locator('main [data-dependency-state-hint]')).toContainText('no longer open on GitLab, left 1 hour ago')
  await expect(page.locator('main [data-dependency-menu]')).toHaveCount(0)

  await page.goto('/projects/team-a/shop/dependencies/999')
  await expect(page.getByRole('heading', { name: 'Not found' })).toBeVisible()
  expect(s.problems).toEqual([])
})

test("without the feature a merge request's page is not found@1280", async ({ page, baseURL }) => {
  await open(page, baseURL, '/projects/team-a/shop/dependencies/47', { off: true, view: handedOver })
  await expect(page.getByRole('heading', { name: 'Not found' })).toBeVisible()
})

for (const width of [375, 1280]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`a merge request's page fits and axe is green in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      const s = await open(page, baseURL, '/projects/team-a/bloop/dependencies/12', { width })
      await page.emulateMedia({ colorScheme })
      await expect(page.locator('main [data-dependency-answers]')).toBeVisible()
      const overflow = await page.evaluate(() => {
        const doc = document.scrollingElement ?? document.documentElement
        return doc.scrollWidth - doc.clientWidth
      })
      expect(overflow).toBe(0)
      // The shell's breadcrumb (its current crumb in dark) is a known contrast
      // gap of every nested page (known-a11y.ts, #641 R6); this checks the page.
      const results = await new AxeBuilder({ page }).include('main').exclude('nav[aria-label="breadcrumb"]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
      expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
      expect(s.problems).toEqual([])
    })
  }
}

test('an old link ?tab=dependencies&mr=N lands on the page, without a valid mr on the tab@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/projects/team-a/shop?tab=dependencies&mr=47', { tab: true, view: handedOver })
  await expect(page).toHaveURL(/\/projects\/team-a\/shop\/dependencies\/47$/)
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Update dependency react to v20')
  await page.goto('/projects/team-a/shop?tab=dependencies&mr=abc')
  await expect(page).toHaveURL(/tab=dependencies/)
  await expect(page.locator('main [data-dependencies]')).toBeVisible()
  expect(s.problems).toEqual([])
})

// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): the
// Area field of New plan and the area badge of the plan page (spec
// plan-areas, R4) and the alert on a broken areas file (spec
// areas-file-problems, R3). The fixtures (e2e/fixtures/plans.ts) give shop areas,
// tools-foo no areas file and tools-pnpm one nobody can read.
import { expect, test, type Page } from '@playwright/test'
import { routes, openRoute, expectA11y } from './desk'
import type { PlanArea } from '../src/generated/api'
import type { PlanAreasView } from '../src/generated/views'
import { createdPlan, shopAreas } from './fixtures/plans'
import { journeyAt } from './journey'

const widths = [375, 768, 1280]
const size = (width: number) => ({ width, height: 800 })

// fakeCreate answers POST …/plans of a project with a plan that echoes the
// area, and serves that plan and its empty chat; it returns the sent bodies.
async function fakeCreate(page: Page, project: string): Promise<unknown[]> {
  const sent: unknown[] = []
  let plan: unknown
  const base = `**/api/v1/projects/team-a/${project}/plans`
  await page.route(base, async (r) => {
    const body = r.request().postDataJSON()
    sent.push(body)
    plan = createdPlan(project, 'plan-area', body)
    await r.fulfill({ status: 201, json: plan })
  })
  await page.route(`${base}/plan-area`, (r) => r.fulfill({ json: plan }))
  await page.route(`${base}/plan-area/chat*`, (r) => r.fulfill({ json: { messages: [] } }))
  return sent
}

async function pickProject(page: Page, path: string) {
  await page.locator('main [data-plan-project]').click()
  await page.getByRole('listbox').getByRole('option').filter({ hasText: path }).click()
}

const areaSelect = (page: Page) => page.locator('main [data-plan-area-select]')
const areaAlert = (page: Page) => page.locator('main [data-plan-area-alert]')
const areaLines = (page: Page) => page.locator('main [data-plan-area-problem]')
const areasDoc = 'https://github.com/jonathanwiemers/ai-operator/blob/main/docs/reference/areas-file.md'

// answerAreas answers a project's areas request in place of the fixture.
const answerAreas = (page: Page, project: string, json: PlanAreasView) =>
  page.route(`**/api/v1/projects/team-a/${project}/plans/areas`, (r) => r.fulfill({ json }))

// startsPlan starts a plan and expects exactly this body to be sent.
async function startsPlan(page: Page, project: string, body: { message: string; area?: PlanArea }) {
  const sent = await fakeCreate(page, project)
  await page.getByLabel('What do you want to plan?').fill(body.message)
  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page).toHaveURL(new RegExp(`/projects/team-a/${project}/plans/plan-area$`))
  expect(sent).toEqual([body])
}

for (const width of widths) {
  // Picking shop offers General and its areas in file order, with their
  // descriptions as plain text; the search finds an area by its
  // description. The picked area is sent, and the plan page shows it.
  test(`plan-new picks an area and the plan shows its badge@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'plan-new')!
    const problems = await openRoute(page, baseURL, route, size(width))
    await route.ready(page)
    await expect(areaSelect(page)).toContainText('General')
    await pickProject(page, 'team-a/shop')
    await expect(areaSelect(page)).toBeEnabled()
    await expect(areaSelect(page)).toContainText('General')

    await areaSelect(page).click()
    const options = page.getByRole('listbox').getByRole('option')
    await expect(options).toHaveCount(5)
    await expect(options.nth(0)).toContainText('General')
    await expect(options.nth(3)).toContainText('Refunds')
    await expect(options.nth(4)).toContainText('Admin **tools**')
    await expect(options.nth(4)).toContainText('Back office <b>reports</b> and exports')
    await expect(page.getByRole('listbox').locator('b')).toHaveCount(0)
    await expect(page.locator('main [data-plan-area-hint], main [data-plan-area-alert]')).toHaveCount(0)
    await page.getByPlaceholder('Search areas…').fill('typo')
    await expect(options).toHaveCount(1)
    await options.first().click()
    await expect(areaSelect(page)).toContainText('Search')
    await expectA11y(page, `plan-area@${width}`)

    const sent = await fakeCreate(page, 'shop')
    await page.getByLabel('What do you want to plan?').fill('Typo tolerance for brand names')
    await page.getByRole('button', { name: 'Start plan' }).click()
    await expect(page).toHaveURL(/\/projects\/team-a\/shop\/plans\/plan-area$/)
    expect(sent).toEqual([{ message: 'Typo tolerance for brand names', area: shopAreas[1] }])
    const badge = page.locator('main [data-plan-area]')
    await expect(badge).toHaveText('Area: Search')
    await expect(badge).toHaveAttribute('title', shopAreas[1]!.description!)
    await expectA11y(page, `plan-area-badge@${width}`)
    expect(problems.pageErrors, 'uncaught errors').toEqual([])
  })

  // A project without the areas file offers General only, with the hint
  // that links to the reference page.
  test(`plan-new without an areas file offers General and the hint@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'plan-new-dark')!
    await openRoute(page, baseURL, route, size(width), 'light')
    await route.ready(page)
    const hint = page.locator('main [data-plan-area-hint]')
    await expect(hint).toContainText('This project offers no areas yet. Add .ai-operator/areas.yaml to its default branch.')
    await expect(hint.locator('code')).toHaveText('.ai-operator/areas.yaml')
    await expect(hint.getByRole('link')).toHaveAttribute('href', 'https://github.com/jonathanwiemers/ai-operator/blob/main/docs/reference/areas-file.md')
    await expect(hint.getByRole('link')).toHaveAttribute('target', '_blank')
    await areaSelect(page).click()
    await expect(page.getByRole('listbox').getByRole('option')).toHaveText(['General'])
    await page.keyboard.press('Escape')
    await expectA11y(page, `plan-area-none@${width}`)
  })

  // One description is too long and one path is absolute: one line each, the
  // shortened area can be picked and sent, the other is not offered.
  test(`plan-new keeps the valid areas of a broken file@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'plan-new')!
    await openRoute(page, baseURL, route, size(width))
    await route.ready(page)
    const long: PlanArea = { name: 'Checkout', description: 'c'.repeat(199) + '…', paths: ['src/checkout'] }
    await answerAreas(page, 'shop', {
      areas: [long, { name: 'Search' }],
      file: '.ai-operator/areas.yaml',
      found: true,
      problems: [
        { entry: 1, name: 'Checkout', message: 'description is longer than 200 characters', effect: 'shortened' },
        { entry: 2, name: 'Admin <b>tools</b>', message: 'path 1 starts with /', effect: 'leftOut' },
        { entry: 3, message: 'name is empty', effect: 'leftOut' },
      ],
    })
    await pickProject(page, 'team-a/shop')
    await expect(areaAlert(page)).toContainText('Some areas in .ai-operator/areas.yaml have a problem')
    await expect(areaLines(page)).toHaveText([
      'Checkout (entry 1): description is longer than 200 characters. Shortened here.',
      'Admin <b>tools</b> (entry 2): path 1 starts with /. Left out.',
      'Entry 3: name is empty. Left out.',
    ])
    await expect(areaAlert(page).locator('b')).toHaveCount(0)
    await expect(areaAlert(page).getByRole('link')).toHaveAttribute('href', areasDoc)
    await expectA11y(page, `plan-area-problems@${width}`)
    await areaSelect(page).click()
    const options = page.getByRole('listbox').getByRole('option')
    await expect(options).toHaveCount(3)
    await options.filter({ hasText: 'Checkout' }).click()
    await startsPlan(page, 'shop', { message: 'Pay later', area: long })
  })

  // More than 10 problems, with a name as long as the server sends one.
  test(`plan-new lists 10 problems and how many more@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'plan-new')!
    await openRoute(page, baseURL, route, size(width))
    await route.ready(page)
    await answerAreas(page, 'shop', {
      areas: [],
      file: '.ai-operator/areas.yaml',
      found: true,
      problems: Array.from({ length: 13 }, (_, i) => ({ entry: i + 1, name: 'x'.repeat(60), message: 'path 1 contains ..', effect: 'leftOut' as const })),
    })
    await pickProject(page, 'team-a/shop')
    await expect(areaLines(page)).toHaveCount(11)
    await expect(areaLines(page).last()).toHaveText('and 3 more')
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'no sideways scroll').toBe(true)
    await expectA11y(page, `plan-area-many@${width}`)
  })

  // Nobody can read the file: the alert says why, General is the only
  // choice, and a plan still starts, without an area.
  test(`plan-new with an unreadable areas file says why and starts a plan@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'plan-new')!
    await openRoute(page, baseURL, route, size(width))
    await route.ready(page)
    await pickProject(page, 'team-a/tools/pnpm')
    await expect(areaAlert(page)).toContainText('The areas file could not be read')
    await expect(areaLines(page)).toHaveText(["yaml: line 7: did not find expected ',' or ']'"])
    await expect(areaAlert(page).getByRole('link')).toHaveAttribute('href', areasDoc)
    await expect(page.locator('main [data-plan-area-hint]')).toHaveCount(0)
    await expectA11y(page, `plan-area-broken@${width}`)
    await areaSelect(page).click()
    await expect(page.getByRole('listbox').getByRole('option')).toHaveText(['General'])
    await page.keyboard.press('Escape')
    await startsPlan(page, 'tools-pnpm', { message: 'Pin the lockfile' })
    await expect(page.locator('main [data-plan-area]')).toHaveCount(0)
  })

  // GitLab hides the project: the page says so, does not claim that the file
  // is missing, and a plan still starts.
  test(`plan-new shows a failed areas request and starts a plan@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'plan-new')!
    await openRoute(page, baseURL, route, size(width))
    await route.ready(page)
    const hidden = 'GitLab does not show this project to your account, so the areas file could not be read'
    await page.route('**/api/v1/projects/team-a/shop/plans/areas', (r) => r.fulfill({ status: 403, json: { error: hidden } }))
    await pickProject(page, 'team-a/shop')
    await expect(areaAlert(page)).toContainText('The areas could not be loaded')
    await expect(areaLines(page)).toHaveText([hidden])
    await expect(areaAlert(page).getByRole('link')).toHaveCount(0)
    await expect(page.locator('main [data-plan-area-hint]')).toHaveCount(0)
    await expectA11y(page, `plan-area-hidden@${width}`)
    await startsPlan(page, 'shop', { message: 'Pay later' })
  })
}

// Picking another project removes the alert at once; a slow answer for a project
// picked before never replaces the areas of the project picked now.
test('plan-new area load errors and stale answers@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'plan-new')!
  await openRoute(page, baseURL, route, size(1280))
  await route.ready(page)
  let release = () => {}
  const held = new Promise<void>((done) => (release = done))
  await page.route('**/api/v1/projects/team-a/shop/plans/areas', async (r) => {
    await held
    await r.fallback()
  })
  await page.route('**/api/v1/projects/team-a/tools-pnpm/plans/areas', (r) =>
    r.fulfill({ status: 409, json: { error: 'connect your GitLab account first' } }),
  )
  await pickProject(page, 'team-a/shop')
  await expect(areaSelect(page)).toBeDisabled()
  await expect(areaSelect(page)).toContainText('Loading areas…')
  await pickProject(page, 'team-a/tools/pnpm')
  await expect(areaLines(page)).toHaveText(['connect your GitLab account first'])
  const late = page.waitForResponse('**/api/v1/projects/team-a/shop/plans/areas')
  release()
  await late
  await areaSelect(page).click()
  await expect(page.getByRole('listbox').getByRole('option')).toHaveText(['General'])
  await expect(areaLines(page)).toHaveText(['connect your GitLab account first'])

  // shop's second answer is held too: the alert is gone before it arrives.
  let answer = () => {}
  const second = new Promise<void>((done) => (answer = done))
  await page.route('**/api/v1/projects/team-a/shop/plans/areas', async (r) => {
    await second
    await r.fallback()
  })
  await page.keyboard.press('Escape')
  await pickProject(page, 'team-a/shop')
  await expect(areaSelect(page)).toBeDisabled()
  await expect(areaAlert(page)).toHaveCount(0)
  answer()
  await expect(areaSelect(page)).toBeEnabled()
  await expect(areaAlert(page)).toHaveCount(0)
})

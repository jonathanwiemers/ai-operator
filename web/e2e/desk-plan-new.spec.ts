// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): the New plan page: the
// picker, field errors, attachments and its entry points.
// Shared routes and helpers are in e2e/desk.ts.
import AxeBuilder from '@axe-core/playwright'
import { expect, test } from '@playwright/test'
import { routes, openRoute, a11yTags } from './desk'

// The New plan picker (PlanNew.vue, planStartGroups): AgentProjects under
// Projects, the set's dormant entry under the set, each project once, none
// the caller may only view; typing finds an entry by its path. Start plan
// sends the message and opens the new plan.
test('plan-new picker finds a dormant entry and starts a plan@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'plan-new')!
  const problems = await openRoute(page, baseURL, route, { width: 1280, height: 800 })
  await route.ready(page)
  await page.locator('main [data-plan-project]').click()
  const list = page.getByRole('listbox')
  // shop once (its dormant duplicate dropped), the set child, the dormant entry.
  await expect(list.getByRole('option')).toHaveCount(3)
  await expect(list.getByRole('option').nth(2)).toContainText('team-a/tools/foo')
  await expect(list.getByText('team-a-group')).toBeVisible()
  await expect(list.getByText('team-b/web')).toHaveCount(0)
  await page.getByPlaceholder('Search projects…').fill('foo')
  const foo = list.getByRole('option')
  await expect(foo).toHaveCount(1)
  await expect(foo).toContainText('team-a/tools/foo')
  await expect(foo).toContainText('dormant, starts with the plan')
  await foo.click()

  let sent: unknown
  await page.route('**/api/v1/projects/team-a/tools-foo/plans', async (r) => {
    sent = r.request().postDataJSON()
    await r.fulfill({ status: 201, json: { name: 'plan-csv' } })
  })
  await page.getByLabel('What do you want to plan?').fill('Add a CSV export to the Metrics page')
  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page).toHaveURL(/\/projects\/team-a\/tools-foo\/plans\/plan-csv$/)
  expect(sent).toEqual({ message: 'Add a CSV export to the Metrics page' })
  expect(problems.pageErrors, 'uncaught errors').toEqual([])
})

// A 400 about a field shows on that field (PlanNew.vue).
test('plan-new shows a field error on its field@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'plan-new-dark')!
  await openRoute(page, baseURL, route, { width: 1280, height: 800 })
  await route.ready(page)
  await page.route('**/api/v1/projects/team-a/tools-foo/plans', (r) =>
    r.fulfill({ status: 400, json: { error: 'The title is too long.', field: 'title' } }),
  )
  await page.getByLabel('What do you want to plan?').fill('Plan it')
  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page.locator('main [data-slot=error]')).toHaveText('The title is too long.')
  await expect(page).toHaveURL(/\/plans\/new/)
})

// Files on the first message (PlanNew.vue, planNewSubmit.ts): a pasted image
// shows as a chip (axe stays green); a failed upload names the file, creates
// no plan and keeps the form; with the upload working, the plan is created
// with the link line.
test('plan-new attaches a pasted image; a failed upload keeps the form@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'plan-new-dark')!
  await openRoute(page, baseURL, route, { width: 1280, height: 800 })
  await route.ready(page)
  let created: unknown
  let uploadStatus = 400
  await page.route('**/api/v1/projects/team-a/tools-foo/plans', async (r) => {
    created = r.request().postDataJSON()
    await r.fulfill({ status: 201, json: { name: 'plan-csv' } })
  })
  await page.route('**/api/v1/projects/team-a/tools-foo/plans/uploads', (r) =>
    uploadStatus === 201
      ? r.fulfill({ status: 201, json: { markdown: '![pasted-1.png](/uploads/' + '1'.repeat(32) + '/pasted-1.png)' } })
      : r.fulfill({ status: uploadStatus, json: { error: 'not an image', field: 'file' } }),
  )
  await page.getByLabel('What do you want to plan?').fill('Fix the header')
  // The page has a known color-contrast finding (known-a11y.ts): the chip
  // must add no node to the ones axe finds before it is shown.
  const axeNodes = async () => {
    const { violations } = await new AxeBuilder({ page }).include('main [data-plan-new-form]').withTags(a11yTags).analyze()
    return violations.flatMap((v) => v.nodes.map((n) => `${v.id}: ${n.target.join(' ')} ${n.any[0]?.message ?? ''}`))
  }
  const before = await axeNodes()
  await page.locator('main textarea').evaluate((el) => {
    const dt = new DataTransfer()
    dt.items.add(new File([new Uint8Array(10)], 'image.png', { type: 'image/png' }))
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }))
  })
  const chip = page.locator('main [data-attachment-chip]')
  await expect(chip).toContainText('pasted-1.png')
  expect((await axeNodes()).filter((n) => !before.includes(n)), 'axe nodes the chip adds').toEqual([])

  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page.locator('main [data-slot=error]')).toContainText('pasted-1.png')
  await expect(page).toHaveURL(/\/plans\/new/)
  expect(created).toBeUndefined()
  await expect(page.getByLabel('What do you want to plan?')).toHaveValue('Fix the header')
  await expect(chip).toHaveCount(1)

  uploadStatus = 201
  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page).toHaveURL(/\/plans\/plan-csv$/)
  expect(created).toEqual({ message: 'Fix the header\n![pasted-1.png](/uploads/' + '1'.repeat(32) + '/pasted-1.png)' })
})

// New plan at the top of the rail (RailNav.vue, railNewPlan) opens the New
// plan page, expanded and collapsed (an icon with its name as tooltip).
test('rail New plan opens the New plan page, expanded and collapsed@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'all-plans')!
  const problems = await openRoute(page, baseURL, route, { width: 1280, height: 800 })
  await route.ready(page)
  const rail = page.locator('.rail')
  const newPlan = rail.locator('[data-rail-new-plan]')
  await expect(newPlan).toHaveText('New plan')
  await newPlan.click()
  await expect(page).toHaveURL(/\/plans\/new$/)
  await expect(page.locator('main [data-plan-new-form]')).toBeVisible()

  await page.goBack()
  await route.ready(page)
  await rail.getByRole('button', { name: 'Collapse sidebar' }).click()
  await expect(rail).toHaveAttribute('data-collapsed', 'true')
  const icon = rail.getByRole('link', { name: 'New plan' })
  await expect(icon).toHaveText('')
  await icon.hover()
  await expect(page.getByRole('tooltip')).toHaveText('New plan')
  await icon.click()
  await expect(page).toHaveURL(/\/plans\/new$/)
  expect(problems.pageErrors, 'uncaught errors').toEqual([])
})

// The Plans tab's New plan preselects its project on the New plan page.
test('Plans tab New plan opens the New plan page with its project@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'stream-project-plans')!
  await openRoute(page, baseURL, route, { width: 1280, height: 800 })
  await route.ready(page)
  await page.locator('main').getByRole('link', { name: 'New plan' }).click()
  await expect(page).toHaveURL(/\/plans\/new\?project=team-a(\/|%2F)shop$/)
  await expect(page.locator('main [data-plan-project]')).toContainText('team-a/shop')
})

// The frame of the Lessons page (views/Lessons.vue): its views by URL, the
// default view, the numbers and the project filter, the #lesson-<id> links,
// the phone width and axe in both colour schemes. Run with npm run e2e.
import { expect, test } from '@playwright/test'
import { lessons } from './fixtures/lessons'
import { axe, card, expectFits, expectNumbers, expectView, open, pickProject, tab, toggle } from './lessons'
import { sync } from './loose'

const decided = lessons.rows.filter((r) => r.state !== 'open')
const noneOpen = { ...lessons, rows: decided }
const oneOpen = { ...lessons, rows: [lessons.rows[0]!, ...decided] }

for (const width of [375, 1280]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`every view opens by its URL, fits and is green in axe in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      // Before the page loads: a colour on its way to the other scheme is no finding.
      await page.emulateMedia({ colorScheme })
      const s = await open(page, baseURL, '/lessons?view=decide', { width })
      await expectView(page, 'To decide')
      await toggle(page, 101).click()
      await expect(card(page, 101).locator('[data-lesson-who]')).toContainText('ada')
      await expectFits(page, width)
      await axe(page)
      await page.screenshot({ path: `e2e-results/lessons-decide-${colorScheme}-${width}.png` })
      await page.goto('/lessons?view=results')
      await expectView(page, 'Results')
      await expect(card(page, 61)).toBeVisible()
      await expectFits(page, width)
      await axe(page)
      await page.screenshot({ path: `e2e-results/lessons-results-${colorScheme}-${width}.png` })
      await page.goto('/lessons?view=runs')
      await expectView(page, 'Runs')
      await expectFits(page, width)
      await axe(page)
      await page.screenshot({ path: `e2e-results/lessons-runs-${colorScheme}-${width}.png` })
      expect(s.problems).toEqual([])
    })
  }

  test(`without a view the page opens To decide with a proposal, else Results@${width}`, async ({ page, baseURL }) => {
    const s = await open(page, baseURL, '/lessons', { width, view: oneOpen })
    await expectView(page, 'To decide')
    // The proposal is open with its change, its reason and how it is measured.
    for (const at of ['change', 'evidence', 'know', 'accept']) await expect(card(page, 103).locator(`[data-lesson-${at}]`)).toBeVisible()
    await page.goto('/lessons?view=nope')
    await expectView(page, 'To decide')
    s.all.rows.shift()
    await page.goto('/lessons')
    await expectView(page, 'Results')
    await page.goto('/lessons?view=nope')
    await expectView(page, 'Results')
    expect(s.problems).toEqual([])
  })

  for (const action of ['accept', 'dismiss'] as const) {
    test(`after the last proposal, ${action} stays on To decide@${width}`, async ({ page, baseURL }) => {
      const s = await open(page, baseURL, '/lessons', { width, view: oneOpen })
      await card(page, 103).locator(`[data-lesson-${action}]`).click()
      await page.locator(`[data-lesson-${action}-confirm]`).click()
      await expect(page.locator('[data-lesson-view="decide"] [data-lessons-empty]')).toContainText('Nothing to decide.')
      await expectNumbers(page, 'To decide', 'Results 49')
      await expectView(page, 'To decide')
      expect(s.problems).toEqual([])
    })
  }

  test(`a link finds its view and its lesson, with and without a view@${width}`, async ({ page, baseURL }) => {
    // 13 page loads.
    test.slow()
    const s = await open(page, baseURL, '/lessons', { width })
    // The first link only changes the hash of the open page. The router
    // follows that once the page is there, not while it still loads.
    await expect(card(page, 101)).toBeVisible()
    // 12 is on the third page of Results.
    for (const [id, view] of [[101, 'To decide'], [61, 'Results'], [12, 'Results']] as const) {
      for (const query of ['', '?view=decide', '?view=results', '?view=runs']) {
        await page.goto(`/lessons${query}#lesson-${id}`)
        await expectView(page, view)
        await expect(card(page, id)).toBeInViewport()
        await expect(card(page, id)).toBeFocused()
        await expect(card(page, id).locator(id === 61 ? '[data-lesson-counted]' : '[data-lesson-change]')).toBeVisible()
        await expect(page.locator('[data-lesson-missing]')).toHaveCount(0)
      }
    }
    await page.goto('/lessons?view=decide#lesson-9999')
    await expectView(page, 'Results')
    await expect(page.locator('[data-lesson-missing]')).toHaveText('The linked proposal is not in this list.')
    expect(s.problems).toEqual([])
  })
}

test('a link finds a lesson behind the 200 rows the server reads for it@1280', async ({ page, baseURL }) => {
  const old = decided.at(-1)!
  const many = Array.from({ length: 230 }, (_, i) => ({ ...old, id: 1000 + i }))
  const s = await open(page, baseURL, '/lessons#lesson-12', { view: { ...lessons, rows: [...lessons.rows, ...many] } })
  await expectView(page, 'Results')
  await expect(card(page, 12)).toBeFocused()
  await expect(card(page, 12)).toBeInViewport()
  await expect(page.locator('[data-lesson-missing]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('the switch names each view in the URL and keeps the filter; a link gives way@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons?project=team-a%2Fshop#lesson-103')
  await expect(card(page, 103)).toBeFocused()
  for (const [name, view] of [['Results', 'results'], ['Runs', 'runs'], ['To decide', 'decide']] as const) {
    await tab(page, name).click()
    await expect(page).toHaveURL(new RegExp(`\\?project=team-a(%2F|/)shop&view=${view}$`))
    await expectView(page, name)
  }
  expect(s.problems).toEqual([])
})

test('a live update and the filter do not switch the view@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons', { view: oneOpen })
  await expectNumbers(page, 'To decide 1', 'Results 48')
  s.all.rows[0]!.state = 'expired'
  await sync(page)
  await expectNumbers(page, 'To decide', 'Results 49')
  await expectView(page, 'To decide')

  // Results opens by a link here; the filter drops the link, not the view.
  s.all.rows[0]!.state = 'open'
  await page.goto('/lessons?view=runs#lesson-61')
  await expect(card(page, 61)).toBeFocused()
  await pickProject(page, 'shop')
  await expectNumbers(page, 'To decide 1', 'Results 47')
  await expect(page).toHaveURL(/view=results/)
  await expectView(page, 'Results')
  expect(s.problems).toEqual([])
})

test('the numbers follow the filter, which survives a reload@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  await expectNumbers(page, 'To decide 3', 'Results 48')
  await pickProject(page, 'shop')
  await expect(page).toHaveURL(/\?project=team-a(%2F|\/)shop$/)
  await expectNumbers(page, 'To decide 2', 'Results 47')
  await expect(card(page, 101)).toHaveCount(0)
  await page.reload()
  await expect(page.locator('[data-lessons-project]')).toContainText('shop')
  await expectNumbers(page, 'To decide 2', 'Results 47')
  await expect(card(page, 103)).toBeVisible()
  await expect(card(page, 101)).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('an Inbox entry opens its proposal, or its result when it was accepted since@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/inbox')
  await page.getByRole('link', { name: /Pin the lint version/ }).click()
  await expect(page).toHaveURL(/\/lessons#lesson-101$/)
  await expectView(page, 'To decide')
  await expect(card(page, 101)).toBeInViewport()
  await expect(card(page, 101)).toBeFocused()

  await page.goto('/inbox')
  const link = page.getByRole('link', { name: /Pin the lint version/ })
  const href = (await link.getAttribute('href'))!
  Object.assign(s.all.rows.find((r) => r.id === 101)!, { state: 'accepted', verdict: 'notLive' })
  await page.goto(href)
  await expectView(page, 'Results')
  await expect(card(page, 101)).toBeInViewport()
  await expect(card(page, 101)).toBeFocused()
  await expect(card(page, 101).locator('[data-lesson-toggle]')).toHaveAttribute('aria-expanded', 'true')
  await expect(card(page, 101).locator('[data-lesson-counted]')).toBeVisible()
  expect(s.problems).toEqual([])
})

test('the rail item@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons', { view: noneOpen })
  await expect(page.getByRole('heading', { name: 'Lessons', level: 1 })).toBeVisible()
  const rail = await page.locator('[data-rail-dependencies], [data-rail-lessons]').evaluateAll((els) => els.map((e) => e.hasAttribute('data-rail-lessons')))
  expect(rail.slice(0, 2)).toEqual([false, true])
  await expect(page.locator('[data-rail-lessons]').first()).toHaveAttribute('aria-current', 'page')
  expect(s.problems).toEqual([])
})

test('without the feature the page is not found@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/lessons', { off: true })
  await expect(page.getByRole('heading', { name: 'Not found' })).toBeVisible()
})

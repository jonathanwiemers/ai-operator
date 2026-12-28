// Results of the Lessons page (LessonResults.vue): the order, Show older, the
// figures and the empty state. Run with npm run e2e.
import { expect, test } from '@playwright/test'
import { lessons } from './fixtures/lessons'
import { card, cards, ids, open } from './lessons'
import { sync } from './loose'

test("the server's order, and Show older pages within the filter@1280", async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons?view=results&project=team-a%2Fshop')
  await expect(cards(page)).toHaveCount(20)
  expect((await ids(page)).slice(0, 7)).toEqual([59, 58, 61, 62, 63, 50, 49])
  const older = page.locator('main [data-list-older]')
  await older.click()
  await expect(cards(page)).toHaveCount(40)
  // A live update reads the shown pages again.
  const before = s.reads.length
  await sync(page)
  await expect.poll(() => s.reads.slice(before).filter((q) => q.includes('before=')).length).toBeGreaterThan(0)
  await expect(cards(page)).toHaveCount(40)
  await older.click()
  await expect(cards(page)).toHaveCount(47)
  await expect(older).toHaveCount(0)
  const shown = await ids(page)
  expect(new Set(shown).size).toBe(47)
  expect(shown.at(-1), 'the expired one is last').toBe(60)
  expect(s.reads.every((q) => q.includes('project=team-a%2Fshop'))).toBe(true)
  expect(s.problems).toEqual([])
})

test('the figures: waiting, too early and measured@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons?view=results')
  await expect(card(page, 63).locator('[data-lesson-before]')).toHaveText('Before: 1.83 over 12 issues, in the 30 days before')
  await expect(card(page, 63).locator('[data-lesson-after]')).toHaveText('After: waiting for the merge')
  await expect(card(page, 62).locator('[data-lesson-after]')).toHaveText('After: too early, 3 issues merged since')
  await expect(card(page, 61).locator('[data-lesson-after]')).toHaveText('After: 0.5 over 8 issues, since the merge')
  await expect(card(page, 50).locator('[data-lesson-after]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('without proposals the page says when the first ones come@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons', { view: { ...lessons, rows: [] } })
  await expect(page.locator('main [data-lessons-empty]')).toContainText('The first run comes within a day')
  expect(s.problems).toEqual([])
})

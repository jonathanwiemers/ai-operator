// Runs of the Lessons page (LessonRuns.vue, LessonRunNow.vue): each project's
// last and next run, and Run now. Run with npm run e2e.
import { expect, test } from '@playwright/test'
import { long } from './fixtures/lessons'
import { open } from './lessons'

test('Run now: disabled with its reason, else sent for the picked project@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons?view=runs')
  const button = page.locator('[data-lessons-run]')
  await expect(button).toBeDisabled()
  await expect(page.locator(`main [data-lesson-run="${long}"]`)).toContainText('not enough evidence')
  await expect(page.locator('main [data-lesson-run="shop"]')).toContainText('Next run in 4 days')

  await page.goto(`/lessons?view=runs&project=team-a%2F${long}`)
  await expect(page.locator('main [data-lesson-run]')).toHaveCount(1)
  await expect(button).toBeDisabled()
  await page.locator('[data-lessons-run-wrap]').hover()
  await expect(page.getByRole('tooltip')).toContainText("Only the project's owners may run lessons now: ada, bob.")

  await page.goto('/lessons?view=runs&project=team-a%2Fshop')
  await button.click()
  await expect(page.getByText('Run requested', { exact: true })).toBeVisible()
  expect(s.posts).toEqual(['/projects/team-a/shop/lessons/run'])
  expect(s.problems).toEqual([])
})

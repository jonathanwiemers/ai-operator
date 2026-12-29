// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): touch: taps and hit areas of
// at least 44 px on a phone.
// Shared routes and helpers are in e2e/desk.ts.
import { join } from 'node:path'
import { expect, test } from '@playwright/test'
import { now } from './fixtures'
import { longBranch } from './fixtures/long'
import { routes, type Problems, mockAPI, watch } from './desk'

// Truncated (src/ui/Truncated.vue): on a phone the long branch name of the
// task page's Overview is clamped, a tap opens it in place and a second tap closes it.
test.describe('touch', () => {
  test.use({ hasTouch: true })

  test('task Truncated branch fact opens on tap@375', async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'task')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const branch = longBranch
    const value = page.locator('main [data-stat-tile]').filter({ hasText: 'Branch' }).getByRole('button')
    await expect(value).toHaveAttribute('aria-expanded', 'false')
    await expect(value).not.toHaveAttribute('title', /.+/)
    const before = (await value.boundingBox())!
    expect(await value.evaluate((e) => e.scrollWidth > e.clientWidth), 'clamped').toBe(true)

    await value.tap()
    await expect(value).toHaveAttribute('aria-expanded', 'true')
    await expect(value).toHaveText(branch)
    const after = (await value.boundingBox())!
    expect(after.height, 'taller once open').toBeGreaterThan(before.height)
    expect(await value.evaluate((e) => e.scrollWidth <= e.clientWidth), 'fully shown').toBe(true)

    await value.tap()
    await expect(value).toHaveAttribute('aria-expanded', 'false')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

// Hit areas on a phone (decision 13; style.css, the phone rule in the base
// layer): every visible button, button-styled link, role=button and input of
// these pages is at least 44 px high at 375 px. Not counted: what cannot be
// tapped (hidden from assistive technology, transparent, or a disabled
// checkbox of a markdown task list). A switch is measured by its row.
// Exceptions are listed in hitAllowlist; a switch never is.
const hitRoutes = ['overview', 'overview-dark', 'inbox', 'metrics', 'metrics-cost', 'metrics-speed', 'metrics-quality', 'metrics-filtered', 'researches', 'research-new', 'task', 'task-logs', 'task-calls', 'stream-milestone-retrospective', 'stream-milestone-metrics', 'research', 'research-report', 'research-run']

// "<route> <element as reported>" → why it may stay under 44 px.
const hitAllowlist: Record<string, string> = {
  // The reported label is cut at 40 characters.
  // UCheckbox and URadioGroup render buttons with a role, reported by it.
  'stream-milestone-retrospective checkbox "Take leftover 1 into a follow-up milesto"':
    'a checkbox keeps its size; the label around it is the 44 px hit area (milestone retrospective e2e)',
  'research-new radio "quick (up to 20 min)"':
    'a radio keeps its size; its item is the 44 px hit area (research list and form e2e)',
  'research-new radio "deep (up to 2 h)"':
    'a radio keeps its size; its item is the 44 px hit area (research list and form e2e)',
}

for (const name of hitRoutes) {
  test(`${name} hit areas of at least 44 px@375`, async ({ page, baseURL }, testInfo) => {
    const route = routes.find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    if (route.colorScheme) await page.emulateMedia({ colorScheme: route.colorScheme })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)
    await page.waitForLoadState('networkidle')

    const found = await page.evaluate(() => {
      const small: string[] = []
      let counted = 0
      for (const e of document.querySelectorAll<HTMLElement>('button, [role=button], input')) {
        const input = e instanceof HTMLInputElement ? e : null
        if (input?.type === 'hidden') continue
        if (input && input.disabled && ['checkbox', 'radio'].includes(input.type)) continue
        if (e.closest('[aria-hidden="true"], [inert]')) continue
        const r = e.getBoundingClientRect()
        const style = getComputedStyle(e)
        if (r.width === 0 || r.height === 0 || style.visibility === 'hidden' || style.opacity === '0') continue
        counted++
        if (r.height >= 44) continue
        const classes = [...e.classList].map((c) => '.' + c).join('')
        const role = e.getAttribute('role')
        // A switch keeps its size: its row (USwitch's root, with the label
        // that flips it) is the hit area. No allowlist for switches.
        if (role === 'switch') {
          const row = e.closest<HTMLElement>("[data-slot='root']")
          const rowHeight = row?.getBoundingClientRect().height ?? 0
          if (rowHeight >= 44) continue
          const labelledBy = (e.getAttribute('aria-labelledby') ?? '').split(/\s+/).filter(Boolean).map((id) => document.getElementById(id)?.textContent ?? '').join(' ')
          const forLabel = e.id ? (document.querySelector(`label[for="${CSS.escape(e.id)}"]`)?.textContent ?? '') : ''
          const name = (labelledBy || forLabel || e.getAttribute('aria-label') || '').trim().replace(/\s+/g, ' ').slice(0, 40)
          small.push(`switch "${name}" row ${Math.round(rowHeight)}px`)
          continue
        }
        const boxed = role === 'checkbox' || role === 'radio'
        // A role checkbox or radio is named by its aria-label only, as its label sits beside it.
        const label = (boxed ? (e.getAttribute('aria-label') ?? '') : (e.getAttribute('aria-label') ?? e.getAttribute('placeholder') ?? e.textContent ?? '')).trim().replace(/\s+/g, ' ').slice(0, 40)
        const what = boxed ? role : `${e.tagName.toLowerCase()}${input ? `[${input.type}]` : ''}${classes}`
        small.push(`${what} "${label}" ${Math.round(r.height)}px`)
      }
      return { small, counted }
    })
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', `hit-areas-${name}@375.png`)
    await page.screenshot({ path: shot, fullPage: true })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

    expect(found.counted, 'controls on the page').toBeGreaterThan(0)
    const unexplained = found.small.filter((s) => s.startsWith('switch ') || !(`${name} ${s.replace(/ \d+px$/, '')}` in hitAllowlist))
    expect(unexplained, 'controls under 44 px high (fix them, or add them to hitAllowlist with a reason)').toEqual([])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Double-tap zoom (docs/contributing/web-ui.md, "Zoom"): only touch-action
// auto allows it, so no element of a page may compute auto.
test.describe('zoom', () => {
  test.use({ hasTouch: true })

  for (const name of hitRoutes) {
    test(`${name} no element allows double-tap zoom@375`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === name)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width: 375, height: 812 })
      if (route.colorScheme) await page.emulateMedia({ colorScheme: route.colorScheme })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)
      await page.waitForLoadState('networkidle')

      const auto = await page.evaluate(() =>
        [...document.querySelectorAll<HTMLElement>('*')]
          .filter((e) => getComputedStyle(e).touchAction === 'auto')
          .map((e) => `${e.tagName.toLowerCase()}${e.id ? '#' + e.id : ''}${[...e.classList].map((c) => '.' + c).join('')}`.slice(0, 120)),
      )
      expect(auto, 'elements with touch-action auto (fix them in CSS, no allowlist)').toEqual([])
      if (name === 'task') {
        await expect(page.locator('[data-swipe-tabs]')).toHaveCSS('touch-action', 'pan-y')
      }
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

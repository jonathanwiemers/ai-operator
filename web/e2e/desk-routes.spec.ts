// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): every route at every width:
// overflow, hit areas, CSP, axe and the heading outline.
// Shared routes and helpers are in e2e/desk.ts.
import { join } from 'node:path'
import { expect, test } from '@playwright/test'
import { knownOverflow } from './known-overflow'
import { widths, journeyRoutes, edgeWidths, routes, atEdges, openRoute, expectA11y, expectOutline } from './desk'

for (const route of routes) {
  const sizes = atEdges(route.name) ? edgeWidths : widths
  // axe runs at the phone size and at the widest of the route's sizes.
  const desktop = sizes[sizes.length - 1]!
  for (const size of sizes) {
    const id = `${route.name}@${size.width}`
    test(id, journeyRoutes.has(id) ? { tag: ['@journey'] } : {}, async ({ page, baseURL }, testInfo) => {
      const known = knownOverflow[id]
      test.fail(known !== undefined, `known overflow: ${known}`)

      const problems = await openRoute(page, baseURL, route, size)
      // The screenshot is taken even when the page never gets ready.
      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `${id}.png`)
      try {
        await route.ready(page)
        await page.waitForLoadState('networkidle')
      } finally {
        await page.screenshot({ path: shot, fullPage: true })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      }

      problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
      expect(problems.unknownAPI, 'API requests without a fixture (add them to e2e/fixtures)').toEqual([])
      expect(problems.csp, 'CSP violations').toEqual([])
      expect(problems.otherOrigin, 'requests to another origin').toEqual([])
      expect(problems.pageErrors, 'uncaught errors').toEqual([])

      // Overflow: how far the page and the content pane (App.vue's main)
      // scroll sideways, in px.
      const overflow = await page.evaluate(() => {
        const doc = document.scrollingElement ?? document.documentElement
        const main = document.querySelector('main')
        return {
          page: doc.scrollWidth - doc.clientWidth,
          pane: main ? main.scrollWidth - main.clientWidth : 0,
        }
      })
      expect(overflow, 'sideways scroll in px of the page and of the content pane').toEqual({ page: 0, pane: 0 })

      if (size === sizes[0] || size === desktop) {
        await expectOutline(page)
        await expectA11y(page, id)
      }
    })
  }
  // The dark pass: axe at the desktop size in the dark tokens, for the
  // routes without a scheme of their own.
  if (!route.colorScheme) {
    const id = `${route.name}@${desktop.width}-dark`
    test(id, async ({ page, baseURL }) => {
      await openRoute(page, baseURL, route, desktop, 'dark')
      await route.ready(page)
      await page.waitForLoadState('networkidle')
      await expectA11y(page, id)
    })
  }
}

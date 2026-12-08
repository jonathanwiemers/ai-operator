// The viewport tag of index.html keeps pinch zoom: npm test.
// Double-tap zoom is turned off in CSS (docs/contributing/web-ui.md, "Zoom").
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

test('the viewport tag exists and never disables zoom', () => {
  const html = readFileSync(fileURLToPath(new URL('../index.html', import.meta.url)), 'utf8')
  const tag = html.match(/<meta\s+name=["']viewport["'][^>]*>/i)?.[0]
  assert.ok(tag, 'web/index.html has no <meta name="viewport"> tag')
  assert.ok(
    !/user-scalable|maximum-scale/i.test(tag),
    `the viewport tag must not contain user-scalable or maximum-scale: ${tag}\nPinch zoom stays; double-tap zoom is turned off with touch-action. See docs/contributing/web-ui.md, "Zoom".`,
  )
})

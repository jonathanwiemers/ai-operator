// Tests of src/lessonRuns.ts: npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { nextRunText, runNow } from '../src/lessonRuns.ts'

test('nextRunText: running, off, unplanned, due and planned', () => {
  const now = Date.parse('2026-11-10T12:00:00Z')
  const text = (p) => nextRunText({ enabled: true, running: false, ...p }, now, () => 'in 4 days')
  assert.equal(text({ running: true }), 'A run is going')
  assert.equal(text({ enabled: false }), 'Lessons are off (spec.lessons.enabled)')
  assert.equal(text({}), 'The first run is not planned yet')
  assert.equal(text({ nextRun: '2026-11-10T11:00:00Z' }), 'Next run is due')
  assert.equal(text({ nextRun: '2026-11-14T12:00:00Z' }), 'Next run in 4 days')
})

test('runNow: one project the caller may run, else the reason', () => {
  const p = (over) => [{ namespace: 'a', name: 'shop', enabled: true, running: false, canAct: true, canRun: true, ...over }]
  const run = (over, picked = 'a/shop') => runNow(p(over), picked, ['ada'], 'jo')
  assert.equal(run({}).enabled, true)
  assert.match(run({}, null).hint, /Pick one project/)
  for (const [over, hint] of [
    [{ canAct: false, canRun: false }, /owners may run lessons now: ada/],
    [{ enabled: false }, /off for shop/],
    [{ canRun: false }, /needs the Desk chat/],
    [{ running: true }, /already requested or going/],
  ]) {
    assert.equal(run(over).enabled, false)
    assert.match(run(over).hint, hint)
  }
})

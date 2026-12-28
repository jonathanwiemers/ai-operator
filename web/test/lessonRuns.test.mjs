// Tests of src/lessonRuns.ts: npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { nextRunText, runCost, runNow, runsLine, splitOutcome } from '../src/lessonRuns.ts'

test('nextRunText: running, off, unplanned, due and planned', () => {
  const now = Date.parse('2026-11-10T12:00:00Z')
  const text = (p) => nextRunText({ enabled: true, running: false, ...p }, now, () => 'in 4 days')
  assert.equal(text({ running: true }), 'A run is going')
  assert.equal(text({ enabled: false }), 'Lessons are off')
  assert.equal(text({}), 'The first run is not planned yet')
  assert.equal(text({ nextRun: '2026-11-10T11:00:00Z' }), 'Next run is due')
  assert.equal(text({ nextRun: '2026-11-14T12:00:00Z' }), 'in 4 days')
})

test('runNow: shown for those who may run, else hidden or disabled with its reason', () => {
  const p = (over) => ({ name: 'shop', enabled: true, running: false, canRun: true, ...over })
  assert.deepEqual(runNow(p({})), { show: true, enabled: true, hint: 'Look back over shop now. The run still needs evidence from 3 milestones.' })
  assert.equal(runNow(p({ canRun: false })).show, false)
  for (const [over, hint] of [
    [{ enabled: false }, /off for shop/],
    [{ running: true }, /already requested or going/],
  ]) {
    const got = runNow(p(over))
    assert.equal(got.show, true)
    assert.equal(got.enabled, false)
    assert.match(got.hint, hint)
  }
})

test('splitOutcome: none, one and many dropped, failed, not enough evidence, cut reasons', () => {
  assert.deepEqual(splitOutcome(undefined), { short: '', reasons: [] })
  assert.deepEqual(splitOutcome('3 proposals'), { short: '3 proposals', reasons: [] })
  assert.deepEqual(splitOutcome('1 proposal'), { short: '1 proposal', reasons: [] })
  assert.deepEqual(splitOutcome('1 proposal, 1 dropped: "Title": it has no evidence'), {
    short: '1 proposal, 1 dropped',
    reasons: ['"Title": it has no evidence'],
  })
  assert.deepEqual(splitOutcome('1 proposal, 2 dropped: "A": it has no why; "B": it has no evidence'), {
    short: '1 proposal, 2 dropped',
    reasons: ['"A": it has no why', '"B": it has no evidence'],
  })
  assert.deepEqual(splitOutcome('failed: no answer'), { short: 'failed: no answer', reasons: [] })
  assert.deepEqual(splitOutcome('not enough evidence'), { short: 'Not enough evidence', reasons: [] })
  assert.deepEqual(splitOutcome('1 proposal, 1 dropped: "Title": it has no evi'), {
    short: '1 proposal, 1 dropped',
    reasons: ['"Title": it has no evi'],
  })
  assert.deepEqual(splitOutcome('0 proposals, 1 dropped: "X": x; 1 mark dropped: mark for lesson 1: y'), {
    short: '0 proposals, 1 dropped',
    reasons: ['"X": x', '1 mark dropped: mark for lesson 1: y'],
  })
  assert.equal(splitOutcome('failed: \u202ehidden').short, 'failed: \\u{202E}hidden')
})

test('runsLine: no run yet, and the projects that ran', () => {
  assert.equal(runsLine([]), 'Each project runs once a week.')
  assert.equal(runsLine([{ lastOutcome: '3 proposals' }]), 'Each project runs once a week.')
  assert.equal(
    runsLine([
      { lastRun: '2026-11-07T12:00:00Z', lastOutcome: '3 proposals' },
      { lastRun: '2026-11-07T12:00:00Z', lastOutcome: 'not enough evidence' },
      { lastRun: '2026-11-07T12:00:00Z', lastOutcome: 'failed: no answer' },
      { lastOutcome: '1 proposal' },
    ]),
    'Each project runs once a week. 2 of 3 had enough evidence last time.',
  )
})

test('runCost: two decimals, or No cost', () => {
  assert.equal(runCost({ lastCostUSD: 1.4 }), '$1.40')
  assert.equal(runCost({ lastCostUSD: 0.31 }), '$0.31')
  assert.equal(runCost({}), 'No cost')
})

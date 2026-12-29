// Tests of src/lessonDecide.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { daysLeft, decideLine, howYouKnow, mergeLine, noProposals, nothingToDecide, targetBadge } from '../src/lessonDecide.ts'

const now = Date.parse('2026-12-28T12:00:00Z')
const at = (days) => new Date(now + days * 24 * 60 * 60 * 1000).toISOString()

test('the closed row: badge, project and problem, days left', () => {
  assert.equal(targetBadge({ target: 'repo' }), 'Project guide')
  assert.equal(targetBadge({ target: 'operator' }), 'Operator prompt')
  assert.equal(decideLine({ project: 'shop', problem: 'No\u200b test.' }), 'shop · No\\u{200B} test.')
  assert.equal(decideLine({ project: 'shop' }), 'shop')
  for (const [days, want] of [[0, '30 days left'], [-2.5, '28 days left'], [-29.5, '1 day left'], [-30, 'expires today'], [-31, 'expires today']]) assert.equal(daysLeft(at(days), now), want)
})

test('howYouKnow: by CI job, with and without a case, and not counted yet', () => {
  const counts = (cases, total, days = 30) => ({ unit: 'issues', before: { cases, total, days }, after: { cases: 0, total: 0 }, needed: cases ? Math.ceil((3 * total) / cases) : undefined, weeks: [] })
  const of = (c, jobs = ['unit']) => howYouKnow({ jobs, counts: c })
  assert.equal(of(counts(9, 140)), '9 of 140 issues had the problem in the last 30 days (6.4%). It is counted by its CI job. A verdict takes about 47 issues.')
  assert.match(of(counts(9, 140), ['a', 'b']), /counted by its CI jobs\./)
  assert.equal(of(counts(0, 300, 90)), 'None of 300 issues had the problem in the last 90 days. It is counted by its CI job. Without a case before, only a clear rise can show.')
  assert.equal(of(counts(0, 0, 90)), 'No issue was counted in the last 90 days. It is counted by its CI job.')
  assert.equal(of(undefined), 'It is counted by its CI job. The first count comes with the next hourly check.')
})

test('howYouKnow: the weekly run judges a proposal without CI jobs', () => {
  assert.match(howYouKnow({}), /^The weekly runs judge it/)
  assert.match(howYouKnow({ jobs: [] }), /^The weekly runs judge it/)
})

test('mergeLine: nothing while it is not known', () => {
  assert.match(mergeLine({ target: 'repo' }, true), /merges by itself/)
  assert.match(mergeLine({ target: 'repo' }, false), /waits for a person/)
  for (const takes of [null, undefined]) assert.equal(mergeLine({ target: 'repo' }, takes), '')
  assert.equal(mergeLine({ target: 'operator' }, true), '')
})

test('nothingToDecide: off, no run yet, and the earliest next run', () => {
  const p = (name, over) => ({ name, enabled: true, running: false, lastRun: at(-3), nextRun: at(4), ...over })
  assert.match(nothingToDecide([p('a', { enabled: false })], now), /^Lessons are off here/)
  assert.match(nothingToDecide([p('a', { lastRun: undefined })], now), /^The first run comes within a day/)
  const day = new Date(at(2)).toLocaleDateString(undefined, { day: 'numeric', month: 'short' })
  assert.equal(nothingToDecide([p('a'), p('b', { nextRun: at(2) }), p('off', { enabled: false, nextRun: at(1) })], now), `The next run is on ${day}, for b.`)
  assert.equal(nothingToDecide([p('a', { nextRun: at(-1) })], now), 'The next run is due, for a.')
  assert.equal(nothingToDecide([p('a'), p('b', { running: true })], now), 'A run of b is going.')
  assert.equal(nothingToDecide([p('a', { nextRun: undefined })], now), 'The next weekly run may propose a change.')
  assert.equal(noProposals([p('a')]), null)
})

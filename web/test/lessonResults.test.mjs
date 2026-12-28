// Tests of src/lessonResults.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { resultBadge, resultLine, resultShares, resultSummary } from '../src/lessonResults.ts'

const now = Date.parse('2026-12-28T12:00:00Z')
const day = (iso, year) => new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year })
const live = '2026-12-27T12:00:00Z'
const next = '2026-12-31T12:00:00Z'
const runs = { enabled: true, nextRun: next }

// lesson is an accepted lesson with the counts as the API gives them.
function lesson(verdict, [cases, total], [after, of], over = {}) {
  const unit = over.jobs === null ? 'milestones' : 'issues'
  const rest = cases ? { expected: (cases * of) / total, needed: Math.max(0, Math.ceil((3 * total) / cases) - of) } : {}
  const counts = { unit, before: { cases, total, days: unit === 'issues' ? 30 : 90 }, after: { cases: after, total: of }, ...rest, weeks: [] }
  return { state: 'accepted', verdict, project: 'shop', issue: { iid: 240 }, landedAt: live, liveAt: live, counts, ...over, jobs: over.jobs === null ? undefined : ['unit'] }
}
const weekly = { jobs: null }
const line = (r, p = runs) => {
  const text = resultLine(r, p, now)
  assert.ok(text.startsWith('shop · '), text)
  assert.doesNotMatch(text, /significant|p-value|undefined|NaN/)
  return text.slice('shop · '.length)
}

test('resultBadge: every verdict and state has its own words; only proven ones have a colour', () => {
  const of = (state, verdict) => Object.values(resultBadge({ state, verdict })).join()
  assert.equal(of('accepted', 'gotWorse'), 'Got worse,danger')
  assert.equal(of('accepted', 'helped'), 'Helped,success')
  assert.equal(of('accepted', 'noChange'), 'No clear change,neutral')
  assert.equal(of('accepted', 'tooEarly'), 'Too early,neutral')
  assert.equal(of('accepted', 'notLive'), 'Not live yet,neutral')
  assert.equal(of('accepted'), 'Not live yet,neutral')
  assert.equal(of('dismissed'), 'Dismissed,neutral')
  assert.equal(of('expired'), 'Expired,neutral')
})

test('resultLine: by CI job', () => {
  for (const [r, want] of [
    [lesson('noChange', [37, 475], [2, 49]), 'came back in 2 of 49 issues, about 4 expected'],
    [lesson('gotWorse', [23, 235], [11, 38]), 'came back in 11 of 38 issues, about 4 expected'],
    [lesson('helped', [24, 289], [1, 96]), 'came back in 1 of 96 issues, about 8 expected'],
    [lesson('tooEarly', [14, 474], [0, 50]), 'not seen again in 50 issues, about 52 more needed'],
    [lesson('tooEarly', [38, 261], [3, 20]), 'came back in 3 of 20 issues, about 1 more needed'],
    [lesson('tooEarly', [14, 474], [1, 1]), 'came back in 1 of 1 issue, about 101 more needed'],
    [lesson('tooEarly', [5, 156], [0, 0]), `no issue has started since ${day(live)}`],
  ]) assert.equal(line(r), want)
})

// The verdicts are Judge's (internal/lessons/verdict_test.go).
test('resultLine: 37 of 475 before, and none in 20, 40 and 70 issues since', () => {
  assert.equal(line(lesson('tooEarly', [37, 475], [0, 20])), 'not seen again in 20 issues, about 19 more needed')
  assert.equal(line(lesson('noChange', [37, 475], [0, 40])), 'not seen again in 40 issues, about 3 expected')
  assert.equal(line(lesson('helped', [37, 475], [0, 70])), 'not seen again in 70 issues, about 5 expected')
})

test('resultLine: by the weekly run', () => {
  const first = lesson('tooEarly', [3, 12], [0, 0], weekly)
  const some = lesson('tooEarly', [3, 12], [0, 2], weekly)
  const off = { enabled: false, nextRun: next }
  const due = { enabled: true, nextRun: live }
  for (const [r, p, want] of [
    [lesson('helped', [6, 27], [0, 26], weekly), runs, 'found in 0 of 26 milestones by the weekly runs, about 6 expected'],
    [lesson('noChange', [6, 27], [3, 20], weekly), off, 'found in 3 of 20 milestones by the weekly runs, about 4 expected'],
    [first, runs, `first check in the run on ${day(next)}`],
    [first, due, 'first check in the next run'],
    [first, { enabled: true }, 'first check in the next run'],
    [first, undefined, 'first check in the next run'],
    [first, off, 'not checked yet, lessons are off'],
    [{ ...first, counts: undefined }, runs, `first check in the run on ${day(next)}`],
    [some, runs, `found in 0 of 2 milestones by the weekly runs, about 10 more needed, next check on ${day(next)}`],
    [some, { enabled: true }, 'found in 0 of 2 milestones by the weekly runs, about 10 more needed, next check in the next run'],
    [some, off, 'found in 0 of 2 milestones by the weekly runs, about 10 more needed, lessons are off'],
    [lesson('tooEarly', [3, 12], [1, 1], weekly), off, 'found in 1 of 1 milestone by the weekly runs, about 11 more needed, lessons are off'],
  ]) assert.equal(resultLine(r, p, now), `shop · ${want}`)
})

test('resultLine: without a case before it says so and names no number', () => {
  assert.equal(line(lesson('tooEarly', [0, 235], [0, 20])), 'not seen again in 20 issues, none in the 30 days before')
  assert.equal(line(lesson('tooEarly', [0, 0], [1, 20])), 'came back in 1 of 20 issues, nothing to compare with in the 30 days before')
  assert.equal(line(lesson('gotWorse', [0, 235], [5, 20])), 'came back in 5 of 20 issues, none in the 30 days before')
  assert.equal(line(lesson('tooEarly', [0, 9], [0, 2], weekly)), `found in 0 of 2 milestones by the weekly runs, none in the 90 days before, next check on ${day(next)}`)
})

test('resultLine: a final result needs no more and has no next check', () => {
  const final = { final: true }
  assert.equal(line(lesson('tooEarly', [14, 474], [0, 50], final)), 'not seen again in 50 issues, about 1 expected, too few to tell')
  assert.equal(line(lesson('tooEarly', [14, 474], [0, 10], final)), 'not seen again in 10 issues, fewer than 1 expected, too few to tell')
  assert.equal(line(lesson('tooEarly', [14, 474], [0, 0], final)), `no issue started in time to count since ${day(live)}`)
  assert.equal(line(lesson('tooEarly', [3, 12], [0, 2], { ...weekly, ...final })), 'found in 0 of 2 milestones by the weekly runs, about 1 expected, too few to tell')
  assert.equal(line(lesson('tooEarly', [3, 12], [0, 0], { ...weekly, ...final })), 'no milestone was checked in time to count')
  assert.equal(line(lesson('helped', [24, 289], [1, 96], final)), 'came back in 1 of 96 issues, about 8 expected')
})

test('resultLine: not live, dismissed and expired', () => {
  const waiting = lesson('notLive', [6, 50], [0, 0], { liveAt: undefined })
  assert.equal(line(waiting), `merged on ${day(live)}, starts with the next operator release`)
  assert.equal(line({ ...waiting, landedAt: undefined }), 'its issue #240 is open')
  assert.equal(line({ ...waiting, landedAt: undefined, issue: undefined }), 'its issue is not recorded yet')
  const dismissed = { state: 'dismissed', project: 'shop', decidedBy: 'ada', decidedAt: '2025-12-20T12:00:00Z' }
  assert.equal(line(dismissed), `dismissed by ada on ${day(dismissed.decidedAt, 'numeric')}`)
  assert.equal(line({ ...dismissed, reason: 'the queue\u202e squashes' }), `dismissed by ada on ${day(dismissed.decidedAt, 'numeric')}: the queue\\u{202E} squashes`)
  assert.equal(line({ state: 'expired', project: 'shop', decidedAt: live }), 'nobody decided within 30 days')
})

test('resultShares: before and after, … without a count after', () => {
  assert.equal(resultShares(lesson('noChange', [37, 475], [2, 49])), '7.8% → 4.1%')
  assert.equal(resultShares(lesson('helped', [37, 475], [0, 70])), '7.8% → 0%')
  assert.equal(resultShares(lesson('tooEarly', [14, 474], [1, 1])), '3.0% → 100%')
  assert.equal(resultShares(lesson('tooEarly', [5, 156], [0, 0])), '3.2% → …')
  assert.equal(resultShares(lesson('tooEarly', [0, 0], [0, 4])), 'no data → 0%')
  assert.equal(resultShares({ state: 'accepted' }), null)
  assert.equal(resultShares({ ...lesson('noChange', [9, 140], [0, 0]), state: 'dismissed' }), null)
  assert.equal(resultShares({ state: 'expired' }), null)
})

test('resultSummary: none, one and many, and with more pages', () => {
  const row = { w: { state: 'accepted', verdict: 'gotWorse' }, h: { state: 'accepted', verdict: 'helped' }, t: { state: 'accepted', verdict: 'tooEarly' }, d: { state: 'dismissed' } }
  const how = ' Each row counts how often its problem came back.'
  for (const [rows, more, want] of [
    ['whhtd', false, `2 lessons helped, 1 got worse.${how}`],
    ['ht', false, `1 lesson helped.${how}`],
    ['wt', false, `1 lesson got worse, none is proven to help yet.${how}`],
    ['wwd', false, `2 lessons got worse, none is proven to help yet.${how}`],
    ['ttd', false, `No lesson here is proven to help yet.${how}`],
    ['dd', false, 'No lesson here is proven to help yet: none was accepted.'],
    // The next page can only add to the verdict the loaded rows end with.
    ['wht', true, `1 lesson helped, 1 got worse.${how}`],
    ['whh', true, `At least 2 lessons helped, 1 got worse.${how}`],
    ['ww', true, `At least 2 lessons got worse.${how}`],
    ['tt', true, `No lesson here is proven to help yet.${how}`],
  ]) assert.equal(resultSummary([...rows].map((c) => row[c]), more), want, rows)
})

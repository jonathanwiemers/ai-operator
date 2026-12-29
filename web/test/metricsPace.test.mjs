// Tests of src/metricsPace.ts and src/metricsTiles.ts: npm test (node --test,
// no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { sparkPoints } from '../src/chartData.ts'
import { lessIsBetter, noPaceTitle, openBucketNote, paceChart, paceRows, paceSummary, paceTiles, partialNote, periodBefore, unmeasuredNote } from '../src/metricsPace.ts'
import { costTile, findingsTile, fixesTile, issuesTile, neededTile, paceTile, perMilestoneTile, pilotTile } from '../src/metricsTiles.ts'

const none = { milestones: 0, lines: 0, elapsedMinPer100: 0, medianElapsedSec: 0, agentMilestones: 0, agentMinPer100: 0, medianAgentSec: 0 }
const some = { milestones: 4, lines: 8000, elapsedMinPer100: 17, medianElapsedSec: 10800, agentMilestones: 3, agentMinPer100: 6.94, medianAgentSec: 4500 }
const milestone = { namespace: 'team-a', project: 'shop', iid: 7, title: 'Cart', finishedAt: '2026-11-09T08:00:00Z', issues: 3, lines: 1200, elapsedSec: 10800, elapsedMinPer100: 15, agentSec: 3600 }
const pace = {
  range: '30d', from: '2026-11-02', to: '2026-11-19', bucket: 'week', tz: 'UTC', unmeasured: 0, partial: 0,
  buckets: [{ bucket: '2026-11-02', figures: some }, { bucket: '2026-11-09', figures: none }, { bucket: '2026-11-16', figures: { ...some, milestones: 1, agentMilestones: 0 } }],
  totals: some, previous: { ...some, elapsedMinPer100: 14.3, medianElapsedSec: 15120, agentMinPer100: 6.9, milestones: 2 },
  milestones: [milestone],
}

test('paceChart: no point without a finished milestone or without calls, per 100 lines and per milestone', () => {
  const per100 = paceChart(pace, 'per100', 'en-US')
  assert.deepEqual(per100.series.map((s) => s.values), [[17, null, 17], [6.94, null, null]])
  assert.deepEqual(per100.series.map((s) => s.total), [17, 6.94])
  assert.deepEqual(per100.notes, ['4 finished milestones', '', '1 finished milestone'])
  assert.deepEqual(paceChart(pace, 'milestone').series.map((s) => s.values), [[3, null, 3], [1.25, null, null]])
})

test('paceSummary names both figures, or that there are none', () => {
  assert.match(paceSummary(pace, 'per100'), /by week: 17 min elapsed over the whole range, 6\.9 min of agents working/)
  assert.match(paceSummary({ ...pace, totals: none }, 'milestone'), /^No data for Median time per milestone, by week/)
  assert.doesNotMatch(paceSummary({ ...pace, totals: { ...some, agentMilestones: 0 } }, 'per100'), /agents/)
})

test('openBucketNote: a week or month that is not over', () => {
  assert.equal(openBucketNote(pace), 'The last week is not complete.')
  assert.equal(openBucketNote({ ...pace, to: '2026-11-22' }), '')
  assert.equal(openBucketNote({ ...pace, bucket: 'day' }), '')
  const month = { bucket: 'month', buckets: [{ bucket: '2026-12-01', figures: none }] }
  assert.equal(openBucketNote({ ...month, to: '2026-12-30' }), 'The last month is not complete.')
  assert.equal(openBucketNote({ ...month, to: '2026-12-31' }), '')
})

test('unmeasuredNote and periodBefore', () => {
  assert.equal(unmeasuredNote(0), '')
  assert.deepEqual([partialNote(0), partialNote(1).slice(0, 38)], ['', '1 milestone with partly counted lines: '.slice(0, 38)])
  assert.match(unmeasuredNote(1), /^1 finished milestone without .* is not/)
  assert.match(unmeasuredNote(2), /^2 finished milestones without .* are not/)
  assert.equal(periodBefore({ from: '2026-11-30', to: '2026-12-29' }), 'the 30 days before')
  assert.equal(periodBefore({ from: '2026-11-30', to: '2026-11-30' }), 'the day before')
})

test('lessIsBetter: up when lower, down when higher, neutral within 5 % or without a figure', () => {
  const tone = (a, b) => lessIsBetter(a, b, String, 'x').tone
  assert.deepEqual([tone(5, 10), tone(15, 10), tone(10.4, 10), tone(null, 10), tone(5, null), tone(5, 0)], ['up', 'down', 'neutral', 'neutral', 'neutral', 'neutral'])
  assert.equal(lessIsBetter(5, null, String, 'the day before').text, 'none in the day before')
})

test('paceTiles: the figures with the period before, a dash without a milestone', () => {
  const tiles = paceTiles(pace)
  assert.deepEqual(tiles.map((t) => t.value), ['17 min', '6.9 min', '3 h', '4'])
  assert.deepEqual(tiles.map((t) => t.before.tone), ['down', 'neutral', 'up', 'neutral'])
  assert.equal(tiles[0].before.text, '14 min in the 18 days before')
  assert.deepEqual(paceTiles({ ...pace, totals: none }).map((t) => t.value), ['—', '—', '—', '0'])
  assert.deepEqual([...new Set(paceTiles({ ...pace, previous: undefined }).map((t) => t.before.text))], ['no history for the 18 days before'])
})

test('paceRows: a milestone with its link, and a dash without calls', () => {
  const [row] = paceRows(pace)
  assert.deepEqual([row.title, row.project, row.lines, row.elapsed, row.agents, row.per100], ['%7 Cart', 'team-a/shop', '1,200', '3h', '1h', '15 min'])
  assert.deepEqual(row.to, { name: 'stream-milestone', params: { namespace: 'team-a', name: 'shop', iid: '7' } })
  assert.equal(paceRows({ ...pace, milestones: [{ ...milestone, agentSec: undefined }] })[0].agents, '—')
})

test('sparkPoints: from 0 to the largest value, gaps skipped, none with one value', () => {
  assert.equal(sparkPoints([0, 5, 10]), '0,23 50,12 100,1')
  assert.equal(sparkPoints([10, null, 5]), '0,1 100,12')
  assert.equal(sparkPoints([0, 0]), '0,23 100,23')
  assert.equal(sparkPoints([null, 5]), '')
  assert.equal(sparkPoints([]), '')
})

const usd = (costUSD, costKnown = true) => ({ calls: 1, costUSD, costKnown, unknownCalls: 0 })
const dates = { from: '2026-11-01', to: '2026-11-30', earliest: '2026-10-02' }

test('costTile: less is better, more is only more', () => {
  const v = { ...dates, buckets: ['a', 'b'], series: [{ bucket: 'b', totals: usd('3.00') }, { bucket: 'b', totals: usd('4.00') }], totals: usd('7.00'), previous: usd('10.00') }
  assert.deepEqual(costTile(v).before, { text: '30% less than the 30 days before', tone: 'up' })
  assert.deepEqual(costTile(v).spark, [0, 7])
  assert.deepEqual(costTile({ ...v, previous: usd('5.00') }).before, { text: '40% more than the 30 days before', tone: 'neutral' })
  assert.equal(costTile({ ...v, previous: usd('7.00') }).before.text, 'the same as the 30 days before')
  assert.equal(costTile({ ...v, previous: usd('0.00', false) }).before.text, 'no known cost in the 30 days before')
})

// The history keeps a year: the year before is gone, not 0.
test('the tiles compare with nothing where the history does not reach back', () => {
  const gone = { text: 'no history for the 30 days before', tone: 'neutral' }
  const flow = { ...dates, buckets: [], totals: { mergedIssues: 12, fixCallsPerIssue: 1, reviewCallsPerIssue: 1 } }
  const cost = { ...dates, earliest: '2026-10-03', buckets: [], series: [], totals: usd('7.00'), previous: usd('1.00') }
  const tiles = [costTile(cost), issuesTile(flow), fixesTile(flow), neededTile({ ...dates, owner: 7, buckets: [] })]
  assert.deepEqual(tiles.map((t) => t.before), [gone, gone, gone, gone])
})

test('noPaceTitle: nothing finished, or nothing that was measured', () => {
  assert.equal(noPaceTitle({ unmeasured: 0 }), 'No milestone finished in this range.')
  assert.match(noPaceTitle({ unmeasured: 3 }), /^No finished milestone with measured lines/)
})

test('paceTile and the flow tiles', () => {
  assert.deepEqual(paceTile(pace).spark, [17, null, 17])
  const totals = { mergedIssues: 12, wallIssues: 12, medianWallSec: 3600, fixCallsPerIssue: 1.25, reviewCallsPerIssue: 2 }
  const flow = { ...dates, buckets: [{ merged: 5 }, { merged: 7 }], totals, previous: { ...totals, mergedIssues: 0 } }
  assert.deepEqual([issuesTile(flow).value, issuesTile(flow).before.text, issuesTile(flow).spark], ['12', '0 in the 30 days before', [5, 7]])
  assert.equal(issuesTile({ ...flow, totals: { ...totals, wallIssues: 0 } }).sub, undefined)
  assert.match(fixesTile(flow).before.text, /^— in/)
})

test('the case tiles: fewer is better; a milestone figure only with a merge', () => {
  const v = {
    ...dates, owner: 4, ownerInMilestones: 3, mergedMilestones: 2, ownerPerMilestone: 1.5, previous: { owner: 6 },
    buckets: [{ owner: 1, pilot: 2, operator: 0 }, { owner: 3, pilot: 1, operator: 5 }],
  }
  assert.deepEqual(neededTile(v).before, { text: '6 in the 30 days before', tone: 'up' })
  assert.equal(neededTile({ ...v, owner: 7 }).before.tone, 'down')
  assert.deepEqual(perMilestoneTile(v), { value: '1.5', sub: '3 cases in 2 milestones with a merge' })
  assert.equal(perMilestoneTile({ ...v, ownerPerMilestone: undefined }).value, '—')
  assert.deepEqual(pilotTile(v), { value: '3 cases', sub: 'The operator handled 5' })
})

test('findingsTile: the three most severe severities over all projects', () => {
  const count = (severity, n) => ({ project: 'a/b', reviewer: 'code', severity, count: n })
  assert.equal(findingsTile({ total: 10, counts: [count('blocker', 1), count('blocker', 2), count('major', 3), count('', 1), count('minor', 2), count('nit', 1)] }).sub, '3 blocker, 3 major, 2 minor')
  assert.deepEqual(findingsTile({ total: 0, counts: [] }), { value: '0', sub: undefined })
})

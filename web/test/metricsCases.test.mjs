// Tests of src/metricsCases.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { caseCauseRows, caseKindLabel, caseKindRows, casesChart, caseTiles, hasCases } from '../src/metricsCases.ts'

const view = {
  range: '7d', from: '2026-11-09', to: '2026-11-10', bucket: 'day', tz: 'UTC',
  owner: 4, ownerInMilestones: 3, mergedMilestones: 2, ownerPerMilestone: 1.5,
  buckets: [
    { bucket: '2026-11-09', owner: 3, pilot: 1, operator: 0 },
    { bucket: '2026-11-10', owner: 1, pilot: 2, operator: 0 },
  ],
  kinds: [{ kind: 'ciRed', closed: 3, pilot: 1, pilotShare: 1 / 3 }, { kind: 'blocked', closed: 1, pilot: 0, pilotShare: 0 }],
  causes: [
    { kind: 'ciRed', cause: 'CI is red: lint', count: 2, milestones: 2 },
    { kind: 'ciRed', cause: ' ', count: 1, milestones: 0 },
  ],
}
const empty = { ...view, owner: 0, ownerInMilestones: 0, mergedMilestones: 0, ownerPerMilestone: undefined, buckets: view.buckets.map((b) => ({ ...b, owner: 0, pilot: 0 })), kinds: [], causes: [] }

test('caseKindLabel: the pause card\'s labels, blocked and stalled, else the kind', () => {
  assert.deepEqual(['ciRed', 'blocked', 'stalled', 'new'].map(caseKindLabel), ['CI is red', 'The issue is blocked', 'The run is stalled', 'new'])
})

test('caseTiles: one decimal per milestone, a dash without a milestone', () => {
  assert.deepEqual(caseTiles(view).map((t) => [t.id, t.value, t.sub]), [['owner', '4', undefined], ['perMilestone', '1.5', '3 cases in 2 milestones with a merge']])
  assert.equal(caseTiles({ ...view, ownerPerMilestone: 2 / 3 })[1].value, '0.7')
  assert.equal(caseTiles({ ...view, ownerPerMilestone: 0 })[1].value, '0.0')
  assert.equal(caseTiles(empty)[1].value, '—')
})

test('casesChart: owner, pilot and operator per bucket, a handler without cases too', () => {
  const c = casesChart(view, 'en-US')
  assert.equal(c.labels.length, 2)
  assert.deepEqual(c.series.map((s) => [s.label, s.values, s.total]), [['Owner', [3, 1], 4], ['Pilot', [1, 2], 3], ['Operator', [0, 0], 0]])
  assert.equal(new Set(c.series.map((s) => s.token)).size, 3)
})

test('rows: the share in percent; causes with equal text keep distinct ids', () => {
  assert.deepEqual(caseKindRows(view).map((r) => [r.label, r.closed, r.pilot, r.share]), [['CI is red', 3, 1, '33.3%'], ['The issue is blocked', 1, 0, '0%']])
  const rows = caseCauseRows(view)
  assert.deepEqual(rows.map((r) => r.cause), ['CI is red: lint', '—'])
  assert.equal(new Set(rows.map((r) => r.id)).size, 2)
})

test('hasCases: a handled or a closed case, also when no owner was needed', () => {
  assert.equal(hasCases(view), true)
  assert.equal(hasCases(empty), false)
  assert.equal(hasCases({ ...empty, buckets: [{ bucket: '2026-11-09', owner: 0, pilot: 1, operator: 0 }] }), true)
  assert.equal(hasCases({ ...empty, kinds: view.kinds }), true)
})

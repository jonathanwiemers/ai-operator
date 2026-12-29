// Tests of src/metricsTabs.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseCostFilters } from '../src/costs.ts'
import { metricsQuery, metricsSections, metricsTab, metricsTabs, tabFilters } from '../src/metricsTabs.ts'

test('metricsTab: ?tab=, else the tab of the section in the hash, else Overview', () => {
  assert.equal(metricsTab({}), 'overview')
  assert.equal(metricsTab({ tab: 'speed' }), 'speed')
  assert.equal(metricsTab({ tab: 'speed' }, '#costs-top'), 'speed')
  assert.equal(metricsTab({ tab: 'nope' }), 'overview')
  assert.equal(metricsTab({ tab: ['speed', 'cost'] }), 'overview')
  assert.equal(metricsTab({}, '#metrics-pauses'), 'speed')
  assert.equal(metricsTab({ project: 'a/b' }, '#costs-budgets'), 'overview')
})

test('metricsTab: an old link with a grouping, kind or engine opens Cost', () => {
  for (const q of [{ group: 'kind' }, { kind: 'review' }, { engine: 'claude' }]) assert.equal(metricsTab(q), 'cost')
  assert.equal(metricsTab({ range: '7d', project: 'a/b' }), 'overview')
})

test('metricsQuery opens its tab again and keeps the filters', () => {
  for (const q of [{}, { range: '7d', project: 'a/b' }, { group: 'kind', engine: 'claude' }]) {
    for (const { id } of metricsTabs) {
      const query = metricsQuery(parseCostFilters(q), id)
      assert.equal(metricsTab(query), id)
      assert.deepEqual({ ...query, tab: undefined }, { ...q, tab: undefined })
    }
  }
  assert.deepEqual(metricsQuery(parseCostFilters({}), 'overview'), {})
  assert.deepEqual(metricsQuery(parseCostFilters({}), 'cost'), { tab: 'cost' })
})

test('tabFilters: the grouping, kind and engine apply to Cost only', () => {
  const f = parseCostFilters({ range: '7d', project: 'a/b', group: 'kind', kind: 'review', engine: 'claude' })
  assert.deepEqual(tabFilters(f, 'cost'), f)
  const { group, kind, engine } = tabFilters(f, 'speed')
  assert.deepEqual([group, kind, engine], ['project', undefined, undefined])
  assert.deepEqual(tabFilters(f, 'overview').project, 'a/b')
})

test('every section has its own anchor and every tab a section', () => {
  assert.equal(new Set(metricsSections.map((s) => s.id)).size, metricsSections.length)
  for (const { id } of metricsTabs) assert.ok(metricsSections.some((s) => s.tab === id))
})

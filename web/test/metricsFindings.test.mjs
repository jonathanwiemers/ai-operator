// Tests of src/metricsFindings.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { findingColumns, findingKey, titleColumns } from '../src/metricsFindings.ts'

const keys = (cs) => cs.map((c) => c.key)

test('findingColumns: the project column only without a project filter', () => {
  assert.deepEqual(keys(findingColumns()), ['project', 'reviewer', 'severity', 'count'])
  assert.deepEqual(keys(findingColumns('team-a/shop')), ['reviewer', 'severity', 'count'])
})

test('titleColumns: title, count and milestones, the figures numeric', () => {
  assert.deepEqual(titleColumns.map((c) => [c.key, !!c.numeric]), [['title', false], ['count', true], ['milestones', true]])
})

test('findingKey tells project, reviewer and severity apart', () => {
  const r = { project: 'team-a/shop', reviewer: 'bugbot', severity: 'major', count: 4 }
  const ks = [r, { ...r, severity: 'minor' }, { ...r, reviewer: 'security' }, { ...r, project: 'team-b/shop' }].map(findingKey)
  assert.equal(new Set(ks).size, 4)
})

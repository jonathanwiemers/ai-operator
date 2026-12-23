// Tests of src/metricsVersions.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { per100Label } from '../src/metrics.ts'
import { perIssue } from '../src/metricsFlow.ts'
import { versionIssues, versionKey, versionTables } from '../src/metricsVersions.ts'

const row = {
  project: 'team-a/shop', role: 'implement', version: '3f9a1c07be42',
  firstSeen: '2026-11-01T08:00:00Z', lastSeen: '2026-11-09T08:00:00Z',
  issues: 8, mergedIssues: 6, reviewCallsPerIssue: 1.5, blockingPerIssue: 0.25, fixCallsPerIssue: 0.5,
  mergedLines: 1200, costUSD: 60, costPer100Lines: 5, low: false,
}
const guide = { ...row, role: undefined, version: 'a81d5e90c6f3' }
const keys = (t) => t.columns.map((c) => c.key)
const figures = ['version', 'firstSeen', 'lastSeen', 'issues', 'reviews', 'blocking', 'fixes', 'per100']

test('versionTables: prompts by project and role, guides by project', () => {
  const [prompts, guides] = versionTables({ prompts: [row], guides: [guide] })
  assert.equal(prompts.title, 'Prompt versions')
  assert.deepEqual(keys(prompts), ['project', 'role', ...figures])
  assert.deepEqual(prompts.rows, [row])
  assert.equal(guides.title, 'Guide versions')
  assert.deepEqual(keys(guides), ['project', ...figures])
  assert.deepEqual(guides.rows, [guide])
})

test('versionTables leaves out the project column with a project filter', () => {
  const [prompts, guides] = versionTables({ prompts: [row], guides: [guide] }, 'team-a/shop')
  assert.deepEqual(keys(prompts), ['role', ...figures])
  assert.deepEqual(keys(guides), figures)
})

test('versionTables keeps both tables without data', () => {
  assert.deepEqual(versionTables({ prompts: [], guides: [] }).map((t) => t.rows), [[], []])
})

test('versionKey tells roles and projects with the same version apart', () => {
  const ks = [row, { ...row, role: 'review' }, { ...row, project: 'team-b/shop' }, guide].map(versionKey)
  assert.equal(new Set(ks).size, 4)
})

test('the labels of a version, and — for missing figures', () => {
  assert.equal(versionIssues(row), '8 · 6 merged')
  assert.equal(perIssue(row.reviewCallsPerIssue, row.issues), '1.5')
  assert.equal(per100Label(row), '$5.00')
  assert.equal(perIssue(0, 0), '—')
  assert.equal(per100Label({ ...row, mergedLines: 0, costPer100Lines: 0 }), '—')
})

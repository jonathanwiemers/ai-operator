// Tests of src/metricsVersions.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { per100Label } from '../src/metrics.ts'
import { perIssue } from '../src/metricsFlow.ts'
import { versionIssues, versionKey, versionProjects, versionTables } from '../src/metricsVersions.ts'

const row = {
  project: 'team-a/shop', role: 'implement', version: '3f9a1c07be42',
  firstSeen: '2026-11-01T08:00:00Z', lastSeen: '2026-11-09T08:00:00Z',
  issues: 8, mergedIssues: 6, reviewCallsPerIssue: 1.5, blockingPerIssue: 0.25, fixCallsPerIssue: 0.5,
  mergedLines: 1200, costUSD: 60, costPer100Lines: 5, low: false,
}
const guide = { ...row, role: undefined, version: 'a81d5e90c6f3' }
const keys = (t) => t.columns.map((c) => c.key)
const figures = ['version', 'firstSeen', 'lastSeen', 'issues', 'reviews', 'blocking', 'fixes', 'per100']

test('versionTables: the prompts by role and the guides of one project', () => {
  const other = { ...row, project: 'team-b/shop' }
  const [prompts, guides] = versionTables({ prompts: [other, row], guides: [guide, { ...guide, project: 'team-b/shop' }] }, 'team-a/shop')
  assert.equal(prompts.title, 'Prompt versions')
  assert.deepEqual(keys(prompts), ['role', ...figures])
  assert.deepEqual(prompts.rows, [row])
  assert.equal(guides.title, 'Guide versions')
  assert.deepEqual(keys(guides), figures)
  assert.deepEqual(guides.rows, [guide])
})

test('versionTables keeps both tables without data', () => {
  assert.deepEqual(versionTables({ prompts: [], guides: [] }, 'team-a/shop').map((t) => t.rows), [[], []])
})

test('versionProjects: each once, the newest version first', () => {
  const newer = { ...guide, project: 'team-b/shop', firstSeen: '2026-11-05T08:00:00Z' }
  assert.deepEqual(versionProjects({ prompts: [row], guides: [guide, newer] }), ['team-b/shop', 'team-a/shop'])
  assert.deepEqual(versionProjects({ prompts: [], guides: [] }), [])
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

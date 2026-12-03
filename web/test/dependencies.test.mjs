// Tests of src/dependencies.ts (the Dependencies page and tab): npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { bumpURL, checkNow, ciLook, dependenciesMeta, filterRows, sortRows, verdictBadge, verdictItems } from '../src/dependencies.ts'

const row = (mr, over = {}) => ({ mr, namespace: 'team-a', project: 'shop', projectPath: 'a/shop', state: 'assessed', ...over })
const rows = [
  row(1, { verdict: 'harmless', assessedAt: '2026-12-03T10:00:00Z' }),
  row(2, { verdict: 'risky', assessedAt: '2026-12-03T09:00:00Z', reason: 'major API change' }),
  row(3, { state: 'pending', headSeenAt: '2026-12-03T11:00:00Z' }),
  row(4, { verdict: 'sameBehaviour', assessedAt: '2026-12-03T08:00:00Z', project: 'bloop' }),
  row(5, { state: 'notAssessed', reason: 'budget spent', assessedAt: '2026-12-03T10:30:00Z', project: 'bloop' }),
  row(6, { verdict: 'notSensible', assessedAt: '2026-12-03T07:00:00Z' }),
  row(7, { verdict: 'risky', assessedAt: '2026-12-03T12:00:00Z', project: 'bloop' }),
  row(8, { state: 'assessing', headSeenAt: '2026-12-02T11:00:00Z' }),
]

test('sortRows: by verdict group, newest first within each', () => {
  assert.deepEqual(sortRows(rows).map((r) => r.mr), [7, 2, 6, 3, 5, 8, 4, 1])
  assert.deepEqual(rows.map((r) => r.mr), [1, 2, 3, 4, 5, 6, 7, 8], 'the input stays as it was')
})

test('filterRows: by project and by verdict', () => {
  assert.deepEqual(filterRows(rows, 'team-a/bloop', null).map((r) => r.mr), [4, 5, 7])
  assert.deepEqual(filterRows(rows, null, 'risky').map((r) => r.mr), [2, 7])
  assert.deepEqual(filterRows(rows, null, 'notAssessed').map((r) => r.mr), [3, 5, 8])
  assert.deepEqual(filterRows(rows, 'team-a/shop', 'risky').map((r) => r.mr), [2])
  assert.equal(filterRows(rows, null, null).length, rows.length)
  assert.deepEqual(verdictItems.map((i) => i.value), ['all', 'risky', 'notSensible', 'notAssessed', 'sameBehaviour', 'harmless'])
})

test('verdictBadge: labels, tones and the reason as hint', () => {
  const look = (r) => [verdictBadge(r).label, verdictBadge(r).tone, verdictBadge(r).hint]
  assert.deepEqual(look(rows[1]), ['Risky', 'warning', 'major API change'])
  assert.deepEqual(look(rows[5]), ["Doesn't make sense", 'warning', undefined])
  assert.deepEqual(look(rows[3]), ['Same behaviour', 'info', undefined])
  assert.deepEqual(look(rows[0]), ['Harmless', 'success', undefined])
  assert.deepEqual(look(rows[4]), ['Not assessed', 'neutral', 'budget spent'])
  assert.deepEqual(look(rows[2]), ['Pending', 'neutral', undefined])
  assert.deepEqual(look(rows[7]), ['Assessing', 'neutral', undefined])
})

test('ciLook: the pipeline status in a tone', () => {
  assert.deepEqual(ciLook('success'), { label: 'success', tone: 'success' })
  assert.deepEqual(ciLook('failed'), { label: 'failed', tone: 'danger' })
  assert.deepEqual(ciLook('running'), { label: 'running', tone: 'progress' })
  assert.deepEqual(ciLook(''), { label: 'none', tone: 'muted' })
})

test('dependenciesMeta: open, risky and the newest check', () => {
  const now = Date.parse('2026-12-03T12:05:00Z')
  const projects = [
    { namespace: 'team-a', name: 'bloop', ownerSubjects: [], checkNow: false, lastCheck: '2026-12-03T11:00:00Z' },
    { namespace: 'team-a', name: 'shop', ownerSubjects: [], checkNow: false, lastCheck: '2026-12-03T12:00:00Z' },
  ]
  assert.equal(dependenciesMeta(rows, projects, now), '8 open · 2 risky · checked 5 minutes ago')
  assert.equal(dependenciesMeta([], [{ namespace: 'a', name: 'b', ownerSubjects: [], checkNow: false }], now), '0 open · 0 risky · not checked yet')
})

test('checkNow: one picked project the caller may check, else who may act', () => {
  const projects = [
    { namespace: 'team-a', name: 'bloop', ownerSubjects: ['ada', 'bob'], checkNow: false },
    { namespace: 'team-a', name: 'shop', ownerSubjects: ['ada'], checkNow: true },
    { namespace: 'team-a', name: 'lone', ownerSubjects: [], checkNow: false },
  ]
  assert.deepEqual(checkNow(projects, null), { enabled: false, hint: 'Pick one project to check it now.' })
  assert.equal(checkNow(projects, 'team-a/shop').enabled, true)
  assert.deepEqual(checkNow(projects, 'team-a/bloop'), { enabled: false, hint: "Only the project's owners may check now: ada, bob." })
  assert.match(checkNow(projects, 'team-a/lone').hint, /no owners set \(looseIssues\.ownerSubjects\)/)
})

test('bumpURL: the extra bump MR in the same project', () => {
  assert.equal(bumpURL('https://gitlab.com/a/shop/-/merge_requests/45', 46), 'https://gitlab.com/a/shop/-/merge_requests/46')
  assert.equal(bumpURL('https://gitlab.com/a/shop/-/merge_requests/45', undefined), undefined)
  assert.equal(bumpURL('https://gitlab.com/a/shop', 46), undefined)
})

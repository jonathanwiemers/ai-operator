// Tests of src/dependencies.ts (the Dependencies page and tab): npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { assessedStale, bumpURL, checkNow, ciLook, dependenciesMeta, filterRows, noteURL, queueNote, rowActions, sortRows, stateLabel, verdictBadge, verdictItems } from '../src/dependencies.ts'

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

test('stateLabel: each handover with its label, link and hint', () => {
  const url = 'https://gitlab.example.com/a/shop/-/merge_requests/45'
  assert.deepEqual(stateLabel({ handover: 'queued', issue: 7, acceptedBy: 'jo', webURL: url }), {
    label: 'Queued',
    tone: 'progress',
    link: { text: '#7', href: 'https://gitlab.example.com/a/shop/-/issues/7' },
    hint: 'Go ahead by jo',
  })
  assert.deepEqual(stateLabel({ handover: 'merged', landedMR: 50, webURL: url }), {
    label: 'Merged',
    tone: 'success',
    link: { text: '!50', href: 'https://gitlab.example.com/a/shop/-/merge_requests/50' },
  })
  assert.deepEqual(stateLabel({ handover: 'waiting', waitingReason: 'the fix is bigger than 300 lines' }), {
    label: 'Waiting for you',
    tone: 'warning',
    hint: 'the fix is bigger than 300 lines',
  })
  assert.deepEqual(stateLabel({ handover: 'closed', closedBy: 'jo' }), { label: 'Closed', tone: 'muted', hint: 'Closed by jo' })
  assert.deepEqual(stateLabel({ handover: 'superseded', landedMR: 50 }), { label: 'Superseded', tone: 'muted', link: { text: '!50', href: undefined } })
  assert.equal(stateLabel({ handover: 'queued' }).link, undefined, 'no issue yet: no link')
  assert.deepEqual(stateLabel({ waitingReason: 'Fixing and merging needs the loose issues queue' }), {
    label: 'Not handed over',
    tone: 'neutral',
    hint: 'Fixing and merging needs the loose issues queue',
  })
  assert.deepEqual(stateLabel({}), { label: '—', tone: 'muted' })
})

test('rowActions: only for owners and open rows; Go ahead hidden once handed over, disabled with the queue off', () => {
  const owner = { canAct: true, needsQueue: false }
  assert.equal(rowActions({ state: 'assessed', handover: 'waiting' }, { canAct: false, needsQueue: false }), null)
  assert.equal(rowActions({ state: 'assessed', handover: 'waiting' }, undefined), null)
  assert.deepEqual(rowActions({ state: 'assessed', handover: 'waiting' }, owner), { go: { disabled: false }, close: true, plan: false })
  assert.deepEqual(rowActions({ state: 'pending' }, owner), { go: { disabled: false }, close: true, plan: false })
  assert.deepEqual(rowActions({ state: 'assessed', handover: 'waiting', issue: 7 }, owner), { go: null, close: true, plan: false })
  for (const handover of ['queued', 'merged', 'closed', 'superseded']) assert.equal(rowActions({ state: 'assessed', handover }, owner), null, handover)
  assert.equal(rowActions({ state: 'left', handover: 'waiting' }, owner), null)
  assert.deepEqual(rowActions({ state: 'assessed' }, { canAct: true, needsQueue: true }), {
    go: { disabled: true, hint: 'Fixing and merging needs the loose issues queue' },
    close: true,
    plan: false,
  })
})

test('queueNote: the projects with the queue off, none on a tab', () => {
  const ps = [
    { namespace: 'a', name: 'shop', needsQueue: true },
    { namespace: 'a', name: 'bloop', needsQueue: false },
  ]
  assert.equal(queueNote(ps, null), 'Fixing and merging needs the loose issues queue: shop.')
  assert.equal(queueNote(ps, 'a/shop'), 'Fixing and merging needs the loose issues queue.')
  assert.equal(queueNote(ps, 'a/bloop'), null)
})

test('rowActions: Plan a milestone for who may plan, on assessed rows without a queue fix', () => {
  const planner = { canAct: false, canPlan: true, needsQueue: false }
  const both = { canAct: true, canPlan: true, needsQueue: false }
  assert.deepEqual(rowActions({ state: 'assessed', verdict: 'risky' }, planner), { go: null, close: false, plan: true }, 'canPlan without canAct')
  assert.equal(rowActions({ state: 'assessed', verdict: 'risky' }, both).plan, true)
  assert.equal(rowActions({ state: 'assessed', verdict: 'notSensible' }, both).plan, true)
  assert.equal(rowActions({ state: 'assessed', verdict: 'harmless', handover: 'waiting' }, both).plan, true, 'held by the queue')
  assert.equal(rowActions({ state: 'assessed', verdict: 'risky' }, { canAct: true, canPlan: false, needsQueue: false }).plan, false)
  assert.equal(rowActions({ state: 'pending' }, both).plan, false, 'not assessed yet')
  assert.equal(rowActions({ state: 'notAssessed' }, both).plan, false)
  assert.equal(rowActions({ state: 'assessed', handover: 'waiting', issue: 7 }, both).plan, false, 'queue issue')
  assert.equal(rowActions({ state: 'assessed', handover: 'waiting', handedOver: { headSHA: 'abc' } }, both).plan, false, 'handed over')
  for (const handover of ['queued', 'merged', 'closed', 'superseded', 'planned']) assert.equal(rowActions({ state: 'assessed', handover }, planner), null, handover)
  assert.equal(rowActions({ state: 'assessed' }, { canAct: false, canPlan: false, needsQueue: false }), null)
})

test('stateLabel: planned links the plan, then the milestone; merged through a milestone shows it', () => {
  const url = 'https://gitlab.example.com/a/shop/-/merge_requests/45'
  const base = { namespace: 'team-a', project: 'shop', webURL: url }
  assert.deepEqual(stateLabel({ ...base, handover: 'planned', plan: 'plan-x1' }), {
    label: 'Planned',
    tone: 'progress',
    link: { text: 'plan', to: { name: 'plans', params: { namespace: 'team-a', name: 'shop', plan: 'plan-x1' } } },
  })
  assert.deepEqual(stateLabel({ ...base, handover: 'planned', plan: 'plan-x1', milestone: 12 }), {
    label: 'Planned',
    tone: 'progress',
    link: { text: '%12', href: 'https://gitlab.example.com/a/shop/-/milestones/12' },
  })
  assert.deepEqual(stateLabel({ ...base, handover: 'merged', milestone: 12 }), {
    label: 'Merged',
    tone: 'success',
    link: { text: '%12', href: 'https://gitlab.example.com/a/shop/-/milestones/12' },
  })
  assert.equal(stateLabel({ handover: 'planned' }).link, undefined, 'no plan name: no link')
})

test('stateLabel: a left entry without a handover is Left; a handover still shows', () => {
  assert.deepEqual(stateLabel({ state: 'left' }), { label: 'Left', tone: 'muted', hint: 'no longer open on GitLab' })
  assert.equal(stateLabel({ state: 'left', handover: 'merged', landedMR: 50 }).label, 'Merged')
  assert.deepEqual(stateLabel({ state: 'left', handover: 'waiting', waitingReason: 'Major version.' }), { label: 'Left', tone: 'muted', hint: 'no longer open on GitLab' }, 'nobody has to act any more')
  assert.equal(stateLabel({ state: 'left', handover: 'waiting', issue: 7 }).label, 'Waiting for you', 'its queue issue is not finished yet')
})

test('stateLabel: how a finished update ended', () => {
  const url = 'https://gitlab.example.com/a/shop/-/merge_requests/45'
  const base = { namespace: 'a', project: 'shop', mr: 45, state: 'left', webURL: url }
  assert.deepEqual(stateLabel({ ...base, handover: 'merged', landedMR: 45 }), { label: 'Merged by itself', tone: 'success' }, 'no link: the row links !45')
  assert.deepEqual(stateLabel({ ...base, handover: 'merged', landedMR: 50 }), {
    label: 'Merged',
    tone: 'success',
    link: { text: '!50', href: 'https://gitlab.example.com/a/shop/-/merge_requests/50' },
  })
  assert.deepEqual(stateLabel({ ...base, handover: 'merged', landedMR: 45, milestone: 12 }), {
    label: 'Merged',
    tone: 'success',
    link: { text: '%12', href: 'https://gitlab.example.com/a/shop/-/milestones/12' },
  })
  assert.deepEqual(stateLabel({ ...base, handover: 'closed', closedBy: 'jo' }), { label: 'Closed', tone: 'muted', hint: 'Closed by jo' })
  assert.deepEqual(stateLabel({ ...base, handover: 'closed' }), { label: 'Closed', tone: 'muted', hint: undefined }, 'closed on GitLab: no name')
})

test('noteURL: the assessment note on the merge request, none without an ID', () => {
  const url = 'https://gitlab.example.com/team-a/shop/-/merge_requests/47'
  assert.equal(noteURL(url, 9001), `${url}#note_9001`)
  assert.equal(noteURL(url, undefined), undefined)
  assert.equal(noteURL(undefined, 9001), undefined)
})

test('assessedStale: only when both heads are known and differ', () => {
  assert.equal(assessedStale({ headSHA: 'abc', assessedSHA: 'abc' }), false)
  assert.equal(assessedStale({ headSHA: 'def', assessedSHA: 'abc' }), true)
  assert.equal(assessedStale({ headSHA: 'def' }), false)
  assert.equal(assessedStale({}), false)
})

// Tests of src/milestoneRows.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  issueProgress,
  issueStateTone,
  issueTime,
  leftoversLabel,
  milestoneBadge,
  milestoneColumns,
  milestoneRowKey,
  milestoneStatus,
  milestonesSummary,
  progressBar,
  progressPct,
  rowCost,
  rowTokens,
  sortInProgress,
  stateTone,
  tierLabel,
} from '../src/milestoneRows.ts'

test('tierLabel: tier, model and effort; no effort off claude; name only without the profile', () => {
  assert.equal(
    tierLabel({ profile: 'balanced', engine: 'claude', model: 'claude-sonnet-5-5', effort: 'high', why: 'x' }),
    'balanced · claude-sonnet-5-5 · high',
  )
  assert.equal(tierLabel({ profile: 'fast', engine: 'cursor', model: 'auto' }), 'fast · cursor auto')
  assert.equal(tierLabel({ profile: 'gone', why: 'Old tier.' }), 'gone')
})

const row = (iid, state, needsYou = false) => ({ namespace: 'ns', project: 'p', iid, state, needsYou })

test('sortInProgress: needs you, running, waiting, then paused and planned; server order within a rank', () => {
  const rows = [
    row(1, 'planned'),
    row(2, 'waiting'),
    row(3, 'paused'),
    row(4, 'running'),
    row(5, 'paused', true),
    row(6, 'running'),
    row(7, 'waiting'),
    row(8, 'running', true),
  ]
  assert.deepEqual(
    sortInProgress(rows).map((r) => r.iid),
    [5, 8, 4, 6, 2, 7, 1, 3],
  )
  // A new array: the input keeps its order.
  assert.deepEqual(
    rows.map((r) => r.iid),
    [1, 2, 3, 4, 5, 6, 7, 8],
  )
  assert.deepEqual(sortInProgress([]), [])
})

test('a paused milestone with a fix in CI says In CI, and sorts with those that run', () => {
  const work = { state: 'waiting', wait: { kind: 'ci', issueIID: 3 } }
  assert.deepEqual(milestoneStatus({ state: 'paused', autopilot: { phase: 'Paused' }, work }), { label: 'In CI', tone: 'progress' })
  assert.deepEqual(milestoneBadge({ state: 'paused', inCI: true }), { label: 'In CI', tone: 'progress' })
  assert.deepEqual(milestoneBadge({ state: 'paused' }), { label: 'paused', tone: 'neutral' })
  const rows = [row(1, 'paused'), { ...row(2, 'paused'), inCI: true }, row(3, 'running')]
  assert.deepEqual(sortInProgress(rows).map((r) => r.iid), [2, 3, 1])
})

test('rowCost: a dash when the cost is unknown, never $0', () => {
  assert.equal(rowCost({ costUSD: '', costKnown: false }), '—')
  assert.equal(rowCost({ costUSD: '0.00', costKnown: false }), '—')
  assert.equal(rowCost({ costUSD: '12.346', costKnown: true }), '$12.35')
  assert.equal(rowCost({ costUSD: '0.004', costKnown: true }), '<$0.01')
  assert.equal(rowTokens({ tokens: 0 }), '—')
  assert.equal(rowTokens({ tokens: 1200 }), '1.2k')
})

test('progressPct: rounded, 0 without issues, capped', () => {
  assert.equal(progressPct({ progress: { merged: 0, total: 0, open: 0 } }), 0)
  assert.equal(progressPct({ progress: { merged: 1, total: 3, open: 2 } }), 33)
  assert.equal(progressPct({ progress: { merged: 2, total: 3, open: 1 } }), 67)
  assert.equal(progressPct({ progress: { merged: 1, total: 8, open: 7 } }), 13)
  assert.equal(progressPct({ progress: { merged: 4, total: 4, open: 0 } }), 100)
  assert.equal(progressPct({ progress: { merged: 5, total: 4, open: 0 } }), 100)
})

test('leftoversLabel: singular, plural, empty without any', () => {
  assert.equal(leftoversLabel({ followUpsOpen: 0 }), '')
  assert.equal(leftoversLabel({ followUpsOpen: 1 }), '1 leftover')
  assert.equal(leftoversLabel({ followUpsOpen: 3 }), '3 leftovers')
})

test('stateTone and milestoneRowKey', () => {
  assert.deepEqual(
    ['running', 'paused', 'waiting', 'done', 'planned'].map(stateTone),
    ['progress', 'neutral', 'neutral', 'success', 'neutral'],
  )
  assert.equal(milestoneRowKey(row(3, 'running')), 'ns/p/3')
})

test('issueProgress: merged, skipped and closed count as done', () => {
  const issues = [{ state: 'merged' }, { state: 'skipped' }, { state: 'closed' }, { state: 'active' }, { state: 'planned' }]
  assert.deepEqual(issueProgress(issues), { merged: 3, total: 5, open: 2 })
  assert.deepEqual(issueProgress([]), { merged: 0, total: 0, open: 0 })
})

test('issueStateTone: active runs, merged succeeded', () => {
  assert.equal(issueStateTone('active'), 'progress')
  assert.equal(issueStateTone('merged'), 'success')
  assert.equal(issueStateTone('skipped'), 'muted')
  assert.equal(issueStateTone('closed'), 'muted')
  assert.equal(issueStateTone('planned'), 'neutral')
})

test('issueTime: a dash without figures or a run', () => {
  const figures = { wallSec: 3900, agentSec: 600, pausedSec: 0, costUSD: '', costKnown: false, tokens: 0 }
  assert.equal(issueTime({ figures }, 'wallSec'), '1h 5m')
  assert.equal(issueTime({ figures }, 'agentSec'), '10m')
  assert.equal(issueTime({ figures }, 'pausedSec'), '0m')
  assert.equal(issueTime({ figures: { ...figures, wallSec: 0 } }, 'wallSec'), '—')
  assert.equal(issueTime({}, 'agentSec'), '—')
})

test('milestoneStatus: the state, named for the autopilot while one drives it', () => {
  assert.deepEqual(milestoneStatus({ state: 'paused', autopilot: { phase: 'Paused' } }), { label: 'Autopilot paused', tone: 'neutral' })
  assert.deepEqual(milestoneStatus({ state: 'paused', autopilot: { phase: 'Paused' } }, true), { label: 'Autopilot paused', tone: 'warning' })
  assert.equal(milestoneStatus({ state: 'running', autopilot: { phase: 'Running' } }, true).tone, 'progress')
  assert.deepEqual(milestoneStatus({ state: 'running', autopilot: { phase: 'Running' } }), { label: 'Autopilot running', tone: 'progress' })
  assert.deepEqual(milestoneStatus({ state: 'done', autopilot: { phase: 'Off' } }), { label: 'Done', tone: 'success' })
  assert.deepEqual(milestoneStatus({ state: 'planned' }), { label: 'Planned', tone: 'neutral' })
  assert.deepEqual(milestoneStatus({ state: 'waiting' }), { label: 'Waiting', tone: 'neutral' })
})

test('progressBar: merged of total, capped, an empty bar without issues, the name first', () => {
  assert.deepEqual(progressBar({ merged: 3, total: 5 }, 'Desk'), { value: 3, max: 5, label: 'Desk: 3 of 5 merged' })
  assert.deepEqual(progressBar({ merged: 0, total: 0 }), { value: 0, max: 1, label: '0 of 0 merged' })
  assert.deepEqual(progressBar({ merged: 5, total: 4 }), { value: 4, max: 4, label: '5 of 4 merged' })
})


test('milestoneColumns: lead and trail add an auto column around the title and figures', () => {
  const core = 'minmax(8rem,1fr) auto minmax(4.5rem,160px) auto auto auto auto'
  const cols = (o) => milestoneColumns(o)['--mc']
  assert.equal(cols({}), core)
  assert.equal(cols({ lead: true }), `auto ${core}`)
  assert.equal(cols({ trail: true }), `${core} auto`)
  assert.equal(cols({ lead: true, trail: true }), `auto ${core} auto`)
  // The project column stays first, before the lead column.
  const project = 'minmax(5rem,134px)'
  assert.equal(cols({ showProject: true }), `${project} ${core}`)
  assert.equal(cols({ showProject: true, lead: true }), `${project} auto ${core}`)
  assert.equal(cols({ showProject: true, trail: true }), `${project} ${core} auto`)
  assert.equal(cols({ showProject: true, lead: true, trail: true }), `${project} auto ${core} auto`)
})

test('milestoneColumns: done adds an auto track right after State', () => {
  const cols = (o) => milestoneColumns(o)['--mc']
  const withDone = 'minmax(8rem,1fr) auto auto minmax(4.5rem,160px) auto auto auto auto'
  assert.equal(cols({ done: true }), withDone)
  const project = 'minmax(5rem,134px)'
  assert.equal(cols({ done: true, showProject: true }), `${project} ${withDone}`)
  assert.equal(cols({ done: true, lead: true, trail: true }), `auto ${withDone} auto`)
  assert.equal(cols({ done: true, showProject: true, lead: true, trail: true }), `${project} auto ${withDone} auto`)
})

test('milestonesSummary: each count in order, zero counts left out, an empty project', () => {
  const q = (state) => ({ state })
  const parts = milestonesSummary(
    [q('running'), q('holding'), q('waiting'), q('paused'), q('budget')],
    2,
    [{ state: 'planned' }, { state: 'planned' }, { state: 'running' }],
  )
  assert.deepEqual(
    parts.map((p) => p.label),
    ['1 running', '4 queued', '2 finishing', '2 planned'],
  )
  assert.deepEqual(parts.map((p) => p.key), ['running', 'queued', 'finishing', 'planned'])
  assert.deepEqual(milestonesSummary([q('paused')], 0, []).map((p) => p.label), ['1 queued'])
  assert.deepEqual(milestonesSummary([], 0, [{ state: 'running' }]), [])
  assert.deepEqual(milestonesSummary([], 0, []), [])
})

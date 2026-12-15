// Tests of src/overview.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { clockTime } from '../src/format.ts'
import {
  activeLimits,
  activeUsageCap,
  finishingLabel,
  overviewEngines,
  overviewStrip,
  usageCapLine,
} from '../src/overview.ts'

const base = { running: 2, paused: 1, waiting: 0, needsYou: 3, working: [], history: true }
const spend = (usd, tokens) => ({ costUSD: usd, costKnown: true, tokens, costFrom: 'calls' })

test('overviewStrip: counts, needs you links to the Inbox, spend today and 7 days', () => {
  const chips = overviewStrip({ ...base, spendToday: spend('1.5', 1200), spend7d: spend('12.34', 0) })
  assert.deepEqual(
    chips.map((c) => [c.id, c.value, c.label]),
    [
      ['running', '2', 'running'],
      ['paused', '1', 'paused'],
      ['waiting', '0', 'waiting'],
      ['needsYou', '3', 'need you'],
      ['spendToday', '$1.50 · 1.2k tok', 'today'],
      ['spend7d', '$12.34', 'last 7 days'],
    ],
  )
  assert.deepEqual(chips.filter((c) => c.inbox).map((c) => c.id), ['needsYou'])
  assert.deepEqual(chips.filter((c) => c.costs).map((c) => c.id), ['spendToday', 'spend7d'])
  assert.deepEqual(chips.filter((c) => c.warn).map((c) => c.id), ['paused', 'needsYou'])
})

test('overviewStrip: no spend without the database, never $0', () => {
  const chips = overviewStrip({ ...base, paused: 0, needsYou: 0, history: false })
  assert.deepEqual(chips.map((c) => c.id), ['running', 'paused', 'waiting', 'needsYou'])
  assert.ok(!chips.some((c) => c.warn))
})

test('overviewStrip: an unknown spend says n/a', () => {
  const chips = overviewStrip({ ...base, spendToday: { ...spend('0', 0), costKnown: false } })
  assert.equal(chips.find((c) => c.id === 'spendToday').value, 'n/a')
})

test('activeLimits: only limits still in force, soonest first', () => {
  const now = Date.parse('2026-11-07T12:00:00Z')
  const limits = [
    { engine: 'claude', until: '2026-11-07T15:00:00Z' },
    { engine: 'codex', until: '2026-11-07T11:00:00Z' },
    { engine: 'cursor', until: '2026-11-07T13:00:00Z' },
  ]
  assert.deepEqual(activeLimits(limits, now).map((l) => l.engine), ['cursor', 'claude'])
  assert.deepEqual(activeLimits(undefined, now), [])
})

test('finishingLabel: N finishing when held open, nothing for 0 or absent', () => {
  assert.equal(finishingLabel(2), '2 finishing')
  assert.equal(finishingLabel(0), undefined)
  assert.equal(finishingLabel(undefined), undefined)
})

const cap = (until, extra = {}) => ({
  engine: 'claude',
  window: 'five_hour',
  percent: 82,
  capPercent: 80,
  until,
  ...extra,
})

test('usageCapLine: window, percent, cap and until label', () => {
  assert.equal(
    usageCapLine(cap('2026-11-07T17:00:00Z'), '18:00'),
    'Usage cap reached (claude five_hour 82 % of 80 %) until 18:00',
  )
})

test('activeUsageCap: only while until is ahead', () => {
  const now = Date.parse('2026-11-07T12:00:00Z')
  assert.equal(activeUsageCap(cap('2026-11-07T15:00:00Z'), now)?.window, 'five_hour')
  assert.equal(activeUsageCap(cap('2026-11-07T11:00:00Z'), now), undefined)
  assert.equal(activeUsageCap(undefined, now), undefined)
})

test('overviewEngines: lists a cap-only project and hides the line after until', () => {
  const now = Date.parse('2026-11-07T12:00:00Z')
  const held = {
    namespace: 'team-a',
    project: 'held',
    usageCap: cap('2026-11-07T17:00:00Z'),
  }
  const expired = {
    namespace: 'team-a',
    project: 'expired',
    usageCap: cap('2026-11-07T11:00:00Z'),
  }
  const withMeters = {
    namespace: 'team-a',
    project: 'meters',
    engineUsage: [{ engine: 'claude', windows: [] }],
  }
  const engines = overviewEngines([held, expired, withMeters, { ...held, issueIID: 1 }], now)
  assert.deepEqual(
    engines.map((e) => [e.key, !!e.usageCap, !!e.w.engineUsage?.length]),
    [
      ['team-a/held', true, false],
      ['team-a/meters', false, true],
    ],
  )
  assert.equal(
    usageCapLine(engines[0].usageCap, clockTime(engines[0].usageCap.until, now)),
    `Usage cap reached (claude five_hour 82 % of 80 %) until ${clockTime('2026-11-07T17:00:00Z', now)}`,
  )
  assert.equal(overviewEngines([held], Date.parse('2026-11-07T18:00:00Z')).length, 0)
})

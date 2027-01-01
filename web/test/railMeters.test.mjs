// Tests of src/railMeters.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { creditMeters, usageCapInfo, usageMeters } from '../src/railMeters.ts'

const now = Date.parse('2026-11-28T12:00:00Z')
const credit = (over = {}) => ({
  engine: 'claude-api',
  usd: '100',
  spentUSD: '37',
  resetsAt: '2026-12-01T00:00:00Z',
  observedAt: '2026-11-28T11:00:00Z',
  ...over,
})
const proj = (...engineCredits) => ({ engineCredits })

test('creditMeters: $37 of $100 spent', () => {
  const [m] = creditMeters([proj(credit())], now)
  assert.equal(m.label, 'claude-api credit')
  assert.equal(m.left, '$63 left')
  assert.equal(m.percent, 37)
  assert.match(m.reset.text, /^resets /)
  assert.ok(m.resetTitle)
})

test('creditMeters: floors the left amount', () => {
  const [m] = creditMeters([proj(credit({ spentUSD: '36.60' }))], now)
  assert.equal(m.left, '$63 left')
})

test('creditMeters: overspent shows $0 left and 100 %', () => {
  const [m] = creditMeters([proj(credit({ spentUSD: '104' }))], now)
  assert.equal(m.left, '$0 left')
  assert.equal(m.percent, 100)
})

test('creditMeters: no credits, no rows', () => {
  assert.deepEqual(creditMeters([{}, proj()], now), [])
  assert.deepEqual(creditMeters(null, now), [])
})

test('creditMeters: the newest observedAt per engine wins', () => {
  const old = credit({ spentUSD: '10', observedAt: '2026-11-28T09:00:00Z' })
  const fresh = credit({ spentUSD: '50', observedAt: '2026-11-28T10:00:00Z' })
  const rows = creditMeters([proj(fresh), proj(old)], now)
  assert.equal(rows.length, 1)
  assert.equal(rows[0].left, '$50 left')
})

const usage = (windows, observedAt = '2026-11-28T11:00:00Z', engine = 'claude') => ({ engineUsage: [{ engine, windows, observedAt }] })
const hm = (s) => new Date(s).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })

test('usageMeters: a current window and a past one', () => {
  const [cur, past] = usageMeters(
    [
      usage([
        { name: 'seven_day', percent: 13, resetsAt: '2026-11-28T18:00:00Z' },
        { name: 'five_hour', percent: 77, resetsAt: '2026-11-28T11:05:00Z' },
      ]),
    ],
    now,
  )
  assert.equal(cur.label, 'claude 7 days')
  assert.equal(cur.engine, 'claude')
  assert.equal(cur.past, false)
  assert.equal(cur.title, '')
  assert.equal(cur.reset.text, `resets ${hm('2026-11-28T18:00:00Z')}`)
  assert.equal(past.label, 'claude 5 h')
  assert.equal(past.percent, 77)
  assert.equal(past.past, true)
  assert.equal(past.reset.text, `reset ${hm('2026-11-28T11:05:00Z')}`)
  assert.equal(past.title, `77 % before the reset at ${past.resetTitle}; the next claude call brings a new reading`)
})

test('usageMeters: Mistral month and week are labeled and stale is explicit', () => {
  const rows = usageMeters(
    [
      {
        engineUsage: [
          {
            engine: 'vibe',
            status: 'stale',
            observedAt: '2026-11-28T09:00:00Z',
            windows: [
              { name: 'month', percent: 42, resetsAt: '2026-12-01T00:00:00Z' },
              { name: 'week', percent: 17, resetsAt: '2026-11-30T09:00:00Z' },
            ],
          },
        ],
      },
    ],
    now,
  )
  assert.deepEqual(rows.map((m) => m.label), ['vibe month', 'vibe week'])
  assert.ok(rows.every((m) => m.stale))
  assert.match(rows[0].title, /stale reading from/)
})

test('usageMeters: the newest observedAt per engine wins', () => {
  const old = usage([{ name: 'five_hour', percent: 10, resetsAt: '2026-11-28T15:00:00Z' }], '2026-11-28T09:00:00Z')
  const fresh = usage([{ name: 'five_hour', percent: 50, resetsAt: '2026-11-28T15:00:00Z' }], '2026-11-28T10:00:00Z')
  const other = usage([{ name: 'seven_day', percent: 5 }], '2026-11-28T08:00:00Z', 'cursor')
  const rows = usageMeters([old, fresh, other], now)
  assert.deepEqual(
    rows.map((m) => [m.key, m.percent]),
    [
      ['claude five_hour', 50],
      ['cursor seven_day', 5],
    ],
  )
  assert.equal(rows[1].reset, null)
  assert.equal(rows[1].past, false)
  assert.deepEqual(usageMeters(null, now), [])
})

const capProj = (name, usageCapPercent, until) => ({ name, usageCapPercent, ...(until ? { usageCap: { until } } : {}) })

test('usageCapInfo: the lowest cap, and a title naming each cap with its projects', () => {
  const info = usageCapInfo([capProj('gamma', 80), capProj('alpha', 60), capProj('delta', 80), capProj('beta', 60)], now)
  assert.deepEqual(info, { cap: 60, off: false, until: null, title: '60 %: alpha, beta · 80 %: gamma, delta' })
})

test('usageCapInfo: the same cap everywhere has no title', () => {
  assert.deepEqual(usageCapInfo([capProj('a', 80), capProj('b', 80), {}], now), { cap: 80, off: false, until: null, title: '' })
})

test('usageCapInfo: at most 5 names per cap, then "and N more"; 100 reads off', () => {
  const many = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'].map((n) => capProj(n, 80))
  const info = usageCapInfo([...many, capProj('z', 100)], now)
  assert.equal(info.title, '80 %: a, b, c, d, e, … and 3 more · off: z')
  assert.equal(info.cap, 80)
  assert.equal(info.off, false)
})

test('usageCapInfo: every project at 100 is off', () => {
  assert.deepEqual(usageCapInfo([capProj('a', 100), capProj('b', 100)], now), { cap: 100, off: true, until: null, title: '' })
})

test('usageCapInfo: the latest hold ahead, none once passed', () => {
  const info = usageCapInfo([capProj('a', 80, '2026-11-28T15:00:00Z'), capProj('b', 80, '2026-11-28T18:00:00Z'), capProj('c', 80, '2026-11-28T11:00:00Z')], now)
  assert.equal(info.until, '2026-11-28T18:00:00Z')
  assert.equal(usageCapInfo([capProj('a', 80, '2026-11-28T11:00:00Z')], now).until, null)
})

test('usageCapInfo: no project with the field is null', () => {
  assert.equal(usageCapInfo([{ name: 'a' }, {}], now), null)
  assert.equal(usageCapInfo(null, now), null)
  assert.equal(usageCapInfo([], now), null)
})

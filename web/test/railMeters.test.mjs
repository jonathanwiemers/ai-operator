// Tests of src/railMeters.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { creditMeters } from '../src/railMeters.ts'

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

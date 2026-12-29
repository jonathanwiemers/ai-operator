// Tests of src/metricsParts.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { anyLoading, dropOld, isOld, loadParts, newParts, pageError, tabParts } from '../src/metricsParts.ts'

const { overview, cost, speed } = tabParts
const signedOut = (e) => e.message === 'signed out'
const range = (r) => ({ range: r, group: 'project' })

// start begins a tab's load whose answers the test gives: reply(name, value)
// or reply(name, new Error()), in any order; asked are the parts requested.
function start(parts, shown, filters) {
  const pending = {}
  const loaders = Object.fromEntries(Object.keys(parts).map((n) => [n, () => new Promise((resolve, reject) => (pending[n] = { resolve, reject }))]))
  void loadParts(parts, shown, loaders, filters, filters, signedOut)
  const asked = Object.keys(pending).sort()
  const reply = async (name, v) => {
    pending[name][v instanceof Error ? 'reject' : 'resolve'](v)
    await new Promise((r) => setImmediate(r))
  }
  const all = async (value, order = asked) => {
    for (const n of order) await reply(n, `${value} ${n}`)
  }
  return { asked, reply, all }
}
const data = (parts, shown) => shown.map((n) => parts[n].data)
const old = (parts, shown) => shown.filter((n) => isOld(parts, shown, parts[n]))
const answers = (value, shown) => shown.map((n) => `${value} ${n}`)

test('a tab asks for its own parts only, each answer sets its part, in any order', async () => {
  const parts = newParts()
  const load = start(parts, speed, range('30d'))
  assert.deepEqual(load.asked, [...speed].sort())
  await load.reply('code', 'c')
  assert.equal(parts.code.state, 'shown')
  assert.deepEqual([parts.pace.state, parts.pace.data], ['loading', null])
  assert.deepEqual(old(parts, speed), [])
  assert.equal(anyLoading(parts, speed), true)
  await load.all('a', speed.filter((n) => n !== 'code').reverse())
  assert.deepEqual(data(parts, speed), speed.map((n) => (n === 'code' ? 'c' : `a ${n}`)))
  assert.equal(anyLoading(parts, speed), false)
})

test('another tab asks only for what is missing, with other filters for all', async () => {
  const parts = newParts()
  await start(parts, overview, range('30d')).all('a')
  assert.deepEqual(start(parts, speed, range('30d')).asked, ['code', 'pauses'])
  assert.deepEqual(start(parts, speed, range('7d')).asked, [...speed].sort())
})

test('a part on its way is not asked for twice, a failed one is asked again', async () => {
  const parts = newParts()
  const load = start(parts, overview, range('30d'))
  assert.deepEqual(start(parts, overview, range('30d')).asked, [])
  await load.reply('flow', new Error('boom'))
  await load.all('a', ['costs', 'pace', 'cases'])
  assert.deepEqual(start(parts, overview, range('30d')).asked, ['flow'])
})

test('a failed part has no data, the others stand', async () => {
  const parts = newParts()
  await start(parts, speed, range('30d')).all('a')
  const load = start(parts, speed, range('7d'))
  await load.reply('flow', new Error('boom'))
  assert.deepEqual([parts.flow.state, parts.flow.data], ['failed', null])
  assert.equal(pageError(parts, speed), null)
  assert.equal(parts.code.data, 'a code')
})

test('two quick range changes end with the second range, also when the first answers last', async () => {
  const parts = newParts()
  await start(parts, cost, range('30d')).all('a')
  const first = start(parts, cost, range('7d'))
  const second = start(parts, cost, range('90d'))
  await second.all('second')
  await first.reply('costs', new Error('boom'))
  await first.all('first', ['top', 'metrics'])
  assert.deepEqual(data(parts, cost), answers('second', cost))
  assert.equal(pageError(parts, cost), null)
})

test('back to filters whose figures are still shown asks again and drops the answer between', async () => {
  const parts = newParts()
  await start(parts, cost, range('30d')).all('a')
  const other = start(parts, cost, range('7d'))
  const back = start(parts, cost, range('30d'))
  await other.all('other')
  assert.deepEqual(data(parts, cost), answers('a', cost))
  await back.all('b')
  assert.deepEqual(data(parts, cost), answers('b', cost))
})

test('an error of /costs is the page error where the tab has it, and the next load starts without old figures', async () => {
  const parts = newParts()
  await start(parts, cost, range('30d')).all('a')
  await start(parts, cost, range('7d')).reply('costs', new Error('boom'))
  assert.equal(pageError(parts, cost).error.message, 'boom')
  assert.equal(pageError(parts, speed), null)
  start(parts, cost, range('90d'))
  assert.equal(pageError(parts, cost), null)
  assert.ok(cost.every((n) => parts[n].data === null && parts[n].state === 'loading'))
})

test('a tab without /costs has a page error once all its parts failed', async () => {
  const parts = newParts()
  const load = start(parts, speed, range('30d'))
  for (const n of speed) {
    assert.equal(pageError(parts, speed), null)
    await load.reply(n, new Error(`no ${n}`))
  }
  assert.equal(pageError(parts, speed).error.message, 'no pace')
})

test('a part is old only while figures of two filters are on the tab, and keeps its own filters', async () => {
  const parts = newParts()
  const [a, b] = [range('30d'), { ...range('7d'), kind: 'review' }]
  await start(parts, cost, a).all('a')
  const load = start(parts, cost, b)
  assert.deepEqual(old(parts, cost), [])
  await load.reply('costs', 'b')
  assert.deepEqual(old(parts, cost), ['top', 'metrics'])
  assert.deepEqual([parts.costs.filters, parts.top.filters], [b, a])
  await load.all('b', ['top', 'metrics'])
  assert.deepEqual(old(parts, cost), [])
})

test('a tab that opens shows no figures of filters another tab had', async () => {
  const parts = newParts()
  const filtered = { ...range('30d'), engine: 'cursor' }
  await start(parts, cost, filtered).all('cursor')
  dropOld(parts, overview, range('30d'))
  assert.equal(parts.costs.data, null)
  await start(parts, overview, range('30d')).all('every')
  dropOld(parts, overview, range('30d'))
  assert.deepEqual(data(parts, overview), answers('every', overview))
})

test('a signed-out answer is no error', async () => {
  const parts = newParts()
  await start(parts, cost, range('30d')).reply('costs', new Error('signed out'))
  assert.equal(pageError(parts, cost), null)
  assert.equal(parts.costs.state, 'loading')
})

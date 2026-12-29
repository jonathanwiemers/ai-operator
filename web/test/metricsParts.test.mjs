// Tests of src/metricsParts.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { anyLoading, isOld, loadParts, newPage } from '../src/metricsParts.ts'

const names = Object.keys(newPage().parts)
const signedOut = (e) => e.message === 'signed out'
const range = (r) => ({ range: r, group: 'project' })

// start begins a load whose answers the test gives: reply(name, value) or
// reply(name, new Error()), in any order.
function start(page, filters) {
  const pending = {}
  const loaders = Object.fromEntries(names.map((n) => [n, () => new Promise((resolve, reject) => (pending[n] = { resolve, reject }))]))
  void loadParts(page, loaders, {}, filters, signedOut)
  const reply = async (name, v) => {
    pending[name][v instanceof Error ? 'reject' : 'resolve'](v)
    await new Promise((r) => setImmediate(r))
  }
  const all = async (value, order = names) => {
    for (const n of order) await reply(n, `${value} ${n}`)
  }
  return { reply, all }
}
const data = (page) => Object.fromEntries(names.map((n) => [n, page.parts[n].data]))
const old = (page) => names.filter((n) => isOld(page.parts, page.parts[n]))
const answers = (value) => Object.fromEntries(names.map((n) => [n, `${value} ${n}`]))

test('each answer sets its part, in any order', async () => {
  const page = newPage()
  const load = start(page, range('30d'))
  await load.reply('code', 'c')
  assert.equal(page.parts.code.state, 'shown')
  assert.equal(page.parts.costs.state, 'loading')
  assert.equal(page.parts.costs.data, null)
  assert.deepEqual(old(page), [])
  await load.all('a', [...names].reverse())
  assert.deepEqual({ ...data(page), code: 'a code' }, answers('a'))
  assert.equal(anyLoading(page.parts), false)
})

test('a failed part has no data, the others stand', async () => {
  const page = newPage()
  await start(page, range('30d')).all('a')
  const load = start(page, range('7d'))
  await load.reply('flow', new Error('boom'))
  assert.deepEqual([page.parts.flow.state, page.parts.flow.data], ['failed', null])
  assert.equal(page.error, null)
  assert.equal(page.parts.top.data, 'a top')
  assert.equal(anyLoading(page.parts), true)
})

test('two quick range changes end with the second range, also when the first answers last', async () => {
  const page = newPage()
  await start(page, range('30d')).all('a')
  const first = start(page, range('7d'))
  const second = start(page, range('90d'))
  await second.all('second')
  await first.all('first')
  await start(page, range('90d')).reply('top', 'third')
  assert.deepEqual(data(page), { ...answers('second'), top: 'third' })
})

test('a late failure of an older load changes nothing', async () => {
  const page = newPage()
  const first = start(page, range('7d'))
  await start(page, range('90d')).all('second')
  await first.reply('costs', new Error('boom'))
  assert.equal(page.parts.costs.state, 'shown')
  assert.equal(page.error, null)
})

test('/costs without calls comes after other parts', async () => {
  const page = newPage()
  const load = start(page, range('30d'))
  await load.reply('code', 'c')
  await load.reply('costs', { totals: { calls: 0 } })
  assert.equal(page.parts.costs.data.totals.calls, 0)
  assert.equal(page.parts.code.data, 'c')
})

test('an error of /costs is the page error, and the next load starts without old figures', async () => {
  const page = newPage()
  await start(page, range('30d')).all('a')
  const failing = start(page, range('7d'))
  await failing.reply('costs', new Error('boom'))
  assert.equal(page.error.message, 'boom')
  assert.equal(page.parts.costs.state, 'failed')
  start(page, range('90d'))
  assert.equal(page.error, null)
  assert.ok(names.every((n) => page.parts[n].data === null && page.parts[n].state === 'loading'))
})

test('a part is old only while figures of two filters are there, and keeps its own filters', async () => {
  const page = newPage()
  const [a, b] = [range('30d'), { ...range('7d'), kind: 'review' }]
  await start(page, a).all('a')
  assert.deepEqual(old(page), [])
  const load = start(page, b)
  assert.deepEqual(old(page), [])
  await load.reply('costs', 'b')
  assert.deepEqual(old(page), names.filter((n) => n !== 'costs'))
  assert.equal(page.parts.costs.filters, b)
  assert.equal(page.parts.code.filters, a)
  await load.all('b')
  assert.deepEqual(old(page), [])
})

test('a signed-out answer is no error', async () => {
  const page = newPage()
  const load = start(page, range('30d'))
  await load.reply('costs', new Error('signed out'))
  assert.equal(page.error, null)
  assert.equal(page.parts.costs.state, 'loading')
})

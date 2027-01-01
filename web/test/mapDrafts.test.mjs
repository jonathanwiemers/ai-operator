// The text boxes of the live map's panel (src/map/drafts.ts).
import assert from 'node:assert/strict'
import { beforeEach, test } from 'node:test'
import { draftsOf, dropText, forgetBoxes, hasDraft, moveDraft, openBox, sendBox } from '../src/map/drafts.ts'
import { handOver, takeOver } from '../src/planHandover.ts'

let store
beforeEach(() => {
  store = new Map()
  globalThis.sessionStorage = { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v), removeItem: (k) => store.delete(k) }
  forgetBoxes()
})
const post = (send, more = {}) => ({ send, repeatable: true, refused: (e) => !!e.refused, say: (e) => e.message, ...more })
const refusal = Object.assign(new Error('not allowed'), { refused: true })

test('a text is kept as one types, for each reader, over a reload', () => {
  openBox('a').text = 'for a'
  openBox('b').text = 'for b'
  assert.equal(openBox('a').text, 'for a')
  forgetBoxes()
  assert.equal(hasDraft('a'), true)
  assert.equal(openBox('a').text, 'for a')
  assert.equal(openBox('b').text, 'for b')
  openBox('a').text = ' '
  forgetBoxes()
  assert.equal(hasDraft('a'), false)
})

test('a text is handed over to the New plan page once, and leaves its box only when it is used', () => {
  openBox('new:a/shop').text = 'A page with all payments'
  handOver({ text: openBox('new:a/shop').text, box: 'new:a/shop' })
  const h = takeOver()
  assert.deepEqual(h, { text: 'A page with all payments', box: 'new:a/shop' })
  assert.equal(takeOver(), null)
  assert.ok(hasDraft('new:a/shop'))
  // Another text written meanwhile stays.
  openBox('new:a/shop').text = 'Something else'
  dropText(h.box, h.text)
  assert.equal(openBox('new:a/shop').text, 'Something else')
  openBox('new:a/shop').text = h.text
  dropText(h.box, h.text)
  assert.ok(!hasDraft('new:a/shop'))
  store.set('desk-plan-handover', '{"text":1}')
  assert.equal(takeOver(), null)
  globalThis.sessionStorage = undefined
  handOver(h)
  assert.equal(takeOver(), null)
})

test('a new plan keeps its key over a lost answer and a reload, and the next one gets its own', async () => {
  openBox('new:a/shop').text = 'A page'
  const keys = []
  const create = (fails) => post(async (_t, key) => { keys.push(key); if (fails) throw new Error('no answer') })
  assert.equal(openBox('new:a/shop').lost, false)
  await sendBox('new:a/shop', create(true))
  assert.equal(openBox('new:a/shop').text, 'A page')
  forgetBoxes()
  // It may have arrived: a refusal of the next try does not change that.
  assert.equal(openBox('new:a/shop').lost, true)
  await sendBox('new:a/shop', post(async () => Promise.reject(refusal)))
  assert.equal(openBox('new:a/shop').lost, true)
  await sendBox('new:a/shop', create(false))
  assert.equal(openBox('new:a/shop').lost, false)
  openBox('new:a/shop').text = 'A page'
  await sendBox('new:a/shop', create(false))
  assert.equal(keys[0], keys[1])
  assert.notEqual(keys[1], keys[2])
})

test('a sent text is gone, with its prefix sent once', async () => {
  openBox('a').text = ' hello '
  const sent = []
  const out = await sendBox('a', post(async (t) => (sent.push(t), { id: 1 }), { prefix: '#283: ' }))
  assert.deepEqual([out, sent, openBox('a').text, store.size], [{ id: 1 }, ['#283: hello'], '', 0])
  assert.equal(await sendBox('a', post(async () => assert.fail('nothing to send'))), undefined)
})

test('a double click sends once, and a late answer clears only its own box', async () => {
  openBox('a').text = 'one'
  let done
  let n = 0
  const send = post(() => (n++, new Promise((r) => (done = r))))
  const first = sendBox('a', send)
  assert.equal(await sendBox('a', send), undefined)
  openBox('b').text = 'two'
  done({})
  await first
  assert.deepEqual([n, openBox('a').text, openBox('b').text], [1, '', 'two'])
})

test('a refusal keeps the text and says why; the same text goes with the same key', async () => {
  openBox('a').text = 'one'
  const keys = []
  const fail = (e) => post(async (_t, key) => (keys.push(key), Promise.reject(e)))
  await sendBox('a', fail(refusal))
  assert.deepEqual([openBox('a').text, openBox('a').error, openBox('a').unsure, openBox('a').lost, openBox('a').sending], ['one', 'not allowed', false, false, false])
  await sendBox('a', fail(new Error('timeout')))
  forgetBoxes()
  await sendBox('a', fail(refusal))
  openBox('a').text = 'another'
  await sendBox('a', fail(refusal))
  assert.equal(new Set(keys.slice(0, 3)).size, 1)
  assert.notEqual(keys[3], keys[0])
})

test('the number left out stays left out until the text was sent', async () => {
  Object.assign(openBox('a'), { text: 'one', about: false })
  const sent = []
  const lost = post(async (t, key) => (sent.push([t, key]), Promise.reject(new Error('timeout'))))
  await sendBox('a', lost)
  forgetBoxes()
  assert.deepEqual([openBox('a').text, openBox('a').about], ['one', false])
  await sendBox('a', lost)
  assert.deepEqual(sent[1], sent[0])
  await sendBox('a', post(async () => ({})))
  assert.equal(openBox('a').about, true)
  // It goes along to another reader.
  Object.assign(openBox('a'), { text: 'two', about: false })
  moveDraft('a', 'b')
  assert.deepEqual([openBox('a').about, openBox('b').about], [true, false])
})

test('each user has their own texts', () => {
  draftsOf('ada')
  openBox('a').text = 'for the pilot'
  draftsOf('bob')
  assert.deepEqual([hasDraft('a'), openBox('a').text], [false, ''])
  draftsOf('ada')
  assert.equal(openBox('a').text, 'for the pilot')
  draftsOf('')
})

test('a comment without an answer may be posted: that is said, also after a reload', async () => {
  openBox('a').text = 'one'
  await sendBox('a', post(async () => Promise.reject(refusal), { repeatable: false }))
  assert.equal(openBox('a').unsure, false)
  await sendBox('a', post(async () => Promise.reject(new Error('timeout')), { repeatable: false }))
  assert.equal(openBox('a').unsure, true)
  forgetBoxes()
  assert.deepEqual([openBox('a').unsure, openBox('a').text], [true, 'one'])
  openBox('a').text = ''
  assert.equal(openBox('a').unsure, false)
  // The page went away while it was on its way.
  openBox('b').text = 'two'
  void sendBox('b', post(() => new Promise(() => {}), { repeatable: false }))
  forgetBoxes()
  assert.equal(openBox('b').unsure, true)
})

test('a text goes along to another reader only into an empty box', () => {
  openBox('a').text = 'one'
  moveDraft('a', 'b')
  assert.deepEqual([openBox('a').text, openBox('b').text], ['', 'one'])
  openBox('c').text = 'mine'
  moveDraft('b', 'c')
  assert.deepEqual([openBox('b').text, openBox('c').text], ['one', 'mine'])
})

test('without storage the text lasts as long as the page', () => {
  globalThis.sessionStorage = undefined
  openBox('a').text = 'one'
  assert.equal(openBox('a').text, 'one')
  assert.equal(hasDraft('a'), true)
})

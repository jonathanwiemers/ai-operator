// The text boxes of the live map's panel (src/map/drafts.ts).
import assert from 'node:assert/strict'
import { beforeEach, test } from 'node:test'
import { forgetBoxes, hasDraft, moveDraft, openBox, sendBox } from '../src/map/drafts.ts'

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
  assert.deepEqual([openBox('a').text, openBox('a').error, openBox('a').unsure, openBox('a').sending], ['one', 'not allowed', false, false])
  await sendBox('a', fail(new Error('timeout')))
  forgetBoxes()
  await sendBox('a', fail(refusal))
  openBox('a').text = 'another'
  await sendBox('a', fail(refusal))
  assert.equal(new Set(keys.slice(0, 3)).size, 1)
  assert.notEqual(keys[3], keys[0])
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

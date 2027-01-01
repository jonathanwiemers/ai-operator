// Keep on the live map: the marks of a draft go until its next change (src/map/kept.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'

const store = new Map()
globalThis.localStorage = { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v) }
// The module reads the storage when it loads, as a page that opens does.
let opened = 0
const open = () => import(`../src/map/kept.ts?${++opened}`)

const cards = (revision) => [
  { id: 'plan', kind: 'plan' },
  { id: 'plan/d1', kind: 'draft', parent: 'plan', draftInfo: { revision, change: 'changed', removed: [{ number: '2', title: 'Refunds' }], requirements: 1 } },
  { id: 'plan/d1/r1', kind: 'requirement', parent: 'plan/d1', requirementInfo: { number: '1', change: 'new' } },
  { id: 'plan/d2', kind: 'draft', parent: 'plan', draftInfo: { revision, change: 'new', requirements: 0 } },
]
const marks = (list) => list.map((c) => [c.draftInfo?.change ?? c.requirementInfo?.change, c.draftInfo?.removed?.length])
const all = [[undefined, undefined], ['changed', 1], ['new', undefined], ['new', undefined]]

test('Keep takes the marks of one draft and its requirements, until its next revision, also after a reload', async () => {
  const k = await open()
  assert.deepEqual(marks(k.withoutKept(cards(3))), all)
  k.keepDraft(k.draftID('plan', 1), 3)
  const gone = [[undefined, undefined], [undefined, undefined], [undefined, undefined], ['new', undefined]]
  assert.deepEqual(marks(k.withoutKept(cards(3))), gone)
  assert.deepEqual(marks(k.withoutKept(cards(4))), all)
  const again = await open()
  assert.ok(again.isKept('plan/d1', 3))
  assert.deepEqual(marks(again.withoutKept(cards(3))), gone)
})

test('the browser remembers the last revision of a draft, and the newest 200 drafts', async () => {
  const k = await open()
  k.keepDraft('plan/d1', 4)
  assert.ok(!k.isKept('plan/d1', 3) && k.isKept('plan/d1', 4))
  for (let i = 0; i < 200; i++) k.keepDraft(`other/d${i}`, 1)
  assert.equal(JSON.parse(store.get('desk-map-kept')).length, 200)
  assert.ok(!k.isKept('plan/d1', 4) && k.isKept('other/d199', 1))
})

test('a storage that is blocked or broken costs the memory, not the page', async () => {
  store.set('desk-map-kept', '{"no":')
  const k = await open()
  globalThis.localStorage = undefined
  k.keepDraft('plan/d1', 3)
  assert.ok(k.isKept('plan/d1', 3))
  assert.deepEqual(marks((await open()).withoutKept(cards(3))), all)
})

// Where the address of a draft leads once its milestone is created
// (src/map/created.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { effectScope, nextTick, ref, shallowRef } from 'vue'
import { draftOf, useCreated } from '../src/map/created.ts'

const plan = 'team-a/shop/plan/loyalty'
const draft = (key, createdMilestoneIID) => ({ id: `${plan}/d${key}`, kind: 'draft', namespace: 'team-a', project: 'shop', draftInfo: { key, createdMilestoneIID } })
const m118 = { id: 'team-a/shop/m118', kind: 'milestone', namespace: 'team-a', project: 'shop' }
const on = (...cards) => new Map(cards.map((c) => [c.id, c]))
// turn lets the watchers and an answer of the server go through.
const turn = () => new Promise((done) => setTimeout(done, 5))

// open is a map with an address; asked are the requests it sends, answered with the
// plan's drafts.
function open(at, cards, drafts = []) {
  const state = { at: ref(at), cards: shallowRef(cards), typing: ref(false), asked: [] }
  const getPlan = async (...of) => {
    state.asked.push(of)
    return { drafts }
  }
  Object.assign(state, effectScope(true).run(() => useCreated(() => state.at.value, () => state.cards.value, () => state.typing.value, getPlan)))
  return state
}

test('the address of a draft and of its requirements names the plan and the draft', () => {
  const d = { id: `${plan}/d2`, namespace: 'team-a', project: 'shop', plan: 'loyalty', key: 2 }
  assert.deepEqual(draftOf(`${plan}/d2`), d)
  assert.deepEqual(draftOf(`${plan}/d2/r3`), d)
  for (const other of [null, plan, `${plan}/agent`, 'team-a/shop/m12/i7']) assert.equal(draftOf(other), null)
})

test('a draft in view leads to its milestone once that has a card', async () => {
  const s = open(`${plan}/d1`, on(draft(1)))
  s.cards.value = on(draft(1, 118))
  await nextTick()
  assert.equal(s.lead(`${plan}/d1`), `${plan}/d1`)
  s.cards.value = on(m118)
  await nextTick()
  assert.equal(s.lead(`${plan}/d1`), m118.id)
  assert.equal(s.lead(`${plan}/d1/r2`), m118.id)
  assert.equal(s.lead(`${plan}/d2`), `${plan}/d2`)
  assert.deepEqual(s.asked, [])
})

test('while one types about the draft its address stays, one elsewhere is not led away', async () => {
  const s = open(`${plan}/d1`, on(draft(1, 118)))
  s.typing.value = true
  s.cards.value = on(m118)
  await turn()
  assert.equal(s.lead(`${plan}/d1`), `${plan}/d1`)
  // The text is sent: the camera does not go by itself then either.
  s.typing.value = false
  await turn()
  assert.equal(s.lead(`${plan}/d1`), `${plan}/d1`)
  const other = open('team-a/docs', on(draft(1, 118)))
  other.cards.value = on(m118)
  await turn()
  assert.equal(other.lead('team-a/docs'), 'team-a/docs')
})

test('an old address asks the plan for the milestone, once the map is there', async () => {
  const s = open(`${plan}/d1/r2`, null, [{ key: 1, createdMilestoneIID: 118 }, { key: 2 }])
  await turn()
  assert.equal(s.asked.length, 0)
  s.cards.value = on(m118)
  await nextTick()
  assert.ok(s.asking.value, 'the address waits for the answer')
  await turn()
  assert.equal(s.asking.value, '')
  assert.deepEqual(s.asked, [['team-a', 'shop', 'loyalty']])
  assert.equal(s.lead(`${plan}/d1/r2`), m118.id)
  // A draft that was removed, or a milestone without a card, leads nowhere else.
  for (const [at, cards] of [[`${plan}/d2`, on(m118)], [`${plan}/d1`, on()]]) {
    const t = open(at, cards, [{ key: 1, createdMilestoneIID: 118 }, { key: 2 }])
    await turn()
    assert.equal(t.asked.length, 1)
    assert.equal(t.lead(at), at)
  }
})

test('an answer that comes after one went on, or while one types, changes nothing', async () => {
  for (const meanwhile of [(s) => (s.at.value = null), (s) => (s.typing.value = true)]) {
    const s = open(`${plan}/d1`, on(m118), [{ key: 1, createdMilestoneIID: 118 }])
    meanwhile(s)
    await turn()
    assert.equal(s.lead(`${plan}/d1`), `${plan}/d1`)
  }
})

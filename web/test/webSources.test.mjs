// Tests of src/webSources.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { helpfulLabel, sortedSources, turnSourcesLabel, turnsLabel } from '../src/webSources.ts'

test('helpfulLabel: the word and tone of each rating, strong to weak', () => {
  assert.deepEqual(helpfulLabel(3), { text: 'Decisive', tone: 'success' })
  assert.deepEqual(helpfulLabel(2), { text: 'Useful', tone: 'info' })
  assert.deepEqual(helpfulLabel(1), { text: 'Checked', tone: 'neutral' })
  assert.deepEqual(helpfulLabel(0), { text: 'Not used', tone: 'neutral' })
  assert.deepEqual(helpfulLabel(7), { text: 'Not used', tone: 'neutral' })
})

test('turnSourcesLabel: only the parts that are not zero, singular search', () => {
  const src = (n) => Array.from({ length: n }, (_, i) => ({ url: `https://e.com/${i}`, title: '', host: 'e.com', helpful: 1 }))
  assert.equal(turnSourcesLabel({ sources: src(3), searches: ['a', 'b'] }), 'Sources (3) · 2 searches')
  assert.equal(turnSourcesLabel({ sources: src(3) }), 'Sources (3)')
  assert.equal(turnSourcesLabel({ searches: ['a'] }), '1 search')
  assert.equal(turnSourcesLabel({ sources: [], searches: [] }), '')
  assert.equal(turnSourcesLabel(undefined), '')
})

test('sortedSources: highest rating first, equal ratings keep their order', () => {
  const s = [
    { url: 'a', helpful: 1 },
    { url: 'b', helpful: 3 },
    { url: 'c', helpful: 1 },
    { url: 'd', helpful: 0 },
    { url: 'e', helpful: 3 },
  ]
  assert.deepEqual(sortedSources(s).map((x) => x.url), ['b', 'e', 'a', 'c', 'd'])
  assert.deepEqual(s.map((x) => x.url), ['a', 'b', 'c', 'd', 'e'])
  assert.deepEqual(sortedSources(undefined), [])
})

test('turnsLabel: singular for one turn', () => {
  assert.equal(turnsLabel(1), 'in 1 turn')
  assert.equal(turnsLabel(4), 'in 4 turns')
})

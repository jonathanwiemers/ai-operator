// Tests of src/projectOrder.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { compareProjects } from '../src/projectOrder.ts'

const at = (h) => new Date(Date.parse('2026-12-18T12:00:00Z') - h * 3600_000).toISOString()
const p = (name, over = {}) => ({ namespace: 'agents', name, state: { state: 'idle' }, ...over })
const order = (ps) => [...ps].sort(compareProjects).map((x) => `${x.namespace}/${x.name}`)

test('compareProjects: running before a newer project that is not running', () => {
  assert.deepEqual(order([p('new', { lastActivityAt: at(0) }), p('run', { state: { state: 'working', runs: 1, run: { state: 'working', issueIID: 5, task: 't' } }, lastActivityAt: at(48) })]), [
    'agents/run',
    'agents/new',
  ])
})

test('compareProjects: two running projects by activity', () => {
  const run = { state: 'working', runs: 2 }
  assert.deepEqual(order([p('a', { state: run, lastActivityAt: at(3) }), p('b', { state: run, lastActivityAt: at(1) })]), [
    'agents/b',
    'agents/a',
  ])
})

test('compareProjects: newest first among the rest, needs-you is no tier', () => {
  assert.deepEqual(
    order([p('alpha', { lastActivityAt: at(24) }), p('delta', { state: { state: 'needsYou', needs: { count: 1 } }, lastActivityAt: at(48) }), p('beta', { lastActivityAt: at(1) })]),
    ['agents/beta', 'agents/alpha', 'agents/delta'],
  )
})

test('compareProjects: no activity last, by name', () => {
  assert.deepEqual(order([p('zed'), p('aardvark'), p('alpha', { lastActivityAt: at(24) })]), ['agents/alpha', 'agents/aardvark', 'agents/zed'])
})

test('compareProjects: equal times by name, then namespace', () => {
  const t = at(2)
  assert.deepEqual(
    order([p('b', { lastActivityAt: t }), p('a', { namespace: 'z', lastActivityAt: t }), p('a', { lastActivityAt: t })]),
    ['agents/a', 'z/a', 'agents/b'],
  )
})

test('compareProjects: a bad time string counts as no activity', () => {
  assert.deepEqual(order([p('bad', { lastActivityAt: 'yesterday' }), p('alpha'), p('zz', { lastActivityAt: at(100) })]), [
    'agents/zz',
    'agents/alpha',
    'agents/bad',
  ])
})

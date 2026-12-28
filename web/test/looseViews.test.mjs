// Tests of src/looseViews.ts: npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { hashView, looseView, looseViews } from '../src/looseViews.ts'

test('looseViews: Queue carries the unfinished issues, Pilot shows only with a pilot', () => {
  assert.deepEqual(looseViews(4, true).map((v) => v.label), ['Queue 4', 'Add issues', 'Done', 'Pilot'])
  assert.deepEqual(looseViews(0, false).map((v) => v.label), ['Queue', 'Add issues', 'Done'])
})

test('looseView: each view by its name, Queue for none, an unknown one and pilot without a pilot', () => {
  for (const v of ['add', 'done', 'pilot', 'queue']) assert.equal(looseView(v, true), v)
  for (const v of [undefined, null, '', 'issues', 'Done']) assert.equal(looseView(v, true), 'queue', String(v))
  assert.equal(looseView('pilot', false), 'queue')
  assert.equal(looseView('done', false), 'done')
})

test('looseView: the first known value of a repeated ?view=', () => {
  assert.equal(looseView(['done', 'add'], true), 'done')
  assert.equal(looseView([null, 'x', 'add', 'done'], true), 'add')
  assert.equal(looseView(['pilot', 'add'], false), 'add')
  assert.equal(looseView([], true), 'queue')
})

test('hashView: a finished issue is in Done, everything else in Queue', () => {
  const items = [
    { iid: 58, section: 'finished' },
    { iid: 3, section: 'finished' },
    { iid: 128, section: 'working' },
  ]
  assert.equal(hashView('#loose-58', items), 'done')
  for (const hash of ['', '#loose-128', '#loose-999', '#loose-5', '#loose-0', '#loose-P3', '#prompt-Q9']) assert.equal(hashView(hash, items), 'queue', hash)
})

// Tests of src/lessonViews.ts: npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { lessonView, lessonViews } from '../src/lessonViews.ts'

test('lessonViews: To decide and Results carry their numbers, 0 and unknown show none', () => {
  const labels = (counts) => lessonViews(counts).map((v) => v.label)
  assert.deepEqual(labels({ decide: 2, results: 10 }), ['To decide 2', 'Results 10', 'Runs'])
  assert.deepEqual(labels({ decide: 0, results: 1 }), ['To decide', 'Results 1', 'Runs'])
  assert.deepEqual(labels(undefined), ['To decide', 'Results', 'Runs'])
})

test('lessonView: each view by its name, whatever is open', () => {
  for (const v of ['decide', 'results', 'runs']) for (const open of [true, false, null]) assert.equal(lessonView(v, open), v)
})

test('lessonView: none and an unknown one follow the open proposals, once they are known', () => {
  for (const v of [undefined, null, '', 'open', 'Runs', []]) {
    assert.equal(lessonView(v, true), 'decide', String(v))
    assert.equal(lessonView(v, false), 'results', String(v))
    assert.equal(lessonView(v, null), null, String(v))
  }
})

test('lessonView: the first known value of a repeated ?view=', () => {
  assert.equal(lessonView(['runs', 'decide'], false), 'runs')
  assert.equal(lessonView([null, 'x', 'results', 'runs'], true), 'results')
  assert.equal(lessonView(['x', null], true), 'decide')
})

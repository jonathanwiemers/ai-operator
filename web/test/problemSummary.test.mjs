// Tests of src/problemSummary.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { confidenceText, exitsBeside, handOverText, pauseSummary, problemTitle, summaryFixes, triesText } from '../src/problemSummary.ts'

const summary = (over = {}) => ({ what: '#14 and #15 wait for #12, which was skipped.', by: 'operator', at: '2026-12-28T10:00:00Z', ...over })
const stuckFixes = [
  { text: 'Unskip #12, so that it is done first', command: '/agent unskip #12' },
  { text: 'Start #14 anyway, without #12', command: '/agent startAnyway #14' },
  { text: 'Skip #14 and go on without it', command: '/agent skip #14' },
  { text: 'Do #12 by hand, then close it with the label `agent::done`' },
]
const stuckExits = ['somethingCanStart', 'closeAsDone', 'removeLink', 'unskip', 'startAnyway', 'skip', 'resume'].map((id) => ({
  id,
  does: '',
  ...(['unskip', 'startAnyway', 'skip', 'resume'].includes(id) ? { command: id } : {}),
}))

test('problemTitle: a pause and a hold with and without a summary', () => {
  assert.deepEqual(problemTitle('stuck', summary()), { title: '#14 and #15 wait for #12, which was skipped.', label: 'Nothing can start yet' })
  assert.deepEqual(problemTitle('stuck', undefined), { title: 'Nothing can start yet', label: '' })
  assert.deepEqual(problemTitle('ciRed', summary({ what: 'The lint job needs a newer image.' }), 14), {
    title: 'The lint job needs a newer image.',
    label: '#14 is held — CI is red',
  })
  assert.deepEqual(problemTitle('ciRed', undefined, 14), { title: '#14 is held — CI is red', label: '' })
  assert.equal(problemTitle('stuck', summary({ what: ' ' })).title, 'Nothing can start yet')
})

test('pauseSummary: the pause issue, else the only held one, else the milestone', () => {
  const problems = [0, 7, 8].map((issueIID) => ({ issueIID, summary: summary({ what: `#${issueIID}` }) }))
  const of = (ap) => pauseSummary({ autopilot: { phase: 'Paused', ...ap }, problems })?.what
  const held = (iid, state = 'Active') => ({ iid, state, hold: { kind: 'ciRed' } })
  assert.equal(of({ pausedFor: 8, items: [held(7)] }), '#8')
  assert.equal(of({ items: [held(7), held(8, 'Merged'), { iid: 9, state: 'Active' }] }), '#7')
  assert.equal(of({ items: [held(7), held(8)] }), '#0')
  assert.equal(of({}), '#0')
  assert.equal(of({ phase: 'Running', items: [held(7)] }), undefined)
  assert.equal(pauseSummary({}), undefined)
})

test('confidenceText: a cause that is not certain says so', () => {
  assert.match(confidenceText(summary({ confidence: 'likely' })), /not certain/)
  assert.match(confidenceText(summary({ confidence: 'unknown' })), /not known/)
  assert.equal(confidenceText(summary({ confidence: 'known' })), '')
  assert.equal(confidenceText(undefined), '')
})

test('handOverText: why an owner is asked, nothing before the hand-over', () => {
  assert.equal(handOverText({ tried: [] }), '')
  assert.equal(handOverText({ tried: [], handedOverAt: 'x', handedOverFor: 'triesUsed' }), 'You are asked because the pilot has no tries left.')
  assert.equal(handOverText({ tried: [], handedOverAt: 'x', handedOverFor: 'new' }), '')
})

test('triesText: how many tries are gone, never more than there are', () => {
  assert.match(triesText({ used: 0, max: 3 }), /^No try used yet, 3 are allowed\./)
  assert.match(triesText({ used: 1, max: 3 }), /^1 of 3 tries used\./)
  assert.match(triesText({ used: 4, max: 3 }), /^3 of 3 tries used\./)
})

test('summaryFixes: a stuck milestone names the issues; skip stays in the Way out', () => {
  const fixes = summaryFixes('stuck', summary({ fixes: stuckFixes }), stuckExits)
  assert.deepEqual(fixes.map((f) => f.cmd), [{ cmd: 'unskip', issue: 12 }, { cmd: 'startanyway', issue: 14 }, undefined])
  assert.equal(fixes[2].command, undefined)
  assert.deepEqual(exitsBeside(stuckExits, fixes).map((e) => e.id), ['somethingCanStart', 'skip', 'resume'])
  assert.equal(exitsBeside(stuckExits, []), stuckExits)
})

test('summaryFixes: nothing is offered twice', () => {
  const retry = summary({ fixes: [{ text: 'Run the agent again', command: '/agent retry' }] })
  assert.deepEqual(summaryFixes('runFailed', retry, [{ id: 'retry', command: 'retry', does: '' }]), [])
  assert.deepEqual(summaryFixes('stuck', summary({ fixes: [{ text: 'Publish it', promptID: 'Q1', optionID: 'A' }] }), stuckExits), [])
  assert.deepEqual(summaryFixes('stuck', summary({ fixes: stuckFixes }), stuckExits, true), [])
  // A problem without a Way out (a blocked issue) lists them, as text.
  assert.deepEqual(summaryFixes(undefined, retry, undefined), [{ key: 'fix0', text: 'Run the agent again', command: '/agent retry', cmd: undefined }])
})

import assert from 'node:assert/strict'
import { test } from 'node:test'
import { runningFacts } from '../src/runningIssue.ts'
import { activeText } from '../src/workState.ts'
import { stateRoute } from '../src/stateRoute.ts'

const now = Date.parse('2026-12-29T14:00:00Z')
const at = (sec) => new Date(now - sec * 1000).toISOString()

test('activeText: the last sign of progress, else the age of the step', () => {
  assert.equal(activeText({ progressAt: at(20), stepSince: at(6000) }, now), 'active 20s ago')
  assert.equal(activeText({ progressAt: at(125) }, now), 'active 2m ago')
  assert.equal(activeText({ stepSince: at(6300) }, now), 'for 1h 45m')
  assert.equal(activeText({}, now), '')
})

test('runningFacts: what the run does, restarts and CI', () => {
  const run = { state: 'working', issueIID: 5, task: 't', step: '3 run implementer', progressAt: at(20), since: at(6720) }
  const w = { work: { state: 'working', runs: 1, run }, restarts: 1, ci: 'Running' }
  assert.deepEqual(runningFacts(w, now), ['Working for 1h 52m · implementing · active 20s ago', '1 restart', 'CI running'])
  assert.deepEqual(runningFacts({}, now), [])
  assert.equal(runningFacts({ ...w, restarts: 2 }, now)[1], '2 restarts')
  const slow = (sec) => ({ ...w, work: { ...w.work, nextSlow: { ...run, state: 'slow', command: true, since: at(sec) } } })
  assert.equal(runningFacts(slow(601), now)[0], 'Slow: one command for 10m · active 20s ago', 'by time alone')
  assert.equal(runningFacts(slow(600), now)[0], 'Working for 1h 52m · implementing · active 20s ago')
  assert.equal(runningFacts({ work: { state: 'overdue', runs: 1, run: { ...run, state: 'overdue', command: true, since: at(960) } } }, now)[0], 'Overdue: one command for 16m · the pilot looks at it')
})

test('stateRoute: to what the line names', () => {
  const to = (s) => {
    const r = stateRoute('a', 'shop', s)
    return r && [r.name, r.params.iid ?? r.params.task ?? '', r.query?.tab ?? '', r.hash ?? ''].join(' ').trim()
  }
  const run = { state: 'working', issueIID: 5, milestoneIID: 12, task: 't5' }
  assert.equal(to({ state: 'needsYou', needs: { count: 1 }, run }), 'stream-project  cockpit')
  assert.equal(to({ state: 'working', run }), 'stream-milestone 12 cockpit #issue-5')
  assert.equal(to({ state: 'working', run: { ...run, issueIID: undefined } }), 'stream-milestone 12')
  assert.equal(to({ state: 'working', run: { ...run, milestoneIID: undefined } }), 'stream-project  loose')
  assert.equal(to({ state: 'overdue', run: { ...run, state: 'overdue', action: 'restart' } }), 'task t5')
  assert.equal(to({ state: 'waiting', wait: { kind: 'ci', issueIID: 5, milestoneIID: 12 } }), 'stream-milestone 12 cockpit #issue-5')
  assert.equal(to({ state: 'waiting', wait: { kind: 'suspended' } }), null)
  assert.equal(to({ state: 'idle' }), null)
})

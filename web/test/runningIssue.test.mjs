import assert from 'node:assert/strict'
import { test } from 'node:test'
import { activeText, runningFacts } from '../src/runningIssue.ts'
import { stateRoute } from '../src/stateRoute.ts'

const now = Date.parse('2026-12-29T14:00:00Z')
const at = (sec) => new Date(now - sec * 1000).toISOString()

test('activeText: the last sign of progress, else the age of the step', () => {
  assert.equal(activeText({ progressAt: at(20), stepSince: at(6000) }, now), 'active 20s ago')
  assert.equal(activeText({ progressAt: at(125) }, now), 'active 2m ago')
  assert.equal(activeText({ stepSince: at(6300) }, now), 'for 1h 45m')
  assert.equal(activeText({}, now), '')
})

test('runningFacts: step, progress, age, restarts and CI', () => {
  const w = { step: 'run implementer', progressAt: at(20), since: at(6720), runState: 'working', restarts: 1, ci: 'Running' }
  assert.deepEqual(runningFacts(w, now), ['run implementer', 'active 20s ago', 'run started 1h 52m ago', '1 restart', 'CI running'])
  assert.deepEqual(runningFacts({ runState: 'working' }, now), ['run starts'])
  assert.equal(runningFacts({ ...w, restarts: 2 }, now)[3], '2 restarts')
  assert.equal(runningFacts({ ...w, runState: 'slow', commandSince: at(720) }, now)[0], 'Slow: one command for 12m')
  assert.equal(runningFacts({ ...w, commandSince: at(601) }, now)[0], 'Slow: one command for 10m', 'by time alone')
  assert.equal(runningFacts({ ...w, commandSince: at(600) }, now)[0], 'run implementer')
  assert.equal(runningFacts({ ...w, runState: 'overdue', commandSince: at(960) }, now)[0], 'Overdue: one command for 16m')
  assert.equal(runningFacts({ ...w, runState: 'overdue' }, now)[0], 'Overdue')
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

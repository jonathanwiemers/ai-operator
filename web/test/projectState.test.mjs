import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { SlowAfter } from '../src/generated/views.ts'
import { clockTime } from '../src/format.ts'
import { isStuck, milestoneLine, pausedInCI, rowWork, shownState, stateColor, stateLine } from '../src/projectState.ts'

const now = Date.parse('2026-12-29T14:00:00Z')
const at = (min) => new Date(now - min * 60_000).toISOString()
const run = (over) => ({ state: 'working', issueIID: 1343, milestoneIID: 12, task: 't', since: at(112), ...over })
const waiting = (wait) => ({ state: 'waiting', wait })
const line = (s, t = now) => stateLine(shownState(s, t), t)

test('stateLine: the words of each state', () => {
  const clock = clockTime(at(-40), now)
  for (const [s, want] of [
    [{ state: 'idle' }, 'Idle'],
    [{ state: 'working', runs: 1, run: run() }, 'Working on #1343 for 1h 52m'],
    [{ state: 'working', runs: 1, run: run({ since: undefined }) }, 'Working on #1343'],
    [{ state: 'working', runs: 2, run: run() }, 'Working on #1343 for 1h 52m · 2 runs'],
    [{ state: 'working', runs: 1, run: run({ issueIID: undefined, since: at(4) }) }, 'Planning %12 for 4m'],
    [{ state: 'slow', runs: 1, run: run({ state: 'slow', command: true, since: at(12) }) }, 'Slow: one command for 12m on #1343'],
    [{ state: 'overdue', runs: 1, run: run({ state: 'overdue', command: true, since: at(16), action: 'looks' }) }, 'Overdue: one command for 16m on #1343 · the pilot looks at it'],
    [{ state: 'overdue', runs: 1, run: run({ state: 'overdue', since: at(5), action: 'again', looksAt: at(-40) }) }, `Overdue: #1343 for 5m · the pilot looks again at ${clock}`],
    [{ state: 'overdue', runs: 1, run: run({ state: 'overdue', since: at(5), action: 'restarts' }) }, 'Overdue: #1343 for 5m · the pilot restarts it'],
    [{ state: 'overdue', runs: 1, run: run({ state: 'overdue', since: at(5), action: 'left' }) }, 'Overdue: #1343 for 5m · the pilot leaves it running'],
    [{ state: 'overdue', runs: 1, run: run({ state: 'overdue', issueIID: undefined, since: at(5), action: 'restart' }) }, 'Overdue: %12 for 5m · restart it on the task page'],
    [{ state: 'needsYou', needs: { count: 1, issueIID: 7, since: at(120) } }, 'Needs you: 1 · #7 for 2h'],
    [{ state: 'needsYou', needs: { count: 2, milestoneIID: 12 } }, 'Needs you: 2 · %12'],
    [{ state: 'needsYou', needs: { count: 1 } }, 'Needs you: 1'],
    [{ state: 'needsYou', needs: { count: 1, issueIID: 7 }, runs: 1, run: run({ since: at(3) }) }, 'Needs you: 1 · working on #1343 for 3m'],
    [waiting({ kind: 'usageLimit', issueIID: 3, until: at(-40) }), `Waiting: usage limit until ${clock}`],
    [waiting({ kind: 'usageLimit', until: at(1) }), 'Waiting: usage limit'],
    [waiting({ kind: 'gitlabLimit', until: at(-40) }), `Waiting: GitLab limit until ${clock}`],
    [waiting({ kind: 'budget', issueIID: 3 }), 'Waiting: budget used on #3'],
    [waiting({ kind: 'retry', issueIID: 3 }), 'Waiting: out of memory on #3, starts again'],
    [waiting({ kind: 'suspended' }), 'Waiting: project suspended'],
    [waiting({ kind: 'pause', issueIID: 3, milestoneIID: 12, since: at(90) }), 'Waiting: %12 paused for 1h 30m'],
    [waiting({ kind: 'pause', since: at(90) }), 'Waiting: loose issues paused for 1h 30m'],
    [waiting({ kind: 'ci', issueIID: 1343, since: at(8) }), 'In CI: #1343 for 8m'],
    [waiting({ kind: 'ci', issueIID: 1383, nextIID: 1384, since: at(8) }), '#1383 is in CI, then #1384'],
    [{ ...waiting({ kind: 'ci', issueIID: 1383, nextIID: 1384 }), state: 'needsYou', needs: { count: 1, issueIID: 7, since: at(120) } }, 'Needs you: 1 · #7 for 2h · #1383 is in CI'],
    [waiting({ kind: 'hold', issueIID: 3, since: at(30) }), 'Waiting: #3 held for 30m'],
    [waiting({ kind: 'slot', issueIID: 3, since: at(6) }), 'Waiting for a free slot on #3 for 6m'],
    [waiting({ kind: 'milestone', milestoneIID: 12, behindIID: 10 }), 'Waiting: %12 comes after %10'],
    [waiting({ kind: 'operator', milestoneIID: 12 }), 'Waiting for the next check on %12'],
  ]) {
    assert.equal(line(s), want)
    assert.ok(stateColor[s.state])
  }
})

test('shownState: Working becomes Slow after 10 minutes of one command, without a load', () => {
  const next = run({ state: 'slow', issueIID: 5, command: true, since: at(9) })
  const s = { state: 'working', runs: 2, run: run(), nextSlow: next }
  assert.equal(line(s), 'Working on #1343 for 1h 52m · 2 runs')
  assert.equal(shownState(s, now + 60_000).state, 'working', 'exactly 10 minutes')
  assert.equal(line(s, now + 60_001), 'Slow: one command for 10m on #5 · 2 runs')
  const needs = { ...s, state: 'needsYou', needs: { count: 1 } }
  assert.equal(line(needs, now + 120_000), 'Needs you: 1 · slow: one command for 11m on #5 · 2 runs')
})

test('the web takes the 10 minutes from the server', () => {
  const go = readFileSync(new URL('../../internal/ui/project_state.go', import.meta.url), 'utf8')
  assert.equal(Number(/^const SlowAfter = (\d+) \* time\.Minute$/m.exec(go)?.[1]) * 60e9, SlowAfter)
})

test('rowWork: a paused milestone with a fix in CI says so, a paused one else nothing', () => {
  const ci = waiting({ kind: 'ci', issueIID: 3, nextIID: 4 })
  assert.equal(rowWork('paused', ci), ci)
  assert.ok(pausedInCI('paused', ci) && !pausedInCI('running', ci))
  const pause = waiting({ kind: 'pause', milestoneIID: 12 })
  assert.equal(rowWork('paused', pause), undefined)
  assert.ok(!pausedInCI('paused', pause) && !pausedInCI('paused', undefined))
})

test('isStuck: a pause shows unless the fix of a held issue is in CI, also next to a run', () => {
  const ci = waiting({ kind: 'ci', issueIID: 3 })
  assert.ok(isStuck('Paused', undefined) && isStuck('Paused', waiting({ kind: 'pause', milestoneIID: 12 })))
  assert.ok(!isStuck('Paused', ci) && !isStuck('Paused', { ...ci, state: 'working', run: { state: 'working', issueIID: 2 } }))
  assert.ok(!isStuck('Running', undefined) && !isStuck(undefined, undefined))
})

test('milestoneLine: merged of total, and what is next', () => {
  const m = { iid: 12, title: 'x', merged: 4, total: 9 }
  assert.equal(milestoneLine({ state: 'idle', milestone: { ...m, next: 3 } }), '4 of 9 merged · 3 next')
  assert.equal(milestoneLine({ state: 'idle', milestone: m }), '4 of 9 merged')
  assert.equal(milestoneLine({ state: 'idle' }), '')
})

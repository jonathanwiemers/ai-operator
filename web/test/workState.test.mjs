import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ciTone, clockTime, phaseTone, stageInfo } from '../src/format.ts'
import { queueBadge } from '../src/looseIssues.ts'
import { queueTone as issueQueueTone } from '../src/milestoneQueue.ts'
import { issueStateTone, stateTone } from '../src/milestoneRows.ts'
import { queueTone } from '../src/projectQueue.ts'
import { stateLine } from '../src/projectState.ts'
import { releaseTone } from '../src/releaseRows.ts'
import { taskStatus } from '../src/taskHealth.ts'
import { mergesItself, shownState, stateColor, stateDot, stateWord, wasHeld, workLine, workText } from '../src/workState.ts'

const now = Date.parse('2026-12-29T14:00:00Z')
const ago = (sec) => new Date(now - sec * 1000).toISOString()
const at = (min) => ago(min * 60)
const run = (over) => ({ state: 'working', issueIID: 5, milestoneIID: 12, task: 't', since: at(112), step: '3 run implementer', stepSince: at(100), progressAt: ago(20), ...over })
const work = (r) => ({ state: r.state, runs: 1, run: r })
const waiting = (wait) => ({ state: 'waiting', wait })
const clock = clockTime(at(-40), now)
const hold = { since: at(14 * 60 + 8), fixedAt: at(8), kind: 'findings', reason: '1 blocking review finding' }
const fixed = (wait) => shownState({ ...waiting({ kind: 'ci', issueIID: 5, since: at(8), ...wait }), held: hold }, now)

test('wasHeld: from the hold to its fix, which does not count up', () => {
  assert.equal(mergesItself, 'Merges by itself when green')
  assert.equal(wasHeld(hold), 'Was held for 14h: 1 blocking review finding')
  assert.equal(wasHeld({ ...hold, since: undefined, reason: '' }), 'Was held')
})

test('workLine and workText: next to a badge, and with the word first', () => {
  for (const [s, line, text] of [
    [work(run()), 'For 1h 52m · implementing · active 20s ago', 'Working for 1h 52m · implementing · active 20s ago'],
    // An older agent image: the step shows its age.
    [work(run({ progressAt: undefined })), 'For 1h 52m · implementing for 1h 40m', 'Working for 1h 52m · implementing for 1h 40m'],
    [work(run({ since: undefined, step: undefined, stepSince: undefined, progressAt: undefined })), 'Starting', 'Working: starting'],
    [work(run({ state: 'slow', command: true, since: at(12) })), 'One command for 12m · active 20s ago', 'Slow: one command for 12m · active 20s ago'],
    [work(run({ state: 'slow', command: true, since: at(12), progressAt: undefined })), 'One command for 12m', 'Slow: one command for 12m'],
    [work(run({ state: 'overdue', command: true, since: at(17), action: 'looks' })), 'One command for 17m · the pilot looks at it', 'Overdue: one command for 17m · the pilot looks at it'],
    [work(run({ state: 'overdue', since: at(5), action: 'again', looksAt: at(-40) })), `For 5m · the pilot looks again at ${clock}`, `Overdue for 5m · the pilot looks again at ${clock}`],
    [waiting({ kind: 'usageLimit', until: at(-40) }), `Usage limit until ${clock}`, `Waiting: usage limit until ${clock}`],
    [waiting({ kind: 'usageLimit', until: at(1) }), 'Usage limit', 'Waiting: usage limit'],
    [waiting({ kind: 'gitlabLimit', until: at(-40) }), `GitLab limit until ${clock}`, `Waiting: GitLab limit until ${clock}`],
    [waiting({ kind: 'budget' }), 'Budget used', 'Waiting: budget used'],
    [waiting({ kind: 'retry' }), 'Out of memory, starts again', 'Waiting: out of memory, starts again'],
    [waiting({ kind: 'suspended' }), 'Project suspended', 'Waiting: project suspended'],
    [waiting({ kind: 'suspended', issueIID: 5 }), 'Task suspended', 'Waiting: task suspended'],
    [waiting({ kind: 'pause', milestoneIID: 12, issueIID: 4, since: at(90) }), 'Milestone paused for 1h 30m', 'Waiting: milestone paused for 1h 30m'],
    [waiting({ kind: 'pause', since: at(90) }), 'Queue paused for 1h 30m', 'Waiting: queue paused for 1h 30m'],
    [shownState(waiting({ kind: 'ci', since: at(8) }), now), 'For 8m', 'In CI for 8m'],
    [shownState(waiting({ kind: 'ci' }), now), '', 'In CI'],
    // Held, fixed, and only its pipeline has to end.
    [fixed({ started: true, done: 1, total: 11 }), 'Fixed, 1 of 11 jobs done', 'In CI: fixed, 1 of 11 jobs done'],
    [fixed({ started: true }), 'Fixed, the pipeline runs', 'In CI: fixed, the pipeline runs'],
    [fixed({}), 'Fixed, waits for its pipeline', 'In CI: fixed, waits for its pipeline'],
    [waiting({ kind: 'hold', since: at(120) }), 'Held for 2h', 'Waiting: held for 2h'],
    [waiting({ kind: 'slot', since: at(6) }), 'No free slot for 6m', 'Waiting: no free slot for 6m'],
    [waiting({ kind: 'merge', since: at(4) }), 'Ready to merge for 4m', 'Waiting: ready to merge for 4m'],
    [waiting({ kind: 'review' }), 'Review of the merge request', 'Waiting: review of the merge request'],
    [waiting({ kind: 'dependency', behindIID: 281 }), 'After #281', 'Waiting: after #281'],
    [waiting({ kind: 'milestone', behindIID: 11 }), 'After %11', 'Waiting: after %11'],
    [waiting({ kind: 'operator' }), 'The next check', 'Waiting: the next check'],
    [{ state: 'failed', failed: { kind: 'run', since: at(3) } }, 'The last run failed 3m ago', 'Failed: the last run failed 3m ago'],
    [{ state: 'failed', failed: { kind: 'blocked' } }, 'Stopped at a safety limit', 'Failed: stopped at a safety limit'],
    [{ state: 'failed', failed: { kind: 'problem', since: at(3) } }, 'The last run ended with an open problem 3m ago', 'Failed: the last run ended with an open problem 3m ago'],
    [{ state: 'needsYou', needs: { count: 2 } }, '2 items in the Inbox', 'Needs you: 2 items in the Inbox'],
    [{ ...work(run({ since: at(12) })), state: 'needsYou', needs: { count: 1, since: at(120) } }, '1 item in the Inbox for 2h · working for 12m', 'Needs you: 1 item in the Inbox for 2h · working for 12m'],
    [{ ...work(run({ state: 'slow', command: true, since: at(12) })), state: 'needsYou', needs: { count: 1 } }, '1 item in the Inbox · slow: one command for 12m · active 20s ago', 'Needs you: 1 item in the Inbox · slow: one command for 12m · active 20s ago'],
  ]) {
    assert.equal(workLine(s, now), line)
    assert.equal(workText(s, now), text)
    assert.ok(!line.startsWith(stateWord[s.state]), 'the line repeats the badge')
  }
})

test('Working turns Slow at 10 minutes of one command, without a request', () => {
  const s = { ...work(run()), nextSlow: run({ state: 'slow', command: true, since: at(9) }) }
  const text = (t) => workText(shownState(s, t), t)
  assert.match(text(now + 60_000), /^Working/)
  assert.match(text(now + 60_001), /^Slow: one command for 10m/)
  assert.equal(shownState(s, now + 60_001).state, 'slow')
})

test("a milestone's line is the project's: it names the issue", () => {
  assert.equal(stateLine({ ...work(run({ state: 'slow', command: true, since: at(12), issueIID: 1343 })), runs: 2 }, now), 'Slow: one command for 12m on #1343 · 2 runs')
})

test('one meaning per colour', () => {
  const [purple, green, red, orange] = [['progress'], ['success'], ['danger'], ['warning']]
  const grey = ['neutral', 'muted']
  for (const [tone, want, what] of [
    [stateColor.working, purple], [stateColor.inCI, purple], [stateColor.slow, purple], [stateColor.overdue, red], [stateColor.failed, red],
    [stateColor.waiting, grey], [stateColor.idle, grey], [stateColor.needsYou, orange],
    ...['planned', 'waiting', 'paused'].map((s) => [stateTone(s), grey, s]), [stateTone('running'), purple], [stateTone('done'), green],
    ...['planned', 'pending', 'skipped', 'closed'].map((s) => [issueStateTone(s), grey, s]), [issueStateTone('active'), purple], [issueStateTone('merged'), green],
    ...['holding', 'waiting', 'paused', 'budget'].map((state) => [queueTone({ state }), grey, state]), [queueTone({ state: 'running' }), purple],
    ...['Pending', 'Skipped'].map((s) => [issueQueueTone(s), grey, s]), [issueQueueTone('Active'), purple], [issueQueueTone('Merged'), green],
    [queueBadge.needsYou.tone, orange], [queueBadge.onIt.tone, purple], [queueBadge.working.tone, purple], [queueBadge.left.tone, grey], [queueBadge.next.tone, grey],
    [stageInfo.working.tone, purple], [stageInfo.failed.tone, red], [stageInfo.blocked.tone, red],
    [stageInfo.ci.tone, purple], ...['pending', 'waiting', 'review'].map((s) => [stageInfo[s].tone, grey, s]),
    ...['Pending', 'Queued', 'Waiting', 'Idle', 'Hibernated', 'Archived'].map((s) => [phaseTone(s), grey, s]), [phaseTone('Running'), purple], [phaseTone('Blocked'), red],
    [taskStatus({ suspend: true }).tone, grey],
    ...['Pending', 'Running', 'Fixing'].map((s) => [ciTone(s), purple, s]), [ciTone('Success'), green], [ciTone('Failed'), red], [ciTone('BaseFailing'), red], [ciTone('Canceled'), grey],
    ...['Planned', 'Waiting', 'Dropped', 'NotNeeded'].map((s) => [releaseTone(s), grey, s]), [releaseTone('Running'), purple], [releaseTone('Released'), green], [releaseTone('Failed'), red],
  ]) {
    assert.ok(want.includes(tone), `${what ?? ''} is ${tone}, want ${want}`)
  }
  // A dot has the colour of its word, and only needs you is orange.
  for (const [s, dot] of Object.entries(stateDot)) {
    assert.equal(dot === 'bg-(--accent-2)', s === 'needsYou')
    assert.equal(dot.includes('--tone-progress'), stateColor[s] === 'progress')
    assert.equal(dot.includes('--tone-danger'), stateColor[s] === 'danger')
  }
})

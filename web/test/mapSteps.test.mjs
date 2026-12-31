// The five steps of an issue on its page on the live map (src/map/steps.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { findingsOf, roundLine, roundsOf, stepAt, stepsOf } from '../src/map/steps.ts'

const now = Date.parse('2026-12-31T12:00:00Z')
const ago = (min) => new Date(now - min * 60_000).toISOString()
const card = (state, info = {}) => ({ state, issueInfo: { state: 'active', ...info } })
const run = (step) => ({ state: 'working', run: { state: 'working', task: 't', since: ago(8), step } })
const wait = (kind) => ({ state: 'waiting', wait: { kind, since: ago(8) } })
const task = (status) => ({ status })
const at = (facts) => stepAt({ now, ...facts })
const steps = (facts) => Object.fromEntries(stepsOf({ now, ...facts }).map((s) => [s.key, s]))

test('the step an issue is at', () => {
  const cases = [
    ['nothing began', { card: card('waiting', { state: 'pending' }) }, null],
    ['a run without a step', { card: card('running', { work: run() }) }, 'write'],
    ['a run that writes', { card: card('running', { work: run('implementing') }) }, 'write'],
    ['a run in review', { card: card('running', { work: run('reviewing (round 2)') }) }, 'review'],
    ['a run that fixes what a review found', { card: card('running', { work: run('fixing review findings') }) }, 'review'],
    ['a run that fixes CI', { card: card('running', { work: run('fixing CI') }) }, 'ci'],
    ['its pipeline runs', { card: card('running', { work: wait('ci') }) }, 'ci'],
    ['it waits for its merge', { card: card('waiting', { work: wait('merge') }) }, 'merge'],
    ['stopped with findings', { card: card('needsYou'), task: task({ run: { runCount: 3, blockingFindings: 2 } }) }, 'review'],
    ['stopped with a red pipeline', { card: card('failed'), task: task({ run: { runCount: 3, pushedSHA: 'a' }, ci: { sha: 'a', state: 'Failed' } }) }, 'ci'],
    ['stopped, green', { card: card('needsYou'), task: task({ run: { runCount: 3, pushedSHA: 'a' }, ci: { sha: 'a', state: 'Success' } }) }, 'merge'],
    ['the pipeline is of an older push', { card: card('needsYou'), task: task({ run: { runCount: 3, pushedSHA: 'b' }, ci: { sha: 'a', state: 'Success' } }) }, 'write'],
    ['held before its first run', { card: card('paused', { state: 'pending', hold: 'CI is red' }) }, null],
    ['merged, a release is to come', { card: card('done', { state: 'merged' }), release: { state: 'Planned' } }, 'release'],
    ['merged, none is', { card: card('done', { state: 'merged' }) }, 'over'],
    ['released', { card: card('done', { state: 'merged' }), version: '2026.12.1' }, 'over'],
    ['skipped', { card: card('done', { state: 'skipped' }) }, null],
    ['a card without its facts', { card: { state: 'running' } }, null],
  ]
  for (const [name, facts, want] of cases) assert.equal(at(facts), want, name)
})

test('a released issue has every step behind it, with what is not known said so', () => {
  const s = steps({ card: card('done', { state: 'merged', mergedAt: ago(60), mergeRequestIID: 9 }), version: '2026.12.1' })
  assert.deepEqual(Object.values(s).map((x) => x.state), ['done', 'unknown', 'unknown', 'done', 'done'])
  assert.equal(s.review.line, 'Not known')
  assert.match(s.merge.line, /^!9 · /)
  assert.equal(s.release.line, '2026.12.1')
})

test('the step it is at says what it does, those to come say little', () => {
  const s = steps({ card: card('running', { work: run('reviewing') }), task: task({ run: { runCount: 2, mergeRequestIID: 9 } }), release: { state: 'Planned', afterIssue: 7 } })
  assert.deepEqual(Object.values(s).map((x) => x.state), ['done', 'now', 'next', 'next', 'next'])
  assert.equal(s.write.line, '2 runs')
  assert.match(s.review.line, /reviewing/)
  assert.equal(s.ci.line, '')
  assert.equal(s.merge.line, '!9 is open')
  assert.equal(s.release.line, 'With the next release, after #7')
})

test('an issue that waits says for what, one left out has no steps to come', () => {
  const s = steps({ card: card('waiting', { state: 'pending', waitsFor: [3, 4] }) })
  assert.equal(s.write.line, 'Starts after #3, #4')
  assert.equal(s.release.state, 'none')
  assert.ok(Object.values(steps({ card: card('done', { state: 'skipped' }) })).every((x) => x.state === 'none' && !x.line))
})

test('a round is clean only when nothing was found and everyone answered', () => {
  assert.equal(roundLine({ reviewers: 3 }), 'Nothing to fix')
  assert.equal(roundLine({ reviewers: 3, blocking: 2, other: 1 }), '2 to fix, 1 remark')
  assert.equal(roundLine({ reviewers: 3, errors: 1 }), 'Nothing found, 1 of 3 reviewers failed')
  assert.equal(roundLine({ reviewers: 3, errors: 3 }), 'Nobody could review it')
  assert.equal(roundLine({ errors: 1 }), 'Nobody could review it')
})

test('findings belong to a round by its run and its number', () => {
  const rounds = roundsOf([{ run: 2, round: 1, blocking: 1 }, { run: 1, round: 1, blocking: 2, other: 1 }])
  assert.deepEqual(rounds.map((r) => r.run), [1, 2])
  const all = [
    { run: 1, round: 1, title: 'A', file: 'a.go' },
    { run: 1, round: 1, title: 'B', file: 'a.go' },
    { run: 2, round: 1, title: 'B', file: 'a.go' },
  ]
  const first = findingsOf(rounds[0], rounds, all)
  assert.deepEqual(first.findings.map((f) => [f.title, f.gone]), [['A', true], ['B', false]])
  assert.equal(first.missing, 1)
  // A later round that failed in part, or whose findings are not all known, says nothing.
  for (const later of [{ run: 2, round: 1, blocking: 1, errors: 1 }, { run: 2, round: 1, blocking: 2 }])
    assert.ok(findingsOf(rounds[0], [rounds[0], later], all).findings.every((f) => !f.gone))
  assert.deepEqual(findingsOf(rounds[0], rounds, undefined), { findings: [], missing: 3 })
})

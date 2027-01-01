// The five steps of an issue on its page on the live map (src/map/steps.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { findingsOf, ofCard, ofTask, roundLine, roundsOf, stepAt, stepsOf } from '../src/map/steps.ts'

const now = Date.parse('2026-12-31T12:00:00Z')
const ago = (min) => new Date(now - min * 60_000).toISOString()
const card = (state, info = {}) => ({ state, issueInfo: { state: 'active', ...info } })
const run = (step) => ({ state: 'working', run: { state: 'working', task: 't', since: ago(8), step } })
const wait = (kind) => ({ state: 'waiting', wait: { kind, since: ago(8) } })
const task = (status) => ({ status })
const read = ({ task, ...facts }) => ({ now, run: ofTask(task), ...facts })
const at = (facts) => stepAt(read(facts))
const steps = (facts) => Object.fromEntries(stepsOf(read(facts)).map((s) => [s.key, s]))

test('the step an issue is at', () => {
  const cases = [
    ['nothing began', { card: card('waiting', { state: 'pending' }) }, null],
    ['a run without a step', { card: card('running', { work: run() }) }, 'write'],
    ['a run that writes', { card: card('running', { work: run('3 run implementer, step 2') }) }, 'write'],
    ['a run in review', { card: card('running', { work: run('6 review round 2') }) }, 'review'],
    ['a run that fixes what a review found', { card: card('running', { work: run('7 fix round 1') }) }, 'review'],
    ['a run that fixes CI', { card: card('running', { work: run('2 read failed CI jobs') }) }, 'ci'],
    ['a run that starts CI', { card: card('running', { work: run('14 start pipeline') }) }, 'ci'],
    ['a run that takes in the default branch', { card: card('running', { work: run('4 merge main') }) }, 'write'],
    ['a run that ends that', { card: card('running', { work: run('9 conclude merge') }) }, 'write'],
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

// The card has the facts the server reads from the same task (internal/ui/map_facts.go).
test('the large card and the page name the same steps', () => {
  const round = { run: 1, round: 1, reviewers: 3, blocking: 2 }
  const release = { id: 1, state: 'Planned', afterIssue: 9 }
  const out = { id: 1, state: 'Released', version: '2026.12.1', afterIssue: 7 }
  const red = { ci: { sha: 'a', state: 'Failed' }, run: { runCount: 2, pushedSHA: 'a', reviewRounds: [round, { ...round, round: 2, blocking: 0 }], mergeRequestIID: 9 } }
  const facts = { runs: 2, rounds: 2, review: { ...round, round: 2, blocking: 0 }, ci: 'Failed', mergeRequest: { iid: 9 } }
  const jobs = { pipelineID: 1, passed: 9, failed: 1, items: [{ id: 1, name: 'lint', state: 'Failed' }] }
  const cases = [
    ['its first run', card('running', { work: run('3 run implementer') }), { run: {} }, {}, 'write'],
    ['its first run, paused by a limit', card('waiting', { work: wait('usageLimit') }), { run: { lastActivityTime: ago(5), lastResult: 'Deferred' } }, {}, 'write'],
    ['a later run', card('running', { work: run('3 run implementer') }), red, facts, 'write'],
    ['in review', card('running', { work: run('6 review round 2') }), { run: { runCount: 1 } }, { runs: 1 }, 'review'],
    ['its pipeline runs', card('running', { work: wait('ci') }), { ...red, ci: { sha: 'a', state: 'Running' } }, { ...facts, ci: 'Running' }, 'ci', release],
    ['red', card('failed'), red, facts, 'ci', release],
    ['stopped with findings', card('needsYou'), { run: { runCount: 1, blockingFindings: 2, reviewRounds: [round] } }, { runs: 1, blocking: 2, rounds: 1, review: round }, 'review'],
    ['green, before its merge', card('waiting', { work: wait('merge') }), { ...red, ci: { sha: 'a', state: 'Success' } }, { ...facts, ci: 'Success' }, 'merge', release],
    ['merged, its release is to come', card('done', { state: 'merged', mergedAt: ago(5) }), red, facts, 'release', release],
    ['merged, its release failed', card('done', { state: 'merged', mergedAt: ago(5) }), red, facts, 'release', { ...release, state: 'Failed', reason: 'no runner' }],
    ['released', card('done', { state: 'merged', mergedAt: ago(5) }), red, facts, 'over', out],
    ['merged, no release', card('done', { state: 'merged', mergedAt: ago(5) }), red, facts, 'over'],
  ]
  for (const [name, issue, status, facts, want, release] of cases) {
    const c = { ...issue, iid: 7, milestoneIID: 12, pipelines: [{ jobs }] }
    const page = read({ card: c, task: task(status), jobs, release, version: release?.version, releasesKnown: true })
    // A merged issue's facts have no reason: it is on the release's card.
    const { reason, ...short } = release ?? {}
    const large = ofCard({ ...c, issueInfo: { ...c.issueInfo, facts: { ...facts, release: release && short } } }, now, { releaseInfo: { reason } })
    assert.equal(stepAt(large), want, name)
    assert.deepEqual(stepsOf(large), stepsOf(page), name)
  }
})

test('a large card says no release only where that is known', () => {
  const release = (more) => stepsOf(ofCard({ ...card('running', { work: run(), ...more }), iid: 7, ...(more.loose ? {} : { milestoneIID: 12 }) }, now)).at(-1).state
  assert.equal(release({ facts: { runs: 1 } }), 'none')
  assert.equal(release({ facts: { runs: 1 }, loose: true }), 'unknown')
  assert.equal(release({}), 'unknown')
})

test('a released issue has every step behind it, with what is not known said so', () => {
  const s = steps({ card: card('done', { state: 'merged', mergedAt: ago(60), mergeRequestIID: 9 }), version: '2026.12.1' })
  assert.deepEqual(Object.values(s).map((x) => x.state), ['done', 'unknown', 'unknown', 'done', 'done'])
  assert.equal(s.review.line, 'Not known')
  assert.match(s.merge.line, /^!9 · /)
  assert.equal(s.release.line, '2026.12.1')
})

test('the step it is at says what it does, those to come say little', () => {
  const s = steps({ card: card('running', { work: run('5 review round 1') }), task: task({ run: { runCount: 2, mergeRequestIID: 9 } }), release: { state: 'Planned', afterIssue: 7 } })
  assert.deepEqual(Object.values(s).map((x) => x.state), ['done', 'now', 'next', 'next', 'next'])
  assert.equal(s.write.line, '2 runs')
  assert.match(s.review.line, /reviewing/)
  assert.equal(s.ci.line, '')
  assert.equal(s.merge.line, '!9 is open')
  assert.equal(s.release.line, 'With the next release, after #7')
})

test('the CI step of a fix in CI runs like any other', () => {
  const work = { ...wait('ci'), held: { kind: 'findings', reason: 'x' } }
  const s = steps({ card: card('running', { work }), task: task({ run: { runCount: 2, pushedSHA: 'a' }, ci: { sha: 'a', state: 'Running' } }), jobs: { passed: 1, failed: 1, running: 9 } })
  assert.deepEqual([s.ci.state, s.ci.line, s.merge.state], ['now', 'Fixed, 2 of 11 jobs done', 'next'])
})

test('a later run says that the steps before it were there already', () => {
  const s = steps({ card: card('running', { work: run('4 merge main') }), task: task({ run: { runCount: 2, reviewRounds: [{ run: 1, round: 1 }, { run: 1, round: 2 }] }, ci: { state: 'Failed' } }), releasesKnown: true })
  assert.deepEqual(Object.values(s).map((x) => x.state), ['now', 'next', 'next', 'next', 'none'])
  assert.equal(s.review.line, '2 rounds so far')
  assert.equal(s.ci.line, 'The last one: failed')
})

test('that no release comes is said only when the releases are known', () => {
  const merged = { card: card('done', { state: 'merged' }) }
  const line = (f) => { const { state, line } = steps(f).release; return [state, line] }
  assert.deepEqual(line({ ...merged, releasesKnown: true }), ['none', 'Not planned'])
  assert.deepEqual(line(merged), ['unknown', 'Not known'])
  assert.deepEqual(line({ card: card('running', { work: run() }) }), ['unknown', 'Not known'])
})

test('its own release and its pipeline are said in words', () => {
  const s = steps({ card: { ...card('running', { work: wait('ci') }), iid: 7 }, task: task({ ci: { state: 'Running' } }), release: { state: 'Planned', afterIssue: 7 } })
  assert.equal(s.ci.line, 'The pipeline runs for 8m')
  assert.equal(s.release.line, 'With the release right after it')
  const ci = (work, state) => steps({ card: card('running', { work }), task: task({ ci: { state } }) }).ci.line
  assert.equal(ci(wait('ci'), 'Fixing'), 'For 8m · Fixing')
  const pushed = (sha) => steps({ card: card('running', { work: wait('ci') }), task: task({ run: { pushedSHA: 'new' }, ci: { sha, state: 'Failed' } }) }).ci.line
  assert.equal(pushed('old'), 'The pipeline runs for 8m')
  assert.equal(pushed('new'), 'For 8m · Failed')
  // The result there is of the pipeline before.
  assert.equal(ci(run('14 start pipeline'), 'Failed'), 'For 8m · starting CI')
})

test('CI and the release say their jobs, where they are known', () => {
  const jobs = { pipelineID: 1, passed: 9, running: 1, waiting: 2 }
  const red = { pipelineID: 1, passed: 9, failed: 1, items: [{ id: 1, name: 'lint', state: 'Failed' }] }
  const ci = (jobs, state, work = wait('ci')) => steps({ card: card('running', { work }), jobs, task: state && task({ ci: { state } }) }).ci.line
  assert.equal(ci(jobs, 'Running'), '9 of 12 jobs passed · 8m')
  assert.equal(ci(jobs), '9 of 12 jobs passed · 8m')
  assert.equal(ci(red, 'Failed'), 'For 8m · 1 job failed: lint')
  assert.equal(ci(red, 'Fixing'), 'For 8m · Fixing · 1 job failed: lint')
  assert.equal(ci({ pipelineID: 1 }, 'Running'), 'The pipeline runs for 8m')
  const past = (jobs, state) => ci(jobs, state, wait('merge'))
  assert.equal(past({ pipelineID: 1, passed: 12 }, 'Success'), '12 of 12 jobs passed')
  assert.equal(past({ pipelineID: 1, passed: 11, mayFail: 1 }, 'Success'), 'Passed · 11 of 12 jobs passed')
  assert.equal(past(undefined, 'Success'), 'Passed')
  assert.equal(past(jobs), '9 of 12 jobs passed')
  const release = (state, releaseJobs) => steps({ card: card('done', { state: 'merged' }), release: { state }, releaseJobs }).release.line
  assert.match(release('Running', jobs), /Is being released now · 9 of 12 jobs passed$/)
  assert.match(release('Failed', red), /The release failed · 1 job failed: lint$/)
  assert.equal(release('Running'), 'Is being released now')
})

test('an issue that waits says for what, one left out has no steps to come', () => {
  const s = steps({ card: card('waiting', { state: 'pending', waitsFor: [3, 4] }), releasesKnown: true })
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

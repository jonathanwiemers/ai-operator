// The CI jobs on the live map in words, rows and parts of a ring (src/map/jobs.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { jobRows, jobsCount, jobsLine, jobsTogether, jobsWords, pipelinesOf, ringOf, ringPaths } from '../src/map/jobs.ts'

const now = Date.parse('2026-12-31T12:00:00Z')
const ago = (sec) => new Date(now - sec * 1000).toISOString()
const job = (id, state, name = `job-${id}`, rest = {}) => ({ id, name, state, ...rest })
const url = 'https://gitlab.com/acme/shop/-/pipelines/9'

test('how far a pipeline is, and what failed', () => {
  assert.equal(jobsLine({ passed: 9, running: 1, waiting: 2 }), '9 of 12 jobs passed')
  assert.equal(jobsLine({ passed: 1 }), '1 of 1 job passed')
  assert.equal(jobsLine({ failed: 2, passed: 3, items: [job(1, 'Failed', 'lint'), job(2, 'Failed', 'test'), job(3, 'Passed')] }), '2 jobs failed: lint, test')
  const many = Array.from({ length: 5 }, (_, i) => job(i, 'Failed', `t${i}`))
  assert.equal(jobsLine({ failed: 40, items: many }), '40 jobs failed: t0, t1, t2 and 37 more')
  assert.equal(jobsCount({ passed: 9, waiting: 3 }), '9 of 12')
})

test('a job that may fail and did is named so and is not a failed one', () => {
  const jobs = { passed: 2, mayFail: 1, items: [job(1, 'MayFail', 'audit')] }
  assert.equal(jobsLine(jobs), '2 of 3 jobs passed')
  assert.equal(jobsWords(jobs), '2 of 3 jobs passed, 1 may fail')
  assert.equal(jobsWords({ failed: 1, passed: 2, notRun: 1 }), '1 job failed, 2 passed, 1 did not run')
  assert.deepEqual(jobRows({ jobs }, now).rows.map((r) => [r.word, r.mark]), [['May fail', 'off']])
})

test('nothing is said without stored jobs', () => {
  for (const jobs of [undefined, { pipelineID: 9 }, { pipelineID: 9, passed: 0, items: [] }]) {
    assert.deepEqual([jobsCount(jobs), jobsLine(jobs), jobsWords(jobs), ringOf(jobs)], ['', '', '', []])
  }
  assert.equal(jobsTogether([]), undefined)
  assert.equal(jobsTogether(undefined), undefined)
  assert.deepEqual(pipelinesOf({}, undefined), [])
  assert.deepEqual(pipelinesOf({}, { status: { ci: { sha: 'a', state: 'Running' } } }), [])
})

test('a ring has a part per job, up to 30', () => {
  assert.deepEqual(ringOf({ passed: 1 }), ['passed'])
  assert.deepEqual(ringOf({ notRun: 1, waiting: 1, running: 1, failed: 1, mayFail: 1, passed: 1 }), ['passed', 'mayFail', 'failed', 'running', 'waiting', 'notRun'])
  assert.equal(ringOf({ passed: 9, running: 1, waiting: 2 }).length, 12)
  assert.equal(ringOf({ passed: 30 }).length, 30)
  const count = (jobs) => ringOf(jobs).reduce((n, s) => ({ ...n, [s]: (n[s] ?? 0) + 1 }), {})
  assert.deepEqual(count({ passed: 30, waiting: 15 }), { passed: 20, waiting: 10 })
  assert.deepEqual(count({ passed: 200, mayFail: 1, failed: 1, running: 1, waiting: 1, notRun: 1 }), { passed: 25, mayFail: 1, failed: 1, running: 1, waiting: 1, notRun: 1 })
  for (let n = 31; n < 80; n++) {
    const parts = count({ passed: n - 7, running: 3, waiting: 3, failed: 1 })
    assert.equal(Object.values(parts).reduce((a, b) => a + b), 30)
    assert.equal(parts.failed, 1)
  }
})

test('every part of a ring has some length and a gap beside it, at every size', () => {
  const all = { passed: 20, mayFail: 1, failed: 1, running: 3, waiting: 3, notRun: 2 }
  for (const jobs of [all, { waiting: 2, notRun: 2 }, { passed: 1, notRun: 1 }])
    for (const size of [10, 16, 24, 40, 80, 120, 240]) {
      const parts = ringPaths(ringOf(jobs), size)
      const turn = (2 * Math.PI) / parts.length
      for (const [n, p] of parts.entries()) {
        for (const [from, to] of [p.outer, p.inner]) {
          assert.ok(to - from >= turn * 0.29, `${p.state} at ${size} px is ${((to - from) / turn).toFixed(2)} of its place`)
          assert.ok(from > n * turn && to < (n + 1) * turn, `${p.state} at ${size} px has its gaps`)
        }
        assert.doesNotMatch(p.d, /NaN|-\d/)
      }
    }
  // What did not run is as long as what passed.
  const long = (p) => (p.outer[1] - p.outer[0]).toFixed(1)
  const parts = ringPaths(ringOf(all), 40)
  assert.equal(long(parts.at(-1)), long(parts[0]))
})

test('a row has the order, the time and the log of its job', () => {
  const items = [
    job(1, 'Failed', 'lint', { stage: 'test', startedAt: ago(300), finishedAt: ago(180) }),
    job(2, 'Running', 'e2e', { startedAt: ago(240) }),
    job(3, 'Waiting', 'deploy'),
    job(4, 'Passed', 'quick', { startedAt: ago(20), finishedAt: ago(5) }),
  ]
  const { rows, more } = jobRows({ url, jobs: { failed: 1, running: 1, waiting: 1, passed: 1, items } }, now)
  assert.deepEqual(rows.map((r) => [r.name, r.stage, r.word, r.time]), [['lint', 'test', 'Failed', '2m'], ['e2e', '', 'Running', 'for 4m'], ['deploy', '', 'Waiting', ''], ['quick', '', 'Passed', '<1m']])
  assert.equal(rows[0].url, 'https://gitlab.com/acme/shop/-/jobs/1')
  assert.equal(more, 0)
  const link = (u) => jobRows({ url: u, jobs: { failed: 1, items } }, now).rows[0].url
  assert.deepEqual([undefined, '', 'javascript:alert(1)//-/pipelines/9', 'https://gitlab.com/acme'].map(link), [undefined, undefined, undefined, undefined])
  assert.equal(link(`${url}?a=1#b`), 'https://gitlab.com/acme/shop/-/jobs/1')
})

test('of 45 jobs the list has 30 and says how many more', () => {
  const items = Array.from({ length: 30 }, (_, i) => job(i + 1, 'Passed'))
  const { rows, more } = jobRows({ url, jobs: { passed: 45, items } }, now)
  assert.deepEqual([rows.length, more, jobsLine({ passed: 45, items })], [30, 15, '45 of 45 jobs passed'])
})

test('the jobs of an issue are those of its card, else of its task', () => {
  const stored = { sha: 'a', pipelineID: 9, pipelineURL: url, jobs: { pipelineID: 9, passed: 2 }, companions: [{ project: 'acme/api', pipelineID: 11, jobs: { pipelineID: 11, failed: 1, passed: 1 } }, { project: 'acme/old', pipelineID: 12, jobs: { pipelineID: 10, passed: 1 } }] }
  const task = (ci, pushedSHA = 'a') => ({ status: { ci, run: { pushedSHA } } })
  assert.deepEqual(pipelinesOf({}, task(stored)).map((p) => [p.project, p.url]), [[undefined, url], ['acme/api', undefined]])
  assert.deepEqual(pipelinesOf({}, task(stored, 'b')), [])
  assert.deepEqual(pipelinesOf({}, task({ ...stored, pipelineID: 8, companions: [] })), [])
  const card = { pipelines: [{ jobs: { pipelineID: 9, passed: 3 } }] }
  assert.equal(pipelinesOf(card, task(stored)), card.pipelines)
  assert.equal(jobsWords(jobsTogether(pipelinesOf({}, task(stored)))), '1 job failed, 3 passed')
})

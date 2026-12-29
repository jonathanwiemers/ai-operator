// Tests of src/jobs.ts: npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { callbackText, figuresText, jobCost, jobDuration, jobSpan, jobTitle, loadJobs, slotsText, stateFromQuery, toolName } from '../src/jobs.ts'

const at = (sec) => new Date(Date.parse('2026-12-29T10:00:00Z') + sec * 1000).toISOString()

test('jobTitle: the title of the app, else its name and the start of the UID', () => {
  const job = { client: 'art', uid: '0bd3ff71-9d4e-4b5e' }
  assert.equal(jobTitle({ ...job, title: 'Postcard' }), 'Postcard')
  assert.equal(jobTitle(job), 'Art job 0bd3ff71')
})

test('jobSpan and jobDuration: seconds count, a running job goes on, one that never started has none', () => {
  assert.deepEqual([-5, 0, 45, 60, 80, 3599, 3600, 3900].map((s) => jobSpan(s * 1000)), ['0 s', '0 s', '45 s', '1 min', '1 min 20 s', '59 min 59 s', '1 h', '1 h 5 min'])
  assert.equal(jobDuration({ startedAt: at(0), finishedAt: at(80) }, Date.parse(at(500))), '1 min 20 s')
  assert.equal(jobDuration({ startedAt: at(0) }, Date.parse(at(30))), '30 s')
  assert.equal(jobDuration({ finishedAt: at(80) }, Date.parse(at(500))), '')
})

test('jobCost and figuresText: an unknown cost is never $0', () => {
  assert.equal(jobCost({ costUSD: 0.21, startedAt: at(0) }), '$0.21')
  assert.equal(jobCost({ startedAt: at(0), finishedAt: at(9) }), 'Cost unknown')
  assert.equal(jobCost({ startedAt: at(0) }), '')
  assert.equal(jobCost({ finishedAt: at(9) }), '')
  assert.equal(figuresText({ jobs: 0, costUSD: 0, costUnknown: 0 }), 'No jobs')
  assert.equal(figuresText({ jobs: 1, costUSD: 0.2, costUnknown: 0 }), '1 job · $0.20')
  assert.equal(figuresText({ jobs: 12, costUSD: 1.84, costUnknown: 1 }), '12 jobs · $1.84, 1 of unknown cost')
})

test('slotsText, toolName, callbackText and stateFromQuery', () => {
  assert.equal(slotsText({ running: 1, slots: 3, waiting: 0 }), '1 of 3 running')
  assert.equal(slotsText({ running: 3, slots: 3, waiting: 2 }), '3 of 3 running · 2 waiting')
  assert.deepEqual(['mcp__art__save_image', 'mcp__my_art__a__b', 'WebSearch'].map(toolName), ['save_image', 'a__b', 'WebSearch'])
  assert.equal(callbackText({ callback: 'failed', finishedAt: at(9) }), 'Failed')
  assert.equal(callbackText({ finishedAt: at(9) }), 'None')
  assert.deepEqual(['failed', 'done', 'toString', undefined, ['failed']].map(stateFromQuery), ['failed', '', '', '', ''])
})

test('loadJobs: reads on until it has enough, and lists a job once', async () => {
  const pages = { '': { jobs: ['a', 'b'], next: 'p2' }, p2: { jobs: ['b', 'c'], next: 'p3' }, p3: { jobs: ['d'] } }
  const reads = []
  const read = async (before = '') => {
    reads.push(before)
    return { apps: [], history: 'on', next: pages[before].next, jobs: pages[before].jobs.map((uid) => ({ uid })) }
  }
  const uids = (v) => v.jobs.map((j) => j.uid).join('')
  const first = await loadJobs(read, 0)
  assert.deepEqual([uids(first), first.next, reads], ['ab', 'p2', ['']])
  const more = await loadJobs(read, 3)
  assert.deepEqual([uids(more), more.next], ['abc', 'p3'])
  const all = await loadJobs(read, 50)
  assert.deepEqual([uids(all), all.next], ['abcd', undefined])
})

test('loadJobs: says that the history failed on a later page', async () => {
  const read = async (before) => (before ? { apps: [], jobs: [], history: 'down' } : { apps: [], jobs: [{ uid: 'a' }], next: 'p2', history: 'on' })
  assert.equal((await loadJobs(read, 1)).history, 'on')
  assert.equal((await loadJobs(read, 2)).history, 'down')
})

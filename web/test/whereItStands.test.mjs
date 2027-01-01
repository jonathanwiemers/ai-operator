// Tests of src/whereItStands.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { whereItStands } from '../src/whereItStands.ts'

const now = Date.parse('2026-12-03T12:00:00Z')

const item = (iid, state, lane, extra = {}) => ({ iid, title: `Issue ${iid}`, state, lane, ...extra })
const four = (last) => [item(916, 'Merged', 'done'), item(917, 'Merged', 'done'), item(918, 'Merged', 'done'), last]
const prompt = (id, issueIID, question = `${id}?`) => ({ id, kind: 'assessment', question, options: [], state: 'open', ...(issueIID ? { issueIID } : {}) })
// needs are Inbox items of problems of these issues; 0 is the milestone.
const needs = (...iids) => iids.map((iid) => ({ kind: 'problem', key: `p${iid}`, ...(iid && { issueIID: iid }) }))
const milestone = (over) => ({ iid: 72, title: 'Desk', state: 'running', issues: [], prompts: [], tasks: [], ...over })

test('whereItStands: running, nothing needs you, says what it waits for', () => {
  const w = whereItStands(
    milestone({ autopilot: { phase: 'Running', holds: [], items: four(item(920, 'Active', 'ready')) } }),
    now,
  )
  assert.equal(w.line, 'Running · 3/4 merged · #920 ready to land')
  assert.equal(w.top, undefined)
  assert.deepEqual(w.rest, [])
})

test('whereItStands: the most advanced item wins: landing before running', () => {
  const w = whereItStands(
    milestone({
      autopilot: { phase: 'Running', holds: [], items: [item(921, 'Active', 'running'), item(920, 'Active', 'landing')] },
    }),
    now,
  )
  assert.equal(w.line, 'Running · 0/2 merged · #920 merging')
})

test('whereItStands: paused with a hold names the held issue and its reason', () => {
  const hold = { iid: 919, title: 'Web', kind: 'ciFailed', reason: 'CI is red on web', since: '2026-12-03T10:00:00Z' }
  const w = whereItStands(
    milestone({
      state: 'paused',
      inbox: needs(919),
      issues: [{ iid: 919, title: 'Web', state: 'active' }],
      autopilot: { phase: 'Paused', pauseKind: 'ciFailed', pausedFor: 919, pauseIssue: 919, pausedReason: 'CI is red on web', holds: [hold], items: four(item(919, 'Active', 'held', { hold })) },
    }),
    now,
  )
  assert.equal(w.line, 'Paused · 3/4 merged · #919 needs you: CI is red on web')
  assert.equal(w.top.kind, 'problem')
  assert.equal(w.top.problem.iid, 919)
  assert.equal(w.top.problem.paused, true)
})

test('whereItStands: a pause without a reason uses its kind, the milestone without an issue', () => {
  const w = whereItStands(milestone({ state: 'paused', inbox: needs(0), autopilot: { phase: 'Paused', pauseKind: 'release', holds: [], items: [] } }), now)
  assert.equal(w.line, 'Paused · The milestone needs you: The final release failed twice')
})

test('whereItStands: the summary of a pause and of a hold says what is wrong', () => {
  const report = (what) => ({ summary: { what, by: 'pilot', at: '' }, tried: [] })
  const pause = { phase: 'Paused', pauseKind: 'stuck', pausedReason: 'stuck: nothing', report: report('#14 waits for #12, which was skipped.'), holds: [], items: [] }
  assert.equal(whereItStands(milestone({ state: 'paused', inbox: needs(0), autopilot: pause }), now).line, 'Paused · The milestone needs you: #14 waits for #12, which was skipped.')
  const hold = { iid: 919, title: '', kind: 'ciRed', reason: 'red', since: '', report: report('The lint image is too old.') }
  assert.equal(whereItStands(milestone({ inbox: needs(919), autopilot: { phase: 'Running', holds: [hold], items: [] } }), now).top.text, '#919 needs you: The lint image is too old.')
})

test('whereItStands: an owner paused it, or left a problem: nobody is needed', () => {
  const owner = { phase: 'Paused', pauseKind: 'owner', pausedReason: 'paused by @ada', holds: [], items: [] }
  assert.equal(whereItStands(milestone({ state: 'paused', autopilot: owner }), now).line, 'Paused · The milestone is paused: paused by @ada')
  const left = { iid: 919, kind: 'ciRed', reason: 'red', report: { tried: [], leftByOwner: true } }
  assert.equal(whereItStands(milestone({ autopilot: { phase: 'Running', holds: [left], items: [] } }), now).top.text, '#919 was left as it is: red')
})

test('whereItStands: #1383 before and after its fix, and next to one that needs you', () => {
  const ci = { state: 'waiting', wait: { kind: 'ci', issueIID: 1383, nextIID: 1384, started: true, done: 1, total: 11 } }
  const hold = { iid: 1383, kind: 'findings', reason: '1 blocking review finding' }
  const m = (work, more = {}) => milestone({
    state: 'paused', work, ...more,
    autopilot: { phase: 'Paused', pauseKind: 'stuck', pausedReason: 'every running issue is held', holds: [hold, ...(more.holds ?? [])], items: [item(1383, 'Active', 'held', { work: work.wait && { ...ci, held: hold } })] },
  })
  const before = whereItStands(m({ state: 'needsYou' }, { inbox: needs(1383) }), now)
  assert.equal(before.line, 'Paused · 0/1 merged · #1383 needs you: 1 blocking review finding')
  const after = whereItStands(m(ci), now)
  assert.deepEqual([after.line, after.top, after.rest], ['In CI · 0/1 merged · #1383 fixed, 1 of 11 jobs done, then #1384', undefined, []])
  const both = whereItStands(m({ ...ci, state: 'needsYou' }, { inbox: needs(1385), holds: [{ iid: 1385, kind: 'ciRed', reason: 'red' }] }), now)
  assert.deepEqual([both.line, both.rest], ['In CI · 0/1 merged · #1385 needs you: red', []])
})

test('whereItStands: waiting for its turn', () => {
  const w = whereItStands(
    milestone({ state: 'waiting', autopilot: { phase: 'Running', holds: [], items: [item(930, 'Pending', 'waiting')] } }),
    now,
  )
  assert.match(w.line, /^Waiting · 0\/1 merged · #930 waiting/)
})

test('whereItStands: done and stored milestones say Done with nothing open', () => {
  const done = whereItStands(milestone({ state: 'done', autopilot: { phase: 'Done', holds: [], items: four(item(919, 'Skipped', 'done')) } }), now)
  assert.equal(done.line, 'Done · 4/4 merged')
  const stored = whereItStands(milestone({ stored: true, issues: [{ iid: 1, state: 'merged' }, { iid: 2, state: 'closed' }], pilot: { proposals: [{ id: 1, summary: 'x' }] } }), now)
  assert.equal(stored.line, 'Done · 1/2 merged')
  assert.equal(stored.top, undefined)
})

test('whereItStands: a proposal-only milestone shows the proposal, cut to its first line', () => {
  const w = whereItStands(
    milestone({
      autopilot: { phase: 'Off', holds: [], items: [] },
      pilot: { task: 'pilot', proposals: [{ id: 3, summary: 'Split #919 in two\n\nBecause it is big.' }] },
    }),
    now,
  )
  assert.equal(w.line, 'Off · Proposal P3 needs you: Split #919 in two')
  assert.equal(w.top.kind, 'proposal')
  assert.equal(w.top.key, 'P3')
})

test('whereItStands: the pause comes first, then holds, questions and proposals', () => {
  const hold = (iid) => ({ iid, title: '', kind: 'ciFailed', reason: `red ${iid}`, since: '' })
  const w = whereItStands(
    milestone({
      state: 'paused',
      inbox: needs(912, 901, 908, 0, 905),
      prompts: [prompt('Q1', 0, 'Which way?'), prompt('Q2', 905)],
      autopilot: { phase: 'Paused', pauseKind: 'cycle', pauseIssue: 912, pausedReason: 'cycle', holds: [hold(901), hold(908)], items: [] },
      pilot: { task: 'pilot', proposals: [{ id: 2, summary: 'Merge it' }] },
    }),
    now,
  )
  assert.equal(w.top.key, 'issue-912')
  assert.deepEqual(w.rest.map((n) => n.key), ['issue-901', 'issue-908', 'issue-0', 'issue-905', 'P2'])
  assert.deepEqual(w.rest.map((n) => n.text), [
    '#901 needs you: red 901',
    '#908 needs you: red 908',
    'The milestone needs you: Which way?',
    '#905 needs you: Q2?',
    'Proposal P2 needs you: Merge it',
  ])
})

test('whereItStands: a long reason is cut on the line', () => {
  const w = whereItStands(milestone({ prompts: [prompt('Q1', 7, 'x'.repeat(200))], autopilot: { phase: 'Running', holds: [], items: [] } }), now)
  assert.ok(w.line.endsWith('…'))
  assert.ok(w.line.length < 140)
})

test('whereItStands: what the operator works on comes last and needs nobody', () => {
  const hold = (iid, progress) => ({ iid, title: '', kind: 'ciRed', reason: 'red', since: '', report: { tried: [], progress } })
  const on = hold(918, { text: 'A new run starts.', used: 1, max: 3 })
  assert.equal(whereItStands(milestone({ autopilot: { phase: 'Running', holds: [on], items: [] } }), now).top.text, '#918 has the operator on it: red')
  const both = whereItStands(milestone({ inbox: needs(919), autopilot: { phase: 'Running', holds: [on, hold(919)], items: [] } }), now)
  assert.equal(both.top.text, '#919 needs you: red')
  assert.deepEqual(both.rest.map((n) => n.key), ['issue-918'])
})

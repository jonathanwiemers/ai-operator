// Tests of src/looseIssues.ts and the Loose issues tab: npm test.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { test } from 'node:test'
import { commandLabel } from '../src/chatState.ts'
import { answerToast, doingText, filterIssues, finishedRows, handOverIn, itemActions, markQueued, offersResume, opens, ownersNote, queueFixes, queueRows, rowLine, selectionOrder, takeCommand, unfinishedIIDs } from '../src/looseIssues.ts'
import { projectTabFromRoute, projectTabsFor } from '../src/streamTabs.ts'

test('projectTabsFor: Loose issues after the Cockpit only with the flag', () => {
  assert.deepEqual(projectTabsFor(false).map((t) => t.id), ['milestones', 'history', 'cockpit', 'decisions', 'metrics'])
  assert.deepEqual(projectTabsFor(false, true).map((t) => t.id), ['milestones', 'history', 'cockpit', 'loose', 'decisions', 'metrics'])
  assert.deepEqual(projectTabsFor(true, true).map((t) => t.label), ['Milestones', 'History', 'Cockpit', 'Loose issues', 'Decisions', 'Metrics', 'Plans'])
  assert.equal(projectTabFromRoute('loose', projectTabsFor(false, true)), 'loose')
  assert.equal(projectTabFromRoute('loose', projectTabsFor(true, false)), 'milestones')
})

const items = [
  { iid: 50, title: 'a', webURL: '', state: 'Merged', mergedAt: '2026-11-10T11:00:00Z' },
  { iid: 51, title: 'b', webURL: '', state: 'Active', headSHA: 'abc123' },
  { iid: 52, title: 'c', webURL: '', state: 'Active', holdReason: 'CI stays red', headSHA: 'def456' },
  { iid: 53, title: 'd', webURL: '', state: 'Pending' },
  { iid: 54, title: 'e', webURL: '', state: 'Pending', holdReason: 'Budget spent' },
  { iid: 55, title: 'f', webURL: '', state: 'Pending' },
  { iid: 56, title: 'g', webURL: '', state: 'Left', leftReason: 'dropped by @ada' },
  { iid: 57, title: 'h', webURL: '', state: 'Active' },
]

test('doingText: the step in words, else what it waits for', () => {
  const now = new Date(2026, 11, 28, 12).getTime()
  const text = (d) => doingText(d, now)
  assert.equal(text({ step: '3 run implementer, step 2' }), 'Implementing')
  assert.equal(text({ step: 'Starting' }), 'Starting')
  assert.equal(text({ wait: 'ci' }), 'Waits for CI')
  assert.equal(text({ wait: 'slot' }), 'Waits for a run slot')
  assert.equal(text({ wait: 'review' }), 'Waits for its review')
  assert.equal(text({ wait: 'merge' }), 'Waits to be merged')
  assert.equal(text({ wait: 'operator' }), "Waits for the operator's next check")
  assert.equal(text(undefined), "Waits for the operator's next check")
  assert.equal(text({ wait: 'usageLimit' }), 'Waits for the usage limit')
  assert.match(text({ wait: 'usageLimit', until: new Date(2026, 11, 28, 14).toISOString() }), /^Waits for the usage limit until (14:00|0?2:00\sPM)$/)
})

test('finishedRows: newest first by the merge or the leave, without a time last', () => {
  const it = (iid, section, over) => ({ iid, title: '', webURL: '', state: 'Merged', section, ...over })
  const list = [
    it(1, 'finished', { mergedAt: '2026-12-01T10:00:00Z' }),
    it(2, 'finished', {}),
    it(3, 'working', {}),
    it(4, 'finished', { state: 'Left', leftAt: '2026-12-03T10:00:00Z' }),
    it(5, 'finished', {}),
    it(6, 'finished', { mergedAt: '2026-12-02T10:00:00Z' }),
  ]
  assert.deepEqual(finishedRows(list).map((x) => x.iid), [4, 6, 1, 5, 2])
  assert.equal(list[0].iid, 1)
})

test('itemActions: resume held, drop unfinished, merge an active pushed head', () => {
  const ids = (i) => itemActions(items[i]).map((a) => a.id)
  assert.deepEqual(ids(0), [])
  assert.deepEqual(ids(1), ['drop', 'merge'])
  assert.deepEqual(ids(2), ['resume', 'drop', 'merge'])
  assert.deepEqual(ids(3), ['drop'])
  assert.deepEqual(ids(4), ['resume', 'drop'])
  assert.deepEqual(ids(6), [])
  assert.deepEqual(ids(7), ['drop'])
  assert.deepEqual(itemActions(items[2]).map((a) => a.cmd), [
    { cmd: 'resume', issue: 52 },
    { cmd: 'drop', issue: 52 },
    { cmd: 'merge', issue: 52, sha: 'def456' },
  ])
  assert.deepEqual(itemActions(items[3]).map((a) => commandLabel(JSON.stringify(a.cmd))), ['drop #53'])
})

const issues = [
  { iid: 421, title: 'Runner timeout on e2e', labels: ['ci::flaky'], author: 'ada', webURL: '', inQueue: false },
  { iid: 350, title: 'Flaky helm-lint', labels: ['ci::flaky', 'agent::ready'], author: 'operator-bot', webURL: '', inQueue: false },
  { iid: 128, title: 'Docs typo', labels: [], author: 'grace', webURL: '', inQueue: true },
  { iid: 46, title: 'Retry webhook', labels: ['bug'], author: 'linus', webURL: '', inQueue: false },
]

test('takeCommand: the IIDs in selection order', () => {
  assert.equal(takeCommand([]), null)
  const cmd = takeCommand([350, 421])
  assert.deepEqual(cmd, { cmd: 'take', issues: [350, 421] })
  assert.equal(commandLabel(JSON.stringify(cmd)), 'take #350 #421')
})

test('selectionOrder: keeps the order ticked, appends new ones in row order, skips queued', () => {
  let order = selectionOrder([], { 350: true }, issues)
  assert.deepEqual(order, [350])
  order = selectionOrder(order, { 350: true, 421: true }, issues)
  assert.deepEqual(order, [350, 421])
  assert.deepEqual(takeCommand(order), { cmd: 'take', issues: [350, 421] })
  // Unticking keeps the rest in order; a select-all adds top down.
  assert.deepEqual(selectionOrder([350, 421], { 421: true }, issues), [421])
  assert.deepEqual(selectionOrder([46], { 46: true, 421: true, 350: true, 128: true }, issues), [46, 421, 350])
  assert.deepEqual(selectionOrder([350], { 350: false }, issues), [])
})

test('markQueued: unfinished items and inQueue count, finished ones do not', () => {
  assert.deepEqual(unfinishedIIDs([...items].reverse()), [51, 52, 53, 54, 55, 57])
  const queue = [
    { iid: 421, title: '', webURL: '', state: 'Pending' },
    { iid: 350, title: '', webURL: '', state: 'Left' },
    { iid: 46, title: '', webURL: '', state: 'Active', holdReason: 'CI' },
  ]
  const marked = markQueued(issues, queue)
  assert.deepEqual(marked.map((i) => i.inQueue), [true, false, true, true])
  assert.equal(issues[0].inQueue, false)
  // An issue the queue has by now is no longer ticked, also when a filter hides it.
  assert.deepEqual(selectionOrder([421, 350], { 421: true, 350: true }, marked), [350])
  assert.deepEqual(selectionOrder([350], { 350: true, 421: true }, marked), [350])
})

test('filterIssues: by IID, title, label or author, every word', () => {
  const iids = (q) => filterIssues(issues, q).map((i) => i.iid)
  assert.deepEqual(iids(''), [421, 350, 128, 46])
  assert.deepEqual(iids('  '), [421, 350, 128, 46])
  assert.deepEqual(iids('#350'), [350])
  assert.deepEqual(iids('46'), [46])
  assert.deepEqual(iids('FLAKY'), [421, 350])
  assert.deepEqual(iids('agent::ready'), [350])
  assert.deepEqual(iids('grace'), [128])
  assert.deepEqual(iids('flaky ada'), [421])
  assert.deepEqual(iids('nothing'), [])
})

test('ownersNote: names the owner subjects, or nobody', () => {
  assert.match(ownersNote(['ada@example.com', 'grace']), /ada@example\.com, grace\.$/)
  assert.match(ownersNote([]), /Who may act: nobody: the queue has no ownerSubjects\.$/)
})

test('answerToast: the answer as it is, refusals as a warning', () => {
  assert.equal(answerToast({ state: 'pending' }), null)
  assert.deepEqual(answerToast({ state: 'failed', reason: 'chat is off' }), { title: 'The command failed', description: 'chat is off', color: 'error' })
  const some = answerToast({ state: 'answered', text: 'Taken into the loose issues queue: #350. Not taken: #564 is in milestone "M".', redacted: false })
  assert.equal(some.color, 'warning')
  assert.match(some.description, /#564/)
  assert.equal(answerToast({ state: 'answered', text: '#46 left the queue: dropped by @ada.', redacted: false }).color, 'info')
  assert.equal(answerToast({ state: 'answered', text: '', redacted: true }).description, undefined)
})

// lines is fn (headLine, roundLine) of each value at now, in a fresh node in
// Europe/Berlin and en_US: ICU takes the locale from the environment.
function lines(fn, values, now) {
  const mod = new URL('../src/looseIssues.ts', import.meta.url).href
  const code = `import { ${fn} } from ${JSON.stringify(mod)}; console.log(JSON.stringify(${JSON.stringify(values)}.map((v) => ${fn}(v, ${now}))))`
  const out = execFileSync(process.execPath, ['--input-type=module', '-e', code], {
    env: { ...process.env, TZ: 'Europe/Berlin', LANG: 'en_US.UTF-8', LC_ALL: 'en_US.UTF-8' },
    encoding: 'utf8',
  })
  return JSON.parse(out)
}
const queue = { phase: 'Running', maxParallel: 2, slotsUsed: 0, slotsHeld: 0 }

test("headLine: the queue's state, its slots, why nothing starts and until when", () => {
  const solve = 'Nothing starts until one is solved or dropped.'
  const got = lines(
    'headLine',
    [
      null,
      queue,
      { ...queue, slotsUsed: 1, slotsHeld: 1 },
      { ...queue, maxParallel: 1, slotsUsed: 1, slotsHeld: 1, blocked: solve },
      { ...queue, slotsUsed: 2, slotsHeld: 1 },
      { ...queue, slotsUsed: 2, slotsHeld: 2, blocked: solve },
      { ...queue, maxParallel: 3, slotsUsed: 3, slotsHeld: 2 },
      { ...queue, maxParallel: 3, slotsUsed: 3, slotsHeld: 3 },
      { ...queue, frozenAt: '2026-11-26T08:12:00Z', blocked: 'Nothing starts or merges until the default branch is green.' },
      { ...queue, phase: 'Paused', pausedReason: 'by ada', frozenAt: '2026-11-26T08:12:00Z', blocked: 'Nothing starts while the queue is paused.' },
      { ...queue, slotsUsed: 1, blocked: 'No run starts until the usage window resets.', blockedUntil: '2026-11-26T17:30:00Z' },
    ],
    Date.parse('2026-11-26T14:00:00Z'),
  )
  assert.deepEqual(got, [
    'The queue starts once the operator has created its task.',
    'Running. 0 of 2 slots used.',
    'Running. 1 of 2 slots used, by a held issue.',
    `Running. 1 of 1 slot used, by a held issue. ${solve}`,
    'Running. 2 of 2 slots used, 1 by a held issue.',
    `Running. 2 of 2 slots used, both by held issues. ${solve}`,
    'Running. 3 of 3 slots used, 2 by held issues.',
    'Running. 3 of 3 slots used, all by held issues.',
    'Frozen since 09:12 AM: the default branch is red. 0 of 2 slots used. Nothing starts or merges until the default branch is green.',
    'Paused. 0 of 2 slots used. Nothing starts while the queue is paused.',
    'Running. 1 of 2 slots used. No run starts until the usage window resets (06:30 PM).',
  ])
})

test("roundLine: the pilot's round with its local start, the date when not today, the issue limit and the spend", () => {
  const round = { number: 3, startedAt: '2026-11-26T08:12:00Z', finished: 2, roundIssues: 5, roundHours: 24, costUSD: '1.40' }
  const got = lines(
    'roundLine',
    [
      round,
      { ...round, startedAt: '2026-11-25T22:30:00Z', finished: 1 },
      { ...round, startedAt: '2025-12-31T08:12:00Z' },
      { ...round, roundIssues: 0, finished: 1 },
      { ...round, roundIssues: 0, finished: 0, costUSD: '0.00' },
    ],
    Date.parse('2026-11-26T14:00:00Z'),
  )
  assert.deepEqual(got, [
    'Round 3, started 09:12 AM. 2 of 5 issues, $1.40.',
    // 23:30 in Berlin is the day before.
    'Round 3, started Nov 25, 11:30 PM. 1 of 5 issues, $1.40.',
    'Round 3, started Dec 31, 2025, 09:12 AM. 2 of 5 issues, $1.40.',
    'Round 3, started 09:12 AM. 1 issue, no issue limit, $1.40.',
    'Round 3, started 09:12 AM. 0 issues, no issue limit, $0.',
  ])
})

const prompt = (id, over = {}) => ({ id, state: 'open', kind: 'assessment', question: `${id}?`, canAnswer: true, target: { task: 'shop-queue-pilot' }, ...over })
const report = (issueIID, record, over = {}) => ({
  issueIID,
  section: record?.handedOverAt ? 'needsYou' : 'onIt',
  what: `What ${issueIID}`,
  openedAt: `2026-12-28T10:00:${String(issueIID % 60).padStart(2, '0')}Z`,
  prompts: [],
  ...(record ? { report: { tried: [], ...record } } : {}),
  ...over,
})
const over = { handedOverAt: '2026-12-28T10:30:00Z', handedOverFor: 'triesUsed' }
const answerAt = '2026-12-28T12:00:00Z'
const view = (v) => ({ items: [], problems: [], reports: [], prompts: [], proposals: [], ...v })
const rowsOf = (v) => queueRows(view(v))
const ownOf = (v) => rowsOf(v).filter((r) => !r.iid)
const issueItem = (iid, section, more = {}) => ({ iid, title: `Title ${iid}`, webURL: `https://gl/${iid}`, state: 'Active', section, ...more })
const at = (time) => `2026-12-28T${time}:00Z`

test('queueRows: each state in its order, ties and missing times in queue order', () => {
  const rows = rowsOf({
    items: [
      issueItem(1, 'next', { state: 'Pending' }),
      issueItem(2, 'working'),
      issueItem(3, 'onIt'),
      issueItem(4, 'onIt'),
      issueItem(5, 'onIt'),
      issueItem(6, 'onIt'),
      issueItem(7, 'needsYou'),
      issueItem(8, 'needsYou'),
      issueItem(9, 'needsYou'),
      issueItem(10, 'needsYou'),
      issueItem(11, 'needsYou'),
      issueItem(12, 'needsYou'),
      issueItem(13, 'finished', { state: 'Merged' }),
      issueItem(14, 'finished', { state: 'Merged' }),
      issueItem(15, 'working'),
      issueItem(16, 'next', { state: 'Pending' }),
      issueItem(17, 'needsYou'),
    ],
    reports: [
      report(3, {}),
      report(4, {}, { handOverAt: at('13:00') }),
      report(5, {}, { handOverAt: at('12:30') }),
      report(7, { ...over, leftByOwner: true, handedOverAt: at('08:00') }),
      report(8, { ...over, handedOverAt: at('11:00') }),
      report(9, { ...over, handedOverAt: at('09:00') }),
      // Its problem has no hand-over time: since it was opened.
      report(11, {}, { section: 'needsYou', openedAt: at('10:00') }),
      report(12, { ...over, handedOverAt: at('11:00') }),
      report(14, over, { section: 'finished' }),
    ],
    prompts: [
      prompt('Q6', { issueIID: 6, answerAt, postedAt: at('07:00') }),
      prompt('Q10b', { issueIID: 10, postedAt: at('10:45') }),
      // The oldest question that waits for an owner counts, not a timed one.
      prompt('Q10a', { issueIID: 10, postedAt: at('10:30') }),
      prompt('Q10t', { issueIID: 10, answerAt, postedAt: at('06:00') }),
      prompt('Q13', { issueIID: 13, kind: 'revisit', postedAt: at('05:00') }),
      prompt('Q17', { issueIID: 17 }),
      prompt('Q2', { issueIID: 2, state: 'answered' }),
    ],
  })
  assert.deepEqual(rows.map((r) => [r.iid, r.state, r.since?.slice(11, 16)]), [
    [9, 'needsYou', '09:00'],
    [11, 'needsYou', '10:00'],
    [10, 'needsYou', '10:30'],
    [8, 'needsYou', '11:00'],
    [12, 'needsYou', '11:00'],
    [17, 'needsYou', undefined],
    [13, 'needsYou', '05:00'],
    [7, 'left', '08:00'],
    [5, 'onIt', '10:00'],
    [4, 'onIt', '10:00'],
    [3, 'onIt', '10:00'],
    [6, 'onIt', '07:00'],
    [2, 'working', undefined],
    [15, 'working', undefined],
    [1, 'next', undefined],
    [16, 'next', undefined],
  ])
  assert.deepEqual(rows.filter((r) => r.place).map((r) => [r.iid, r.place]), [[1, 1], [16, 2]])
  assert.deepEqual(rows.filter((r) => !opens(r)).map((r) => r.iid), [2, 15, 1, 16])
  // The row of a finished issue is in Done, with the anchor.
  assert.deepEqual(rows.filter((r) => r.anchor !== `loose-${r.iid}`).map((r) => [r.iid, r.anchor]), [[13, undefined]])
  assert.deepEqual(rowsOf({}), [])
})

test('queueRows: a problem and all questions of an issue share one row', () => {
  const facts = { iid: 3, issue: { iid: 3, title: 'Facts 3', url: 'https://gl/x' } }
  const rows = rowsOf({
    items: [issueItem(3, 'onIt'), issueItem(4, 'onIt')],
    problems: [facts],
    reports: [report(3, {}, { prompts: ['Q1', 'Q3'], trying: 'Retry lint' })],
    // Q3 names no issue: the problem it acts on has it.
    prompts: [prompt('Q1', { issueIID: 3 }), prompt('Q2', { issueIID: 3, kind: 'revisit' }), prompt('Q3'), prompt('Q4', { issueIID: 4, answerAt }), prompt('Q5', { issueIID: 4, answerAt })],
  })
  assert.deepEqual(rows.map((r) => [r.key, r.title, r.url, r.prompts.map((p) => p.id)]), [
    ['3', 'Facts 3', 'https://gl/x', ['Q1', 'Q2', 'Q3']],
    ['4', 'Title 4', 'https://gl/4', ['Q4', 'Q5']],
  ])
  assert.equal(rows[0].facts, facts)
})

test('queueRows: the section decides, not the hand-over; an issue the queue does not list goes by its questions', () => {
  const rows = rowsOf({ items: [issueItem(7, 'onIt')], reports: [report(7, over, { section: 'onIt' })], prompts: [prompt('Q8', { issueIID: 8 }), prompt('Q9', { issueIID: 9, answerAt })] })
  assert.deepEqual(rows.map((r) => [r.iid, r.state]), [[8, 'needsYou'], [7, 'onIt'], [9, 'onIt']])
})

test('rowLine: what happens with an issue in each state', () => {
  const now = Date.parse(answerAt)
  const line = (v, i = 0) => Object.values(rowLine(rowsOf(v)[i], now))
  const onIt = (more) => line({ items: [issueItem(1, 'onIt')], reports: [report(1, {}, { what: 'The job `unit` fails.', ...more })] })
  const t = { used: 2, max: 3, action: 'rebase', at: at('11:56') }
  assert.deepEqual(onIt({ try: { ...t, running: true } }), ['The job `unit` fails.', 'Try 2 of 3: rebase, running for 4 min'])
  assert.deepEqual(onIt({ try: t }), ['The job `unit` fails.', 'Try 2 of 3: rebase, 4 min ago'])
  assert.deepEqual(onIt({ try: { used: 1, max: 3, running: true } }), ['The job `unit` fails.', 'Try 1 of 3: running'])
  assert.deepEqual(onIt({ try: { used: 1, max: 3 } }), ['The job `unit` fails.', 'Try 1 of 3'])
  assert.deepEqual(onIt({ trying: 'the pilot looks into it', what: 'CI is red' }), ['CI is red.', 'The pilot looks into it'])
  assert.deepEqual(onIt({ what: 'CI is red' }), ['CI is red', ''])
  // The question the operator answers, and when.
  assert.deepEqual(line({ prompts: [prompt('Q1', { issueIID: 1, question: 'Right place?', answerAt: at('13:30') })] }), ['Right place?', 'The operator answers in 1 h 30 min'])
  // A problem with timed questions: the try, and when the next one is answered.
  const asks = (more, ...times) => {
    const prompts = times.map((time, i) => prompt(`Q${i}`, { issueIID: 1, answerAt: time && at(time) }))
    return line({ reports: [report(1, {}, { what: 'CI is red', prompts: prompts.map((q) => q.id), ...more })], prompts })
  }
  assert.deepEqual(asks({ try: { ...t, running: true } }, '13:30', '12:20'), ['CI is red.', 'Try 2 of 3: rebase, running for 4 min. The operator answers in 20 min'])
  assert.deepEqual(asks({ trying: 'The pilot asks.' }, '12:20'), ['CI is red.', 'The pilot asks. The operator answers in 20 min'])
  assert.deepEqual(asks({}, undefined, '12:20'), ['CI is red.', 'The operator answers in 20 min'])
  assert.deepEqual(asks({}, undefined), ['CI is red', ''])
  // Needs you, or left: only what is wrong, else the question that waits.
  assert.deepEqual(line({ reports: [report(1, over, { try: t, prompts: ['Q1'] })], prompts: [prompt('Q1')] }), ['What 1', ''])
  assert.deepEqual(line({ reports: [report(1, { ...over, leftByOwner: true })] }), ['What 1', ''])
  assert.deepEqual(line({ prompts: [prompt('Q2', { issueIID: 1, answerAt }), prompt('Q1', { issueIID: 1 })] }), ['Q1?', ''])
  assert.deepEqual(line({ items: [issueItem(1, 'working', { doing: { wait: 'ci' } })] }), ['', 'Waits for CI'])
})

test('rowLine: the place in line, who took the issue and when', () => {
  const now = Date.parse(answerAt)
  const taken = (more) => rowLine(rowsOf({ items: [issueItem(1, 'next', more)] })[0], now).then
  assert.equal(taken({ takenBy: '@ada', takenAt: at('11:40') }), '1st in line. Taken by ada, 20 min ago')
  assert.equal(taken({ takenBy: 'ada via the Desk', takenAt: '2026-12-25T12:00:00Z' }), '1st in line. Taken by ada via the Desk, 3 days ago')
  assert.equal(taken({ takenBy: '@ada' }), '1st in line. Taken by ada')
  assert.equal(taken({ takenAt: at('11:40') }), '1st in line. Taken 20 min ago')
  const many = rowsOf({ items: Array.from({ length: 112 }, (_, i) => issueItem(i + 1, 'next')) }).map((r) => rowLine(r, now).then.split(' ')[0])
  assert.deepEqual([1, 2, 3, 4, 10, 11, 12, 13, 21, 22, 101, 111].map((n) => many[n - 1]), ['1st', '2nd', '3rd', '4th', '10th', '11th', '12th', '13th', '21st', '22nd', '101st', '111th'])
})

test("queueRows: the queue's problem, its questions and its pause, with one way to resume", () => {
  const paused = { ...queue, phase: 'Paused', pausedReason: 'The budget is used up', pausedAt: at('09:00') }
  const fix = (command) => ({ ...over, summary: { what: 'x', by: 'operator', at: answerAt, fixes: [{ text: 'Resume', command }] } })
  const short = (rows) => rows.map((r) => [r.key, r.anchor, r.state, r.title, r.what, offersResume(r)])
  assert.deepEqual(ownOf({ queue }), [])
  assert.deepEqual(short(ownOf({ queue: paused })), [['pause', 'loose-0', 'needsYou', 'The queue is paused', '', true]])
  const [pause] = ownOf({ queue: paused })
  assert.equal(pause.since, at('09:00'))
  assert.equal(opens(pause), false)
  // The reason is plain text, also when there is none.
  assert.deepEqual(rowLine(pause, 0), { what: '', then: 'The budget is used up' })
  assert.deepEqual(rowLine(ownOf({ queue: { ...paused, pausedReason: undefined } })[0], 0), { what: '', then: '' })
  // Its problem says it, also while the operator works on it.
  assert.deepEqual(short(ownOf({ queue: paused, reports: [report(0, over)] })), [['0', 'loose-0', 'needsYou', 'The queue', 'What 0', true]])
  assert.deepEqual(short(ownOf({ queue, reports: [report(0, {})] })), [['0', 'loose-0', 'onIt', 'The queue', 'What 0', false]])
  const [fixed] = ownOf({ queue: paused, reports: [report(0, fix('/agent resume'))] })
  assert.deepEqual([queueFixes(fixed)[0].cmd, offersResume(fixed)], [{ cmd: 'resume' }, false])
  const [asked] = ownOf({ queue: paused, reports: [report(0, over, { prompts: ['Q1'] })], prompts: [prompt('Q1')] })
  assert.equal(offersResume(asked), false)
  // A question of no problem has its own card; the pause keeps the Resume.
  assert.deepEqual(short(ownOf({ queue: paused, prompts: [prompt('Q1', { kind: 'revisit' }), prompt('Q2', { issueIID: 5 })] })), [
    ['pause', 'loose-0', 'needsYou', 'The queue is paused', '', true],
    ['0', undefined, 'needsYou', 'The queue', '', false],
  ])
})

test("queueRows: the queue's own rows come before every issue, proposals the oldest first", () => {
  const issues = { items: [issueItem(1, 'needsYou'), issueItem(2, 'working')], reports: [report(1, { ...over, handedOverAt: at('01:00') })] }
  const proposals = [{ id: 4, summary: 'Drop #2', postedAt: at('11:00') }, { id: 3, summary: 'Rebase !905', postedAt: at('10:00') }]
  const keys = (v) => rowsOf({ ...issues, proposals, ...v }).map((r) => `${r.key} ${r.state}`)
  const p = ['P3 needsYou', 'P4 needsYou', '1 needsYou', '2 working']
  assert.deepEqual(keys({ queue }), p)
  assert.deepEqual(keys({ queue: { ...queue, phase: 'Paused' } }), ['pause needsYou', ...p])
  // The operator works on the queue's own problem: still first.
  assert.deepEqual(keys({ queue: { ...queue, phase: 'Paused' }, reports: [...issues.reports, report(0, {})] }), ['0 onIt', ...p])
  const [p3] = rowsOf({ proposals })
  assert.deepEqual([p3.anchor, p3.title, p3.proposal, p3.since, opens(p3), rowLine(p3, 0).what], ['loose-P3', 'Pilot proposal', 3, at('10:00'), true, 'Rebase !905'])
})

test('queueFixes: resume and drop are buttons, other commands text; none beside a question about the problem', () => {
  const fixes = [
    { text: 'Resume it', command: '/agent resume #46' },
    { text: 'Merge it', command: '/agent merge #46 abc12345' },
    { text: 'Repair the job by hand' },
  ]
  const p = { iid: 46, report: { tried: [], summary: { what: 'Red.', by: 'operator', at: answerAt, fixes } }, prompts: [] }
  assert.deepEqual(queueFixes(p).map((f) => [f.key, f.text, f.cmd]), [
    ['46:fix0', 'Resume it', { cmd: 'resume', issue: 46 }],
    ['46:fix1', 'Merge it', undefined],
    ['46:fix2', 'Repair the job by hand', undefined],
  ])
  assert.deepEqual(queueFixes({ ...p, prompts: [prompt('Q1')] }), [])
  assert.equal(queueFixes({ ...p, prompts: [prompt('Q1', { kind: 'revisit' })] }).length, 3)
})

test('handOverIn: the time left, none without a time', () => {
  const now = Date.parse('2026-12-28T12:00:00Z')
  assert.equal(handOverIn('2026-12-28T13:20:00Z', now), 'Handed over to you in 1 h 20 min if nothing moves')
  assert.equal(handOverIn('2026-12-28T11:59:00Z', now), 'Handed over to you at the next check if nothing moves')
  assert.equal(handOverIn(undefined, now), '')
})

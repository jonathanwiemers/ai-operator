// Tests of src/looseIssues.ts and the Loose issues tab: npm test.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { test } from 'node:test'
import { commandLabel } from '../src/chatState.ts'
import { answerToast, doingText, filterIssues, finishedRows, handOverIn, itemActions, markQueued, offersResume, ownersNote, queueFixes, queueNeeds, rowOf, selectionOrder, takeCommand, tryText, unfinishedIIDs } from '../src/looseIssues.ts'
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

test("queueNeeds: an issue with a row of its own in the queue keeps the anchor there", () => {
  const items = [{ iid: 2, title: '', webURL: '', state: 'Merged', section: 'finished' }, { iid: 3, title: '', webURL: '', state: 'Active', section: 'onIt' }]
  const { handling } = needsOf({ items, reports: [report(2, {}, { section: 'finished' }), report(3, {})], prompts: [prompt('Q1', { issueIID: 2, answerAt })] })
  assert.deepEqual(handling.map((r) => [r.key, r.anchor]), [['3', 'loose-3'], ['Q1', undefined]])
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

// headLines is headLine of each [queue, round] at now, in a fresh node in
// Europe/Berlin and en_US: ICU takes the locale from the environment.
function headLines(heads, now) {
  const mod = new URL('../src/looseIssues.ts', import.meta.url).href
  const code = `import { headLine } from ${JSON.stringify(mod)}; console.log(JSON.stringify(${JSON.stringify(heads)}.map(([q, r]) => headLine(q, r ?? undefined, ${now}))))`
  const out = execFileSync(process.execPath, ['--input-type=module', '-e', code], {
    env: { ...process.env, TZ: 'Europe/Berlin', LANG: 'en_US.UTF-8', LC_ALL: 'en_US.UTF-8' },
    encoding: 'utf8',
  })
  return JSON.parse(out)
}
const queue = { phase: 'Running', maxParallel: 2, slotsUsed: 0, slotsHeld: 0 }

test("headLine: the queue's state, its slots, why nothing starts and until when", () => {
  const solve = 'Nothing starts until one is solved or dropped.'
  const lines = headLines(
    [
      [null],
      [queue],
      [{ ...queue, slotsUsed: 1, slotsHeld: 1 }],
      [{ ...queue, maxParallel: 1, slotsUsed: 1, slotsHeld: 1, blocked: solve }],
      [{ ...queue, slotsUsed: 2, slotsHeld: 1 }],
      [{ ...queue, slotsUsed: 2, slotsHeld: 2, blocked: solve }],
      [{ ...queue, maxParallel: 3, slotsUsed: 3, slotsHeld: 2 }],
      [{ ...queue, maxParallel: 3, slotsUsed: 3, slotsHeld: 3 }],
      [{ ...queue, frozenAt: '2026-11-26T08:12:00Z', blocked: 'Nothing starts or merges until the default branch is green.' }],
      [{ ...queue, phase: 'Paused', pausedReason: 'by ada', frozenAt: '2026-11-26T08:12:00Z', blocked: 'Nothing starts while the queue is paused.' }],
      [{ ...queue, slotsUsed: 1, blocked: 'No run starts until the usage window resets.', blockedUntil: '2026-11-26T17:30:00Z' }],
    ],
    Date.parse('2026-11-26T14:00:00Z'),
  )
  assert.deepEqual(lines, [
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

test("headLine: the pilot's round with its local start, the date when not today, the issue limit and the spend", () => {
  const round = { number: 3, startedAt: '2026-11-26T08:12:00Z', finished: 2, roundIssues: 5, roundHours: 24, costUSD: '1.40' }
  const lines = headLines(
    [
      round,
      { ...round, startedAt: '2026-11-25T22:30:00Z', finished: 1 },
      { ...round, startedAt: '2025-12-31T08:12:00Z' },
      { ...round, roundIssues: 0, finished: 1 },
      { ...round, roundIssues: 0, finished: 0, costUSD: '0.00' },
    ].map((r) => [queue, r]),
    Date.parse('2026-11-26T14:00:00Z'),
  )
  assert.deepEqual(lines.map((l) => l.replace('Running. 0 of 2 slots used. ', '')), [
    'Round 3 · started 09:12 AM · 2 of 5 issues · $1.40',
    // 23:30 in Berlin is the day before.
    'Round 3 · started Nov 25, 11:30 PM · 1 of 5 issues · $1.40',
    'Round 3 · started Dec 31, 2025, 09:12 AM · 2 of 5 issues · $1.40',
    'Round 3 · started 09:12 AM · 1 issue, no issue limit · $1.40',
    'Round 3 · started 09:12 AM · 0 issues, no issue limit · $0',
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
const needsOf = (v) => queueNeeds({ items: [], problems: [], reports: [], prompts: [], proposals: [], ...v })
const short = (list) => list.map((p) => [p.iid, p.anchor, p.what, p.prompts.map((q) => q.id)])

test('queueNeeds: by section; what an owner left, a pause and a question of a finished issue do not count', () => {
  const facts = { iid: 3, issue: { iid: 3, title: 'Facts 3', url: 'https://gl/3' } }
  const n = needsOf({
    queue: { ...queue, phase: 'Paused', pausedReason: 'paused by @ada' },
    items: [
      { iid: 3, title: 'Three', webURL: 'https://gl/x', state: 'Active', section: 'needsYou' },
      { iid: 6, title: 'Six', webURL: 'https://gl/6', state: 'Merged', section: 'finished' },
      { iid: 8, title: 'Eight', webURL: 'https://gl/8', state: 'Active', section: 'onIt' },
    ],
    problems: [facts],
    reports: [
      report(1, undefined),
      report(2, {}, { trying: 'Retry lint' }),
      report(3, over, { prompts: ['Q3'] }),
      report(4, { ...over, leftByOwner: true }),
      report(5, over, { prompts: ['Q5'] }),
      // The section decides, not handedOverAt.
      report(7, over, { section: 'onIt' }),
    ],
    prompts: [
      prompt('Q3', { issueIID: 3 }),
      prompt('Q5', { issueIID: 5, answerAt }),
      prompt('Q6', { issueIID: 6, kind: 'revisit' }),
      prompt('Q8', { issueIID: 8, answerAt, postedAt: '2026-12-28T11:00:00Z' }),
      prompt('Q0', { issueIID: 9, state: 'answered' }),
      prompt('Q10', { issueIID: 10 }),
      prompt('Q11', { issueIID: 10, answerAt }),
    ],
    proposals: [{ id: 3, summary: 'Retry #421' }],
  })
  assert.deepEqual(short(n.problems), [
    [3, 'loose-3', 'What 3', ['Q3']],
    [5, 'loose-5', 'What 5', ['Q5']],
    // An issue has one card for all its questions.
    [10, 'loose-10', '', ['Q10', 'Q11']],
  ])
  assert.equal(n.problems[0].title, 'Facts 3')
  assert.equal(n.problems[0].url, 'https://gl/3')
  assert.equal(n.problems[0].facts, facts)
  assert.equal(n.count, 4)
  assert.deepEqual(short(n.others), [
    [0, 'loose-0', 'paused by @ada', []],
    [6, undefined, '', ['Q6']],
    [4, 'loose-4', 'What 4', []],
  ])
  // Newest first.
  assert.deepEqual(short(n.handling), [
    [8, 'loose-8', 'Q8?', ['Q8']],
    [7, 'loose-7', 'What 7', []],
    [2, 'loose-2', 'What 2', []],
    [1, 'loose-1', 'What 1', []],
  ])
  assert.deepEqual(n.handling.map((r) => r.answerAt), [answerAt, undefined, undefined, undefined])
  assert.equal(n.handling[2].trying, 'Retry lint')
  assert.equal(n.handling[0].title, 'Eight')
  assert.deepEqual(needsOf({}), { problems: [], proposals: [], others: [], count: 0, handling: [] })
})

test("queueNeeds: the paused queue has one card, its problem's when there is one, with one way to resume", () => {
  const paused = { ...queue, phase: 'Paused', pausedReason: 'The budget is used up' }
  const fix = (command) => ({ ...over, summary: { what: 'x', by: 'operator', at: answerAt, fixes: [{ text: 'Resume', command }] } })
  const [pause] = needsOf({ queue: paused }).others
  assert.deepEqual([pause.key, offersResume(pause)], ['pause', true])

  const own = needsOf({ queue: paused, reports: [report(0, over)] })
  assert.deepEqual([own.others, own.problems.map((p) => [p.key, offersResume(p)]), own.count], [[], [['0', true]], 1])
  const [fixed] = needsOf({ queue: paused, reports: [report(0, fix('/agent resume'))] }).problems
  assert.deepEqual([queueFixes(fixed)[0].cmd, offersResume(fixed)], [{ cmd: 'resume' }, false])
  const [asked] = needsOf({ queue: paused, reports: [report(0, over, { prompts: ['Q1'] })], prompts: [prompt('Q1')] }).problems
  assert.equal(offersResume(asked), false)
  // The operator works on it: no card. A running queue has no pause to end.
  assert.deepEqual(needsOf({ queue: paused, reports: [report(0, {})] }).others, [])
  assert.equal(offersResume(needsOf({ queue, reports: [report(0, over)] }).problems[0]), false)
})

test("queueNeeds: a question that acts on a problem in work is on its row", () => {
  const n = needsOf({ reports: [report(2, {}, { prompts: ['Q1'] })], prompts: [prompt('Q1', { kind: 'revisit', issueIID: 2 }), prompt('Q2', { issueIID: 7, answerAt }), prompt('Q4', { issueIID: 7, answerAt })] })
  assert.deepEqual([n.problems, n.count], [[], 0])
  assert.deepEqual(short(n.handling.filter((r) => r.iid === 2)), [[2, 'loose-2', 'What 2', ['Q1']]])
  assert.deepEqual(n.handling.filter((r) => r.iid === 7).map((r) => [r.key, r.anchor]), [['Q2', 'loose-7'], ['Q4', undefined]])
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

test('tryText: a running try, one that is over, and without a try what the pilot does', () => {
  const now = Date.parse('2026-12-28T12:00:00Z')
  const t = { used: 2, max: 3, action: 'rebase', at: '2026-12-28T11:56:00Z' }
  assert.equal(tryText({ trying: 'x', try: { ...t, running: true } }, now), 'try 2 of 3: rebase, running for 4 min')
  assert.equal(tryText({ trying: 'x', try: t }, now), 'try 2 of 3: rebase, 4 min ago')
  assert.equal(tryText({ trying: 'x', try: { used: 1, max: 3, running: true } }, now), 'try 1 of 3: running')
  assert.equal(tryText({ trying: 'x', try: { used: 1, max: 3 } }, now), 'try 1 of 3')
  assert.equal(tryText({ trying: 'The pilot looks into it' }, now), 'The pilot looks into it')
})

test('handOverIn: the time left, none without a time', () => {
  const now = Date.parse('2026-12-28T12:00:00Z')
  assert.equal(handOverIn('2026-12-28T13:20:00Z', now), 'Handed over to you in 1 h 20 min if nothing moves')
  assert.equal(handOverIn('2026-12-28T11:59:00Z', now), 'Handed over to you at the next check if nothing moves')
  assert.equal(handOverIn(undefined, now), '')
})

test('rowOf: the row of an issue link or of a question link', () => {
  const { handling } = needsOf({ reports: [report(2, {}), report(1, {})], prompts: [prompt('Q8', { issueIID: 8, answerAt })] })
  assert.equal(rowOf(handling, 'loose-1'), 1)
  assert.equal(rowOf(handling, 'prompt-Q8'), 2)
  assert.equal(rowOf(handling, 'loose-99'), -1)
})

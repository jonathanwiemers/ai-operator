// Tests of src/promptCard.ts: npm test (node --test, no extra dependencies).
// The answerAt line is in the zone of the run, fixed to Europe/Berlin.
process.env.TZ = 'Europe/Berlin'

import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  answerAtClock,
  answerAtText,
  answerCommand,
  askedQuestion,
  canAnswerText,
  closedOptions,
  diffBlock,
  maxAnswerText,
  promptAnchor,
  promptAnsweredSummary,
  promptOfAnswer,
  promptOptions,
  promptKey,
  promptStatus,
  promptWaits,
  readFirst,
  readOnlyText,
  recommendedOption,
  retryWarning,
  shortStatus,
  splitPrompts,
  takenByOperator,
  textBox, thenText,
} from '../src/promptCard.ts'
import { localMinute } from '../src/localTime.ts'

const option = (id, label, extra = {}) => ({ id, label, actions: [], recommended: false, fromAnswer: false, ...extra })

const prompt = (extra = {}) => ({
  id: 'Q4',
  kind: 'proposal',
  question: 'Re-review #42?',
  options: [
    option('A', 'Do nothing'),
    option('B', 'Re-review #42', { recommended: true, detail: 'its reviewers failed', actions: ['reReview #42'] }),
    option('C', 'Skip #42'),
  ],
  allowFreeText: true,
  state: 'open',
  canAnswer: true,
  target: { namespace: 'team-a', task: 'shop-pilot-m3' },
  postedAt: '2026-11-05T09:00:00Z',
  ...extra,
})

test('promptOptions: the recommended option first, the others in order', () => {
  const lines = promptOptions(prompt())
  assert.deepEqual(
    lines.map((o) => o.id),
    ['B', 'A', 'C'],
  )
  assert.deepEqual(lines[0].tags, ['recommended'])
  assert.equal(lines[0].detail, 'its reviewers failed')
  assert.deepEqual(lines[0].actions, ['reReview #42'])
  assert.deepEqual(lines[1].tags, [])
  assert.ok(lines.every((o) => !o.chosen))
})

test('promptOptions: an option from the answer follows and is tagged', () => {
  const p = prompt()
  p.options.push(option('D', 'From your answer: retry #42', { fromAnswer: true, actions: ['retry #42: a new run'] }))
  const lines = promptOptions(p)
  assert.deepEqual(
    lines.map((o) => o.id),
    ['B', 'A', 'C', 'D'],
  )
  assert.deepEqual(lines[3].tags, ['from your answer'])
})

test('promptOptions: marks the chosen option, tolerates missing actions', () => {
  const p = prompt({ state: 'answered', answer: { optionID: 'C', by: 'ada', at: '2026-11-05T10:00:00Z' } })
  delete p.options[1].actions
  const lines = promptOptions(p)
  assert.deepEqual(
    lines.filter((o) => o.chosen).map((o) => o.id),
    ['C'],
  )
  assert.deepEqual(lines[0].actions, [])
  assert.deepEqual(promptOptions(prompt({ options: undefined })), [])
})

test('readFirst: a compact card does not take an option its owner must read first', () => {
  assert.equal(readFirst(option('A', 'Retry')), '')
  assert.match(readFirst(option('A', 'Publish', { steps: '1. Push' })), /steps/)
  assert.match(readFirst(option('A', 'Edit #1', { changes: '-a\n+b\n' })), /diff/)
})

test('diffBlock: a fence in the diff does not end the block', () => {
  assert.equal(diffBlock('-a\n+b\n'), '```diff\n-a\n+b\n```')
  assert.equal(diffBlock('+````\n'), '`````diff\n+````\n`````')
})

test('recommendedOption: the compact card button', () => {
  assert.equal(recommendedOption(prompt()).id, 'B')
  assert.equal(recommendedOption(prompt({ options: [option('A', 'Yes')] })), undefined)
})

test('promptStatus: open waits, with the posting time', () => {
  assert.deepEqual(promptStatus(prompt()), { tone: 'warning', text: 'Waiting for an answer', at: '2026-11-05T09:00:00Z' })
  assert.equal(promptStatus(prompt({ state: undefined })).text, 'Waiting for an answer')
})

test('takenByOperator: the GitLab words, with the duration from after', () => {
  assert.equal(takenByOperator('2h0m0s'), 'taken by the operator, no owner answered within 2 h')
  assert.equal(takenByOperator('2h'), 'taken by the operator, no owner answered within 2 h')
  assert.equal(takenByOperator('1h30m0s'), 'taken by the operator, no owner answered within 1 h 30 min')
  assert.equal(takenByOperator('90s'), 'taken by the operator, no owner answered within 1 min 30 s')
  assert.equal(takenByOperator(undefined), 'taken by the operator, no owner answered in time')
  assert.equal(takenByOperator(''), 'taken by the operator, no owner answered in time')
  assert.equal(takenByOperator('0s'), 'taken by the operator, no owner answered in time')
})

test('answerAtText: the recommended option and the local clock time', () => {
  const now = Date.parse('2026-11-10T12:00:00Z')
  const at = '2026-11-10T14:00:00Z'
  const open = prompt({ answerAt: at })
  assert.equal(answerAtText(open, now), `If nobody answers, Re-review #42 is taken at ${localMinute(at, now)}.`)
  assert.equal(answerAtClock(open, now), localMinute(at, now))
  // The clock is the viewer's, not UTC (14:00 UTC is 15:00 in Europe/Berlin).
  const utc = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', timeZone: 'UTC' }).format(new Date(at))
  assert.notEqual(localMinute(at, now), utc)
  assert.ok(answerAtText(open, now).includes(localMinute(at, now)))
  assert.ok(!answerAtText(open, now).includes(utc))
  assert.equal(answerAtText(prompt(), now), '')
  assert.equal(answerAtText(prompt({ answerAt: at, state: 'answered' }), now), '')
  assert.equal(answerAtText(prompt({ answerAt: at, options: [option('A', 'Do nothing')] }), now), '')
  // The label is untrusted: shown as written, no markdown.
  const labelled = prompt({ answerAt: at, options: [option('B', 'Use **v2**', { recommended: true })] })
  assert.equal(answerAtText(labelled, now), `If nobody answers, Use **v2** is taken at ${localMinute(at, now)}.`)
})

test('promptAnsweredSummary: a timeout names the operator, else the event summary', () => {
  const owner = { kind: 'prompt.answered', summary: 'Q3 answered by jo: Release SDK 4 first', data: { promptID: 'Q3', via: 'desk', by: 'jo' } }
  assert.equal(promptAnsweredSummary(owner), owner.summary)
  const timed = {
    kind: 'prompt.answered',
    summary: 'Q3 answered: Release SDK 4 first',
    data: { promptID: 'Q3', optionLabel: 'Release SDK 4 first', via: 'timeout', after: '2h0m0s' },
  }
  assert.equal(promptAnsweredSummary(timed), 'Q3 taken by the operator, no owner answered within 2 h: Release SDK 4 first')
  const fromPrompt = prompt({
    id: 'Q3',
    state: 'answered',
    answer: { optionID: 'B', by: '', at: '2026-11-05T10:00:00Z', via: 'timeout', after: '2h0m0s' },
  })
  assert.equal(
    promptAnsweredSummary({ kind: 'prompt.answered', summary: 'Q3 answered: Re-review #42', data: { promptID: 'Q3', optionLabel: 'Re-review #42', via: 'timeout' } }, fromPrompt),
    'Q3 taken by the operator, no owner answered within 2 h: Re-review #42',
  )
  assert.equal(promptOfAnswer({ data: { promptID: 'Q3' } }, [fromPrompt]), fromPrompt)
})

test('promptStatus: answered names who, the option, where and when', () => {
  const at = '2026-11-05T10:00:00Z'
  assert.deepEqual(promptStatus(prompt({ state: 'answered', answer: { optionID: 'B', by: 'ada', at, via: 'desk' } })), {
    tone: 'success',
    text: 'Answered by ada in the Desk: Re-review #42',
    at,
  })
  assert.equal(
    promptStatus(prompt({ state: 'answered', answer: { optionID: 'A', by: 'bob', at, via: 'gitlab' } })).text,
    'Answered by bob on GitLab: Do nothing',
  )
  assert.equal(
    promptStatus(prompt({ state: 'answered', answer: { optionID: 'E', by: 'ada', at } })).text,
    'Answered by ada: option E',
  )
  const long = 'use\n the  v2 API '.padEnd(300, 'x')
  const text = promptStatus(prompt({ kind: 'needsInput', state: 'answered', answer: { text: long, by: 'ada', at, via: 'desk' } })).text
  assert.ok(text.startsWith('Answered by ada in the Desk: "use the v2 API xx'), text)
  assert.ok(text.endsWith('…"'), text)
  assert.deepEqual(promptStatus(prompt({ state: 'answered', closedAt: at })), { tone: 'success', text: 'Answered', at })
  assert.deepEqual(
    promptStatus(prompt({ state: 'answered', answer: { optionID: 'B', by: '', at, via: 'timeout', after: '2h0m0s' } })),
    { tone: 'success', text: 'taken by the operator, no owner answered within 2 h', at },
  )
})

test('promptStatus: superseded and expired say why they closed', () => {
  const closedAt = '2026-11-05T11:00:00Z'
  assert.deepEqual(promptStatus(prompt({ state: 'superseded', closedAt })), {
    tone: 'neutral',
    text: 'Superseded: its cause resolved or a newer question replaced it',
    at: closedAt,
  })
  assert.deepEqual(promptStatus(prompt({ state: 'expired', closedAt })), {
    tone: 'neutral',
    text: 'Expired: nobody answered in time',
    at: closedAt,
  })
})

test('promptStatus: the recorded close reason names who closed it and why', () => {
  const closedAt = '2026-11-05T11:00:00Z'
  const closed = (closedReason, closedBy, extra = {}) =>
    promptStatus(prompt({ state: 'superseded', closedAt, closedReason, closedBy, ...extra }))
  const at = '2026-11-05T10:00:00Z'
  assert.deepEqual(
    closed('answered', 'owner', { state: 'answered', answer: { optionID: 'B', by: 'ada', at, via: 'desk' } }),
    { tone: 'success', text: 'Answered by ada in the Desk: Re-review #42', at },
  )
  assert.deepEqual(closed('expired', 'operator', { state: 'expired' }), {
    tone: 'neutral',
    text: 'Expired: nobody answered in time',
    at: closedAt,
  })
  assert.deepEqual(closed('replaced', 'operator', { replacedBy: 'Q14' }), {
    tone: 'neutral',
    text: 'Replaced by Q14',
    at: closedAt,
    replacedBy: 'Q14',
  })
  const causes = {
    mainHealthy: 'main is green again',
    issueDone: 'the issue was merged or closed',
    agentRanAgain: 'the agent ran again without the answer',
    budgetResolved: 'the budget is no longer short',
    pauseOver: 'the pause ended',
    ciGreen: 'CI is green again, so the hold lifted',
    causeFixed: 'the cause was fixed',
    stateChanged: 'the milestone moved on',
  }
  for (const [reason, cause] of Object.entries(causes)) {
    assert.deepEqual(closed(reason, 'operator'), { tone: 'neutral', text: `Resolved on its own: ${cause}`, at: closedAt }, reason)
  }
  assert.deepEqual(closed('pauseOver', 'pilot'), {
    tone: 'progress',
    text: 'Handled by the pilot: the pause ended',
    at: closedAt,
  })
  for (const by of ['selfHealed', 'laterRun', undefined, '']) {
    assert.deepEqual(closed('pauseOver', by), { tone: 'neutral', text: 'Resolved on its own: the pause ended', at: closedAt }, by)
  }
  assert.deepEqual(closed('pauseOver', 'owner'), { tone: 'success', text: 'Handled by an owner: the pause ended', at: closedAt })
})

test('promptStatus: without a recorded reason, the texts by state stay', () => {
  const closedAt = '2026-11-05T11:00:00Z'
  const old = { tone: 'neutral', text: 'Superseded: its cause resolved or a newer question replaced it', at: closedAt }
  assert.deepEqual(promptStatus(prompt({ state: 'superseded', closedAt })), old)
  assert.deepEqual(promptStatus(prompt({ state: 'superseded', closedAt, closedReason: 'someday' })), old)
  // An open prompt ignores stray close fields.
  assert.equal(promptStatus(prompt({ closedReason: 'expired' })).text, 'Waiting for an answer')
})

test('shortStatus: the badge word of a stream row and the card', () => {
  assert.equal(shortStatus(prompt()), 'open')
  assert.equal(shortStatus(prompt({ state: 'superseded' })), 'superseded')
  assert.equal(shortStatus(prompt({ state: 'answered', closedReason: 'answered', closedBy: 'owner' })), 'answered')
  assert.equal(shortStatus(prompt({ state: 'superseded', closedReason: 'replaced', replacedBy: 'Q5' })), 'replaced')
  assert.equal(shortStatus(prompt({ state: 'superseded', closedReason: 'pauseOver', closedBy: 'pilot' })), 'handled')
  assert.equal(shortStatus(prompt({ state: 'superseded', closedReason: 'mainHealthy', closedBy: 'operator' })), 'resolved')
})

test('closedOptions: the choice stays, the rest folds', () => {
  const answered = closedOptions(prompt({ state: 'answered', answer: { optionID: 'C', by: 'ada' } }))
  assert.deepEqual(answered.shown.map((o) => o.id), ['C'])
  assert.deepEqual(answered.folded.map((o) => o.id), ['B', 'A'])
  assert.equal(answered.fold, 'Other options')
  const words = closedOptions(prompt({ state: 'answered', answer: { text: 'retry it', by: 'ada' } }))
  assert.deepEqual(words.shown, [])
  assert.equal(words.folded.length, 3)
  assert.equal(words.fold, 'Other options')
  for (const state of ['superseded', 'expired']) {
    const c = closedOptions(prompt({ state }))
    assert.deepEqual(c.shown, [])
    assert.equal(c.folded.length, 3)
    assert.equal(c.fold, 'Options')
  }
})

test('askedQuestion: the prompt in status, else the event summary', () => {
  assert.equal(askedQuestion('Q4 posted: old words', 'Q4', prompt()), 'Re-review #42?')
  assert.equal(askedQuestion('Q4 posted: Re-review #42?', 'Q4'), 'Re-review #42?')
  assert.equal(askedQuestion('Which flow?', 'Q4'), 'Which flow?')
})

test('answerCommand: an option sends the prompt and option id', () => {
  assert.deepEqual(answerCommand(prompt(), { option: 'B' }), {
    ok: true,
    cmd: { cmd: 'answer', prompt: 'Q4', option: 'B' },
    label: 'Re-review #42',
  })
  assert.deepEqual(answerCommand(prompt(), { option: 'E' }), { ok: false, error: 'Q4 has no option E.' })
})

test('answerCommand: text is trimmed and sent as the answer', () => {
  assert.deepEqual(answerCommand(prompt(), { text: '  retry it instead \n' }), {
    ok: true,
    cmd: { cmd: 'answer', prompt: 'Q4', text: 'retry it instead' },
    label: 'Your answer',
  })
})

test('answerCommand: empty, oversize and refused text', () => {
  assert.deepEqual(answerCommand(prompt(), { text: ' \n\t' }), { ok: false, error: 'Write an answer first.' })
  const exact = 'x'.repeat(maxAnswerText)
  assert.equal(answerCommand(prompt(), { text: exact }).ok, true)
  assert.deepEqual(answerCommand(prompt(), { text: exact + 'x' }), {
    ok: false,
    error: 'The answer is longer than 4000 bytes.',
  })
  // Bytes, as the operator counts: 2000 two-byte characters fit, one more does not.
  assert.equal(answerCommand(prompt(), { text: 'ä'.repeat(2000) }).ok, true)
  assert.equal(answerCommand(prompt(), { text: 'ä'.repeat(2001) }).ok, false)
  assert.deepEqual(answerCommand(prompt({ allowFreeText: false }), { text: 'hi' }), {
    ok: false,
    error: 'Q4 takes no free text; pick an option.',
  })
})

test('answerCommand: closed prompts and non-owners send nothing', () => {
  assert.deepEqual(answerCommand(prompt({ state: 'answered' }), { option: 'B' }), {
    ok: false,
    error: 'Q4 is closed (answered).',
  })
  assert.deepEqual(answerCommand(prompt({ canAnswer: false }), { option: 'B' }), {
    ok: false,
    error: "Only the milestone's owners can answer.",
  })
  assert.equal(answerCommand(prompt({ canAnswer: false }), { text: 'hi' }).ok, false)
})

test('read-only rule: non-owners see the prompt without buttons or text box', () => {
  assert.equal(readOnlyText(prompt()), '')
  assert.equal(readOnlyText(prompt({ canAnswer: false })), "Only the milestone's owners can answer.")
  assert.equal(readOnlyText(prompt({ canAnswer: false, state: 'expired' })), '')
  assert.equal(canAnswerText(prompt()), true)
  assert.equal(canAnswerText(prompt({ canAnswer: false })), false)
  assert.equal(canAnswerText(prompt({ allowFreeText: false })), false)
  assert.equal(canAnswerText(prompt({ state: 'superseded' })), false)
})

test('textBox: action prompts ask to do it differently, agent questions for the answer', () => {
  assert.equal(textBox(prompt()).placeholder, 'Do it differently: …')
  assert.match(textBox(prompt()).hint, /option for you to confirm/)
  assert.equal(textBox(prompt({ kind: 'needsInput' })).placeholder, 'Your answer…')
})

test('splitPrompts: open first, then closed, each in view order', () => {
  const list = [
    prompt({ id: 'Q9', state: 'expired' }),
    prompt({ id: 'Q8' }),
    prompt({ id: 'Q7', state: 'answered' }),
    prompt({ id: 'Q6', state: undefined }),
  ]
  const { open, closed } = splitPrompts(list)
  assert.deepEqual(
    open.map((p) => p.id),
    ['Q8', 'Q6'],
  )
  assert.deepEqual(
    closed.map((p) => p.id),
    ['Q9', 'Q7'],
  )
  assert.deepEqual(splitPrompts(undefined), { open: [], closed: [] })
})

test('promptAnchor: the id GitLab links scroll to', () => {
  assert.equal(promptAnchor('Q4'), 'prompt-Q4')
})

test('taskPrompts keeps open needsInput prompts and the newest closed one', async () => {
  const { taskPrompts } = await import('../src/promptCard.ts')
  const p = (id, kind, state) => ({ id, kind, state })
  const got = taskPrompts([
    p('Q5', 'needsInput', 'answered'),
    p('Q4', 'needsInput', 'open'),
    p('Q3', 'mainHealth', 'open'),
    p('Q2', 'needsInput', 'superseded'),
  ])
  assert.deepEqual(got.map((x) => x.id), ['Q4', 'Q5'])
  assert.deepEqual(taskPrompts(undefined), [])
})

test('retryWarning warns on a retry option when the facts show uncommitted lines', () => {
  const retry = option('A', 'Rerun #558', { tools: ['instruct', 'retry'] })
  const facts = (saved) => ({ iid: 558, issue: { iid: 558, title: 'x', url: 'u' }, saved })
  assert.equal(
    retryWarning(retry, facts({ uncommittedLines: 348 })),
    '⚠ Retry resets the workspace: 348 uncommitted lines that are not on the branch are lost.',
  )
  assert.equal(
    retryWarning(retry, facts({ uncommittedLines: 1 })),
    '⚠ Retry resets the workspace: 1 uncommitted line that is not on the branch is lost.',
  )
  // The pilot's consequence does not change it.
  assert.match(retryWarning({ ...retry, consequence: 'nothing is lost' }, facts({ uncommittedLines: 5 })), /^⚠ Retry resets the workspace: 5 /)
  // No uncommitted lines: saved work, none at all, no facts.
  assert.equal(retryWarning(retry, facts({ sha: 'abc1234', lines: 348 })), '')
  assert.equal(retryWarning(retry, facts({ uncommittedLines: 0 })), '')
  assert.equal(retryWarning(retry, facts(undefined)), '')
  assert.equal(retryWarning(retry, undefined), '')
  // Other tools, or no actions, never warn.
  assert.equal(retryWarning(option('B', 'Restart', { tools: ['restartRun', 'reReview'] }), facts({ uncommittedLines: 348 })), '')
  assert.equal(retryWarning(option('C', 'Do nothing'), facts({ uncommittedLines: 348 })), '')
})

test('thenText: only a choice that starts a run or a pipeline goes on by itself', () => {
  const view = (tools, over = {}) => ({ id: 'Q1', issueIID: 14, options: [{ id: 'A', label: 'x', tools }, { id: 'B', label: 'Do nothing', tools: [] }], ...over })
  assert.match(thenText(view(['setTier', 'retry'])), /^Then, without you: .*#14 goes on if both pass/)
  assert.match(thenText(view(['rebase'], { issueIID: undefined })), /the issue goes on/)
  assert.equal(thenText(view(['skip'])), '')
  assert.equal(thenText(view(undefined)), '')
})

// toDo: an owner chose the fix by hand of option C and has not done it yet.
const toDo = (extra = {}) =>
  prompt({
    state: 'answered',
    toDo: true,
    postedAt: '2026-07-01T08:00:00Z',
    options: [option('A', 'Do nothing'), option('C', 'Edit the issue', { steps: '1. Open #42' })],
    answer: { optionID: 'C', by: 'ada', at: '2026-07-01T09:00:00Z', via: 'desk' },
    ...extra,
  })

test('a fix by hand waits for its owner until it is done', () => {
  const open = toDo()
  assert.deepEqual([promptWaits(open), shortStatus(open)], [true, 'to do'])
  assert.deepEqual(splitPrompts([prompt({ id: 'Q1', state: 'expired' }), open]).open, [open])
  assert.equal(promptStatus(open).tone, 'warning')
  assert.match(promptStatus(open).text, /^To do by hand/)
  const done = toDo({ toDo: undefined, answer: { ...open.answer, stepsDone: '2026-07-01T10:00:00Z', stepsDoneBy: 'bea' } })
  assert.equal(promptWaits(done), false)
  assert.match(promptStatus(done).text, /done by hand by bea$/)
  assert.equal(promptStatus(done).at, '2026-07-01T10:00:00Z')
})

test('answerCommand: an owner ends a to-do or chooses again, nobody else', () => {
  assert.deepEqual(answerCommand(toDo({ canAnswer: true }), { toDo: 'done' }).cmd, { cmd: 'done', prompt: 'Q4' })
  assert.deepEqual(answerCommand(toDo({ canAnswer: true }), { toDo: 'reopen' }).cmd, { cmd: 'reopen', prompt: 'Q4' })
  assert.equal(answerCommand(toDo({ canAnswer: false }), { toDo: 'done' }).ok, false)
  assert.equal(answerCommand(prompt({ canAnswer: true }), { toDo: 'done' }).ok, false)
  assert.equal(readOnlyText(toDo({ canAnswer: false })), "Only the milestone's owners can answer.")
})

test('a question asked again has a new card and keeps its text', () => {
  assert.notEqual(promptKey(toDo()), promptKey(toDo({ postedAt: '2026-07-01T11:00:00Z' })))
  assert.equal(askedQuestion('Q4 opened again: Now what?', 'Q4'), 'Now what?')
})

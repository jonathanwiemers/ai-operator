import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  agentTurnPending,
  chatAuthorLabel,
  chatDraftKey,
  forgetDeleted,
  repeatsDraft,
  chatPostBody,
  chatStateLabel,
  chatTurns,
  chatWaiting,
  chatWithPrefix,
  commandLabel,
  problemChatRef,
  parseChatDraft,
  planChatBlocked,
  planChatDraftKey,
  planChatWaiting,
  readChatDraft,
  skipOptions,
  writeChatDraft,
} from '../src/chatState.ts'

test('chatWaiting: capacity uses the task status message', () => {
  const w = chatWaiting({
    pending: true,
    delivered: false,
    phase: 'Queued',
    message: 'waiting for capacity (1/1 runs in flight)',
  })
  assert.equal(w?.kind, 'capacity')
  assert.equal(w?.label, 'waiting for capacity (1/1 runs in flight)')
  assert.equal(w?.canInterrupt, false)

  assert.equal(
    chatWaiting({ pending: true, delivered: false, phase: 'Pending', message: 'starting' })?.label,
    'starting',
  )
  assert.equal(
    chatWaiting({ pending: true, delivered: true, phase: 'Blocked', message: 'safety limit' })?.label,
    'safety limit',
  )
  assert.equal(
    chatWaiting({ pending: true, delivered: false, phase: 'Queued' })?.label,
    'waiting for capacity',
  )
})

test('chatWaiting: starting without a pod', () => {
  const hib = chatWaiting({
    pending: true,
    delivered: true,
    phase: 'Hibernated',
    message: 'hibernated',
  })
  assert.equal(hib?.kind, 'starting')
  assert.equal(hib?.label, 'starting the agent…')
  assert.equal(hib?.canInterrupt, false)

  const runningNoPod = chatWaiting({
    pending: true,
    delivered: true,
    phase: 'Running',
    message: 'answering chat',
    podName: '',
  })
  assert.equal(runningNoPod?.kind, 'starting')
  assert.equal(runningNoPod?.canInterrupt, false)

  const room = chatWaiting({
    pending: true,
    delivered: true,
    phase: 'Running',
    message: 'waiting for room on mbp (needs 3Gi memory, 1.2Gi free)',
    podName: '',
  })
  assert.equal(room?.kind, 'capacity')
  assert.equal(room?.label, 'waiting for room on mbp (needs 3Gi memory, 1.2Gi free)')
  assert.equal(room?.canInterrupt, false)
})

test('chatWaiting: answering only Running/Idle with a pod', () => {
  const ans = chatWaiting({
    pending: true,
    delivered: true,
    phase: 'Running',
    message: 'answering chat',
    podName: 'task-pod',
  })
  assert.equal(ans?.kind, 'answering')
  assert.equal(ans?.label, 'the agent is answering…')
  assert.equal(ans?.canInterrupt, true)

  const idle = chatWaiting({
    pending: true,
    delivered: true,
    phase: 'Idle',
    podName: 'task-pod',
  })
  assert.equal(idle?.kind, 'answering')
  assert.equal(idle?.canInterrupt, true)

  const queuedDelivered = chatWaiting({
    pending: true,
    delivered: false,
    phase: 'Running',
    podName: 'task-pod',
  })
  assert.equal(queuedDelivered?.canInterrupt, false)
})

test('chatWaiting: null when not pending', () => {
  assert.equal(chatWaiting({ pending: false, delivered: false, phase: 'Running', podName: 'p' }), null)
})

test('agentTurnPending ignores commands', () => {
  assert.equal(agentTurnPending('message', 'delivered', false), true)
  assert.equal(agentTurnPending('interrupt', 'queued', false), true)
  assert.equal(agentTurnPending('command', 'delivered', false), false)
  assert.equal(agentTurnPending('message', 'answered', false), false)
  assert.equal(agentTurnPending('message', 'delivered', true), false)
})

test('commandLabel formats known commands', () => {
  assert.equal(commandLabel('{"cmd":"retry"}'), 'retry')
  assert.equal(commandLabel('{"cmd":"review"}'), 'review again')
  assert.equal(commandLabel('{"cmd":"pause"}'), 'pause')
  assert.equal(commandLabel('{"cmd":"resume"}'), 'resume')
  assert.equal(commandLabel('{"cmd":"resume","issue":12}'), 'resume #12')
  assert.equal(commandLabel('{"cmd":"start"}'), 'move to top')
  assert.equal(commandLabel('{"cmd":"move","to":"top"}'), 'move to top')
  assert.equal(commandLabel('{"cmd":"move","to":"bottom"}'), 'move to bottom')
  assert.equal(commandLabel('{"cmd":"move","before":6}'), 'move before %6')
  assert.equal(commandLabel('{"cmd":"move","after":6}'), 'move after %6')
  assert.equal(commandLabel('{"cmd":"move","to":"middle"}'), '{"cmd":"move","to":"middle"}')
  assert.equal(commandLabel('{"cmd":"unstart"}'), 'clear mark')
  assert.equal(commandLabel('{"cmd":"endmilestone"}'), 'end milestone')
  assert.equal(commandLabel('{"cmd":"restart"}'), 'restart run')
  assert.equal(commandLabel('{"cmd":"parallel","parallel":4}'), 'parallel 4')
  assert.equal(commandLabel('{"cmd":"parallel"}'), '{"cmd":"parallel"}')
  assert.equal(commandLabel('{"cmd":"use","default":true}'), 'use default')
  assert.equal(
    commandLabel('{"cmd":"use","engine":"claude","model":"opus-x","effort":"high"}'),
    'use claude opus-x high',
  )
  assert.equal(commandLabel('{"cmd":"use","engine":"cursor","model":"auto"}'), 'use cursor auto')
  assert.equal(commandLabel('{"cmd":"effort","effort":"high"}'), 'effort high')
  assert.equal(commandLabel('{"cmd":"effort","effort":"default"}'), 'effort default')
  assert.equal(commandLabel('{"cmd":"skip","issue":12}'), 'skip #12')
  assert.equal(commandLabel('{"cmd":"unskip","issue":12}'), 'unskip #12')
  assert.equal(commandLabel('{"cmd":"startanyway","issue":14}'), 'startAnyway #14')
  assert.equal(commandLabel('{"cmd":"unskip"}'), '{"cmd":"unskip"}')
  assert.equal(commandLabel('{"cmd":"accept","proposal":3}'), 'accept P3')
  assert.equal(commandLabel('{"cmd":"reject","proposal":3}'), 'reject P3')
})

test('commandLabel: merge names the issue and the short head', () => {
  assert.equal(
    commandLabel('{"cmd":"merge","issue":12,"sha":"abcdef0123456789"}'),
    'merge #12 abcdef0',
  )
  for (const body of [
    '{"cmd":"merge","issue":12}',
    '{"cmd":"merge","issue":12,"sha":""}',
    '{"cmd":"merge","issue":0,"sha":"abcdef0"}',
    '{"cmd":"merge","issue":"12","sha":"abcdef0"}',
    '{"cmd":"merge","sha":"abcdef0"}',
  ]) {
    assert.equal(commandLabel(body), body)
  }
})

test('commandLabel: revisit names the decision and the text', () => {
  assert.equal(commandLabel('{"cmd":"revisit","decision":"d12-3"}'), 'revisit D12-3')
  assert.equal(
    commandLabel('{"cmd":"revisit","decision":"D12-3","text":"use  gRPC\\ninstead"}'),
    'revisit D12-3: "use gRPC instead"',
  )
  assert.equal(
    commandLabel(`{"cmd":"revisit","decision":"D12-3","text":"${'x'.repeat(41)}"}`),
    `revisit D12-3: "${'x'.repeat(39)}…"`,
  )
  assert.equal(commandLabel('{"cmd":"revisit","decision":"D12-3","text":" "}'), 'revisit D12-3')
  assert.equal(commandLabel('{"cmd":"revisit"}'), '{"cmd":"revisit"}')
})

test('commandLabel: answer names the prompt and the option or text', () => {
  assert.equal(commandLabel('{"cmd":"answer","prompt":"Q3","option":"A"}'), 'answer Q3: A')
  assert.equal(
    commandLabel('{"cmd":"answer","prompt":"Q3","text":"use the  second\\nAPI"}'),
    'answer Q3: "use the second API"',
  )
  const long = 'x'.repeat(41)
  assert.equal(
    commandLabel(`{"cmd":"answer","prompt":"Q3","text":"${long}"}`),
    `answer Q3: "${'x'.repeat(39)}…"`,
  )
  assert.equal(
    commandLabel(`{"cmd":"answer","prompt":"Q3","text":"${'x'.repeat(40)}"}`),
    `answer Q3: "${'x'.repeat(40)}"`,
  )
  for (const body of [
    '{"cmd":"answer","option":"A"}',
    '{"cmd":"answer","prompt":"Q3"}',
    '{"cmd":"answer","prompt":"Q3","text":"  "}',
    '{"cmd":"answer","prompt":3,"option":"A"}',
  ]) {
    assert.equal(commandLabel(body), body)
  }
})

test('commandLabel falls back to raw text', () => {
  assert.equal(commandLabel('not json'), 'not json')
  assert.equal(commandLabel('{"cmd":"nope"}'), '{"cmd":"nope"}')
  assert.equal(commandLabel('{"foo":1}'), '{"foo":1}')
  assert.equal(commandLabel(''), '')
  assert.equal(commandLabel(undefined), '')
})

test('commandLabel: draft names the follow-ups', () => {
  assert.equal(commandLabel('{"cmd":"draft","followUps":[1,3]}'), 'draft follow-ups 1, 3')
  assert.equal(commandLabel('{"cmd":"draft","followUps":[]}'), '{"cmd":"draft","followUps":[]}')
})

test('chatDraftKey and parseChatDraft: a stored draft round-trips, anything else is none', () => {
  assert.equal(chatDraftKey('ns', 'p', 't-1'), 'desk-chat:ns/p/t-1')
  const d = { body: 'hi', clientKey: 'k1', kind: 'interrupt' }
  assert.deepEqual(parseChatDraft(JSON.stringify(d)), d)
  assert.equal(parseChatDraft(null), null)
  assert.equal(parseChatDraft(''), null)
  assert.equal(parseChatDraft('{not json'), null)
  assert.equal(parseChatDraft('null'), null)
  assert.equal(parseChatDraft(JSON.stringify({ ...d, clientKey: '' })), null)
  assert.equal(parseChatDraft(JSON.stringify({ ...d, kind: 'shout' })), null)
  assert.equal(parseChatDraft(JSON.stringify({ clientKey: 'k', kind: 'message' })), null)
})

test('repeatsDraft: only the same text and files take the key of the failed message', () => {
  const d = { body: ' hi ', clientKey: 'k1', kind: 'message' }
  assert.equal(repeatsDraft(d, 'message', 'hi'), true)
  assert.equal(repeatsDraft(d, 'message', 'hi there'), false)
  assert.equal(repeatsDraft(d, 'interrupt', 'hi'), false)
  assert.equal(repeatsDraft(d, 'message', 'hi', 'a.png:1:2'), false)
  assert.equal(repeatsDraft(parseChatDraft(JSON.stringify({ ...d, files: 'a.png:1:2' })), 'message', 'hi', 'a.png:1:2'), true)
  assert.equal(repeatsDraft({ ...d, body: '', kind: 'interrupt' }, 'interrupt', 'Stop.'), true)
  assert.equal(repeatsDraft(null, 'message', 'hi'), false)
})

test('forgetDeleted: a failed text one deletes is gone, a command and an empty Stop stay', () => {
  const store = new Map()
  globalThis.sessionStorage = { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v), removeItem: (k) => store.delete(k) }
  try {
    writeChatDraft('a', { body: 'hi', clientKey: 'k', kind: 'message' })
    assert.equal(forgetDeleted('a', 'h'), false)
    assert.equal(readChatDraft('a').body, 'hi')
    assert.equal(forgetDeleted('a', ' '), true)
    assert.equal(readChatDraft('a'), null)
    writeChatDraft('a', { body: '{"cmd":"skip"}', clientKey: 'k', kind: 'command' })
    writeChatDraft('b', { body: '', clientKey: 'k', kind: 'interrupt' })
    assert.deepEqual([forgetDeleted('a', ''), forgetDeleted('b', ''), store.size], [false, false, 2])
  } finally {
    delete globalThis.sessionStorage
  }
})

test('readChatDraft and writeChatDraft: no sessionStorage is no draft, not an error', () => {
  assert.equal(readChatDraft('desk-chat:a/b/c'), null)
  writeChatDraft('desk-chat:a/b/c', { body: 'x', clientKey: 'k', kind: 'message' })
})

test('chatPostBody: trimmed text, Stop. for an empty interrupt, nothing for an empty message', () => {
  assert.equal(chatPostBody('message', '  hi \n'), 'hi')
  assert.equal(chatPostBody('message', '  '), '')
  assert.equal(chatPostBody('interrupt', ' '), 'Stop.')
  assert.equal(chatPostBody('interrupt', 'wait'), 'wait')
})

test('skipOptions leaves out the merged issues', () => {
  assert.deepEqual(
    skipOptions([{ iid: 1, state: 'Merged' }, { iid: 2, state: 'Planned' }]).map((i) => i.iid),
    [2],
  )
  assert.deepEqual(skipOptions(undefined), [])
})

test('chatTurns: replies nest under their message, orphans stay turns', () => {
  const g = chatTurns([
    { id: 4, role: 'agent', replyTo: 3 },
    { id: 1, role: 'user' },
    { id: 2, role: 'agent', replyTo: 1 },
    { id: 5, role: 'system', replyTo: 99 },
    { id: 3, role: 'user' },
  ])
  assert.deepEqual(g.chronological.map((m) => m.id), [1, 2, 3, 4, 5])
  assert.deepEqual(g.turns.map((m) => m.id), [1, 3, 5])
  assert.equal(g.repliesByParent.get(1)?.id, 2)
  assert.equal(g.repliesByParent.get(3)?.id, 4)
  assert.equal(g.newestUser?.id, 3)
  assert.equal(chatTurns([]).newestUser, null)
})

test('planChatWaiting: delivered or Working is answering, queued is starting', () => {
  assert.equal(planChatWaiting(false, false, 'Ready'), null)
  const live = planChatWaiting(true, true, 'Working')
  assert.equal(live?.kind, 'answering')
  assert.equal(live?.canInterrupt, true)
  assert.equal(planChatWaiting(true, false, 'Working')?.canInterrupt, false)
  assert.equal(planChatWaiting(true, false, 'Idle')?.label, 'starting the agent…')
  assert.equal(planChatWaiting(true, false, 'Starting')?.kind, 'starting')
  assert.equal(planChatWaiting(true, true, 'Failed'), null)
  assert.equal(planChatWaiting(true, false, 'Created'), null)
})

test('planChatBlocked: created or budget used stops the composer', () => {
  assert.match(planChatBlocked('Created', '0', '5'), /milestone is created/)
  assert.match(planChatBlocked('Ready', '5.0000', '5'), /used its budget \(\$5\)/)
  assert.match(planChatBlocked('Idle', '6.1', '5.00'), /budget/)
  assert.equal(planChatBlocked('Ready', '4.9999', '5'), '')
  assert.equal(planChatBlocked('Working', undefined, undefined), '')
  assert.equal(planChatBlocked(undefined, '1', '0'), '')
})

test('planChatDraftKey: one draft per plan, apart from task drafts', () => {
  assert.equal(planChatDraftKey('ns', 'p', 'plan-1'), 'desk-plan-chat:ns/p/plan-1')
  assert.notEqual(planChatDraftKey('ns', 'p', 'x'), chatDraftKey('ns', 'p', 'x'))
})

test('chatStateLabel and chatAuthorLabel', () => {
  assert.deepEqual(chatStateLabel('delivered'), { text: 'sent to the agent', tone: 'progress' })
  assert.deepEqual(chatStateLabel(undefined), { text: '', tone: 'muted' })
  assert.equal(chatAuthorLabel({ role: 'agent', author: 'x' }), 'agent')
  assert.equal(chatAuthorLabel({ role: 'user', authorName: 'Jo', author: 'jo' }), 'Jo')
  assert.equal(chatAuthorLabel({ role: 'user' }), 'you')
})

test('problemChatRef: an issue problem names its issue, the milestone its own', () => {
  assert.equal(problemChatRef(558), 'problem: #558')
  assert.equal(problemChatRef(0), 'problem: milestone')
})

test('chatWithPrefix: the prefix and a blank line go before the text, none without one', () => {
  assert.equal(chatWithPrefix('rerun it', 'problem: #558'), 'problem: #558\n\nrerun it')
  assert.equal(chatWithPrefix('rerun it', undefined), 'rerun it')
  assert.equal(chatWithPrefix('rerun it', ''), 'rerun it')
})

test('chatDraftKey: a prefix keeps its own draft', () => {
  assert.equal(chatDraftKey('ns', 'p', 't', 'problem: #558'), 'desk-chat:ns/p/t#problem: #558')
  assert.notEqual(chatDraftKey('ns', 'p', 't', 'problem: #558'), chatDraftKey('ns', 'p', 't'))
})

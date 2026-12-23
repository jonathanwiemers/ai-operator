import assert from 'node:assert/strict'
import { test } from 'node:test'
import { actorLook, commentLine, holdsEvent, partLine, placeChips, stepActorLabel, stepBadges, stepSummary, stepVersion } from '../src/cockpitStep.ts'
import { ciTone } from '../src/format.ts'
import { releaseEventBadge } from '../src/releaseEvents.ts'
import { cockpitFeed, streamActor } from '../src/stream.ts'

let id = 0
const ev = (kind, m, extra = {}) => ({
  id: ++id,
  at: `2026-11-24T10:${String(m).padStart(2, '0')}:00Z`,
  namespace: 'ns',
  project: 'p',
  milestoneIID: 5,
  issueIID: 919,
  kind,
  summary: kind,
  data: {},
  ...extra,
})
const stream = (...events) => [...events].sort((a, b) => Date.parse(b.at) - Date.parse(a.at) || b.id - a.id)

test('actorLook names and marks every actor', () => {
  assert.deepEqual(
    Object.values(actorLook).map((a) => a.label),
    ['You', 'Pilot', 'Operator', 'Agent', 'CI', 'Person'],
  )
  for (const a of Object.values(actorLook)) assert.match(a.icon, /^i-lucide-/)
})

test('stepSummary is one line: the message, the group, the event', () => {
  const msg = ev('chat.user', 1, { issueIID: undefined, data: { body: 'why is #919 held?\nand more' } })
  const answer = ev('chat.agent', 2, { issueIID: undefined, data: { body: 'CI is red.', replyTo: msg.id } })
  // Without an issue: an issue's events form rounds.
  const none = { issueIID: undefined }
  const steps = cockpitFeed(stream(msg, answer, ev('ci', 3, none), ev('push', 4, none), ev('pilot.acted', 5, { ...none, summary: 'fix round 4: pushed 02837098' })))
  assert.deepEqual(steps.map(stepSummary), ['fix round 4: pushed 02837098', '%5 · 1 push, 1 CI round', 'why is #919 held?'])
})

const step = (e) => ({ key: `e${e.id}`, at: e.at, actor: 'ci', namespace: 'ns', project: 'p', type: 'event', event: e })
const badgeOf = (kind, data = {}, ctx) => {
  const b = stepBadges(step(ev(kind, 1, { data })), ctx)
  assert.equal(b.length, 1)
  return b[0]
}
const b = (label, tone) => ({ label, tone })

test('stepBadges: every kind has its badge in the words and tone of its card', () => {
  const rows = [
    ['run.started', {}, b('running', 'progress')],
    ['run.finished', { result: 'Failed' }, b('Failed', 'danger')],
    ['run.finished', {}, b('done', 'neutral')],
    ['push', {}, b('pushed', 'info')],
    ['checkpoint', { reason: 'budget' }, b('budget', 'warning')],
    ['checkpoint', {}, b('checkpoint', 'warning')],
    ['ci', { state: 'Failed' }, b('Failed', 'danger')],
    ['ci', { state: 'weird' }, b('weird', ciTone('weird'))],
    ['ci', {}, b('CI', ciTone(undefined))],
    ['ci.started', {}, b('CI running', 'progress')],
    ['review', { blocking: 2, reviewErrors: 1 }, b('2 findings', 'danger')],
    ['review', { blocking: 1 }, b('1 finding', 'danger')],
    ['review', { reviewErrors: 1 }, b('review errors', 'warning')],
    ['review', {}, b('review clean', 'success')],
    ['merged', {}, b('merged', 'success')],
    ['closed', {}, b('closed', 'muted')],
    ['item.skipped', {}, b('skipped', 'muted')],
    ['autopilot', { phase: 'building' }, b('building', 'progress')],
    ['autopilot', {}, b('autopilot', 'progress')],
    ['autopilot.paused', {}, b('paused', 'warning')],
    ['autopilot.resumed', {}, b('resumed', 'success')],
    ['milestone.started', {}, b('started', 'progress')],
    ['hold.set', {}, b('held', 'warning')],
    ['hold.cleared', {}, b('lifted', 'success')],
    ['problem.opened', {}, b('problem', 'danger')],
    ['problem.resolved', {}, b('resolved', 'success')],
    ['needs', {}, b('needs you', 'warning')],
    ['prompt.posted', { promptID: 'q1' }, b('question', 'info')],
    ['prompt.answered', {}, b('answered', 'success')],
    ['prompt.closed', {}, b('closed', 'muted')],
    ['release.decided', {}, b('decided', 'neutral')],
    ['release.started', {}, b('started', 'progress')],
    ['release.started', { attempt: 1 }, b('started', 'progress')],
    ['release.started', { attempt: 2 }, b('started · attempt 2', 'progress')],
    ['release.ended', {}, b('ended', 'neutral')],
    ['pilot.acted', {}, b('acted', 'info')],
    ['pilot.writeFailed', {}, b('write failed', 'danger')],
    ['decision.recorded', {}, b('decision', 'neutral')],
    ['lesson.proposed', {}, b('lesson proposed', 'info')],
    ['lesson.accepted', { by: 'ada' }, b('lesson accepted', 'success')],
    ['lesson.dismissed', { reason: 'no' }, b('lesson dismissed', 'muted')],
    ['lesson.expired', {}, b('lesson expired', 'muted')],
    ['proposal', {}, b('proposal', 'neutral')],
    ['retrospective', {}, b('retrospective', 'neutral')],
    ['note', {}, b('comment', 'neutral')],
    ['chat.agent', {}, b('message', 'neutral')],
    ['chat.user', {}, b('message', 'neutral')],
  ]
  for (const [kind, data, want] of rows) assert.deepEqual(badgeOf(kind, data), want, `${kind} ${JSON.stringify(data)}`)
  const ended = badgeOf('release.ended', { state: 'Released' })
  assert.deepEqual(ended, releaseEventBadge(ev('release.ended', 1, { data: { state: 'Released' } })))
  assert.ok(ended.label && ended.label !== 'ended')
})

test('stepBadges: a loaded prompt shows its short status and tone', () => {
  const open = { id: 'q1', state: 'open' }
  assert.deepEqual(badgeOf('prompt.posted', { promptID: 'q1' }, { prompts: [open] }), b('open', 'warning'))
  const answered = { id: 'q1', state: 'answered', closedReason: 'answered' }
  assert.deepEqual(badgeOf('prompt.posted', { promptID: 'q1' }, { prompts: [answered] }), b('answered', 'success'))
  assert.deepEqual(badgeOf('prompt.posted', { promptID: 'q2' }, { prompts: [open] }), b('question', 'info'))
})

test('stepBadges: no kind goes without a badge', () => {
  for (const kind of Object.keys(streamActor)) {
    const got = stepBadges(step(ev(kind, 1)))
    assert.equal(got.length, 1, kind)
    assert.ok(got[0].label, kind)
  }
  assert.deepEqual(stepBadges(cockpitFeed([ev('note', 1, { data: { body: 'hi' } })])[0]), [b('comment', 'neutral')])
})

test('stepBadges: a group shows its run, CI and review, else its newest event', () => {
  const g = (...events) => {
    // Without an issue: an issue's events form rounds.
    const steps = cockpitFeed(stream(...events.map((e) => ({ ...e, issueIID: undefined }))))
    assert.equal(steps.length, 1)
    assert.equal(steps[0].type, 'group')
    return stepBadges(steps[0])
  }
  assert.deepEqual(
    g(
      ev('review', 1, { data: { blocking: 2 } }),
      ev('run.started', 2),
      ev('run.finished', 3, { data: { result: 'Failed' } }),
      ev('ci', 4, { data: { state: 'Failed' } }),
      ev('push', 5),
      ev('ci.started', 6),
    ),
    [b('Failed', 'danger'), b('CI running', 'progress'), b('2 findings', 'danger')],
  )
  assert.deepEqual(g(ev('ci', 1, { data: { state: 'Failed' } }), ev('review', 2, { data: {} })), [b('Failed', 'danger'), b('review clean', 'success')])
  assert.deepEqual(g(ev('push', 1), ev('push', 2)), [b('pushed', 'info')])
  assert.deepEqual(g(ev('checkpoint', 1, { data: { reason: 'budget' } })), [b('budget', 'warning')])
})

test('stepBadges: an owner message shows the state behind its state line', () => {
  const msg = (data, answers = []) =>
    stepBadges({ ...step(ev('chat.user', 1, { data: { body: 'hi', ...data } })), type: 'message', message: ev('chat.user', 1, { data: { body: 'hi', ...data } }), answers })
  assert.deepEqual(msg({}), [b('Sent', 'neutral')])
  assert.deepEqual(msg({ state: 'queued' }), [b('Sent', 'neutral')])
  assert.deepEqual(msg({ state: 'delivered' }), [b('Picked up', 'progress')])
  assert.deepEqual(msg({ state: 'delivered' }, [ev('chat.agent', 2)]), [b('Answered', 'success')])
  assert.deepEqual(msg({ state: 'answered' }), [b('Answered', 'success')])
  assert.deepEqual(msg({ state: 'deferred' }), [b('Deferred', 'muted')])
  assert.deepEqual(msg({ state: 'failed' }), [b('Failed', 'danger')])
})

test('stepVersion changes when a step grows', () => {
  const msg = ev('chat.user', 1, { data: { body: 'hi' } })
  const [bare] = cockpitFeed([msg])
  const [answered] = cockpitFeed(stream(msg, ev('chat.agent', 2, { data: { replyTo: msg.id } })))
  assert.equal(stepVersion(bare), bare.key)
  assert.notEqual(stepVersion(answered), stepVersion(bare))
  const a = ev('ci', 3)
  const [g1] = cockpitFeed([a])
  const [g2] = cockpitFeed(stream(a, ev('push', 4)))
  assert.equal(g1.key, g2.key)
  assert.notEqual(stepVersion(g1), stepVersion(g2))
})

test('holdsEvent finds history events in events and groups, never in chat', () => {
  const ci = ev('ci', 1, { issueIID: undefined })
  const merged = ev('merged', 2, { issueIID: undefined })
  const msg = ev('chat.user', 3)
  const steps = cockpitFeed(stream(ci, merged, msg))
  const holder = (x) => steps.find((s) => holdsEvent(s, x))?.type
  assert.equal(holder(ci.id), 'group')
  assert.equal(holder(merged.id), 'event')
  assert.equal(holder(msg.id), undefined)
})

test('stepSummary of a reply still being written is its body', () => {
  const [s] = cockpitFeed([ev('chat.agent', 1, { summary: 'message', data: { body: 'Two issues' } })])
  assert.equal(s.type, 'event')
  assert.equal(stepSummary(s), 'Two issues')
})

const note = (m, data, extra = {}) => ev('note', m, { actor: 'operator-ai', ...extra, data: { noteable: 'issue', bot: true, ...data } })

test('stepSummary of a note thread is its newest comment as plain text, and how many', () => {
  const steps = cockpitFeed(
    stream(
      note(1, { body: '📦 Released 2026.12.12' }),
      note(2, { body: '✅ Autopilot is done: 10 of 10 issues merged' }),
      note(3, { body: '## 🧭 **Retrospective**\n\nWhat went well' }),
    ),
  )
  assert.equal(stepSummary(steps[0]), '🧭 Retrospective · 3 comments')
  assert.equal(stepSummary(cockpitFeed(stream(note(1, { body: '\n\n> fine' })))[0]), 'fine')
  // a note without a body falls back to its summary's first line
  const bare = cockpitFeed(stream(note(1, {}, { summary: 'kim commented on #920\nmore' })))[0]
  assert.equal(stepSummary(bare), 'kim commented on #920')
})

test('commentLine strips markdown to plain text and cuts at 120 characters', () => {
  assert.equal(commentLine('## 🧭 **Retrospective**\n…'), '🧭 Retrospective')
  assert.equal(commentLine('\n  \n- see [the MR](https://x/1) and `make ui`'), 'see the MR and make ui')
  assert.equal(commentLine('1. first __step__'), 'first step')
  assert.equal(commentLine('> * quoted item'), 'quoted item')
  assert.equal(commentLine('+ plus'), 'plus')
  assert.equal(commentLine('#919 is red'), '#919 is red')
  assert.equal(commentLine('<img src=x onerror=alert(1)>'), '<img src=x onerror=alert(1)>')
  assert.equal(commentLine(''), '')
  const cut = commentLine('a'.repeat(300))
  assert.equal(cut.length, 120)
  assert.ok(cut.endsWith('…'))
  assert.equal(commentLine('b'.repeat(120)), 'b'.repeat(120))
})

test('stepActorLabel gives a person their @name, else the actor label', () => {
  const [s] = cockpitFeed(stream(note(1, { bot: false }, { actor: 'kim' })), { me: 'jo' })
  assert.equal(stepActorLabel(s), '@kim')
  assert.equal(actorLook[s.actor].icon, 'i-lucide-user-round')
  assert.equal(stepActorLabel(cockpitFeed(stream(note(1, {})))[0]), 'Pilot')
  assert.equal(stepActorLabel(cockpitFeed(stream(note(1, { bot: false }, { actor: 'jo' })), { me: 'jo' })[0]), 'You')
})

test('a story step grows a new version with each part and holds its parts ids', () => {
  const run = ev('run.started', 1)
  const ci = ev('ci', 2, { data: { state: 'success' } })
  const s1 = cockpitFeed([run])[0]
  const s2 = cockpitFeed([ci, run])[0]
  assert.equal(s2.type, 'story')
  assert.equal(s1.key, s2.key)
  assert.notEqual(stepVersion(s1), stepVersion(s2))
  assert.ok(holdsEvent(s2, ci.id))
  assert.ok(holdsEvent(s2, run.id))
  assert.ok(!holdsEvent(s1, ci.id))
  assert.ok(!holdsEvent(s2, 999))
})

const story = (kind, parts, extra = {}) => ({
  key: `story:${kind}`,
  at: parts.at(-1).at,
  actor: 'agent',
  namespace: 'ns',
  project: 'p',
  milestoneIID: 5,
  issueIID: 919,
  type: 'story',
  story: kind,
  parts,
  ...extra,
})
const labels = (s, ctx) => stepBadges(s, ctx).map((x) => x.label)
const r = (m, kind, data = {}, extra = {}) => ev(kind, m, { data, ...extra })

test('a round reads #issue · round n: its counts, then its other words in order', () => {
  const parts = [
    r(1, 'run.started'),
    r(2, 'push'),
    r(3, 'ci', { state: 'Success' }),
    r(4, 'ci', { state: 'Success' }),
    r(5, 'review'),
    r(6, 'hold.set'),
    r(7, 'hold.cleared'),
    r(8, 'run.finished', { result: 'Succeeded', runCount: 2 }),
    r(9, 'merged'),
  ]
  const s = story('round', parts, { round: 2 })
  assert.equal(stepSummary(s), '#919 · round 2: 1 push, 2 CI rounds, review clean, held, lifted, merged')
  assert.deepEqual(stepBadges(s), [b('Succeeded', 'success'), stepBadges(step(parts[3]))[0], b('review clean', 'success'), b('merged', 'success')])
})

test('a running round and a round before the first run have no number', () => {
  assert.equal(stepSummary(story('round', [r(1, 'run.started'), r(2, 'push'), r(3, 'ci.started')])), '#919 · running: 1 push')
  assert.equal(stepSummary(story('round', [r(1, 'hold.set'), r(2, 'hold.cleared')])), '#919: held, lifted')
  assert.equal(stepSummary(story('round', [r(1, 'run.started')])), '#919 · running')
})

test('a round line shows a word repeated in a row once, and a question in plain words', () => {
  const parts = [r(1, 'pilot.acted'), r(2, 'pilot.acted'), r(3, 'hold.set'), r(4, 'pilot.acted'), r(5, 'prompt.posted', { promptID: 'q1' })]
  assert.equal(stepSummary(story('round', parts, { round: 3 })), '#919 · round 3: acted, held, acted, question')
})

test('round badges: needs you, run, CI, review, ending', () => {
  const parts = [
    r(1, 'run.started'),
    r(2, 'problem.opened'),
    r(3, 'ci', { state: 'Failed' }),
    r(4, 'review', { blocking: 1 }),
    r(5, 'run.finished', { result: 'Failed', runCount: 1 }),
    r(6, 'closed'),
  ]
  assert.deepEqual(labels(story('round', parts)), ['needs you', 'Failed', 'Failed', '1 finding', 'closed'])
  assert.deepEqual(stepBadges(story('round', parts))[0], b('needs you', 'warning'))
})

test('an open problem, prompt or proposal needs you; a resolved, answered or decided one does not', () => {
  const problem = [r(1, 'problem.opened'), r(2, 'pilot.acted')]
  assert.deepEqual(labels(story('round', problem)), ['needs you'])
  assert.deepEqual(labels(story('round', [...problem, r(3, 'problem.resolved')])), ['resolved'])
  // a resolve before the problem does not count
  assert.deepEqual(labels(story('round', [r(0, 'problem.resolved'), ...problem]))[0], 'needs you')

  const prompt = [r(1, 'prompt.posted', { promptID: 'q1' })]
  assert.deepEqual(labels(story('round', prompt), { prompts: [{ id: 'q1', state: 'open' }] }), ['needs you'])
  const answered = { prompts: [{ id: 'q1', state: 'answered', closedReason: 'answered' }] }
  assert.deepEqual(labels(story('round', prompt), answered), ['answered'])
  // an unloaded prompt does not claim to need you
  assert.deepEqual(labels(story('round', prompt)), ['question'])

  assert.deepEqual(labels(story('round', [r(1, 'proposal')])), ['needs you'])
  assert.deepEqual(labels(story('round', [r(1, 'proposal', { proposalState: 'open' })])), ['needs you'])
  assert.deepEqual(labels(story('round', [r(1, 'proposal', { proposalState: 'accepted' })])), ['proposal'])
})

test('a round whose last hold was not lifted ends with held', () => {
  const ran = [r(1, 'run.started'), r(2, 'hold.set'), r(3, 'hold.cleared'), r(4, 'hold.set')]
  assert.deepEqual(stepBadges(story('round', ran)), [b('running', 'progress'), b('held', 'warning')])
  assert.deepEqual(labels(story('round', ran.slice(0, 3))), ['running'])
  assert.deepEqual(labels(story('round', [...ran, r(5, 'merged')])), ['running', 'merged'])
})

test('the lines and badges of a release, a pause and a prompt pair', () => {
  const release = story('release', [
    r(1, 'release.decided', { releaseID: 'r1' }),
    r(2, 'release.started', { releaseID: 'r1', version: '2026.12.12' }),
    r(3, 'release.ended', { releaseID: 'r1', version: '2026.12.12', state: 'Released' }),
  ])
  assert.equal(stepSummary(release), 'Release 2026.12.12 · released')
  assert.deepEqual(stepBadges(release), [releaseEventBadge(release.parts[2])])
  assert.equal(stepSummary(story('release', [r(1, 'release.decided')])), 'Release · decided')

  const pause = story('pause', [
    r(1, 'autopilot.paused', { reason: 'CI is red\nsince 10:00' }, { summary: 'Autopilot paused' }),
    r(2, 'autopilot', { phase: 'Paused' }),
    r(3, 'autopilot.resumed'),
  ])
  assert.equal(stepSummary(pause), 'Paused: CI is red · resumed')
  assert.deepEqual(labels(pause), ['resumed'])
  assert.equal(stepSummary(story('pause', [r(1, 'autopilot.paused', {}, { summary: 'Paused by @jo\nmore' })])), 'Paused: Paused by @jo · paused')

  const prompt = story('prompt', [
    r(1, 'prompt.posted', { promptID: 'q9' }, { issueIID: undefined, summary: 'Ship <b>now</b>?\ndetails' }),
    r(2, 'prompt.answered', { promptID: 'q9' }, { issueIID: undefined }),
  ])
  assert.equal(stepSummary(prompt), 'Ship <b>now</b>? · answered')
  assert.deepEqual(labels(prompt), ['answered'])
  assert.deepEqual(labels(story('prompt', prompt.parts.slice(0, 1)), { prompts: [{ id: 'q9', state: 'open' }] }), ['needs you'])
})

test('the finish names the milestone done, its final release, retrospective and comments', () => {
  const note = (m) => r(m, 'note', { bot: true, body: 'done' })
  const parts = [
    r(1, 'autopilot', { phase: 'Done' }),
    r(2, 'release.decided', { final: true }),
    r(3, 'release.started', { final: true }),
    r(4, 'release.ended', { final: true, state: 'Released', version: '2026.12.12' }),
    r(5, 'retrospective'),
  ]
  assert.equal(stepSummary(story('finish', parts)), 'Milestone done · released 2026.12.12 · retrospective')
  assert.equal(stepSummary(story('finish', [...parts, note(6), note(7)])), 'Milestone done · released 2026.12.12 · retrospective · 2 comments')
  assert.equal(stepSummary(story('finish', [parts[0], note(6)])), 'Milestone done · 1 comment')
  const failed = [parts[0], parts[1], r(4, 'release.ended', { final: true, state: 'Failed' })]
  assert.equal(stepSummary(story('finish', failed)), 'Milestone done · failed')
  assert.equal(stepSummary(story('finish', parts.slice(0, 3))), 'Milestone done · decided · started')
  assert.equal(stepSummary(story('finish', parts.slice(0, 1))), 'Milestone done')
  assert.deepEqual(labels(story('finish', parts)), ['retrospective'])
})

test('partLine: actor, first summary line, badge and time of one part', () => {
  const ci = r(1, 'ci', { state: 'Failed' }, { summary: 'Pipeline failed\nlog' })
  assert.deepEqual(partLine(ci), {
    actor: 'ci',
    actorLabel: 'CI',
    icon: actorLook.ci.icon,
    summary: 'Pipeline failed',
    badge: b('Failed', 'danger'),
    at: ci.at,
  })
  const bot = r(2, 'note', { bot: true, body: '## Retro\nmore' }, { actor: 'ai-bot' })
  assert.deepEqual([partLine(bot).actor, partLine(bot).actorLabel, partLine(bot).summary], ['pilot', 'Pilot', 'Retro'])
  const mine = r(3, 'note', { body: '**ship** it' }, { actor: 'jo' })
  const p = partLine(mine, { me: 'jo' })
  assert.deepEqual([p.actor, p.actorLabel, p.icon, p.summary, p.badge], ['you', 'You', actorLook.you.icon, 'ship it', b('comment', 'neutral')])
  const other = partLine(mine, { me: 'someone' })
  assert.deepEqual([other.actor, other.actorLabel, other.icon], ['person', '@jo', actorLook.person.icon])
  const prompt = partLine(r(4, 'prompt.posted', { promptID: 'q1' }), { prompts: [{ id: 'q1', state: 'open' }] })
  assert.deepEqual([prompt.actor, prompt.badge], ['operator', b('open', 'warning')])
  const timed = partLine(
    r(5, 'prompt.answered', { promptID: 'q1', optionLabel: 'Retry', via: 'timeout', after: '2h0m0s' }, { summary: 'q1 answered: Retry' }),
  )
  assert.deepEqual(
    [timed.actor, timed.actorLabel, timed.summary],
    ['operator', 'Operator', 'q1 taken by the operator, no owner answered within 2 h: Retry'],
  )
})

test('placeChips: Loose issues for the queue, %iid for a milestone, neither in a milestone Cockpit', () => {
  const at = '2026-11-24T10:00:00Z'
  const msg = (extra) => ({ key: 'm', at, actor: 'you', namespace: 'ns', project: 'shop', type: 'message', message: {}, answers: [], ...extra })
  const queue = msg({ queue: true })
  for (const scope of ['project', 'all']) {
    assert.deepEqual(placeChips(queue, scope), [
      { label: 'Loose issues', aria: 'Loose issues of shop', to: { name: 'stream-project', params: { namespace: 'ns', name: 'shop' }, query: { tab: 'loose' } } },
    ])
  }
  const milestone = msg({ milestoneIID: 3 })
  assert.deepEqual(placeChips(milestone, 'project', 'Checkout'), [
    {
      label: '%3',
      aria: 'Milestone %3: Checkout',
      to: { name: 'stream-milestone', params: { namespace: 'ns', name: 'shop', iid: '3' }, query: { tab: 'cockpit' } },
    },
  ])
  assert.equal(placeChips(milestone, 'all')[0].aria, 'Milestone %3')
  assert.deepEqual(placeChips(queue, 'milestone'), [])
  assert.deepEqual(placeChips(milestone, 'milestone'), [])
  assert.deepEqual(placeChips(milestone, undefined), [])
  assert.deepEqual(placeChips(msg({}), 'project'), [])
})

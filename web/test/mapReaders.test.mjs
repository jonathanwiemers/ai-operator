// Who reads the text box of the live map's panel (src/map/readers.ts): a case
// for each row of the table in docs/specs/desk-live-map.spec.md, "Who reads
// the text box", with roles and grants.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { aboutOf, follow, nextReader, readersOf, subjectOf, wayTo } from '../src/map/readers.ts'

const base = { namespace: 'team-a', project: 'shop', title: 'A card', state: 'running' }
const P = 'team-a/shop'
const project = { ...base, id: P, kind: 'project' }
const milestone = { ...base, id: `${P}/m14`, kind: 'milestone', milestoneIID: 14, parent: P }
const queue = { ...base, id: `${P}/queue`, kind: 'queue', parent: P }
const issue = { ...base, id: `${P}/i281`, kind: 'issue', iid: 281, milestoneIID: 14, parent: milestone.id, issueInfo: { task: 'shop-281-implement' } }
const loose = { ...base, id: `${P}/i91`, kind: 'issue', iid: 91, parent: queue.id, issueInfo: { task: 'shop-91-implement' } }
const mr = { ...base, id: `${P}/mr7`, kind: 'mergeRequest', iid: 7, milestoneIID: 14, parent: milestone.id }
const pipeline = { ...base, id: `${P}/p9`, kind: 'pipeline', iid: 9, milestoneIID: 14, parent: milestone.id }
const release = { ...base, id: `${P}/r1`, kind: 'release', iid: 1, milestoneIID: 14, parent: milestone.id }
const plan = { ...base, id: `${P}/plan/checkout`, kind: 'plan', title: 'Checkout', parent: P, planInfo: { name: 'checkout' } }
const agent = { ...base, id: `${P}/t/shop-281-implement`, kind: 'agent', iid: 281, parent: milestone.id, agentInfo: { role: 'implement', task: 'shop-281-implement' } }
const pilot = { ...base, id: `${P}/t/shop-m14-pilot`, kind: 'agent', parent: milestone.id, agentInfo: { role: 'pilot', task: 'shop-m14-pilot' } }
const queuePilot = { ...base, id: `${P}/t/shop-loose-pilot`, kind: 'agent', parent: queue.id, agentInfo: { role: 'pilot', task: 'shop-loose-pilot' } }
const planner = { ...base, id: `${plan.id}/agent`, kind: 'agent', parent: plan.id, agentInfo: { role: 'planner', task: '' } }
const reviewer = { ...base, id: `${P}/t/shop-review`, kind: 'agent', iid: 281, parent: milestone.id, agentInfo: { role: 'review', task: 'shop-review' } }

const all = [project, milestone, queue, issue, loose, mr, pipeline, release, plan, agent, pilot, queuePilot, planner, reviewer]
const links = [
  { from: mr.id, to: issue.id, kind: 'belongs' },
  { from: pipeline.id, to: mr.id, kind: 'belongs' },
  { from: agent.id, to: issue.id, kind: 'on' },
]
const none = () => false
function ids(card, { runs = false, drafts = [], cards = all, l = links } = {}) {
  const s = subjectOf(card, (id) => cards.find((c) => c.id === id), l)
  return readersOf(s, () => runs, (id) => drafts.includes(id)).map((r) => r.id)
}
const agentID = `agent:${P}/shop-281-implement`

test('each card has its readers, the default first', () => {
  assert.deepEqual(ids(milestone), [`pilot:${P}/14`])
  assert.deepEqual(ids(release), [`pilot:${P}/14`])
  assert.deepEqual(ids(issue), [`pilot:${P}/14#281`], 'without an agent, about the issue')
  assert.deepEqual(ids(issue, { runs: true }), [agentID, `pilot:${P}/14#281`])
  assert.deepEqual(ids(mr, { runs: true }), [agentID, `pilot:${P}/14#281`])
  assert.deepEqual(ids(pipeline, { runs: true }), [agentID, `pilot:${P}/14#281`])
  assert.deepEqual(ids(agent, { runs: true }), [agentID, `pilot:${P}/14#281`])
  assert.deepEqual(ids(pilot), [`pilot:${P}/14`])
  assert.deepEqual(ids(queue), [`queue:${P}`])
  assert.deepEqual(ids(loose), [`queue:${P}#91`])
  assert.deepEqual(ids(queuePilot), [`queue:${P}`])
  assert.deepEqual(ids(plan), [`planner:${P}/checkout`])
  assert.deepEqual(ids(planner), [`planner:${P}/checkout`])
})

test('a project, the whole map and other agents have nobody', () => {
  assert.deepEqual(ids(project), [])
  assert.deepEqual(ids(reviewer), [])
  assert.deepEqual(readersOf(null, none, none), [])
})

test('on a project and on the whole map a text starts a plan, where one may start one', () => {
  const starts = [{ namespace: 'team-a', name: 'shop' }, { namespace: 'team-b', name: 'docs' }]
  const of = (s, list) => readersOf(s, none, none, list).map((r) => [r.id, r.label])
  const shop = [`new:${P}`, 'A new plan in shop']
  const s = subjectOf(project, () => undefined, [])
  assert.deepEqual(of(s, starts), [shop])
  assert.deepEqual(of(s, starts.slice(1)), [])
  // On the whole map one picks the project first, unless there is only one.
  assert.deepEqual(of(null, starts), [['new:', 'A new plan: pick a project'], shop, ['new:team-b/docs', 'A new plan in docs']])
  assert.deepEqual(of(null, starts.slice(0, 1)), [shop])
  assert.deepEqual(of(null, [starts[0], { namespace: 'team-b', name: 'shop' }]).slice(1).map((r) => r[1]), ['A new plan in team-a/shop', 'A new plan in team-b/shop'])
  // Every other card keeps its readers.
  assert.deepEqual(of(subjectOf(milestone, () => undefined, []), starts).map((r) => r[0]), [`pilot:${P}/14`])
  const [first, picked] = readersOf(null, none, none, starts)
  assert.ok(wayTo(first, {}).off)
  assert.deepEqual(wayTo(picked, {}), { how: 'new', line: 'Starts a plan in shop with your text as its first message.' })
})

test('an agent that ended is listed only while there is a text for it', () => {
  assert.deepEqual(ids(issue, { drafts: [agentID] }), [`pilot:${P}/14#281`, agentID])
  const s = subjectOf(issue, (id) => all.find((c) => c.id === id), links)
  assert.equal(readersOf(s, none, () => true)[1].ended, true)
})

test('the reader stays while held, and else follows the text, then the default', () => {
  const a = { id: 'a', kind: 'agent' }
  const b = { id: 'b', kind: 'pilot' }
  const free = { held: false, picked: '', drafted: none }
  assert.equal(nextReader([a, b], null, free), a)
  assert.equal(nextReader([a, b], b, free), a, 'the box is empty and has no focus')
  assert.equal(nextReader([a, b], b, { ...free, held: true }), b)
  assert.deepEqual(nextReader([b], a, { ...free, held: true }), { ...a, ended: true }, 'its run ended while one types')
  assert.equal(nextReader([a, b], a, { ...free, picked: 'b' }), b)
  assert.equal(nextReader([a, b], null, { ...free, drafted: (id) => id === 'b' }), b)
  assert.equal(nextReader([], a, free), null)
})

test('the panel follows the card in view, and while held offers to switch', () => {
  assert.deepEqual(follow('a', 'b', false), { card: 'b', offer: null })
  assert.deepEqual(follow('a', 'b', true), { card: 'a', offer: 'b' })
  assert.deepEqual(follow('a', 'a', true), { card: 'a', offer: null })
  assert.deepEqual(follow('a', null, true), { card: 'a', offer: null })
  assert.deepEqual(follow(null, 'b', true), { card: null, offer: 'b' }, 'a new plan, written on the whole map')
  assert.deepEqual(follow(null, 'b', false), { card: 'b', offer: null })
})

const toPilot = { id: 'x', kind: 'pilot', namespace: 'team-a', project: 'shop', milestoneIID: 14, issue: 283, label: 'Pilot of %14' }
const m = { permissions: { chat: true, steer: true }, pilot: { task: 'shop-m14-pilot' }, tracking: { iid: 278 } }
const connected = { connected: true, username: 'jo' }

test('a pilot: its chat with the grant, else a /pilot comment, else nothing', () => {
  assert.equal(wayTo(toPilot, {}).how, 'loading')
  const chat = wayTo(toPilot, { milestone: m })
  assert.deepEqual([chat.how, chat.task], ['chat', 'shop-m14-pilot'])
  assert.match(chat.line, /starting with “#283: ”/)
  assert.equal(wayTo({ ...toPilot, issue: undefined }, { milestone: m }).line, 'Sends a message to the pilot.')
  const nobody = wayTo(toPilot, { milestone: { ...m, pilot: undefined } })
  assert.deepEqual([nobody.how, nobody.title, nobody.line], ['none', 'No pilot for this milestone.', 'Autopilot, or /pilot coordinate on an issue, starts one.'])
  assert.equal(wayTo(toPilot, { milestone: { ...m, stored: true } }).how, 'none')

  const steer = { milestone: { ...m, permissions: { chat: false, steer: true } } }
  assert.equal(wayTo(toPilot, steer).how, 'loading', 'until the GitLab connection is known')
  const note = wayTo(toPilot, { ...steer, gitlab: connected })
  assert.deepEqual([note.how, note.target, note.iid], ['comment', 'tracking', 278])
  assert.match(note.line, /^Posts a \/pilot comment on #278 in your name/)

  const neither = { milestone: { ...m, permissions: { chat: false, steer: false } } }
  assert.match(wayTo(toPilot, neither).line, /only the milestone's owners/)
  assert.equal(wayTo(toPilot, { ...neither, chatOff: true }).line, 'Desk chat is off for this project.')
})

test("the queue's pilot: only the queue's owners write to it", () => {
  const r = { ...toPilot, kind: 'queue', milestoneIID: undefined }
  assert.deepEqual([wayTo(r, { loose: { take: true, pilotTask: 'q' } }).how, wayTo(r, { loose: { take: true, pilotTask: 'q' } }).task], ['chat', 'q'])
  assert.match(wayTo(r, { loose: { take: false, pilotTask: 'q' } }).line, /only the queue's owners/)
  assert.equal(wayTo(r, { loose: { take: false, pilotTask: 'q' }, chatOff: true }).line, 'Desk chat is off for this project.')
  assert.equal(wayTo(r, { loose: { take: true } }).title, 'No pilot for the loose issues.')
  assert.equal(wayTo(r, {}).how, 'loading')
})

test('an agent: a comment on its issue, in the name of who may and is connected', () => {
  const r = { ...toPilot, kind: 'agent', task: 't', issue: 282 }
  const task = { permissions: { steer: true } }
  assert.equal(wayTo(r, {}).how, 'loading')
  const ok = wayTo(r, { task, gitlab: connected })
  assert.deepEqual([ok.how, ok.target, ok.iid, ok.off], ['comment', 'issue', 282, undefined])
  assert.match(ok.line, /^Posts a comment on #282 in your name/)
  const login = wayTo(r, { task, gitlab: { connected: false, login: '/gitlab/login' } })
  assert.deepEqual([login.how, login.off, login.connect], ['comment', true, true])
  assert.equal(wayTo(r, { task, gitlab: { connected: false } }).how, 'none')
  assert.equal(wayTo(r, { task: { permissions: { steer: false } }, gitlab: connected }).how, 'none')
})

test('a draft and a requirement: the planner of their plan reads, also when its card is gone', () => {
  const at = { namespace: 'team-a', project: 'shop' }
  const plan = { ...at, id: 'p/plan-1', kind: 'plan', title: 'Loyalty', planInfo: { name: 'loyalty' } }
  const draft = { ...at, id: 'p/plan-1/d2', parent: plan.id, kind: 'draft', title: 'Export', draftInfo: { plan: 'loyalty', key: 2 } }
  const requirement = { ...at, id: 'p/plan-1/d2/r3', parent: draft.id, kind: 'requirement', title: 'As CSV', requirementInfo: { plan: 'loyalty', draft: 2 } }
  for (const c of [draft, requirement]) {
    const s = subjectOf(c, (id) => [plan, draft].find((x) => x.id === id), [])
    assert.deepEqual(s.plan, { id: plan.id, name: 'loyalty', title: 'Loyalty', draft: 2 })
    assert.deepEqual(readersOf(s, () => false, () => false).map((r) => r.id), readersOf(subjectOf(plan, () => undefined, []), () => false, () => false).map((r) => r.id))
    assert.equal(subjectOf(c, () => undefined, []).plan.title, 'loyalty')
  }
})

test('a planner: the chat of its plan', () => {
  const r = { ...toPilot, kind: 'planner', plan: 'checkout' }
  assert.equal(wayTo(r, {}).how, 'loading')
  assert.deepEqual(wayTo(r, { plan: { permissions: { steer: true } } }), { how: 'plan', line: 'Sends a message to the planner.' })
  assert.match(wayTo(r, { plan: { permissions: { steer: false } } }).line, /Read-only/)
})

test('on a past milestone, on a month and with no card in view a text starts a plan in the project', () => {
  const has = (x) => all.some((c) => c.id === x)
  for (const id of [`${P}/m3`, `${P}/past/2026-11`, P, null]) assert.equal(aboutOf(id, P, has), P)
  assert.equal(aboutOf(issue.id, P, has), issue.id)
  assert.deepEqual([null, `${P}/m3`].map((id) => aboutOf(id, null, has)), [null, `${P}/m3`])
  const starts = (id) => readersOf(subjectOf(all.find((c) => c.id === id), () => undefined, links), none, none, [{ namespace: 'team-a', name: 'shop' }])
  assert.deepEqual(starts(aboutOf(`${P}/m3`, P, has)), starts(P))
})

// An issue at work as one card of the live map (src/map/atWork.ts).
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { allOf, doneCounts, namedOf, fold, isLarge, withJobs } from '../src/map/atWork.ts'
import { found } from '../src/map/mapStore.ts'
import { headOf, lastLines, lineOf } from '../src/map/transcriptLines.ts'
import { saidOf, transcriptRows, workHeight, workLabel, workShows, workText } from '../src/map/workCard.ts'

const at = { namespace: 'team-a', project: 'shop' }
const m = 'team-a/shop/m12'
const card = (id, kind, state = 'running', more = {}) => ({ ...at, id, kind, state, title: id, parent: m, ...more })
const issue = (iid, state, info = {}, more = {}) => card(`${m}/i${iid}`, 'issue', state, { iid, issueInfo: { state: 'pending', ...info }, ...more })
const link = (from, to, kind) => ({ from: from.id, to: to.id, kind })

const shop = { ...card('team-a/shop', 'project'), parent: undefined }
const api = { ...card('team-a/api', 'project', 'idle'), parent: undefined }
const m12 = card(m, 'milestone', 'running', { parent: 'team-a/shop' })
const i7 = issue(7, 'running', { state: 'active', task: 'shop-7' }, { pipelines: [{ jobs: { pipelineID: 9, passed: 2 } }, { project: 'acme/api', jobs: { pipelineID: 11, passed: 1 } }] })
const i8 = issue(8, 'waiting', { waitsFor: [7] })
const coder = card('team-a/shop/t/shop-7', 'agent', 'running', { agentInfo: { role: 'implement', task: 'shop-7' } })
const pilot = card('team-a/shop/t/shop-pilot', 'agent', 'running', { agentInfo: { role: 'pilot' } })
const mr = card(`${i7.id}/mr70`, 'mergeRequest', 'running', { iid: 70, mergeInfo: {} })
const ci = card(`${mr.id}/p9`, 'pipeline', 'running', { iid: 9 })
const [other, other2] = [5, 6].map((n) => card(`${i7.id}/c/acme/api!${n}`, 'mergeRequest', 'running', { iid: n, mergeInfo: { companion: 'acme/api' } }))
const otherCI = card(`${other.id}/p11`, 'pipeline', 'running', { iid: 11 })
// #8 is no large card, and has a merge request all the same.
const mr8 = card(`${i8.id}/mr80`, 'mergeRequest', 'waiting', { iid: 80, mergeInfo: {} })
const map = {
  cards: [api, shop, m12, i7, other, otherCI, other2, mr, ci, i8, mr8, coder, pilot],
  links: [link(shop, m12, 'owns'), link(coder, i7, 'on'), link(pilot, m12, 'on'), link(mr, i7, 'belongs'), link(ci, mr, 'on'), link(other, i7, 'belongs'), link(other, api, 'companion'),
    link(other2, i7, 'belongs'), link(other2, api, 'companion'), link(otherCI, other, 'on'), link(i8, i7, 'waitsFor'), link(mr8, i8, 'belongs')],
  problems: [],
}
const ids = (cards) => cards.map((c) => c.id)

test('an issue is a large card while it is at work, needs its owner or has begun', () => {
  for (const state of ['running', 'slow', 'overdue', 'failed', 'needsYou']) assert.ok(isLarge(issue(1, state)), state)
  for (const state of ['waiting', 'paused', 'idle', 'done']) assert.ok(!isLarge(issue(1, state)), state)
  assert.ok(isLarge(issue(1, 'waiting', {}, { needs: [{}] })), 'it needs its owner')
  assert.ok(isLarge(issue(1, 'waiting', { state: 'active', facts: { runs: 1 } })), 'between two runs')
  assert.ok(isLarge(issue(1, 'waiting', { state: 'active', facts: {} })), 'its first run waits for a limit')
  assert.ok(!isLarge(issue(1, 'waiting', { state: 'active' })), 'its turn has come, and nothing began')
  assert.ok(!isLarge(issue(1, 'waiting', { state: 'open', facts: { mergeRequest: { iid: 1 } } })), 'outside autopilot, and nothing runs')
  assert.ok(!isLarge(issue(1, 'done', { state: 'merged', facts: { runs: 1 } }, { needs: [{}] })), 'merged')
  assert.ok(!isLarge(m12), 'a milestone')
})

test('an issue at work takes in its agent, its merge requests and their pipelines', () => {
  const f = fold(map)
  assert.deepEqual(ids(f.cards), ids([api, shop, m12, i7, i8, mr8, pilot]))
  assert.deepEqual([...f.took.keys()].sort(), ids([coder, mr, ci, other, other2, otherCI]).sort())
  assert.ok([...f.took.values()].every((id) => id === i7.id))
  const { agent, merges, pipelines } = f.parts.get(i7.id)
  assert.equal(agent, coder)
  assert.deepEqual([ids(merges), ids(pipelines)], [ids([mr, other, other2]), ids([ci, otherCI])])
  // Its cards and lines stay the objects they were, so nothing is drawn again.
  assert.ok(f.cards.every((c) => map.cards.includes(c)))
})

test('the lines between an issue and its parts go, those of its parts start at the issue, once', () => {
  assert.deepEqual(fold(map).links, [link(shop, m12, 'owns'), link(pilot, m12, 'on'), { from: i7.id, to: api.id, kind: 'companion' }, link(i8, i7, 'waitsFor'), link(mr8, i8, 'belongs')])
})

test('the order of the lines does not matter', () => {
  const f = fold({ ...map, links: [...map.links].reverse() })
  assert.equal(f.took.size, 6)
})

test('an address of a part leads to the issue, also once the run is over', () => {
  const { leadsTo } = fold(map)
  for (const c of [coder, mr, ci, other, otherCI, i7]) assert.equal(leadsTo(c.id), i7.id)
  for (const c of [pilot, mr8, i8, m12, shop]) assert.equal(leadsTo(c.id), c.id)
  for (const state of ['waiting', 'done']) {
    const later = fold({ cards: [shop, m12, { ...i7, state }], links: [] })
    assert.equal(later.leadsTo(coder.id), i7.id, state)
    // The address itself names what is around it, see nearest.
    assert.equal(later.leadsTo(ci.id), ci.id)
  }
  assert.equal(leadsTo('team-a/api/t/shop-7'), 'team-a/api/t/shop-7', 'of another project')
  assert.equal(leadsTo('team-a/shop/t/shop-m12'), 'team-a/shop/t/shop-m12', 'of no issue')
})

test('a pipeline gets the jobs back that the stream sends with its issue', () => {
  const jobs = (x, c) => x.cards.find((y) => y.id === c.id).pipelines
  const full = withJobs(map)
  assert.deepEqual(jobs(full, ci), [i7.pipelines[0]])
  assert.deepEqual(jobs(full, otherCI), [i7.pipelines[1]])
  assert.ok(full.cards.every((c, n) => c.kind === 'pipeline' || c === map.cards[n]))
  // The same card while its jobs are the same.
  const again = withJobs({ ...map })
  assert.equal(again.cards.find((c) => c.id === ci.id), full.cards.find((c) => c.id === ci.id))
  const newer = { ...i7, pipelines: [{ jobs: { pipelineID: 9, passed: 3 } }] }
  const next = withJobs({ ...map, cards: map.cards.map((c) => (c === i7 ? newer : c)) })
  assert.equal(jobs(next, ci)[0].jobs.passed, 3)
  assert.equal(jobs(next, otherCI), undefined)
})

// What the large card says, and how much of it shows (src/map/workCard.ts).
const now = Date.parse('2026-12-31T12:00:00Z')
const ago = (min) => new Date(now - min * 60_000).toISOString()
const said = (state, info, more = {}, parts) => saidOf(issue(7, state, { state: 'active', ...info }, { milestoneIID: 12, ...more }), now, parts)
const run = (step, more) => ({ state: 'working', run: { state: 'working', task: 't', since: ago(8), step, ...more } })
const texts = (s) => Object.fromEntries(s.details.map((d) => [d.label, d.text]))

test('a large card says its step, what happens now and for how long', () => {
  const cases = [
    [said('running', { work: run('3 run implementer') }), 'Write', 'The agent is implementing', 'for 8m'],
    [said('running', { work: run('Writes the list') }), 'Write', 'Writes the list', 'for 8m'],
    [said('running', { work: run('6 review round 2') }), 'Review', 'The agent is reviewing', 'for 8m'],
    [said('running', { work: { state: 'waiting', wait: { kind: 'ci', since: ago(3) } } }), 'CI', 'The pipeline runs', 'for 3m'],
    [said('waiting', { work: { state: 'waiting', wait: { kind: 'merge', since: ago(3) } } }), 'Merge', 'Ready to merge for 3m', ''],
    [said('waiting', { facts: { runs: 1 }, work: { state: 'waiting', wait: { kind: 'slot' } } }), 'Write', 'No free slot', ''],
    [said('failed', { facts: { runs: 1, ci: 'Failed' }, work: { state: 'failed', failed: { kind: 'run', since: ago(5) } } }), 'Failed at CI', 'The last run failed 5m ago', ''],
    [said('needsYou', { facts: { runs: 1, blocking: 1 }, work: { state: 'needsYou', needs: { count: 1, since: ago(9) } } }, { needs: [{}] }), 'Review', 'It waits for you', 'for 9m'],
    [said('done', { state: 'merged', mergedAt: ago(5), facts: { release: { id: 1, state: 'Planned', afterIssue: 7 } } }), 'Release', 'Merged 5 minutes ago', ''],
    [said('done', { state: 'merged', facts: { release: { id: 1, state: 'Released', version: '2026.12.9' } } }), 'Released', 'In 2026.12.9', ''],
    [said('done', { state: 'merged', mergedAt: ago(5), facts: {} }), 'Merged', 'Merged 5 minutes ago', ''],
    [said('done', { state: 'skipped' }), 'Skipped', 'Nothing is left to do', ''],
  ]
  for (const [s, title, says, time] of cases) assert.deepEqual([s.title, s.says, s.time], [title, says, time])
  assert.equal(workLabel('Working', cases[0][0]), 'Working, Write, the agent is implementing for 8m')
  assert.equal(workLabel('Merged', cases[10][0]), 'Merged, merged 5 minutes ago')
})

test('a large card of a fix in CI says what happens next and what it was', () => {
  const held = { since: ago(14 * 60 + 8), fixedAt: ago(8), kind: 'findings', reason: '1 blocking review finding' }
  const s = said('running', { work: { state: 'waiting', wait: { kind: 'ci', since: ago(8), started: true }, held }, facts: { runs: 2, ci: 'Running' } }, { pipelines: [{ jobs: { pipelineID: 9, passed: 1, running: 4, waiting: 6 } }] })
  assert.deepEqual([s.at, s.title, s.says, s.time], ['ci', 'CI', 'Fixed, 1 of 11 jobs done', ''])
  assert.deepEqual(s.details.slice(0, 2).map((d) => d.text), ['Merges by itself when green', 'Was held for 14h: 1 blocking review finding'])
})

test('a large card leaves out a step that does not come, and keeps one nobody knows', () => {
  const keys = (s) => s.steps.map((x) => x.key).join(' ')
  assert.equal(keys(said('running', { work: run(), facts: { runs: 1 } })), 'write review ci merge')
  assert.equal(keys(said('running', { work: run(), facts: { runs: 1, release: { id: 1, state: 'Planned' } } })), 'write review ci merge release')
  assert.equal(said('running', { work: run(), facts: { runs: 1 } }, { milestoneIID: undefined }).steps.at(-1).state, 'unknown')
})

test('the details are those of the step it is at', () => {
  const parts = { agent: { agentInfo: { activity: { tool: 'Bash', since: ago(2), command: 'go test ./...' } } }, merges: [{ iid: 70, mergeInfo: { failedJobs: ['lint'] } }, { iid: 5, mergeInfo: { companion: 'acme/api' } }], pipelines: [] }
  const facts = { runs: 2, rounds: 1, review: { run: 1, round: 1, reviewers: 3, blocking: 2 }, mergeRequest: { iid: 70 }, change: 'Adds cards' }
  assert.deepEqual(texts(said('running', { work: run('3 run implementer'), facts }, {}, parts)), { Now: 'Bash, for 2m', Command: 'go test ./...', 'So far': '2 runs', Changes: 'Adds cards' })
  assert.deepEqual(texts(said('running', { work: run('6 review round 2', { progressAt: ago(1) }), facts })), { 'Last sign': 'Active 1m ago', Review: '1 round · 2 to fix', Changes: 'Adds cards' })
  const ci = { state: 'waiting', wait: { kind: 'ci' } }
  assert.equal(texts(said('running', { work: ci, facts }, { pipelines: [{ jobs: { pipelineID: 1, passed: 9, running: 3 } }] })).Jobs, '9 of 12 jobs passed, 3 running')
  assert.equal(texts(said('failed', { facts: { ...facts, ci: 'Failed' } }, {}, parts))['Failed jobs'], 'lint')
  const merge = texts(said('waiting', { work: { state: 'waiting', wait: { kind: 'merge' } }, facts }, {}, { ...parts, agent: undefined }))
  assert.deepEqual(merge, { 'Merge request': '!70', 'Together with': 'acme/api!5', Changes: 'Adds cards' })
  // Two of them are one row: a label stands once, since the card tells its rows apart by it.
  const two = said('waiting', { work: { state: 'waiting', wait: { kind: 'merge' } }, facts }, {}, { ...parts, agent: undefined, merges: [...parts.merges, { iid: 6, mergeInfo: { companion: 'acme/web' } }] })
  assert.equal(texts(two)['Together with'], 'acme/api!5, acme/web!6')
  assert.equal(new Set(two.details.map((d) => d.label)).size, two.details.length)
  const release = { releaseInfo: { reason: 'no runner' }, pipelines: [{ jobs: { pipelineID: 1, failed: 1 } }] }
  assert.equal(texts(said('done', { state: 'merged', facts: { release: { id: 1, state: 'Failed' } } }, {}, { merges: [], pipelines: [], release })).Release, 'The release failed: no runner · 1 job failed')
})

test('what does not fit goes in a fixed order, and the step it is at stays', () => {
  const has = { details: 3, needs: false, goal: true, points: 3 }
  const line = 16.2
  const level = (s) => (!s ? 0 : [true, s.says, s.names, s.details > 0, s.details === 3, s.goal > 0, s.points > 0, s.points === 3].lastIndexOf(true) + 1)
  // As the card gets lower or narrower, nothing comes back that had left, and a part
  // shows only with all that stays longer than it.
  for (const needs of [false, true]) {
    let was = 9
    for (let h = 500; h > 20; h -= 3) {
      const s = workShows({ w: 1000, h, line }, { ...has, needs })
      const n = level(s)
      assert.ok(n <= was, `${h}: ${n} after ${was}`)
      if (s) for (const [part, needed] of [[s.points, s.goal], [s.goal, s.details === 3], [s.details, s.names], [s.names, s.says]]) assert.ok(!part || needed, `at ${h}`)
      was = n
    }
    assert.equal(was, 0)
  }
  assert.equal(level(workShows({ w: 1000, h: 420, line }, has)), 8)
  // A narrow one has no column beside, a phone has its sentence and its steps.
  assert.equal(workShows({ w: 560, h: 420, line }, has).goal, 0)
  const phone = workShows({ w: 327, h: 200, line: 17.55 }, has)
  assert.ok(phone.names && phone.details > 0)
  assert.equal(workShows({ w: 190, h: 420, line }, has), null)
  // The one read on a tablet has its buttons, a phone has them in the bar below.
  assert.deepEqual([486, 327].map((w) => workShows({ w, h: 420, line }, has).links), [true, false])
  assert.ok(workShows({ w: 1000, h: 300, line }, { ...has, goal: false }).points > 0)
})

test('a milestone too small for its cards names up to three issues at work, those that need the owner first, and says how many more', () => {
  const at = (...states) => states.map((state, i) => ({ id: `i${i + 1}`, kind: 'issue', iid: i + 1, state }))
  const named = (cards, rows) => { const n = namedOf(cards, rows); return [n.cards.map((c) => c.iid).join(' '), n.more] }
  const run = 'running'
  assert.deepEqual([1, 2, 3].map((n) => named(at(...Array(n).fill(run)), 9)), [['1', 0], ['1 2', 0], ['1 2 3', 0]])
  assert.deepEqual(named(at(run, run, run, run, run), 9), ['1 2 3', 2])
  assert.deepEqual(named(at(run, run, 'failed', run, 'needsYou'), 9), ['5 3 1', 2])
  // With little room the last row says how many more there are.
  assert.deepEqual([3, 2, 1, 0].map((rows) => named(at(run, run, run, run), rows)), [['1 2', 2], ['1', 3], ['', 4], ['', 0]])
  assert.deepEqual(named(at(run, run), 2), ['1 2', 0])
})

test('closed and skipped issues are counted by their own word', () => {
  const done = (state) => ({ kind: 'issue', state: 'done', issueInfo: { state } })
  assert.deepEqual(doneCounts(['merged', 'closed', 'merged', 'skipped'].map(done)), [{ word: 'merged', n: 2 }, { word: 'closed', n: 1 }, { word: 'skipped', n: 1 }])
})

test('Find leads to an issue at work also by the number of its merge request, once, and to the release card its facts name', () => {
  const r2 = card(`${m}/r2`, 'release', 'running', { releaseInfo: { state: 'Releasing' } })
  const out = { ...i7, issueInfo: { ...i7.issueInfo, facts: { release: { id: 2, state: 'Releasing' } } } }
  const { cards, parts } = fold({ ...map, cards: [...map.cards.map((c) => (c === i7 ? out : c)), r2] })
  assert.equal(parts.get(i7.id).release, r2)
  assert.ok(cards.includes(r2), 'it stays a card')
  const text = (c) => allOf(c, parts).map((x) => `${x.kind === 'mergeRequest' ? '!' : '#'}${x.iid} ${x.title}`).join(' ')
  assert.deepEqual(['!70', '!5', 'shop-7', '!80'].map((q) => ids(found(cards, q, text))), [[i7.id], [i7.id], [i7.id], [mr8.id]])
})

test('in the list an issue at work says in one line what its card says', () => {
  const s = said('running', { work: { state: 'inCI', wait: { kind: 'ci', since: ago(4) } }, facts: { ci: 'Running', change: '3 files' } })
  assert.equal(workText(s), [s.title, `${s.says} ${s.time}`, ...s.details.map((d) => `${d.label}: ${d.text}`)].join(' · '))
  assert.match(workText(s), /^CI · The pipeline runs .*Changes: 3 files$/)
})

test('a card one reads is just high enough for all it says', () => {
  for (const [w, line] of [[860, 16.2], [343, 17.55], [430, 16.2]])
    for (const details of [0, 1, 4, 7])
      for (const needs of [false, true])
        for (const [goal, points] of [[false, 0], [true, 0], [true, 3], [false, 2]]) {
          const has = { details, needs, goal, points }
          const h = workHeight({ w, line }, has)
          const { details: n, names, says, goal: lines, points: shown } = workShows({ w, h, line }, has)
          const wide = w > 44 * line
          assert.deepEqual([says, names, n, lines > 0, shown], [true, true, details, wide && goal, wide ? points : 0], JSON.stringify({ w, ...has }))
          assert.ok(h < 480, `${h} px`)
          // With a transcript it is higher by the room of its lines, all of them.
          const lined = { ...has, lines: transcriptRows }
          const shows = workShows({ w, h: workHeight({ w, line }, lined), line }, lined)
          assert.deepEqual([shows.lines, shows.details], [transcriptRows, details], JSON.stringify({ w, ...lined }))
        }
})

test('the lines of a transcript leave a card before its details do, and take no room without one', () => {
  const [room, has] = [{ w: 860, line: 16 }, { details: 3, needs: false, goal: false, points: 0 }]
  const [without, full] = [has, { ...has, lines: transcriptRows }].map((x) => workHeight(room, x))
  assert.equal(workShows({ ...room, h: without }, { ...has, lines: transcriptRows }).lines, 0)
  assert.equal(workShows({ ...room, h: full }, has).lines, 0)
  let was = transcriptRows
  for (let h = full; h > 100; h -= 2) {
    const s = workShows({ ...room, h }, { ...has, lines: transcriptRows })
    assert.ok(s.lines <= was && (!s.lines || s.details === 3), `at ${h}`)
    was = s.lines
  }
  assert.equal(was, 0)
})

test('a line of a transcript is plain text in one row, and the newest is last', () => {
  assert.deepEqual(
    [{ kind: 'says', text: 'One\n\n two' }, { kind: 'tool', tool: 'Bash', input: 'go test' }, { kind: 'step', step: 'push', status: 'done' }, { kind: 'cli' }, { kind: 'answers' }, { kind: 'other' }].map(lineOf),
    ['One two', 'Bash: go test', 'push done', 'agent started', 'Answers on GitLab', ''],
  )
  assert.equal(lineOf({ kind: 'thinks', text: 'x'.repeat(9999) }).length, 300)
  const said = ['a', 'b', '', 'c', ' '].map((text) => ({ kind: 'says', text }))
  assert.deepEqual([lastLines(said, 2), lastLines(said, 9), lastLines([], 3)], [['b', 'c'], ['a', 'b', 'c'], []])
  const head = (state, endReason = '', over = false) => headOf({ state, endReason }, over)
  assert.deepEqual([headOf(null, false), head('live'), head('live', '', true), head('ended', 'pod stopped'), head('error')], ['Live transcript', 'Live transcript', 'The run has ended', 'The pod has stopped', 'The transcript is not available'])
})

test('what moves on the map moves by transform, opacity or the offset of its dashes alone', () => {
  const css = readFileSync(new URL('../src/style.css', import.meta.url), 'utf8')
  const read = (f) => readFileSync(new URL(`../src/${f}`, import.meta.url), 'utf8')
  // The page of an issue lies over the map and has a ring of its own.
  const used = new Set(['map/MapWork.vue', 'map/MapSteps.vue', 'map/MapRing.vue', 'map/MapMilestone.vue', 'map/MapCardView.vue', 'map/MapAgent.vue', 'map/MapPipeline.vue', 'map/MapRelease.vue', 'ui/MapCanvas.vue'].flatMap((f) => [...read(f).matchAll(/animate-\[([\w-]+?)_/g)].map((m) => m[1])))
  assert.deepEqual([...used].sort(), ['map-dashes', 'map-glow', 'map-pulse', 'map-ring'])
  for (const name of used) {
    const body = css.slice(css.indexOf(`@keyframes ${name} {`)).split('\n}\n')[0]
    const changes = [...body.matchAll(/^ {4}([\w-]+):/gm)].map((m) => m[1])
    assert.ok(changes.length > 0 && changes.every((c) => ['transform', 'opacity', 'stroke-dashoffset'].includes(c)), `${name}: ${changes}`)
  }
})

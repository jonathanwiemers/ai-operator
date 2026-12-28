// Tests of src/lessons.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { acceptEffect, evidenceLabel, further, hidesText, lessonFigures, lessonFromHash, loadLessons, metricLabel, nextRunText, projectFromQuery, runNow, visible, whoMayAct } from '../src/lessons.ts'

test('lessonFigures: accepted only, waiting, too early and measured', () => {
  const row = { state: 'accepted', metric: 'blockingFindingsPerIssue', baseline: { value: 1.8333, issues: 12, milestones: 3 } }
  assert.equal(lessonFigures({ ...row, state: 'open' }), null)
  assert.deepEqual(lessonFigures({ ...row, after: { state: 'waiting', issues: 0, milestones: 0 } }), {
    before: '1.83 over 12 issues, in the 30 days before',
    after: 'waiting for the merge',
  })
  assert.equal(lessonFigures({ ...row, after: { state: 'tooEarly', issues: 1, milestones: 1 } }).after, 'too early, 1 issue merged since')
  assert.equal(lessonFigures({ ...row, after: { state: 'measured', value: 0, issues: 7, milestones: 2 } }).after, '0 over 7 issues, since the merge')
})

test('lessonFigures: none without a metric', () => {
  assert.equal(lessonFigures({ state: 'accepted', metric: '' }), null)
  assert.equal(lessonFigures({ state: 'accepted', metric: '', after: { state: 'waiting', issues: 0, milestones: 0 } }), null)
})

test('lessonFigures: money, milestones and nothing to divide by', () => {
  const before = (metric, baseline) => lessonFigures({ state: 'accepted', metric, baseline }).before
  assert.equal(before('costPerMergedLine', { value: 0.0421, issues: 9, milestones: 3 }), '$0.042 over 9 issues, in the 30 days before')
  assert.equal(before('needsInputPerMilestone', { value: 2, issues: 9, milestones: 3 }), '2 over 3 milestones, in the 30 days before')
  assert.equal(before('ownerCasesPerMilestone', { value: 0.5, issues: 9, milestones: 2 }), '0.5 over 2 milestones, in the 30 days before')
  assert.equal(before('fixCallsPerIssue', { issues: 0, milestones: 0 }), 'no data (0 issues), in the 30 days before')
  assert.equal(before('fixCallsPerIssue', undefined), 'not recorded')
})

test('labels: an unknown metric or evidence kind shows as it is', () => {
  assert.equal(metricLabel('fixCallsPerIssue'), 'Fix calls per issue')
  assert.equal(metricLabel('ownerCasesPerMilestone'), 'Cases that needed an owner per milestone')
  assert.equal(metricLabel('later'), 'later')
  assert.equal(evidenceLabel({ kind: 'ciJob' }), 'Failing CI job')
  assert.equal(evidenceLabel({ kind: 'case' }), 'Case')
  assert.equal(evidenceLabel({ kind: 'later' }), 'later')
})

test('projectFromQuery and lessonFromHash take only their own form', () => {
  assert.equal(projectFromQuery('team-a/shop'), 'team-a/shop')
  for (const q of [undefined, '', 'shop', 'a/b/c', ['a/b']]) assert.equal(projectFromQuery(q), null)
  assert.equal(lessonFromHash('#lesson-7'), 7)
  for (const h of ['', '#lesson-', '#lesson-0', '#lesson-7x', '#prompt-7']) assert.equal(lessonFromHash(h), 0)
})

// server pages the decided ids 60..1, two open ones first, 20 per page.
function server() {
  const calls = []
  const get = async (before) => {
    calls.push(before)
    const top = before ? Number(before) - 1 : 60
    const ids = Array.from({ length: 20 }, (_, i) => top - i).filter((id) => id > 0)
    const last = ids.at(-1)
    return { rows: [...(before ? [] : [{ id: 90 }, { id: 80 }]), ...ids.map((id) => ({ id }))], older: last > 1 ? String(last) : undefined, projects: [] }
  }
  return { get, calls }
}

test('loadLessons: reads the pages asked for', async () => {
  const s = server()
  const v = await loadLessons(s.get, 2, 0)
  assert.deepEqual(s.calls, [undefined, '41'])
  assert.equal(v.rows.length, 42)
  assert.equal(v.older, '21')
  assert.equal(v.pages, 2)
})

test('loadLessons: reads on until a linked proposal is there, not for one that cannot come', async () => {
  let s = server()
  const v = await loadLessons(s.get, 1, 15)
  assert.equal(v.pages, 3)
  assert.ok(v.rows.some((r) => r.id === 15))
  assert.equal(v.older, undefined)
  s = server()
  await loadLessons(s.get, 1, 90)
  await loadLessons(s.get, 1, 70)
  assert.deepEqual(s.calls, [undefined, undefined])
})

test('loadLessons: stops looking after 10 pages; further says it is still below', async () => {
  let n = 1000
  const v = await loadLessons(async () => ({ rows: [{ id: --n }], older: String(n), projects: [] }), 1, 5)
  assert.equal(v.pages, 10)
  assert.equal(further(v, 5), true)
  assert.equal(further(v, 995), false)
  assert.equal(further({}, 5), false)
})

test('nextRunText: running, off, unplanned, due and planned', () => {
  const now = Date.parse('2026-11-10T12:00:00Z')
  const text = (p) => nextRunText({ enabled: true, running: false, ...p }, now, () => 'in 4 days')
  assert.equal(text({ running: true }), 'A run is going')
  assert.equal(text({ enabled: false }), 'Lessons are off (spec.lessons.enabled)')
  assert.equal(text({}), 'The first run is not planned yet')
  assert.equal(text({ nextRun: '2026-11-10T11:00:00Z' }), 'Next run is due')
  assert.equal(text({ nextRun: '2026-11-14T12:00:00Z' }), 'Next run in 4 days')
})

test('whoMayAct: names the owners when they are known, and the missing access of an owner', () => {
  assert.equal(whoMayAct('accept or dismiss', ['ada', 'bob'], 'jo'), "Only the project's owners may accept or dismiss: ada, bob.")
  assert.equal(whoMayAct('accept or dismiss', [], 'jo'), "Only the project's owners may accept or dismiss.")
  assert.match(whoMayAct('accept or dismiss', ['jo'], 'jo'), /no access to steer/)
})

test('acceptEffect: the project, and whether it merges without a second approval', () => {
  const repo = { target: 'repo', project: 'shop' }
  assert.match(acceptEffect(repo, true).issue, /an issue in shop,/)
  assert.match(acceptEffect(repo, true).merge, /there is no second approval/)
  assert.match(acceptEffect(repo, false).merge, /waits for a person/)
  assert.match(acceptEffect(repo, null).merge, /^The agents implement it. If the loose issues queue/)
  // The project's own queue says nothing about the operator's.
  const op = acceptEffect({ target: 'operator', project: 'shop' }, true)
  assert.match(op.issue, /operator's own project, not in shop/)
  assert.match(op.merge, /If the loose issues queue is on there/)
})

test('runNow: one project the caller may run, else the reason', () => {
  const p = (over) => [{ namespace: 'a', name: 'shop', enabled: true, running: false, canAct: true, canRun: true, ...over }]
  const run = (over, picked = 'a/shop') => runNow(p(over), picked, ['ada'], 'jo')
  assert.equal(run({}).enabled, true)
  assert.match(run({}, null).hint, /Pick one project/)
  for (const [over, hint] of [
    [{ canAct: false, canRun: false }, /owners may run lessons now: ada/],
    [{ enabled: false }, /off for shop/],
    [{ canRun: false }, /needs the Desk chat/],
    [{ running: true }, /already requested or going/],
  ]) {
    assert.equal(run(over).enabled, false)
    assert.match(run(over).hint, hint)
  }
})

test('visible: hidden characters are written out, the rest stays', () => {
  const plain = 'Größe → 日本\n\t- **a** <b> `x`'
  assert.equal(visible(plain), plain)
  assert.equal(visible('a\r\nb\rc'), 'a\nb\nc')
  for (const [cp, name] of [[0x202e, 'bidi'], [0x200b, 'zero width'], [0xe0041, 'tag'], [0xe0100, 'variation selector'], [0x3164, 'filler'], [0x1b, 'control'], [0xe000, 'private use'], [0x2800, 'blank Braille'], [0x2028, 'line separator']])
    assert.equal(visible('a' + String.fromCodePoint(cp) + 'b'), 'a\\u{' + cp.toString(16).toUpperCase() + '}b', name)
})

test('hidesText: any text the owner approves, but not line ends', () => {
  const row = { title: 'T', files: ['CLAUDE.md'], change: 'a\r\nb', why: 'w' }
  assert.equal(hidesText(row), false)
  for (const over of [{ title: 'T\u200b' }, { files: ['a\u202e.md'] }, { change: 'a\u{e0041}' }, { why: 'w\u2066' }]) assert.equal(hidesText({ ...row, ...over }), true)
})

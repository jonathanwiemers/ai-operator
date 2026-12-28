// Tests of src/lessons.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { acceptEffect, evidenceLabel, hidesText, lessonFigures, lessonFromHash, loadLessons, metricLabel, projectFromQuery, visible, whoMayAct } from '../src/lessons.ts'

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

// server pages the ids 60..1 by 20, like Results.
function server() {
  const calls = []
  const get = async (before) => {
    calls.push(before)
    const top = before ? Number(before.split('-')[1]) - 1 : 60
    const ids = Array.from({ length: 20 }, (_, i) => top - i)
    return { rows: ids.map((id) => ({ id })), older: ids.at(-1) > 1 ? `6-${ids.at(-1)}` : undefined, projects: [] }
  }
  return { get, calls }
}

test('loadLessons: reads whole pages until it has the rows asked for, or the end', async () => {
  for (const [least, calls, older] of [
    [0, [undefined], '6-41'],
    [20, [undefined], '6-41'],
    [21, [undefined, '6-41'], '6-21'],
    [99, [undefined, '6-41', '6-21'], undefined],
  ]) {
    const s = server()
    const v = await loadLessons(s.get, least, 0)
    assert.deepEqual(s.calls, calls)
    assert.equal(v.rows.length, calls.length * 20)
    assert.equal(v.older, older)
  }
})

test('loadLessons: a lesson that moved between two pages shows once', async () => {
  const pages = { undefined: { rows: [{ id: 3 }, { id: 2 }], older: '6-2' }, '6-2': { rows: [{ id: 2 }, { id: 1 }] } }
  const v = await loadLessons(async (before) => pages[before], 3, 0)
  assert.deepEqual(v.rows.map((r) => r.id), [3, 2, 1])
})

test('loadLessons: reads on to a linked lesson behind the 200 rows of a page, not for one that is not there', async () => {
  // The server's ids go from 500 to 1.
  const server = (wanted) => {
    const calls = []
    const read = async (before) => {
      calls.push(before)
      const top = before ? Number(before.split('-')[1]) - 1 : 500
      const n = wanted >= 1 && wanted <= top ? Math.min(200, Math.max(20, top - wanted + 1)) : 20
      return { rows: Array.from({ length: n }, (_, i) => ({ id: top - i })), older: top - n > 0 ? `6-${top - n + 1}` : undefined, projects: [] }
    }
    return { read, calls }
  }
  for (const [wanted, rows] of [[495, 20], [400, 101], [301, 200], [40, 461], [9999, 20]]) {
    const s = server(wanted)
    const v = await loadLessons(s.read, 0, wanted)
    assert.equal(v.rows.length, rows, String(wanted))
    assert.equal(v.rows.some((r) => r.id === wanted), wanted <= 500)
    assert.equal(s.calls.length, wanted === 40 ? 3 : 1)
  }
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

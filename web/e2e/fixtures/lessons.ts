import type { LessonBefore, LessonCounts, LessonEvidence, LessonProject, LessonRow, LessonsView, LessonTally } from '../../src/generated/views'
import { ago, now } from './clock'

const web = (project: string) => `https://gitlab.example.com/team-a/${project}/-`
const day = 60 * 24

const evidence = (project: string): LessonEvidence[] => [
  {
    ref: 'E1',
    kind: 'finding',
    text: 'The merge request adds no test for the changed handler (9 findings)',
    milestones: [12, 13, 14].map((iid) => ({ iid, webURL: `${web(project)}/milestones/${iid}` })),
    issues: [{ iid: 281, webURL: `${web(project)}/issues/281` }],
  },
  { ref: 'E4', kind: 'ciJob', text: 'unit', milestones: [{ iid: 14, webURL: `${web(project)}/milestones/14` }], issues: [] },
]

// The change has HTML, Markdown and one long line: it shows as it is.
export const change = `## Tests\n\n- **Always** add a test. <img src=x onerror="alert(1)">\n${'npm-run-test-'.repeat(30)}`

const row = (id: number, over: Partial<LessonRow> = {}): LessonRow => ({
  id,
  namespace: 'team-a',
  project: 'shop',
  createdAt: ago(2 * day),
  title: `Proposal ${id}`,
  target: 'repo',
  files: ['CLAUDE.md'],
  change,
  why: 'Reviewers ask for the same missing tests in every milestone.',
  evidence: evidence(over.project ?? 'shop'),
  metric: 'blockingFindingsPerIssue',
  state: 'open',
  ...over,
})

const tally = (cases: number, total: number): LessonTally => ({ cases, total })

// weeks are the tallies by calendar week, ending with this one. The operator
// starts 8 weeks before the lesson was live.
function weeks(...tallies: [cases: number, total: number][]) {
  const monday = Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() - ((now.getUTCDay() + 6) % 7))
  return tallies.map(([cases, total], i) => ({ week: new Date(monday - (tallies.length - 1 - i) * 7 * day * 60_000).toISOString().slice(0, 10), cases, total }))
}

// counts adds what the operator works out (Judge in internal/lessons).
function counts(unit: LessonCounts['unit'], before: LessonBefore, after: LessonTally, byWeek: LessonCounts['weeks'] = []): LessonCounts {
  return {
    unit,
    before,
    after,
    expected: (before.cases * after.total) / before.total,
    needed: Math.max(0, Math.ceil((3 * before.total) / before.cases) - after.total),
    weeks: byWeek,
  }
}

// live is a lesson that took effect days ago.
const live = (days: number) => ({ landedAt: ago(days * day), liveAt: ago(days * day), until: ago((days - 90) * day) })

const accepted = (id: number, over: Partial<LessonRow>) =>
  row(id, {
    state: 'accepted',
    decidedBy: 'jo',
    decidedAt: ago(20 * day),
    issue: { iid: 400 + id, webURL: `${web('shop')}/issues/${400 + id}`, namespace: 'team-a', project: 'shop' },
    baseline: { value: 1.8333, issues: 12, milestones: 3 },
    ...over,
  })

const project = (name: string, over: Partial<LessonProject> = {}): LessonProject => ({
  namespace: 'team-a',
  name,
  enabled: true,
  running: false,
  lastRun: ago(3 * day),
  nextRun: ago(-4 * day),
  lastOutcome: '2 proposals stored, 1 dropped',
  lastCostUSD: 1.42,
  canAct: true,
  canRun: true,
  ...over,
})

export const long = 'a-project-with-a-rather-long-name.example'

// hidden is a change with a bidi control and a tag character.
export const hidden = 'Add a test.\u202e\u{e0041}'

// lessons is what the server holds: shop, which the caller owns, with two
// open proposals, one with CI jobs and one for the weekly run to look for,
// and a lesson of each verdict; and a project of others with a proposal
// without a metric and a lesson that is counted in milestones. The dismissed
// ones make three pages of Results. The old figures of 61 to 63 go with
// the metric.
export const lessons: { rows: LessonRow[]; projects: LessonProject[] } = {
  projects: [project(long, { canAct: false, canRun: false, lastOutcome: 'not enough evidence', lastCostUSD: 0.31 }), project('shop')],
  rows: [
    row(103, {
      title: 'Ask for a test with every handler change',
      problem: 'The job unit fails because a changed handler has no test.',
      jobs: ['unit'],
      counts: counts('issues', { ...tally(9, 140), days: 30 }, tally(0, 0)),
    }),
    row(102, {
      title: 'Tell the planner to name the test command',
      target: 'operator',
      files: ['the planner prompt'],
      metric: 'needsInputPerMilestone',
      problem: 'Agents ask which command runs the tests.',
    }),
    row(101, { title: 'Pin the lint version', project: long, metric: '' }),
    accepted(63, { verdict: 'notLive', target: 'operator', files: ['the review prompt'], after: { state: 'waiting', issues: 0, milestones: 0 } }),
    accepted(62, {
      verdict: 'tooEarly',
      jobs: ['web', 'web:check'],
      ...live(5),
      counts: counts('issues', { ...tally(38, 261), days: 30 }, tally(3, 20), weeks([2, 40], [6, 52], [5, 48], [8, 61], [9, 70], [10, 66], [7, 58], [12, 67], [3, 20])),
      after: { state: 'tooEarly', issues: 3, milestones: 1, landedAt: ago(5 * day) },
    }),
    accepted(61, {
      verdict: 'noChange',
      jobs: ['rust:test', 'rust:lint', 'node:lint', 'build:wasm', 'test:coverage'],
      ...live(15),
      counts: counts('issues', { ...tally(37, 475), days: 30 }, tally(2, 49), weeks([0, 40], [14, 100], [3, 95], [9, 101], [8, 98], [10, 102], [5, 97], [8, 110], [1, 20], [1, 24], [0, 5])),
      changed: {
        items: [
          { kind: 'lesson', at: ago(16 * day), lessonID: 58, title: 'Lesson 58' },
          { kind: 'prompt', at: ago(12 * day), role: 'implement' },
          { kind: 'model', at: ago(9 * day), role: 'review', model: 'claude-opus-5-5' },
        ],
        more: 2,
      },
      after: { state: 'measured', value: 0.5, issues: 8, milestones: 2, landedAt: ago(15 * day) },
    }),
    accepted(59, {
      verdict: 'gotWorse',
      jobs: ['check'],
      ...live(20),
      counts: counts('issues', { ...tally(23, 235), days: 30 }, tally(11, 38), weeks([5, 50], [6, 61], [4, 55], [7, 60], [5, 58], [6, 57], [5, 60], [7, 60], [3, 12], [4, 13], [4, 13])),
      changed: { items: [], more: 0 },
    }),
    accepted(58, {
      verdict: 'helped',
      jobs: ['drift'],
      ...live(95),
      final: true,
      counts: counts('issues', { ...tally(24, 289), days: 30 }, tally(1, 96), weeks([6, 70], [5, 72], [7, 73], [6, 74], [1, 31], [0, 33], [0, 32])),
      changed: { items: [], more: 0 },
    }),
    accepted(57, {
      project: long,
      verdict: 'tooEarly',
      problem: 'Reviewers find a path without a test in every milestone.',
      ...live(12),
      counts: counts('milestones', { ...tally(3, 12), days: 90 }, tally(0, 2)),
      changed: { items: [], more: 0 },
    }),
    row(60, { state: 'expired', decidedAt: ago(9 * day) }),
    ...Array.from({ length: 41 }, (_, i) => row(50 - i, { state: 'dismissed', decidedBy: 'ada', decidedAt: ago(30 * day), reason: 'We do this already.' })),
  ],
}

// rank is a lesson's place in Results, from 1.
const rank = (r: LessonRow) =>
  r.state === 'dismissed' ? 6 : r.state === 'expired' ? 7 : ['gotWorse', 'helped', 'noChange', 'tooEarly', 'notLive'].indexOf(r.verdict ?? 'notLive') + 1

// answerLessons answers like the server: ?view=decide has the open ones,
// newest first. ?view=results has the others by verdict, 20 after ?before=, or
// more, up to 200, until the page holds ?lesson=.
export function answerLessons(all: typeof lessons, q: URLSearchParams): LessonsView {
  const only = q.get('project')
  const rows = all.rows.filter((r) => !only || `${r.namespace}/${r.project}` === only)
  const open = rows.filter((r) => r.state === 'open').sort((a, b) => b.id - a.id)
  const decided = rows.filter((r) => r.state !== 'open').sort((a, b) => rank(a) - rank(b) || b.id - a.id)
  const view = {
    counts: { decide: open.length, results: decided.length },
    projects: all.projects.filter((p) => !only || `${p.namespace}/${p.name}` === only),
  }
  if (q.get('view') === 'decide') return { rows: open, ...view }
  const [r = 0, id = 0] = (q.get('before') ?? '0-0').split('-').map(Number)
  const rest = decided.filter((x) => rank(x) > r || (rank(x) === r && x.id < id))
  const page = rest.slice(0, Math.min(200, Math.max(20, rest.findIndex((x) => x.id === Number(q.get('lesson'))) + 1)))
  const last = page.at(-1)
  return { rows: page, older: last && rest.length > page.length ? `${rank(last)}-${last.id}` : undefined, ...view }
}

import type { LessonEvidence, LessonProject, LessonRow, LessonsView } from '../../src/generated/views'
import { ago } from './clock'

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
  canAct: true,
  canRun: true,
  ...over,
})

export const long = 'a-project-with-a-rather-long-name.example'

// hidden is a change with a bidi control and a tag character.
export const hidden = 'Add a test.\u202e\u{e0041}'

// lessons is what the server holds: shop, which the caller owns, with two
// open proposals and one accepted in each state of its figures, and a project
// of others with a proposal without a metric. 41 dismissed ones make three pages.
export const lessons: { rows: LessonRow[]; projects: LessonProject[] } = {
  projects: [project(long, { canAct: false, canRun: false, lastOutcome: 'not enough evidence' }), project('shop')],
  rows: [
    row(103, { title: 'Ask for a test with every handler change' }),
    row(102, { title: 'Tell the planner to name the test command', target: 'operator', files: ['the planner prompt'], metric: 'needsInputPerMilestone' }),
    row(101, { title: 'Pin the lint version', project: long, metric: '' }),
    accepted(63, { after: { state: 'waiting', issues: 0, milestones: 0 } }),
    accepted(62, { after: { state: 'tooEarly', issues: 3, milestones: 1, landedAt: ago(5 * day) } }),
    accepted(61, { after: { state: 'measured', value: 0.5, issues: 8, milestones: 2, landedAt: ago(15 * day) } }),
    row(60, { state: 'expired', decidedAt: ago(9 * day) }),
    ...Array.from({ length: 41 }, (_, i) => row(50 - i, { state: 'dismissed', decidedBy: 'ada', decidedAt: ago(30 * day), reason: 'We do this already.' })),
  ],
}

// answerLessons pages like the server: the open ones first, then 20 decided
// ones by descending ID, for ?project= and ?before=.
export function answerLessons(all: typeof lessons, q: URLSearchParams): LessonsView {
  const only = q.get('project')
  const before = Number(q.get('before') ?? 0)
  const rows = all.rows.filter((r) => !only || `${r.namespace}/${r.project}` === only).sort((a, b) => b.id - a.id)
  const decided = rows.filter((r) => r.state !== 'open' && (!before || r.id < before))
  const page = decided.slice(0, 20)
  return {
    rows: [...(before ? [] : rows.filter((r) => r.state === 'open')), ...page],
    older: decided.length > 20 ? String(page.at(-1)!.id) : undefined,
    projects: all.projects.filter((p) => !only || `${p.namespace}/${p.name}` === only),
  }
}

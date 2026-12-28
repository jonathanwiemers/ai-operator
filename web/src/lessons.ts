import { plural, type Tone } from './format.ts'
import type { LessonEvidence, LessonFigure, LessonProject, LessonRow, LessonsView } from './generated/views'

// The Lessons page (R5 and R7 of the milestone "Lessons"): the proposals'
// words, their figures, the pages of the list and the #lesson-<id> anchors.
// Pure, for node --test.

const stateBadges: Record<LessonRow['state'], { label: string; tone: Tone }> = {
  open: { label: 'Open', tone: 'info' },
  accepted: { label: 'Accepted', tone: 'success' },
  dismissed: { label: 'Dismissed', tone: 'neutral' },
  expired: { label: 'Expired', tone: 'neutral' },
}
export const lessonBadge = (r: Pick<LessonRow, 'state'>) => stateBadges[r.state]

// hidden: characters that show as nothing or reorder the text around them:
// controls but newline and tab, format characters (bidi, zero width, tags),
// variation selectors, fillers, private use, and the blank Braille pattern.
const hidden = /[^\P{Cc}\n\t]|[\p{Cf}\p{Default_Ignorable_Code_Point}\p{Zl}\p{Zp}\p{Co}\u2800]/gu

// visible is a proposal's untrusted text with each hidden character as
// \u{…}, so an owner sees all of what they approve. Line ends become \n, as
// in the issue.
export const visible = (text: string): string =>
  text.replace(/\r\n?/g, '\n').replace(hidden, (c) => `\\u{${c.codePointAt(0)!.toString(16).toUpperCase()}}`)

// hidesText: a text the owner approves has hidden characters.
export const hidesText = (r: Pick<LessonRow, 'title' | 'files' | 'change' | 'why'>): boolean =>
  [r.title, ...r.files, r.change, r.why].some((t) => t.search(hidden) >= 0 && visible(t) !== t.replace(/\r\n?/g, '\n'))

// A newer proposal names its problem and has no metric ('').
type Metric = Exclude<LessonRow['metric'], ''>

const metricLabels: Record<Metric, string> = {
  blockingFindingsPerIssue: 'Blocking review findings per issue',
  reviewCallsPerIssue: 'Review calls per issue',
  fixCallsPerIssue: 'Fix calls per issue',
  needsInputPerMilestone: 'Agent questions per milestone',
  ownerCasesPerMilestone: 'Cases that needed an owner per milestone',
  costPerMergedLine: 'Cost per merged line',
}
export const metricLabel = (m: Metric): string => metricLabels[m] ?? m

export const targetLabel = (t: LessonRow['target']): string => (t === 'operator' ? "The operator's built-in prompts" : "The project's own guidance")

const evidenceKinds: Record<string, string> = {
  finding: 'Review finding',
  question: 'Agent question',
  revisit: 'Revisited decision',
  problem: 'Problem',
  case: 'Case',
  ciJob: 'Failing CI job',
  followUp: 'Follow-up',
}
export const evidenceLabel = (e: Pick<LessonEvidence, 'kind'>): string => evidenceKinds[e.kind] ?? e.kind

const count = (n: number, one: string) => `${n} ${plural(n, one)}`

// figureText is a figure with what it was measured over: "1.8 over 12 issues".
function figureText(metric: Metric, f: LessonFigure): string {
  const over = metric === 'needsInputPerMilestone' || metric === 'ownerCasesPerMilestone' ? count(f.milestones, 'milestone') : count(f.issues, 'issue')
  if (f.value == null) return `no data (${over})`
  const value = metric === 'costPerMergedLine' ? `$${f.value.toFixed(f.value < 1 ? 3 : 2)}` : String(Number(f.value.toFixed(2)))
  return `${value} over ${over}`
}

// lessonFigures are the before and after of an accepted proposal (R7), null
// for the others and without a metric. The server measures only from 5 merged issues on.
export function lessonFigures(r: Pick<LessonRow, 'state' | 'metric' | 'baseline' | 'after'>): { before: string; after: string } | null {
  if (r.state !== 'accepted' || !r.metric) return null
  const before = r.baseline ? `${figureText(r.metric, r.baseline)}, in the 30 days before` : 'not recorded'
  if (!r.after || r.after.state === 'waiting') return { before, after: 'waiting for the merge' }
  if (r.after.state === 'tooEarly') return { before, after: `too early, ${count(r.after.issues, 'issue')} merged since` }
  return { before, after: `${figureText(r.metric, r.after)}, since the merge` }
}

// projectFromQuery is ?project=namespace/name, null for all projects.
export function projectFromQuery(q: unknown): string | null {
  return typeof q === 'string' && /^[^/]+\/[^/]+$/.test(q) ? q : null
}

export const lessonAnchor = (id: number): string => `lesson-${id}`

// lessonFromHash is the proposal a #lesson-<id> link names, 0 for none.
export function lessonFromHash(hash: string): number {
  return Number(/^#lesson-([1-9]\d{0,15})$/.exec(hash)?.[1] ?? 0)
}

// maxFindPages is how far a link looks for its proposal by itself.
const maxFindPages = 10

// further: the pages after view may hold the proposal id. The decided ones
// come by descending id, and the cursor is the last one's.
export const further = (view: Pick<LessonsView, 'older'>, id: number): boolean => !!view.older && id > 0 && id < Number(view.older)

export interface LessonPages extends LessonsView {
  // pages is how many pages rows holds.
  pages: number
}

// loadLessons reads the first pages of the list as one view, and more of
// them until it holds the proposal wanted (0: none), at most maxFindPages.
// A reload reads them all again: a decision moves a proposal between pages.
export async function loadLessons(read: (before?: string) => Promise<LessonsView>, pages: number, wanted: number): Promise<LessonPages> {
  let view = await read()
  const out: LessonPages = { ...view, pages: 1 }
  const has = () => out.rows.some((r) => r.id === wanted)
  while (view.older && (out.pages < pages || (out.pages < maxFindPages && !has() && further(view, wanted)))) {
    view = await read(view.older)
    const seen = new Set(out.rows.map((r) => r.id))
    out.rows = [...out.rows, ...view.rows.filter((r) => !seen.has(r.id))]
    out.older = view.older
    out.pages++
  }
  return out
}

// nextRunText is when a project's next run comes, given its relative time.
export function nextRunText(p: Pick<LessonProject, 'enabled' | 'running' | 'nextRun'>, now: number, rel: (iso: string, now: number) => string): string {
  if (p.running) return 'A run is going'
  if (!p.enabled) return 'Lessons are off (spec.lessons.enabled)'
  if (!p.nextRun) return 'The first run is not planned yet'
  return Date.parse(p.nextRun) <= now ? 'Next run is due' : `Next run ${rel(p.nextRun, now)}`
}

// whoMayAct names who may do what ("accept or dismiss") when the caller may
// not. owners are the logins the Desk knows of: none while the project's
// loose issues queue is off. An owner without the steer grant may not either.
export function whoMayAct(what: string, owners: readonly string[], me: string): string {
  if (me && owners.includes(me)) return `You own this project, but your login has no access to steer it, which you need to ${what}.`
  return `Only the project's owners may ${what}${owners.length ? `: ${owners.join(', ')}` : ''}.`
}

// acceptEffect says what Accept does. takes: whether the loose issues queue
// of the proposal's project takes an issue from the caller, null when it is
// not known. The API does not name the operator's project or its queue.
export function acceptEffect(r: Pick<LessonRow, 'target' | 'project'>, takes: boolean | null): { issue: string; merge: string } {
  const operator = r.target === 'operator'
  const issue = operator
    ? "This opens an issue in the operator's own project, not in " + r.project + ', with your GitLab account.'
    : `This opens an issue in ${r.project}, with your GitLab account.`
  const known = operator ? null : takes
  if (known === true) return { issue, merge: 'The agents implement it. It merges by itself once its pipeline is green and its review is clean: there is no second approval.' }
  if (known === false) return { issue, merge: 'The agents implement it. The merge then waits for a person.' }
  return {
    issue,
    merge:
      'The agents implement it. If the loose issues queue is on there and takes issues from you, it merges by itself once its pipeline is green and its review is clean, without a second approval. Otherwise the merge waits for a person.',
  }
}

// runNow is the Run now button for the picked project, with why it is
// disabled or what it does.
export function runNow(projects: readonly LessonProject[], picked: string | null, owners: readonly string[], me: string): { enabled: boolean; hint: string } {
  const p = projects.find((q) => `${q.namespace}/${q.name}` === picked)
  if (!p) return { enabled: false, hint: 'Pick one project to run its lessons now.' }
  if (!p.canAct) return { enabled: false, hint: whoMayAct('run lessons now', owners, me) }
  if (!p.enabled) return { enabled: false, hint: `Lessons are off for ${p.name} (spec.lessons.enabled).` }
  if (!p.canRun) return { enabled: false, hint: `Run now needs the Desk chat, which is off for ${p.name} or for you.` }
  if (p.running) return { enabled: false, hint: 'A run is already requested or going.' }
  return { enabled: true, hint: `Look back over ${p.name} now. The run still needs evidence from 3 milestones.` }
}

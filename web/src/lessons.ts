import { safeURL } from './format.ts'
import type { LessonAccepted, LessonEvidence, LessonRow, LessonsView } from './generated/views'

// The Lessons page (R5 and R7 of the milestone "Lessons"): the proposals'
// words, the pages of the list and the #lesson-<id> anchors.
// Pure, for node --test.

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

// projectFromQuery is ?project=namespace/name, null for all projects.
export function projectFromQuery(q: unknown): string | null {
  return typeof q === 'string' && /^[^/]+\/[^/]+$/.test(q) ? q : null
}

export const lessonAnchor = (id: number): string => `lesson-${id}`

// lessonFromHash is the proposal a #lesson-<id> link names, 0 for none.
export function lessonFromHash(hash: string): number {
  return Number(/^#lesson-([1-9]\d{0,15})$/.exec(hash)?.[1] ?? 0)
}

// pageSize is how many lessons a page of Results has. The server makes one
// longer, up to 200, only on the way to the lesson asked for.
const pageSize = 20

// loadLessons reads pages of Results as one view until it has at least that
// many rows and the lesson wanted (0: none), as long as that one is still to
// come: a longer page without it was cut. A reload reads them all again: a new
// verdict moves a lesson between pages.
export async function loadLessons(read: (before?: string) => Promise<LessonsView>, least: number, wanted: number): Promise<LessonsView> {
  let view = await read()
  const out = { ...view }
  const further = () => view.rows.length > pageSize && wanted > 0 && !out.rows.some((r) => r.id === wanted)
  while (view.older && (out.rows.length < least || further())) {
    view = await read(view.older)
    const seen = new Set(out.rows.map((r) => r.id))
    out.rows = [...out.rows, ...view.rows.filter((r) => !seen.has(r.id))]
    out.older = view.older
  }
  return out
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
export const acceptEffect = (r: Pick<LessonRow, 'target' | 'project'>, takes: boolean | null) => issueEffect(r, takes, 'The agents implement it.')

// undoEffect says what the undo of a lesson does, where its change landed.
export function undoEffect(r: Pick<LessonRow, 'target' | 'project' | 'issue'>, takes: boolean | null): { asks: string; issue: string; merge: string } {
  const by = r.issue ? ` that issue #${r.issue.iid} made` : ''
  return { asks: `The issue asks to take back exactly the change${by}, and nothing else.`, ...issueEffect(r, takes, 'The agents take the change back.') }
}

// issueToast says that the issue of an accept or an undo is open, and whether
// the queue takes it. more are further links, into the Desk.
export function issueToast(done: string, { issue, taken, notTaken }: LessonAccepted, more: { label: string; to: string }[] = []) {
  const to = safeURL(issue.webURL)
  return {
    title: `${done}: issue #${issue.iid} is open`,
    description: taken ? 'The loose issues queue takes it. It merges once it is green and its review is clean.' : notTaken,
    color: 'success' as const,
    duration: 15_000,
    actions: [...(to ? [{ label: `Open #${issue.iid}`, to, target: '_blank' }] : []), ...more].map((a) => ({ ...a, color: 'neutral' as const, variant: 'outline' as const })),
  }
}

function issueEffect(r: Pick<LessonRow, 'target' | 'project'>, takes: boolean | null, does: string): { issue: string; merge: string } {
  const operator = r.target === 'operator'
  const issue = operator
    ? "This opens an issue in the operator's own project, not in " + r.project + ', with your GitLab account.'
    : `This opens an issue in ${r.project}, with your GitLab account.`
  const known = operator ? null : takes
  if (known === true) return { issue, merge: `${does} It merges by itself once its pipeline is green and its review is clean: there is no second approval.` }
  if (known === false) return { issue, merge: `${does} The merge then waits for a person.` }
  return {
    issue,
    merge: `${does} If the loose issues queue is on there and takes issues from you, it merges by itself once its pipeline is green and its review is clean, without a second approval. Otherwise the merge waits for a person.`,
  }
}

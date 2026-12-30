import { answerCountdown } from './answerWait.ts'
import type { ChatCommand } from './chatState'
import { capital, stepWords } from './workState.ts'
import { clockTime, cost, duration, plural, relTime, type Tone } from './format.ts'
import type { Facts } from './generated/problem'
import type { LooseDoing, LooseIssue, LooseIssues, LooseItem, LooseQueue, LooseRoundView, LooseTry, ProblemReport, PromptView, ProposalView } from './generated/views'
import type { CommandAnswer } from './pauseCard'
import { summaryFixes, type Fix } from './problemSummary.ts'
import { splitPrompts } from './promptCard.ts'

// The Loose issues tab (R8 of "Loose issues", LooseIssues.vue): the queue's
// texts and row actions, the selection of issues without a
// milestone, the search and the command texts; the rows of the Queue view;
// and the queue pilot's round line (R6 of "a pilot for the queue").

// finished: the item left the queue, merged or not; it has no actions.
function finished(it: Pick<LooseItem, 'state'>): boolean {
  return it.state === 'Merged' || it.state === 'Left'
}

// doingText is what happens with an active issue: its step in words, else what
// it waits for.
export function doingText(d: LooseDoing | undefined, now: number): string {
  if (d?.step) return capital(stepWords(d.step))
  switch (d?.wait) {
    case 'usageLimit': {
      const until = clockTime(d.until, now)
      return `Waits for the usage limit${until ? ` until ${until}` : ''}`
    }
    case 'slot':
      return 'Waits for a run slot'
    case 'ci':
      return 'Waits for CI'
    case 'merge':
      return 'Waits to be merged'
    case 'review':
      return 'Waits for its review'
    default:
      return "Waits for the operator's next check"
  }
}

// finishedRows are the finished items, newest first by when they merged or
// left; those without a time last, the later in the queue first.
export function finishedRows(items: readonly LooseItem[]): LooseItem[] {
  const at = (it: LooseItem) => Date.parse(it.mergedAt ?? it.leftAt ?? '') || 0
  return items.filter((it) => it.section === 'finished').reverse().sort((a, b) => at(b) - at(a))
}

export interface ItemAction {
  id: 'resume' | 'drop' | 'merge'
  label: string
  cmd: ChatCommand
}

// itemActions are an unfinished item's ⋯ menu: Resume while held, Drop,
// and Merge head while active with a pushed head (the sha the merge
// names, so a later push is not merged unseen).
export function itemActions(it: LooseItem): ItemAction[] {
  if (finished(it)) return []
  const out: ItemAction[] = []
  if (it.holdReason) out.push({ id: 'resume', label: 'Resume', cmd: { cmd: 'resume', issue: it.iid } })
  out.push({ id: 'drop', label: 'Drop', cmd: { cmd: 'drop', issue: it.iid } })
  if (it.state === 'Active' && it.headSHA) out.push({ id: 'merge', label: 'Merge head', cmd: { cmd: 'merge', issue: it.iid, sha: it.headSHA } })
  return out
}

// takeCommand hands the selected issues to the queue, in the order they
// were ticked; null for none.
export function takeCommand(iids: readonly number[]): ChatCommand | null {
  return iids.length ? { cmd: 'take', issues: [...iids] } : null
}

// selectionOrder keeps the ticked IIDs in the order they were ticked: the
// IIDs of prev still selected, then the newly selected in the order of
// rows (a "select all" ticks them top down). selected is keyed by IID; issues in the queue never count.
export function selectionOrder(prev: readonly number[], selected: Readonly<Record<string, boolean>>, rows: readonly LooseIssue[]): number[] {
  const on = (iid: number) => selected[String(iid)] === true
  const takeable = new Set(rows.filter((r) => !r.inQueue).map((r) => r.iid))
  const kept = prev.filter((iid) => on(iid) && takeable.has(iid))
  const added = rows.filter((r) => !r.inQueue && on(r.iid) && !kept.includes(r.iid)).map((r) => r.iid)
  return [...kept, ...added]
}

// unfinishedIIDs are the IIDs of the queue's unfinished items, sorted.
export function unfinishedIIDs(items: readonly LooseItem[]): number[] {
  return items.filter((it) => !finished(it)).map((it) => it.iid).sort((a, b) => a - b)
}

// markQueued sets inQueue on the issues that are unfinished in the queue too:
// the queue reloads on every event, the open issues do not.
export function markQueued(issues: readonly LooseIssue[], items: readonly LooseItem[]): LooseIssue[] {
  const queued = new Set(unfinishedIIDs(items))
  return issues.map((is) => (!is.inQueue && queued.has(is.iid) ? { ...is, inQueue: true } : is))
}

// filterIssues are the issues the search matches, case-insensitive: by IID
// ("350" or "#350"), title, label or author. Every word must match.
export function filterIssues(issues: readonly LooseIssue[], q: string): LooseIssue[] {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean)
  if (!words.length) return [...issues]
  return issues.filter((is) => {
    const hay = [String(is.iid), `#${is.iid}`, is.title, is.author, ...is.labels].map((s) => s.toLowerCase())
    return words.every((w) => hay.some((h) => h.includes(w)))
  })
}

// ownersNote names who may act on the queue, for a user who may not.
export function ownersNote(ownerSubjects: readonly string[]): string {
  const who = ownerSubjects.length ? ownerSubjects.join(', ') : 'nobody: the queue has no ownerSubjects'
  return `Only the queue's owners may take, drop, resume or merge issues here. Who may act: ${who}.`
}

// answerToast is the toast of a command's answer; null while it is pending.
// The operator's answer names each refused IID with its reason ("Not
// taken: #564 is in milestone …"), so the text is shown as it is.
// A take that refused some issues ("Not taken: …") is a warning; other
// answers are shown as information, their text says what happened.
export function answerToast(a: CommandAnswer): { title: string; description?: string; color: 'info' | 'warning' | 'error' } | null {
  switch (a.state) {
    case 'pending':
      return null
    case 'failed':
      return { title: 'The command failed', description: a.reason, color: 'error' }
    case 'answered':
      if (a.redacted) return { title: 'The operator answered', color: 'info' }
      return { title: 'The operator answered', description: a.text, color: /\bNot taken:/.test(a.text) ? 'warning' : 'info' }
  }
}

// roundLine is the pilot's round in the Pilot view: "Round 3, started 09:12.
// 2 of 5 issues, $1.40." The start is local time, with the date when the
// round did not start on now's day; a 0 issue limit is "no issue limit".
export function roundLine(round: LooseRoundView, now: number): string {
  const t = new Date(round.startedAt)
  let start = ''
  if (!Number.isNaN(t.getTime())) {
    const n = new Date(now)
    const clock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit' }).format(t)
    const today = t.toDateString() === n.toDateString()
    const year = t.getFullYear() === n.getFullYear() ? undefined : 'numeric'
    const date = today ? '' : `${new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year }).format(t)}, `
    start = `, started ${date}${clock}`
  }
  const issues = round.roundIssues > 0 ? round.roundIssues : round.finished
  const limit = round.roundIssues > 0 ? `${round.finished} of ${issues}` : `${issues}`
  return `Round ${round.number}${start}. ${limit} ${plural(issues, 'issue')}${round.roundIssues > 0 ? '' : ', no issue limit'}, ${cost(round.costUSD)}.`
}

// slotsText is how many of the queue's slots are used, and how many of those
// by held issues: "2 of 2 slots used, both by held issues".
function slotsText({ slotsUsed: used, slotsHeld: held, maxParallel: max }: LooseQueue): string {
  const text = `${used} of ${max} ${plural(max, 'slot')} used`
  if (!held) return text
  const by = held === 1 ? 'by a held issue' : 'by held issues'
  if (held < used) return `${text}, ${held} ${by}`
  return `${text}, ${used === 1 ? '' : used === 2 ? 'both ' : 'all '}${by}`
}

// headLine is the tab's status line: the queue's state, its slots and why
// nothing starts. A pause comes before a freeze, as in
// the server's reason. Times are local.
export function headLine(queue: LooseQueue | null | undefined, now: number): string {
  if (!queue) return 'The queue starts once the operator has created its task.'
  const since = clockTime(queue.frozenAt, now)
  const until = clockTime(queue.blockedUntil, now)
  const state = queue.phase === 'Paused' ? 'Paused.' : queue.frozenAt ? `Frozen${since ? ` since ${since}` : ''}: the default branch is red.` : 'Running.'
  const blocked = until ? queue.blocked?.replace(/\.?$/, ` (${until}).`) : queue.blocked
  return [state, `${slotsText(queue)}.`, blocked].filter(Boolean).join(' ')
}

// QueueState is a row's state in the queue: the section the server gives, with
// what an owner left apart.
export type QueueState = 'needsYou' | 'left' | 'onIt' | 'working' | 'next'

export const queueBadge: Record<QueueState, { tone: Tone; label: string }> = {
  needsYou: { tone: 'warning', label: 'Needs you' },
  left: { tone: 'neutral', label: 'Left by an owner' },
  onIt: { tone: 'progress', label: 'Operator on it' },
  working: { tone: 'progress', label: 'Working' },
  next: { tone: 'neutral', label: 'Next' },
}

// QueueRow is an issue in the Queue view with its problem and all its open
// questions, or an entry of the queue itself (iid 0): its problem, its pause or
// a proposal of its pilot. Its texts are untrusted.
export interface QueueRow {
  key: string
  // anchor is its element id, unset when another element has it: the row of a
  // finished issue in Done.
  anchor?: string
  iid: number
  title: string
  url?: string
  item?: LooseItem
  state: QueueState
  // order: the group of its state, then the time that sorts it in there.
  order: [group: number, time: number]
  // what is wrong; '' without a problem.
  what: string
  report?: ProblemReport
  facts?: Facts
  prompts: PromptView[]
  trying?: string
  try?: LooseTry
  // next is what the operator does next, handOverAt when it hands over.
  next?: string
  handOverAt?: string
  since?: string
  // openedAt is when its problem began, or the queue's pause; it stays while
  // that lasts.
  openedAt?: string
  // place in the line of the issues that wait to start, from 1.
  place?: number
  // paused: it is the queue's own, and the queue is paused.
  paused?: boolean
  // pausedReason is the second line of the pause, plain text.
  pausedReason?: string
  // proposal is the number of the pilot's proposal.
  proposal?: number
}

type QueueView = Pick<LooseIssues, 'queue' | 'problems' | 'reports' | 'prompts' | 'items' | 'proposals'>

// oldest is the first time one of the questions was posted.
const oldest = (prompts: readonly PromptView[]) => prompts.flatMap((p) => p.postedAt ?? []).sort((a, b) => Date.parse(a) - Date.parse(b))[0]

// rowOf is the row of issue iid, or of the queue's own problem and questions
// (0). The server names the section. Only an issue the queue does not list
// has none: it needs you when a question waits for an owner, as on the server.
// So does a finished issue with a question; its problem is over.
function rowOf(v: QueueView, iid: number): QueueRow {
  const item = iid ? v.items.find((x) => x.iid === iid) : undefined
  const over = item?.section === 'finished'
  const reports = v.reports.filter((r) => r.section !== 'finished')
  const problem = over ? undefined : reports.find((r) => r.issueIID === iid)
  const facts = v.problems.find((f) => f.iid === iid)
  // A question that acts on a problem is on the problem's row.
  const prompts = splitPrompts(v.prompts).open.filter((p) => (reports.find((r) => r.prompts.includes(p.id))?.issueIID ?? p.issueIID ?? 0) === iid)
  const waiting = prompts.filter((p) => !p.answerAt)
  const section = over ? 'needsYou' : (problem?.section ?? item?.section ?? (waiting.length ? 'needsYou' : 'onIt'))
  const state = section === 'needsYou' && problem?.report?.leftByOwner ? 'left' : (section as QueueState)
  const since = {
    needsYou: problem?.report?.handedOverAt ?? oldest(waiting) ?? problem?.openedAt ?? oldest(prompts),
    left: problem?.report?.handedOverAt ?? problem?.openedAt,
    onIt: problem?.openedAt ?? oldest(prompts),
    working: item?.doing?.since,
    next: undefined,
  }[state]
  const group = over ? 1 : { needsYou: 0, left: 2, onIt: 3, working: 4, next: 5 }[state]
  const time = Date.parse((state === 'needsYou' ? since : state === 'onIt' ? problem?.handOverAt : '') ?? '')
  return {
    key: String(iid),
    anchor: over ? undefined : looseAnchor({ issue: iid }),
    iid,
    title: iid ? facts?.issue?.title || item?.title || '' : 'The queue',
    url: facts?.issue?.url ?? item?.webURL,
    item,
    state,
    order: [group, Number.isNaN(time) ? Infinity : time],
    what: problem?.what ?? '',
    report: problem?.report,
    facts: problem && facts,
    prompts,
    trying: problem?.trying,
    try: problem?.try,
    next: problem?.next,
    handOverAt: problem?.handOverAt,
    since,
    openedAt: problem?.openedAt ?? (iid ? undefined : v.queue?.pausedAt),
    paused: !iid && v.queue?.phase === 'Paused',
  }
}

// queueRows are the rows of the Queue view: the queue's own (ownRows), then one
// per unfinished issue: what needs you first, the longest waiting on top; then
// the questions of finished issues, what an owner left, what the operator is on,
// the next to be handed over first; what is worked on, and what is next. Ties
// are in queue order.
export function queueRows(v: QueueView): QueueRow[] {
  const iids = new Set([...v.items.map((x) => x.iid), ...v.reports.filter((r) => r.section !== 'finished').map((r) => r.issueIID), ...v.prompts.map((p) => p.issueIID ?? 0)])
  iids.delete(0)
  const rows = [...iids].map((iid) => rowOf(v, iid)).filter((r) => r.what || r.prompts.length || (r.item && r.item.section !== 'finished'))
  // || 0: two rows without a time.
  rows.sort((a, b) => a.order[0] - b.order[0] || a.order[1] - b.order[1] || 0)
  let place = 0
  return [...ownRows(v), ...rows.map((r) => (r.state === 'next' ? { ...r, place: ++place } : r))]
}

// ownRows are the queue's own rows: its pause, unless the row of its problem
// says it; its problem and questions; and the pilot's proposals, oldest first.
function ownRows(v: QueueView): QueueRow[] {
  const own: QueueRow = { ...rowOf(v, 0), order: [-2, 0] }
  const rows: QueueRow[] = []
  const pause = own.paused && !own.what
  if (pause) {
    rows.push({ ...own, key: 'pause', title: 'The queue is paused', state: 'needsYou', prompts: [], since: v.queue?.pausedAt, pausedReason: v.queue?.pausedReason ?? '' })
  }
  if (opens(own)) rows.push(pause ? { ...own, anchor: undefined, paused: false } : own)
  const posted = (p: ProposalView) => Date.parse(p.postedAt ?? '') || 0
  for (const p of [...v.proposals].sort((a, b) => posted(a) - posted(b) || a.id - b.id)) {
    rows.push({ key: `P${p.id}`, anchor: looseAnchor({ proposal: p.id }), iid: 0, title: 'Pilot proposal', state: 'needsYou', order: [-1, 0], what: p.summary, prompts: [], since: p.postedAt, proposal: p.id })
  }
  return rows
}

// opens: the row has a problem, a question or a proposal, so it opens to its
// details.
export function opens(r: Pick<QueueRow, 'what' | 'prompts' | 'proposal'>): boolean {
  return !!(r.what || r.prompts.length || r.proposal)
}


// ordinal is 1st, 2nd, 3rd, 4th, 11th.
function ordinal(n: number): string {
  const end = Math.floor(n / 10) % 10 === 1 ? 'th' : (['th', 'st', 'nd', 'rd'][n % 10] ?? 'th')
  return `${n}${end}`
}

// takenText is who took the issue and when: "Taken by ada, 20 min ago".
function takenText(it: LooseItem | undefined, now: number): string {
  const ms = now - Date.parse(it?.takenAt ?? '')
  const ago = Number.isNaN(ms) ? '' : ms < 86_400_000 ? `${duration(ms)} ago` : relTime(it?.takenAt, now)
  const by = it?.takenBy ? `by ${it.takenBy.replace(/^@/, '')}` : ''
  return by || ago ? `Taken ${[by, ago].filter(Boolean).join(', ')}` : ''
}

// sentences joins texts, with a full stop after each but the last.
const sentences = (...texts: string[]) => texts.filter(Boolean).map((t, i, all) => (i < all.length - 1 && !/[.!?…]$/.test(t) ? `${t}.` : t))

// rowLine is a row's second line. what is the problem or the question,
// untrusted markdown; then is plain text: what the operator does about it, or
// what happens with an issue without a problem.
export function rowLine(r: QueueRow, now: number): { what: string; then: string } {
  if (r.pausedReason !== undefined) return { what: '', then: r.pausedReason }
  if (r.state === 'working') return { what: '', then: doingText(r.item?.doing, now) }
  if (r.state === 'next') return { what: '', then: sentences(`${ordinal(r.place ?? 1)} in line`, takenText(r.item, now)).join(' ') }
  const asked = r.what ? undefined : (r.prompts.find((p) => !p.answerAt) ?? r.prompts[0])
  const what = (r.what || asked?.question || '').trim()
  if (r.state !== 'onIt') return { what, then: '' }
  // The question the operator answers itself: the one shown, else the next.
  const timed = asked ?? r.prompts.filter((p) => p.answerAt).sort((a, b) => Date.parse(a.answerAt!) - Date.parse(b.answerAt!))[0]
  const then = sentences(capital(tryText(r, now)), answerCountdown(timed?.answerAt, now)).join(' ')
  return { what: what && then ? sentences(what, then)[0]! : what, then }
}

// tryText is the pilot's newest try on a row's problem: "try 2 of 3: rebase,
// running for 4 min", or "…, 4 min ago" once it is over; before the first what
// the pilot does.
function tryText(r: Pick<QueueRow, 'try' | 'trying'>, now: number): string {
  if (!r.try) return r.trying ?? ''
  const { used, max, action, at, running } = r.try
  const ms = now - Date.parse(at ?? '')
  const since = Number.isNaN(ms) ? (running ? 'running' : '') : running ? `running for ${duration(ms)}` : `${duration(ms)} ago`
  const rest = [action, since].filter(Boolean).join(', ')
  return `try ${used} of ${max}${rest ? `: ${rest}` : ''}`
}

// handOverIn says when a row's problem is handed over; '' when that does not
// happen by time.
export function handOverIn(at: string | undefined, now: number): string {
  const ms = Date.parse(at ?? '') - now
  if (Number.isNaN(ms)) return ''
  return `Handed over to you ${ms > 0 ? `in ${duration(ms)}` : 'at the next check'} if nothing moves`
}

// The prompts that ask about a problem (About in internal/problem); others
// only name its issue, such as a revisit.
const aboutProblem = new Set(['assessment', 'mainHealth', 'proposal'])

const asksAbout = (p: Pick<QueueRow, 'prompts'>) => p.prompts.some((q) => aboutProblem.has(q.kind))

// queueFixes are the summary's fixes a problem's card shows. An open question
// about the problem is the one bar to act, and has them as options. resume and
// drop are buttons; other commands show as text.
export function queueFixes(p: Pick<QueueRow, 'iid' | 'report' | 'prompts'>): Fix[] {
  return summaryFixes(undefined, p.report?.summary, undefined, asksAbout(p)).map((f) => {
    const m = /\s(resume|drop) #(\d+)$/.exec(f.command ?? '')
    const cmd: ChatCommand | undefined = m ? { cmd: m[1] as 'resume' | 'drop', issue: Number(m[2]) } : !p.iid && /\sresume$/.test(f.command ?? '') ? { cmd: 'resume' } : undefined
    return { ...f, key: `${p.iid}:${f.key}`, cmd }
  })
}

// offersResume: the row of the paused queue has a Resume of its own, unless a
// fix or a question about it is there to end the pause.
export function offersResume(p: Pick<QueueRow, 'iid' | 'report' | 'prompts' | 'paused'>): boolean {
  return !!p.paused && !asksAbout(p) && !queueFixes(p).some((f) => f.cmd?.cmd === 'resume')
}

// looseAnchor is the element id of a row on the Loose issues tab
// (LooseQueue.vue, LooseDone.vue): an issue's, the queue's own (iid 0) or a
// proposal of the queue's pilot. inboxRoute links them by the same names.
export function looseAnchor(card: { issue: number } | { proposal: number }): string {
  return 'issue' in card ? `loose-${card.issue}` : `loose-P${card.proposal}`
}

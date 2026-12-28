import type { ChatCommand } from './chatState'
import { stepWords } from './cockpitLive.ts'
import { clockTime, cost, plural } from './format.ts'
import type { Facts } from './generated/problem'
import type { LooseDoing, LooseIssue, LooseIssues, LooseItem, LooseRoundView, ProblemReport, PromptView, ProposalView } from './generated/views'
import type { CommandAnswer } from './pauseCard'
import { summaryFixes, type Fix } from './problemSummary.ts'
import { promptAnchor, splitPrompts } from './promptCard.ts'

// The Loose issues tab (R8 of "Loose issues", LooseIssues.vue): the queue's
// texts and row actions, the selection of issues without a
// milestone, the search and the command texts; and the queue pilot's
// problem cards and round line (R6 of "a pilot for the queue").

// finished: the item left the queue, merged or not; it has no actions.
function finished(it: Pick<LooseItem, 'state'>): boolean {
  return it.state === 'Merged' || it.state === 'Left'
}

// doingText is what happens with an active issue: its step in words, else what
// it waits for.
export function doingText(d: LooseDoing | undefined, now: number): string {
  if (d?.step) {
    const words = stepWords(d.step)
    return words.charAt(0).toUpperCase() + words.slice(1)
  }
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

// roundLine is the pilot's round on the tab: "Round 3 · started 09:12 ·
// 2 of 5 issues · $1.40". The start is local time, with the date when the
// round did not start on now's day; a 0 issue limit is "no issue limit".
// No round (before the first) is ''.
export function roundLine(round: LooseRoundView | undefined, now: number): string {
  if (!round) return ''
  const t = new Date(round.startedAt)
  const parts = [`Round ${round.number}`]
  if (!Number.isNaN(t.getTime())) {
    const n = new Date(now)
    const clock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit' }).format(t)
    const today = t.toDateString() === n.toDateString()
    const year = t.getFullYear() === n.getFullYear() ? undefined : 'numeric'
    const date = today ? '' : `${new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year }).format(t)}, `
    parts.push(`started ${date}${clock}`)
  }
  const issues = round.roundIssues > 0 ? round.roundIssues : round.finished
  const limit = round.roundIssues > 0 ? `${round.finished} of ${issues}` : `${issues}`
  parts.push(`${limit} ${plural(issues, 'issue')}${round.roundIssues > 0 ? '' : ', no issue limit'}`)
  parts.push(cost(round.costUSD))
  return parts.join(' · ')
}

// QueueProblem is a problem of the queue, or open prompts that belong to none:
// of one issue, or the queue's own (iid 0). Its texts are untrusted. anchor is
// its element id, unset when another entry of the issue or its row in the queue
// (LooseWork.vue) has it.
interface QueueProblem {
  key: string
  anchor?: string
  iid: number
  title: string
  url?: string
  // item is the issue in the queue; its ⋯ menu is on the entry with the anchor.
  item?: LooseItem
  // what is wrong; '' for prompts without a problem.
  what: string
  report?: ProblemReport
  facts?: Facts
  prompts: PromptView[]
}

// QueueRow is an entry nobody has to act on. answerAt is when the operator
// answers its question.
export interface QueueRow extends QueueProblem {
  trying: string
  since: string
  answerAt?: string
}

// queueNeeds groups the loose issues view in two. Needs you: the problems
// handed over to the owners and not left by them, the questions that wait for
// an owner and belong to no problem (one card per issue), and the pilot's open
// proposals; the queue's own first, then by IID. count is all of them.
// handling, newest first: every other problem, and each question of no problem
// that the operator answers by itself. A problem with such a question is not
// an owner's yet, as in the Inbox.
export function queueNeeds(v: Pick<LooseIssues, 'problems' | 'reports' | 'prompts' | 'proposals' | 'items'>): {
  problems: QueueProblem[]
  proposals: ProposalView[]
  count: number
  handling: QueueRow[]
} {
  const open = splitPrompts(v.prompts).open
  // Issues with a row of their own: that row has the anchor and the menu.
  const rows = new Set(v.items.filter((x) => x.section === 'working' || x.section === 'next' || x.section === 'finished').map((x) => x.iid))
  const anchored = new Set([...rows, ...v.reports.map((r) => r.issueIID)])
  const entry = (iid: number, key: string, prompts: PromptView[]): QueueProblem => {
    const item = iid ? v.items.find((x) => x.iid === iid) : undefined
    const issue = v.problems.find((x) => x.iid === iid)?.issue
    return { key, iid, title: iid ? issue?.title || item?.title || '' : 'The queue', url: issue?.url ?? item?.webURL, item, what: '', prompts }
  }
  const problems: QueueProblem[] = []
  const handling: QueueRow[] = []
  for (const r of v.reports) {
    const prompts = open.filter((p) => r.prompts.includes(p.id))
    const answerAt = prompts.find((p) => p.answerAt)?.answerAt
    const e: QueueProblem = {
      ...entry(r.issueIID, `${r.issueIID}`, prompts),
      anchor: rows.has(r.issueIID) ? undefined : looseAnchor({ issue: r.issueIID }),
      what: r.what,
      report: r.report,
      facts: v.problems.find((f) => f.iid === r.issueIID),
    }
    if (r.report?.handedOverAt && !r.report.leftByOwner && !answerAt) problems.push(e)
    else handling.push({ ...e, trying: r.trying ?? '', since: r.openedAt, answerAt })
  }
  // The problem's entry has the issue's anchor; without one the first prompt's.
  const anchorOf = (iid: number) => {
    if (anchored.has(iid)) return undefined
    anchored.add(iid)
    return looseAnchor({ issue: iid })
  }
  const belongs = new Set(v.reports.flatMap((r) => r.prompts))
  const loose = open.filter((p) => !belongs.has(p.id))
  const waiting = loose.filter((p) => !p.answerAt)
  for (const iid of new Set(waiting.map((p) => p.issueIID ?? 0))) {
    const prompts = waiting.filter((p) => (p.issueIID ?? 0) === iid)
    problems.push({ ...entry(iid, `questions-${iid}`, prompts), anchor: anchorOf(iid) })
  }
  for (const p of loose.filter((x) => x.answerAt)) {
    const iid = p.issueIID ?? 0
    handling.push({ ...entry(iid, p.id, [p]), anchor: anchorOf(iid), what: p.question, trying: '', since: p.postedAt ?? '', answerAt: p.answerAt })
  }
  problems.sort((a, b) => a.iid - b.iid)
  handling.sort((a, b) => (Date.parse(b.since) || 0) - (Date.parse(a.since) || 0))
  const proposals = v.proposals ?? []
  return { problems, proposals, count: problems.length + proposals.length, handling }
}

// The prompts that ask about a problem (About in internal/problem); others
// only name its issue, such as a revisit.
const aboutProblem = new Set(['assessment', 'mainHealth', 'proposal'])

// queueFixes are the summary's fixes a problem's card shows. An open question
// about the problem is the one bar to act, and has them as options. resume and
// drop are buttons; other commands show as text.
export function queueFixes(p: Pick<QueueProblem, 'iid' | 'report' | 'prompts'>): Fix[] {
  const asked = p.prompts.some((q) => aboutProblem.has(q.kind))
  return summaryFixes(undefined, p.report?.summary, undefined, asked).map((f) => {
    const m = /\s(resume|drop) #(\d+)$/.exec(f.command ?? '')
    return { ...f, key: `${p.iid}:${f.key}`, cmd: m ? { cmd: m[1] as 'resume' | 'drop', issue: Number(m[2]) } : undefined }
  })
}

// rowOf is the index of the row the element id (a link's hash without #) is
// in: the row's own anchor, or the card of one of its questions; -1 for none.
export function rowOf(rows: readonly QueueRow[], id: string): number {
  return rows.findIndex((r) => r.anchor === id || r.prompts.some((p) => promptAnchor(p.id) === id))
}

// looseAnchor is the element id of a card on the Loose issues tab
// (LooseNeeds.vue, LooseHandling.vue, LooseWork.vue): an issue's card or row, the queue's own (iid 0) or a
// proposal of the queue's pilot. inboxRoute links them by the same names.
export function looseAnchor(card: { issue: number } | { proposal: number }): string {
  return 'issue' in card ? `loose-${card.issue}` : `loose-P${card.proposal}`
}

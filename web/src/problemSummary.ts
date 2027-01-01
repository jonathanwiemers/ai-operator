import type { ChatCommand } from './chatState'
import { pauseTitle } from './pauseCard.ts'
import type { ExitView, PauseKind, ProblemReport, TaskStatus } from './types'

// The view model of a problem's explanation (status.problems): the card's
// title, how sure the cause is, why it was handed over, and the fixes that no
// other list on the page has. Pure: no Vue. Every text is untrusted.

type Summary = NonNullable<ProblemReport['summary']>

// problemTitle is a card's heading: what the summary says is wrong, with the
// kind as a small label; without a summary the kind's title, as before. held:
// the card is the hold of that issue.
export function problemTitle(kind: PauseKind | undefined, summary: Summary | undefined, held?: number): { title: string; label: string } {
  const fixed = pauseTitle(kind, held)
  const what = summary?.what.trim()
  return what ? { title: what, label: fixed } : { title: fixed, label: '' }
}

// pauseSummary is the summary of a paused task's pause, for a page that has the
// task's status and no milestone view. Its problem is that of pausedFor, else
// of the only Active item with a hold, else the milestone's (0), as
// ProblemIssue in api/v1alpha1/problem.go.
export function pauseSummary(status: Pick<TaskStatus, 'autopilot' | 'problems'>): Summary | undefined {
  const ap = status.autopilot
  if (ap?.phase !== 'Paused') return undefined
  const held = (ap.items ?? []).filter((i) => i.state === 'Active' && i.hold)
  const iid = ap.pausedFor || (held.length === 1 ? held[0]!.iid : 0)
  return status.problems?.find((p) => p.issueIID === iid)?.summary
}

// confidenceText says that the cause is not certain; '' when it is known.
export function confidenceText(s: Summary | undefined): string {
  if (s?.confidence === 'likely') return 'This is the likely cause. It is not certain.'
  if (s?.confidence === 'unknown') return 'The cause is not known for certain.'
  return ''
}

const handedOver: Record<string, string> = {
  triesUsed: 'the pilot has no tries left',
  ownersChoice: 'only an owner may choose the way out',
  pilotUnavailable: 'the pilot cannot work on it',
  noProgress: 'nothing has moved for a while',
}

// handOverText says why an owner is asked; '' while the operator works on it.
export function handOverText(r: ProblemReport | undefined): string {
  if (r?.handedOverAt && r.handedOverFor === 'toDo') return 'You chose to fix it by hand.'
  const why = r?.handedOverAt ? handedOver[r.handedOverFor ?? ''] : undefined
  return why ? `You are asked because ${why}.` : ''
}

// tryResults say how a try ended; a result of a newer operator has no text.
export const tryResults: Partial<Record<string, { text: string; class: string }>> = {
  running: { text: 'running', class: 'text-(--tone-info-fg)' },
  failed: { text: 'did not help', class: 'text-(--tone-danger-fg)' },
  done: { text: 'done', class: 'text-(--tone-success-fg)' },
}

// triesText says how many tries are gone and when an owner is asked.
export function triesText(p: Pick<NonNullable<ProblemReport['progress']>, 'used' | 'max'>): string {
  const used = p.used ? `${Math.min(p.used, p.max)} of ${p.max} tries used.` : `No try used yet, ${p.max} are allowed.`
  return `${used} You are asked only when the operator cannot solve it.`
}

// Fix is one way to fix the problem. cmd: the Desk sends it with a button;
// command: how it is typed on the tracking issue. With neither it is done by
// hand, as text says.
export interface Fix {
  key: string
  text: string
  command?: string
  cmd?: ChatCommand
}

// The exits of a stuck pause that name no issue. The summary's fixes say the
// same with the issue, so they replace these.
const generic = new Set(['unskip', 'startAnyway', 'closeAsDone', 'removeLink'])

// fixCommand reads "/agent unskip #12"; only the words the Way out has no
// button for (it brings the others).
function fixCommand(command: string | undefined): ChatCommand | undefined {
  const m = /\s(unskip|startAnyway) #(\d+)$/.exec(command ?? '')
  if (!m) return undefined
  return { cmd: m[1] === 'unskip' ? 'unskip' : 'startanyway', issue: Number(m[2]) }
}

// summaryFixes are the summary's fixes the page does not offer elsewhere
// (D1227-P2). An option of a question is its PromptCard's. The Way out (exits)
// has every fix of its kind, except that a stuck milestone's fixes name the
// issues; skip and resume stay there. asked: a question about the problem is
// open beside the card, and is the one bar to act.
export function summaryFixes(kind: PauseKind | undefined, summary: Summary | undefined, exits: ExitView[] | undefined, asked = false): Fix[] {
  if (asked || (exits?.length && kind !== 'stuck')) return []
  const words = new Set((exits ?? []).map((e) => e.command).filter((w) => w && !generic.has(w)))
  return (summary?.fixes ?? [])
    .filter((f) => !f.promptID && !words.has(f.command?.split(/\s+/)[1]))
    .map((f, i) => ({ key: `fix${i}`, text: f.text, command: f.command, cmd: fixCommand(f.command) }))
}

// exitsBeside are the exits still listed next to fixes.
export function exitsBeside(exits: ExitView[], fixes: Fix[]): ExitView[] {
  return fixes.length ? exits.filter((e) => !generic.has(e.id)) : exits
}

import { cost, durationShort, plural, tokenCount, type Tone } from './format.ts'
import type { QueueEntry, WorkState } from './generated/views'
import { pausedInCI } from './projectState.ts'
import { stateColor, stateWord } from './workState.ts'
import type { MilestoneIssueRow, MilestoneProgress, MilestoneRow, MilestoneState, TierView } from './types'

// The dashboard's and the project page's milestone rows (decision 5).

// progressPct is the share of merged (or skipped) issues, rounded to whole
// percent, 0 without issues.
export function progressPct(row: Pick<MilestoneRow, 'progress'>): number {
  const { merged, total } = row.progress
  if (!(total > 0)) return 0
  return Math.min(100, Math.max(0, Math.round((merged / total) * 100)))
}

// progressBar holds what a milestone's UProgress gets: the value and max
// (merged capped at total, a max of 1 without issues, so the bar is empty
// rather than indeterminate) and its accessible name, "3 of 5 merged" after
// the name of what progresses.
export function progressBar(
  progress: Pick<MilestoneProgress, 'merged' | 'total'>,
  name?: string,
): { value: number; max: number; label: string } {
  const total = Math.max(0, progress.total || 0)
  const value = Math.min(total, Math.max(0, progress.merged || 0))
  const text = `${progress.merged} of ${progress.total} merged`
  return { value, max: Math.max(1, total), label: name ? `${name}: ${text}` : text }
}

// progressUI is the look of a milestone's UProgress on the plan and
// milestone rows: green, filling the room next to its "3/5".
export const progressUI = { color: 'success', class: 'min-w-0 flex-1' } as const

// rowCost is the row's cost: a dash when it is unknown (no calls recorded,
// the oldest milestones), never $0.
export function rowCost(row: Pick<MilestoneRow, 'costUSD' | 'costKnown'>): string {
  return row.costKnown ? cost(row.costUSD) : '—'
}

// rowTokens is the row's tokens, a dash without any (costs summed over
// tasks carry none).
export function rowTokens(row: Pick<MilestoneRow, 'tokens'>): string {
  return row.tokens > 0 ? tokenCount(row.tokens) : '—'
}

// leftoversLabel says how many of the retrospective's leftovers are still
// open: "1 leftover", "3 leftovers", empty without any.
export function leftoversLabel(row: Pick<MilestoneRow, 'followUpsOpen'>): string {
  const n = row.followUpsOpen
  if (!(n > 0)) return ''
  return `${n} ${plural(n, 'leftover')}`
}

// milestoneStatus is a milestone's one status, the eyebrow of its page
// (decision 4: no badge row repeats it): its state ("Paused"), named for the
// autopilot while one drives it ("Autopilot paused"). A pause is grey unless
// it waits for an owner: inInbox. With a fix in CI it is none.
export function milestoneStatus(m: { state: MilestoneState; autopilot?: { phase: string }; work?: WorkState }, inInbox = false): { label: string; tone: Tone } {
  if (pausedInCI(m.state, m.work)) return { label: stateWord.inCI, tone: stateColor.inCI }
  const auto = !!m.autopilot && m.autopilot.phase !== 'Off'
  const label = auto ? `Autopilot ${m.state}` : m.state.charAt(0).toUpperCase() + m.state.slice(1)
  return { label, tone: inInbox && m.state === 'paused' ? 'warning' : stateTone(m.state) }
}

// milestoneBadge is a milestone's state on its row. A paused one with the fix
// of a held issue in CI moves by itself, and says so.
export function milestoneBadge(m: { state: MilestoneState; inCI?: boolean }): { label: string; tone: Tone } {
  return m.inCI ? { label: stateWord.inCI, tone: stateColor.inCI } : { label: m.state, tone: stateTone(m.state) }
}

// stateTone is the state's tone.
export function stateTone(s: MilestoneState): Tone {
  switch (s) {
    case 'running':
      return 'progress'
    case 'done':
      return 'success'
    default:
      return 'neutral'
  }
}

// inProgressRank orders In progress (decision 4): needs you first, then
// running, then waiting, then paused and planned.
function inProgressRank(r: Pick<MilestoneRow, 'needsYou' | 'state' | 'inCI'>): number {
  if (r.needsYou) return 0
  if (r.inCI) return 1
  switch (r.state) {
    case 'running':
      return 1
    case 'waiting':
      return 2
    case 'paused':
    case 'planned':
      return 3
    default:
      return 4
  }
}

// sortInProgress sorts the open rows as decision 4 asks. The server sorts
// them already; this is a defensive sort that keeps its order within a
// rank. It returns a new array.
export function sortInProgress<T extends Pick<MilestoneRow, 'needsYou' | 'state' | 'inCI'>>(rows: readonly T[]): T[] {
  return rows
    .map((r, i) => ({ r, i, k: inProgressRank(r) }))
    .sort((a, b) => a.k - b.k || a.i - b.i)
    .map((x) => x.r)
}

// milestoneColumns gives MilestoneList's column template from desktop
// width, as the --mc variable its grid-cols-(--mc) reads. Only the
// title's track grows (at least 8rem beside the context panel); the figures
// take their content's width and the progress bar 72 to 160 px. Optional
// tracks: the project (5rem to 134 px) when the rows span projects, a lead
// column (handle and number) before Milestone and a trail column (actions)
// after Lines, both as wide as their content, and with done (only done
// lists) a Done column right after State, as wide as its content.
export function milestoneColumns(o: { showProject?: boolean; lead?: boolean; trail?: boolean; done?: boolean }): { '--mc': string } {
  // Milestone, State, Merged (progress bar), Open, Cost, Tokens, Lines.
  const t = ['minmax(8rem,1fr)', 'auto', 'minmax(4.5rem,160px)', 'auto', 'auto', 'auto', 'auto']
  if (o.done) t.splice(2, 0, 'auto')
  if (o.lead) t.unshift('auto')
  if (o.showProject) t.unshift('minmax(5rem,134px)')
  if (o.trail) t.push('auto')
  return { '--mc': t.join(' ') }
}

// rowGroupClass is the class of a ul of MilestoneRows in MilestoneList's
// grid: a subgrid spanning every column from desktop width. A caller that
// renders its own row groups through MilestoneList's default slot uses it.
export const rowGroupClass = 'm-0 list-none p-0 desktop:col-span-full desktop:grid desktop:grid-cols-subgrid'

// stackGroupClass is a row group's class in a MilestoneList with stack.
export const stackGroupClass = 'm-0 list-none p-0'

// QUEUE_TABLE_PX is the width from which the project queue's table (lead
// and trail columns, the queue's longer badges) fits its columns; below it
// the table stacks (beside the context panel on a desktop).
export const QUEUE_TABLE_PX = 800

// milestoneRowKey identifies a row across projects.
export function milestoneRowKey(r: Pick<MilestoneRow, 'namespace' | 'project' | 'iid'>): string {
  return `${r.namespace}/${r.project}/${r.iid}`
}

// issueProgress counts a milestone page's issues as the rows do: merged
// (or skipped, or closed) of total, and the open rest.
export function issueProgress(issues: readonly Pick<MilestoneIssueRow, 'state'>[]): MilestoneProgress {
  const merged = issues.filter((i) => i.state === 'merged' || i.state === 'skipped' || i.state === 'closed').length
  return { merged, total: issues.length, open: issues.length - merged }
}

// issueStateTone is an issue row's state badge tone.
export function issueStateTone(s: MilestoneIssueRow['state']): Tone {
  switch (s) {
    case 'active':
      return 'progress'
    case 'merged':
      return 'success'
    case 'skipped':
    case 'closed':
      return 'muted'
    default:
      return 'neutral'
  }
}

// issueTime is an issue row's wall, agent or paused time: a dash without
// figures, and a wall time of an issue that never ran is one too.
export function issueTime(
  row: Pick<MilestoneIssueRow, 'figures'>,
  k: 'wallSec' | 'agentSec' | 'pausedSec',
): string {
  const f = row.figures
  if (!f || (k === 'wallSec' && f.wallSec <= 0)) return '—'
  return durationShort(f[k])
}

// tierLabel is an issue's planned tier as its badge reads: the tier, the
// model and the effort, "balanced · claude-sonnet-5-5 · high". A tier the
// project no longer has shows its name only; off claude there is no effort.
// The model is its ID, cursor's auto "cursor auto", as in the Spend tab.
export function tierLabel(t: TierView): string {
  return [t.profile, t.model === 'auto' ? 'cursor auto' : (t.model ?? ''), t.effort ?? ''].filter(Boolean).join(' · ')
}

// SummaryPart is one count of the Queue view's summary line.
export interface SummaryPart {
  key: 'running' | 'queued' | 'finishing' | 'planned'
  count: number
  label: string
}

// milestonesSummary gives the parts of the Queue view's summary line in the
// order running, queued (the other queue entries), finishing and planned
// (open milestones that are planned). Counts of zero are left out, so an
// empty project gives an empty list.
export function milestonesSummary(
  queue: readonly Pick<QueueEntry, 'state'>[],
  finishing: number,
  open: readonly Pick<MilestoneRow, 'state'>[],
): SummaryPart[] {
  const running = queue.filter((q) => q.state === 'running').length
  const parts: SummaryPart[] = [
    { key: 'running', count: running, label: '' },
    { key: 'queued', count: queue.length - running, label: '' },
    { key: 'finishing', count: finishing, label: '' },
    { key: 'planned', count: open.filter((m) => m.state === 'planned').length, label: '' },
  ]
  return parts.filter((p) => p.count > 0).map((p) => ({ ...p, label: `${p.count} ${p.key}` }))
}

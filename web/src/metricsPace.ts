// The time figures of the Metrics page: GET /api/v1/metrics/pace shaped into
// the Time to finish chart, the tiles and the Latest milestones table. Pure:
// no Vue.
import { bucketLabel, formatHours, formatMinutes, type ChartView } from './chartData.ts'
import { dateLabel, durationShort, plural } from './format.ts'
import type { MetricsPaceView, PaceFiguresView, PaceMilestoneView } from './generated/views.ts'
import type { DataListColumn } from './ui/DataList.vue'

// PaceMode is what the chart measures: minutes per 100 merged lines, or the
// median hours per milestone.
export type PaceMode = 'per100' | 'milestone'

const elapsedOf = (f: PaceFiguresView, mode: PaceMode) => (!f.milestones ? null : mode === 'per100' ? f.elapsedMinPer100 : f.medianElapsedSec / 3600)
const agentOf = (f: PaceFiguresView, mode: PaceMode) => (!f.agentMilestones ? null : mode === 'per100' ? f.agentMinPer100 : f.medianAgentSec / 3600)

// paceChart is the elapsed time (solid) and the time agents worked (dashed)
// per bucket of the last merge. A bucket without a finished milestone has no
// point. The legend's figures are of the whole range, not a sum.
export function paceChart(v: MetricsPaceView, mode: PaceMode, locale?: string): ChartView {
  return {
    labels: v.buckets.map((b) => bucketLabel(b.bucket, v.bucket, locale)),
    series: [
      { key: 'elapsed', label: 'Elapsed, first run to last merge', token: '--chart-1', total: elapsedOf(v.totals, mode), values: v.buckets.map((b) => elapsedOf(b.figures, mode)) },
      { key: 'agents', label: 'Agents working, added up', token: '--chart-2', dashed: true, total: agentOf(v.totals, mode), values: v.buckets.map((b) => agentOf(b.figures, mode)) },
    ],
    unknown: v.buckets.map(() => 0),
    notes: v.buckets.map((b) => (b.figures.milestones ? `${b.figures.milestones} finished ${plural(b.figures.milestones, 'milestone')}` : '')),
  }
}

export const paceUnit = (mode: PaceMode) => (mode === 'per100' ? 'minutes' : 'hours')

export function paceTitle(v: Pick<MetricsPaceView, 'bucket'>, mode: PaceMode): string {
  return mode === 'per100' ? `Time per 100 merged lines, by ${v.bucket}` : `Median time per milestone, by ${v.bucket}`
}

// paceSummary is the chart's text for screen readers.
export function paceSummary(v: MetricsPaceView, mode: PaceMode): string {
  const title = paceTitle(v, mode)
  if (!v.totals.milestones) return `No data for ${title}. The table view lists every value.`
  const format = mode === 'per100' ? formatMinutes : formatHours
  const agent = agentOf(v.totals, mode)
  return (
    `${title}: ${format(elapsedOf(v.totals, mode)!)} elapsed over the whole range` +
    `${agent === null ? '' : `, ${format(agent)} of agents working, the dashed line`}. The table view lists every value.`
  )
}

// openBucketNote says that the last week or month still runs, "" when it
// is over or the buckets are days.
export function openBucketNote(v: Pick<MetricsPaceView, 'bucket' | 'to' | 'buckets'>): string {
  const start = v.buckets.at(-1)?.bucket
  if (!start || v.bucket === 'day') return ''
  const end = new Date(`${start}T00:00:00Z`)
  if (v.bucket === 'week') end.setUTCDate(end.getUTCDate() + 6)
  else end.setUTCMonth(end.getUTCMonth() + 1, 0)
  return v.to < end.toISOString().slice(0, 10) ? `The last ${v.bucket} is not complete.` : ''
}

// unmeasuredNote counts the finished milestones that are in no figure.
export function unmeasuredNote(n: number): string {
  return n ? `${n} finished ${plural(n, 'milestone')} without measured production lines ${n === 1 ? 'is' : 'are'} not in these figures.` : ''
}

// partialNote counts the milestones whose lines are a lower bound.
export function partialNote(n: number): string {
  return n ? `${n} ${plural(n, 'milestone')} with partly counted lines: the real time per 100 lines may be lower.` : ''
}

// noPaceTitle is the empty state: whether nothing finished, or nothing that
// could be measured.
export function noPaceTitle(v: Pick<MetricsPaceView, 'unmeasured'>): string {
  return v.unmeasured ? 'No finished milestone with measured lines in this range.' : 'No milestone finished in this range.'
}

// periodBefore names the period of equal length before from to to, both
// inclusive: "the 30 days before".
export function periodBefore(v: { from: string; to: string }): string {
  const days = Math.round((Date.parse(`${v.to}T00:00:00Z`) - Date.parse(`${v.from}T00:00:00Z`)) / 86_400_000) + 1
  return days === 1 ? 'the day before' : `the ${days} days before`
}

// Comparison is a tile's line about the period before; tone colours it: up is
// better, down is worse, within 5 % of each other neither.
export interface Comparison {
  text: string
  tone: 'up' | 'down' | 'neutral'
}

// noHistory is the comparison with a period the history no longer reaches.
export const noHistory = (period: string): Comparison => ({ text: `no history for ${period}`, tone: 'neutral' })

// lessIsBetter compares a time with the period before, null without one.
export function lessIsBetter(now: number | null, before: number | null, format: (n: number) => string, period: string): Comparison {
  if (before === null) return { text: `none in ${period}`, tone: 'neutral' }
  const text = `${format(before)} in ${period}`
  if (now === null || before <= 0 || Math.abs(now - before) / before < 0.05) return { text, tone: 'neutral' }
  return { text, tone: now < before ? 'up' : 'down' }
}

export interface PaceTile {
  id: 'per100' | 'agent100' | 'milestone' | 'finished'
  label: string
  value: string
  before: Comparison
}

// paceTiles are the range's figures, each with the period before; "—"
// without a milestone to take them from.
export function paceTiles(v: MetricsPaceView): PaceTile[] {
  const period = periodBefore(v)
  const tile = (id: PaceTile['id'], label: string, of: typeof elapsedOf, mode: PaceMode): PaceTile => {
    const format = mode === 'per100' ? formatMinutes : formatHours
    const now = of(v.totals, mode)
    const before = v.previous ? lessIsBetter(now, of(v.previous, mode), format, period) : noHistory(period)
    return { id, label, value: now === null ? '—' : format(now), before }
  }
  return [
    tile('per100', 'Time per 100 merged lines', elapsedOf, 'per100'),
    tile('agent100', 'Agents working per 100 lines', agentOf, 'per100'),
    tile('milestone', 'Median time per milestone', elapsedOf, 'milestone'),
    {
      id: 'finished',
      label: 'Measured milestones',
      value: String(v.totals.milestones),
      before: v.previous ? { text: `${v.previous.milestones} in ${period}`, tone: 'neutral' } : noHistory(period),
    },
  ]
}

export const paceColumns: DataListColumn[] = [
  { key: 'title', label: 'Milestone' },
  { key: 'finished', label: 'Finished' },
  { key: 'issues', label: 'Issues', numeric: true },
  { key: 'lines', label: 'Merged lines', numeric: true },
  { key: 'elapsed', label: 'Elapsed', numeric: true },
  { key: 'agents', label: 'Agents working', numeric: true },
  { key: 'per100', label: 'Per 100 lines', numeric: true },
]

export interface PaceRow {
  id: string
  title: string
  project: string
  finished: string
  finishedAt: string
  issues: number
  lines: string
  elapsed: string
  agents: string
  per100: string
  to: { name: 'stream-milestone'; params: { namespace: string; name: string; iid: string } }
}

// paceRows are the latest finished milestones, as the server sorts them.
export function paceRows(v: MetricsPaceView): PaceRow[] {
  return v.milestones.map((m: PaceMilestoneView) => ({
    id: `${m.namespace}/${m.project}/${m.iid}`,
    title: `%${m.iid} ${m.title}`.trim(),
    project: `${m.namespace}/${m.project}`,
    finished: dateLabel(m.finishedAt),
    finishedAt: m.finishedAt,
    issues: m.issues,
    lines: m.lines.toLocaleString('en-US'),
    elapsed: durationShort(m.elapsedSec),
    agents: m.agentSec === undefined ? '—' : durationShort(m.agentSec),
    per100: formatMinutes(m.elapsedMinPer100),
    to: { name: 'stream-milestone', params: { namespace: m.namespace, name: m.project, iid: String(m.iid) } },
  }))
}

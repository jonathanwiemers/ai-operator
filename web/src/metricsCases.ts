import type { CaseCauseView, MetricsCasesView } from './generated/views.ts'
import { bucketLabel, formatCount, formatPercent, type StackedChart } from './chartData.ts'
import { plural } from './format.ts'
import { pauseKindLabel } from './pauseCard.ts'
import type { DataListColumn } from './ui/DataList.vue'

// The Needed you section of the Metrics page: GET /api/v1/metrics/cases
// shaped into the tiles, the chart and the tables. Pure: no Vue.

// The kinds a case has beyond those of the pause card (pauseCard.ts).
const caseKinds = new Map([
  ['blocked', 'The issue is blocked'],
  ['stalled', 'The run is stalled'],
])

// caseKindLabel names a case's kind as the pause card does.
export function caseKindLabel(kind: string): string {
  return caseKinds.get(kind) ?? pauseKindLabel(kind)
}

// hasCases: whether the range has a case to show: one someone handled, or a
// closed one.
export function hasCases(v: MetricsCasesView): boolean {
  return v.kinds.length > 0 || v.buckets.some((b) => b.owner + b.pilot + b.operator > 0)
}

export interface CaseTile {
  id: 'owner' | 'perMilestone'
  label: string
  value: string
  sub?: string
}

// caseTiles are the cases an owner handled, in total and per milestone with
// a merged issue ("—" without one), with the two figures the ratio is of.
export function caseTiles(v: MetricsCasesView): CaseTile[] {
  const per = v.ownerPerMilestone
  return [
    { id: 'owner', label: 'Cases you handled', value: formatCount(v.owner) },
    {
      id: 'perMilestone',
      label: 'Per milestone',
      value: per === undefined ? '—' : per.toFixed(1),
      sub: per === undefined ? 'No milestone with a merge' : `${formatCount(v.ownerInMilestones)} ${plural(v.ownerInMilestones, 'case')} in ${formatCount(v.mergedMilestones)} ${plural(v.mergedMilestones, 'milestone')} with a merge`,
    },
  ]
}

// Who handled a case, in the stack's order. The three are always drawn, each
// with its own colour, so a 0 shows too.
const handlers = [
  { key: 'owner', label: 'Owner', token: '--chart-1' },
  { key: 'pilot', label: 'Pilot', token: '--chart-3' },
  { key: 'operator', label: 'Operator', token: '--chart-4' },
] as const

// casesChart is the cases per bucket, stacked by who handled them.
export function casesChart(v: MetricsCasesView, locale?: string): StackedChart {
  return {
    labels: v.buckets.map((b) => bucketLabel(b.bucket, v.bucket, locale)),
    series: handlers.map((h) => {
      const values = v.buckets.map((b) => b[h.key])
      return { ...h, values, total: values.reduce((a, n) => a + n, 0) }
    }),
    unknown: v.buckets.map(() => 0),
  }
}

export const caseKindColumns: DataListColumn[] = [
  { key: 'label', label: 'Kind' },
  { key: 'closed', label: 'Closed cases', numeric: true },
  { key: 'pilot', label: 'Solved by the pilot', numeric: true },
  { key: 'share', label: 'Share', numeric: true },
]

export interface CaseKindRow {
  kind: string
  label: string
  closed: number
  pilot: number
  share: string
}

// caseKindRows are the closed cases per kind, most first as the server sends
// them, with the pilot's share in percent.
export function caseKindRows(v: MetricsCasesView): CaseKindRow[] {
  return v.kinds.map((k) => ({ kind: k.kind, label: caseKindLabel(k.kind), closed: k.closed, pilot: k.pilot, share: formatPercent(k.pilotShare * 100) }))
}

export const caseCauseColumns: DataListColumn[] = [
  { key: 'cause', label: 'Cause' },
  { key: 'label', label: 'Kind' },
  { key: 'count', label: 'Cases', numeric: true },
  { key: 'milestones', label: 'Milestones', numeric: true },
]

export interface CaseCauseRow extends CaseCauseView {
  id: string
  label: string
}

// caseCauseRows are the most frequent causes an owner handled. A cause is
// untrusted text; two may read the same, so the place is in the id.
export function caseCauseRows(v: MetricsCasesView): CaseCauseRow[] {
  return v.causes.map((c, i) => ({ ...c, id: `${i}:${c.kind}`, label: caseKindLabel(c.kind), cause: c.cause.trim() || '—' }))
}

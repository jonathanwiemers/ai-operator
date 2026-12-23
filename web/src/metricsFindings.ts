import type { FindingCountView } from './generated/views.ts'
import type { DataListColumn } from './ui/DataList.vue'

// The Review findings section of the Metrics page: GET
// /api/v1/metrics/findings shaped into its two tables. Pure: no Vue.

// findingColumns are the columns of the counts, without the project when one
// is picked.
export function findingColumns(project?: string): DataListColumn[] {
  return [
    ...(project ? [] : [{ key: 'project', label: 'Project' }]),
    { key: 'reviewer', label: 'Reviewer' },
    { key: 'severity', label: 'Severity' },
    { key: 'count', label: 'Findings', numeric: true },
  ]
}

// titleColumns are the columns of the most frequent titles.
export const titleColumns: DataListColumn[] = [
  { key: 'title', label: 'Title' },
  { key: 'count', label: 'Findings', numeric: true },
  { key: 'milestones', label: 'Milestones', numeric: true },
]

// findingKey identifies a row of the counts.
export function findingKey(r: FindingCountView): string {
  return `${r.project}/${r.reviewer}/${r.severity}`
}

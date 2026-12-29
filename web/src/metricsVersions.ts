import type { MetricsVersionsView, VersionGroupView } from './generated/views.ts'
import type { DataListColumn } from './ui/DataList.vue'

// The Prompt versions section of the Metrics page: GET
// /api/v1/metrics/versions shaped into its two tables. Pure: no Vue.

// promptVersionsDoc is the guide the section links to.
export const promptVersionsDoc = 'https://github.com/jonathanwiemers/ai-operator/blob/main/docs/guides/prompt-versions.md'

// VersionTable is one of the section's tables. Its rows are newest first by
// first seen, as the server sends them.
export interface VersionTable {
  id: 'prompts' | 'guides'
  title: string
  columns: DataListColumn[]
  rows: VersionGroupView[]
}

// versionProjects are the projects with a version, the one with the newest
// version first.
export function versionProjects(v: MetricsVersionsView): string[] {
  const rows = [...v.prompts, ...v.guides].sort((a, b) => (a.firstSeen < b.firstSeen ? 1 : a.firstSeen > b.firstSeen ? -1 : 0))
  return [...new Set(rows.map((r) => r.project))]
}

// versionTables are a project's prompt versions by role and its guide
// versions.
export function versionTables(v: MetricsVersionsView, project: string): VersionTable[] {
  const columns = (role: boolean): DataListColumn[] => [
    ...(role ? [{ key: 'role', label: 'Role' }] : []),
    { key: 'version', label: 'Version' },
    { key: 'firstSeen', label: 'First seen' },
    { key: 'lastSeen', label: 'Last seen' },
    { key: 'issues', label: 'Issues', numeric: true },
    { key: 'reviews', label: 'Review calls per issue', numeric: true },
    { key: 'blocking', label: 'Blocking findings per issue', numeric: true },
    { key: 'fixes', label: 'Fix calls per issue', numeric: true },
    { key: 'per100', label: 'Per 100 written lines', numeric: true },
  ]
  return [
    { id: 'prompts', title: 'Prompt versions', columns: columns(true), rows: v.prompts.filter((r) => r.project === project) },
    { id: 'guides', title: 'Guide versions', columns: columns(false), rows: v.guides.filter((r) => r.project === project) },
  ]
}

// versionKey identifies a row within its table.
export function versionKey(r: VersionGroupView): string {
  return `${r.project}/${r.role ?? ''}/${r.version}`
}

// versionIssues counts a version's issues and the merged ones among them.
export function versionIssues(r: VersionGroupView): string {
  return `${r.issues} · ${r.mergedIssues} merged`
}

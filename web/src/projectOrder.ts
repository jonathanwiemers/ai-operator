import type { ProjectSummary } from './generated/views'
import { projectDot } from './stream.ts'

// The order of the Desk's project lists (docs/contributing/web-ui.md,
// "Navigation"): running projects first (the blue dot), then the others; in
// both tiers newer lastActivityAt first. Projects without activity, or with a
// time that does not parse, come last. Ties go by name, then namespace.

type Orderable = Pick<ProjectSummary, 'namespace' | 'name' | 'stages' | 'lastActivityAt'>

const activity = (p: Orderable): number => {
  const t = p.lastActivityAt ? Date.parse(p.lastActivityAt) : NaN
  return Number.isNaN(t) ? -Infinity : t
}

const cmp = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0)

export function compareProjects(a: Orderable, b: Orderable): number {
  const ra = projectDot(a.stages) === 'running'
  const rb = projectDot(b.stages) === 'running'
  if (ra !== rb) return ra ? -1 : 1
  const ta = activity(a)
  const tb = activity(b)
  if (ta !== tb) return tb > ta ? 1 : -1
  return cmp(a.name, b.name) || cmp(a.namespace, b.namespace)
}

import type { ProjectSetSummary, ProjectSummary } from './generated/views'
import { compareProjects } from './projectOrder.ts'
import { projectDot } from './stream.ts'

// The rail's project list with set children under their set (R8,
// docs/contributing/web-ui.md, "Navigation").

interface ProjectSetGroup {
  set: ProjectSetSummary
  children: ProjectSummary[]
}

export interface GroupedProjects {
  sets: ProjectSetGroup[]
  ungrouped: ProjectSummary[]
}

const key = (namespace: string, name: string) => `${namespace}/${name}`
const byName = (a: { name: string }, b: { name: string }) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0)

// active: the set's first child is running or has a time of last activity.
const active = (g: ProjectSetGroup) => {
  const first = g.children[0]
  if (!first) return false
  return projectDot(first.stages) === 'running' || !Number.isNaN(Date.parse(first.lastActivityAt ?? ''))
}

// groupProjects puts each set child under its set (same namespace, project.set
// the set's name). Explicit projects and children of a set that is not in
// sets stay in ungrouped. Ungrouped projects and each set's children follow
// compareProjects (running first, then by last activity). Active sets come
// first, ordered by their first children; the others, a set without visible
// children among them, follow by name.
export function groupProjects(projects: ProjectSummary[], sets: ProjectSetSummary[]): GroupedProjects {
  const groups = new Map<string, ProjectSetGroup>()
  for (const set of sets) groups.set(key(set.namespace, set.name), { set, children: [] })
  const ungrouped: ProjectSummary[] = []
  for (const p of projects) {
    const g = p.set ? groups.get(key(p.namespace, p.set)) : undefined
    if (g) g.children.push(p)
    else ungrouped.push(p)
  }
  for (const g of groups.values()) g.children.sort(compareProjects)
  ungrouped.sort(compareProjects)
  const ordered = [...groups.values()].sort((a, b) => {
    const aa = active(a)
    if (aa !== active(b)) return aa ? -1 : 1
    return (aa && compareProjects(a.children[0]!, b.children[0]!)) || byName(a.set, b.set)
  })
  return { sets: ordered, ungrouped }
}

// setCountsLine: "3 active · 12 dormant · 2 excluded · 14 explicit"; zero
// counts are left out, but active (D558-P2).
export function setCountsLine(counts: Partial<ProjectSetSummary['counts']> | undefined): string {
  const c = counts ?? {}
  const parts = [`${c.active ?? 0} active`]
  for (const k of ['dormant', 'excluded', 'explicit'] as const) {
    if (c[k]) parts.push(`${c[k]} ${k}`)
  }
  return parts.join(' · ')
}

// setProblem: the reason of a False Ready or Discovered condition, null when
// neither is False. The header shows it in the warning tone.
export function setProblem(set: Pick<ProjectSetSummary, 'conditions'>): string | null {
  for (const type of ['Ready', 'Discovered']) {
    const c = set.conditions?.find((x) => x.type === type)
    if (c?.status === 'False') return c.message ? `${c.reason}: ${c.message}` : c.reason || `${type} is False`
  }
  return null
}

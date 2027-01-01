import type { MilestoneProgress, MilestoneRow, MilestoneState, ProjectState, ProjectSummary, WorkingNow, WorkState } from './generated/views.ts'
import { compareProjects } from './projectOrder.ts'
import type { Shown } from './workState.ts'

// Project cards (R4 of "Desk: Milestones and Issues first, a Timeline tab,
// and what each project builds"): what each project builds now, what comes
// next and whether it needs you. Pure: no DOM, no fetches.

interface CardMilestone {
  iid: number
  title: string
  state: MilestoneState
  // It is paused, but a fix of it is in CI.
  inCI?: boolean
  progress: MilestoneProgress
  // Its place in the project's autopilot queue from 1, on Up next only.
  queuePosition?: number
}

interface RunningIssue {
  iid: number
  title: string
  work?: WorkState
}

interface IssueGroup {
  milestoneIID?: number
  title: string
  issues: RunningIssue[]
}

export interface ProjectCard {
  namespace: string
  name: string
  state: Shown<ProjectState>
  needsYou: number
  building: CardMilestone[]
  runningIssues: IssueGroup[]
  upNext: CardMilestone[]
  moreQueued: number
  planned: number
  suspended: boolean
}

const UP_NEXT = 3
const LOOSE = 'Loose issues'

const key = (namespace: string, name: string) => `${namespace}/${name}`

function group<T extends { namespace: string; project: string }>(rows: T[]): Map<string, T[]> {
  const out = new Map<string, T[]>()
  for (const r of rows) {
    const k = key(r.namespace, r.project)
    const list = out.get(k)
    if (list) list.push(r)
    else out.set(k, [r])
  }
  return out
}

function groupIssues(entries: WorkingNow[], building: CardMilestone[], titles: Map<number, string>): IssueGroup[] {
  const byMilestone = new Map<number, RunningIssue[]>()
  const loose: RunningIssue[] = []
  for (const w of entries) {
    if (!w.issueIID) continue
    const issue: RunningIssue = { iid: w.issueIID, title: w.title ?? '' }
    if (w.work) issue.work = w.work
    if (w.milestoneIID) {
      const list = byMilestone.get(w.milestoneIID)
      if (list) list.push(issue)
      else byMilestone.set(w.milestoneIID, [issue])
    } else loose.push(issue)
  }
  const buildingIIDs = building.map((m) => m.iid).filter((iid) => byMilestone.has(iid))
  const others = [...byMilestone.keys()].filter((iid) => !buildingIIDs.includes(iid)).sort((a, b) => a - b)
  const groups: IssueGroup[] = [...buildingIIDs, ...others].map((iid) => ({
    milestoneIID: iid,
    title: titles.get(iid) ?? `#${iid}`,
    issues: byMilestone.get(iid) ?? [],
  }))
  if (loose.length) groups.push({ title: LOOSE, issues: loose })
  return groups
}

export type StateKind = Shown<ProjectState>['state']

// The states in the order in which the first one that applies wins.
const stateLabels: [StateKind, string][] = [
  ['needsYou', 'Needs you'],
  ['overdue', 'Overdue'],
  ['slow', 'Slow'],
  ['working', 'Working'],
  ['inCI', 'In CI'],
  ['waiting', 'Waiting'],
  ['idle', 'Idle'],
]

// stateFilter reads ?state=: null for none or an unknown one.
export const stateFilter = (v: unknown): StateKind | null => stateLabels.find(([k]) => k === v)?.[0] ?? null

// stateCounts counts the projects per state, without the empty states but the
// one that is filtered by: a second click must still find it.
export function stateCounts(projects: { state: Pick<Shown<ProjectState>, 'state'> }[], filter: StateKind | null): { state: StateKind; label: string; count: number }[] {
  return stateLabels
    .map(([state, label]) => ({ state, label, count: projects.filter((p) => p.state.state === state).length }))
    .filter((c) => c.count > 0 || c.state === filter)
}

export function projectCards(
  // Their states as shownState gives them.
  projects: (Omit<ProjectSummary, 'state'> & { state: Shown<ProjectState> })[],
  milestones: MilestoneRow[],
  working: WorkingNow[],
): { cards: ProjectCard[]; idle: ProjectCard[] } {
  const ms = group(milestones)
  const ws = group(working)
  const cards: ProjectCard[] = []
  const idle: ProjectCard[] = []
  // Same order as the rail (projectOrder.ts): running first, then by
  // lastActivityAt; which projects fold into Idle: is unchanged.
  for (const p of [...projects].sort(compareProjects)) {
    const k = key(p.namespace, p.name)
    const rows = ms.get(k) ?? []
    const card = (m: MilestoneRow): CardMilestone => ({ iid: m.iid, title: m.title, state: m.state, ...(m.inCI && { inCI: true }), progress: m.progress })
    const building = rows.filter((m) => m.state === 'running' || m.state === 'paused').sort((a, b) => a.iid - b.iid).map(card)
    const queued = rows
      .filter((m) => m.state === 'waiting' && (m.queuePosition ?? 0) > 0)
      .sort((a, b) => (a.queuePosition ?? 0) - (b.queuePosition ?? 0))
    const titles = new Map(rows.map((m) => [m.iid, m.title]))
    const c: ProjectCard = {
      namespace: p.namespace,
      name: p.name,
      state: p.state,
      needsYou: p.state.needs?.count ?? 0,
      building,
      runningIssues: groupIssues(ws.get(k) ?? [], building, titles),
      upNext: queued.slice(0, UP_NEXT).map((m) => ({ ...card(m), queuePosition: m.queuePosition })),
      moreQueued: Math.max(0, queued.length - UP_NEXT),
      planned: rows.filter((m) => m.state === 'planned').length,
      suspended: p.suspend,
    }
    if (p.state.state === 'idle' && c.building.length === 0 && c.runningIssues.length === 0 && c.upNext.length === 0 && c.moreQueued === 0) {
      idle.push(c)
    } else {
      cards.push(c)
    }
  }
  return { cards, idle }
}

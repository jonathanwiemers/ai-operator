import type { NavigationMenuItem } from '@nuxt/ui'
import type { ProjectSetSummary, ProjectSummary, ResearchSummary } from './generated/views'
import { cronRaw, cronText } from './cron.ts'
import { researchRoute } from './format.ts'
import { groupProjects, setCountsLine, setProblem } from './projectSets.ts'
import { milestoneLine, shownState, stateLine } from './projectState.ts'
import { stateDot } from './workState.ts'

// The rail's UNavigationMenu items (RailNav.vue, docs/contributing/web-ui.md
// "Navigation"), built here so node can test them: groups of items, the
// pages first, then Projects and Research, each opened by a label item.

export interface RailInput {
  // The route's path: every link's active state comes from it, so a project
  // lights up on its milestone, issue, task and plan pages too.
  path: string
  inboxCount: number
  // The Renovate merge requests waiting for an owner: the Inbox items of
  // kind dependency (D970-P1), the Dependencies item's badge.
  waiting?: number
  projects: ProjectSummary[] | null
  // The time the projects' state lines count to.
  now: number
  // null when not loaded or the request failed: the flat list.
  projectSets?: ProjectSetSummary[] | null
  researches: ResearchSummary[] | null
  features: { history: boolean; plans: boolean; research: boolean; dependencies?: boolean; jobs?: boolean; lessons?: boolean }
  // The sidebar is collapsed: the pages only, as icons, the counts as chips.
  collapsed?: boolean
  // Called when a link is selected (the phone sheet closes on it).
  onSelect?: () => void
}

// RailItem: a menu item plus the fields RailNav's slots render. description
// is the sub-line under the label, hint its tooltip, lines a project's state
// and its milestone's progress; a set (slot 'set', so
// the menu's #set-label slot is typed) carries its discovery time and
// problem for its header line.
interface RailBase extends NavigationMenuItem {
  description?: string
  lines?: string[]
  hint?: string
  children?: RailItem[]
}
interface RailLink extends RailBase {
  slot?: undefined
}
interface RailSet extends RailBase {
  slot: 'set'
  discoveredAt?: string
  problem: string | null
}
export type RailItem = RailLink | RailSet

// under: path is the page to or a page below it.
const under = (path: string, to: string) => path === to || path.startsWith(to + '/')
const seg = encodeURIComponent

// The count of what needs you, in the warning tone (badgeTone.ts); none at 0.
const countBadge = (n: number) =>
  n > 0 ? { label: String(n), color: 'warning' as const, variant: 'soft' as const, class: 'bg-(--tone-warning-bg) text-(--tone-warning-fg)' } : undefined

// link: a link item with its active state and onSelect. Collapsed, the
// label is hidden, so the link takes it as its accessible name.
function link(input: RailInput, item: RailLink & { to: string }): RailLink {
  const out: RailLink = { ...item, active: item.active ?? under(input.path, item.to), onSelect: input.onSelect }
  if (input.collapsed) out['aria-label'] = item['aria-label'] ?? item.label
  return out
}

// counted: a page's count as a badge and, collapsed, where the badge is
// hidden, as a chip on the icon and in the link's name.
function counted(label: string, n: number, collapsed?: boolean) {
  const on = collapsed && n > 0
  return {
    label,
    badge: countBadge(n),
    chip: on ? { text: n, size: '3xl' as const, ui: { base: 'bg-(--accent-2) text-(--on-accent-2)' } } : undefined,
    'aria-label': on ? `${label} (${n})` : undefined,
  }
}

function pages(input: RailInput): RailItem[] {
  const { features, inboxCount, collapsed } = input
  const items: RailItem[] = [
    link(input, { ...counted('Inbox', inboxCount, collapsed), icon: 'i-lucide-inbox', to: '/inbox' }),
    link(input, { label: 'Map', icon: 'i-lucide-waypoints', to: '/map' }),
    link(input, { label: 'Overview', icon: 'i-lucide-layout-dashboard', to: '/', active: input.path === '/' }),
  ]
  // Metrics read the history database: the feature history says it is there.
  if (features.history) items.push(link(input, { label: 'Metrics', icon: 'i-lucide-receipt', to: '/metrics', 'data-rail-metrics': '' }))
  if (features.plans) items.push(link(input, { label: 'Plans', icon: 'i-lucide-map', to: '/plans', 'data-rail-plans': '' }))
  if (features.dependencies)
    items.push(link(input, { ...counted('Dependencies', input.waiting ?? 0, collapsed), icon: 'i-lucide-package', to: '/dependencies', 'data-rail-dependencies': '' }))
  if (features.jobs) items.push(link(input, { label: 'Jobs', icon: 'i-lucide-bot', to: '/jobs', 'data-rail-jobs': '' }))
  // No badge: the Inbox counts the open proposals (D1170-P3).
  if (features.lessons) items.push(link(input, { label: 'Lessons', icon: 'i-lucide-lightbulb', to: '/lessons', 'data-rail-lessons': '' }))
  return items
}

function projectItem(input: RailInput, p: ProjectSummary): RailItem {
  const s = shownState(p.state, input.now)
  return link(input, {
    label: p.name,
    icon: 'i-lucide-folder-git-2',
    to: `/projects/${seg(p.namespace)}/${seg(p.name)}`,
    chip: { ui: { base: stateDot[s.state] } },
    badge: countBadge(s.needs?.count ?? 0),
    lines: [stateLine(s, input.now), milestoneLine(s)].filter(Boolean),
  })
}

// The Projects group: explicit projects first, then each set with its
// children (D558-P1). A set is a trigger, not a link (it has no page); it
// opens while the route is inside one of its children (openSets).
function projects(input: RailInput): RailItem[] {
  const g = groupProjects(input.projects ?? [], input.projectSets ?? [])
  const items: RailItem[] = [{ label: 'Projects', type: 'label' }]
  items.push(...g.ungrouped.map((p) => projectItem(input, p)))
  for (const { set, children } of g.sets) {
    const kids = children.map((p) => projectItem(input, p))
    items.push({
      label: set.name,
      icon: 'i-lucide-folder-tree',
      type: 'trigger',
      slot: 'set',
      value: `set:${set.namespace}/${set.name}`,
      defaultOpen: kids.some((k) => k.active),
      description: setCountsLine(set.counts),
      discoveredAt: set.lastDiscoveryTime,
      problem: setProblem(set),
      children: kids,
    })
  }
  if (input.projects && !input.projects.length) items.push({ label: 'No projects', type: 'label', class: 'font-normal normal-case tracking-normal' })
  return items
}

// researchSub is a research's sub-line: running, its schedule in words
// with the raw cron as hint (the raw cron alone for a form cronText does
// not read), or one-off.
function researchSub(r: ResearchSummary): { description: string; hint?: string } {
  if (r.phase === 'Running') return { description: 'running' }
  if (r.schedule) return { description: cronText(r.schedule, r.timeZone) ?? r.schedule, hint: cronRaw(r.schedule, r.timeZone) }
  return { description: r.oneOff ? 'one-off' : '' }
}

function research(input: RailInput): RailItem[] {
  const items: RailItem[] = [{ label: 'Research', type: 'label' }]
  for (const r of input.researches ?? []) {
    items.push(
      link(input, {
        label: r.name,
        icon: 'i-lucide-flask-conical',
        to: researchRoute(r.namespace, r.name),
        chip: r.phase === 'Running' ? { color: 'info' } : r.phase === 'Succeeded' ? { color: 'success' } : undefined,
        ...researchSub(r),
      }),
    )
  }
  items.push(link(input, { label: 'All research', icon: 'i-lucide-list', to: '/research', active: input.path === '/research' }))
  return items
}

// railItems: the menu's groups. Collapsed, the pages only: a column of
// identical project icons would not tell the projects apart.
export function railItems(input: RailInput): RailItem[][] {
  const groups = [pages(input)]
  if (input.collapsed) return groups
  groups.push(projects(input))
  if (input.features.research) groups.push(research(input))
  return groups
}

// openSets: the values of the sets that should be open (defaultOpen).
// RailNav adds them to the menu's open list: the items arrive after the menu
// mounts, when Reka's accordion no longer reads defaultOpen.
export function openSets(groups: RailItem[][]): string[] {
  return groups.flat().flatMap((i) => (i.defaultOpen && i.value ? [i.value] : []))
}

// RailNewPlan is the New plan button at the top of the rail (RailNav.vue,
// D758-P2): a UButton, not a menu item, as it is an action, not a page.
export interface RailNewPlan {
  label: string
  icon: string
  to: string
  'aria-label': string
}

// railNewPlan: the New plan button while the plans feature is on, else null.
// The same item serves both widths; collapsed, RailNav shows the icon with
// the label as tooltip and aria-label.
export function railNewPlan(input: Pick<RailInput, 'features'>): RailNewPlan | null {
  if (!input.features.plans) return null
  return { label: 'New plan', icon: 'i-lucide-plus', to: '/plans/new', 'aria-label': 'New plan' }
}

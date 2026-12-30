import type { RouteName } from './routeNames.ts'

// The breadcrumbs of a route (R19, decisions 16 and 17): Overview › project
// › %milestone › #issue, the task page under its issue when it has one, a
// plan as Plans › project › plan, a Renovate merge request as
// Dependencies › project › !N (so a phone, which shows the first and the
// last crumb, leads back to the list), and Research › research › runs › run.
// The last crumb names the current view and has no link; every other one
// links to its level without ?tab=, so it opens that level's default tab,
// but the project crumb of a plan or a merge request, which opens the
// project's tab of the same name. Names come from crumbNames,
// filled by the views from what they loaded; until then a crumb shows the
// IID or the route's label.

interface CrumbLink {
  name: RouteName
  params: Record<string, string>
  // query: only the project crumb of a plan or a merge request (its tab), never the route's query.
  query?: { tab: 'plans' | 'dependencies' }
}

export interface Crumb {
  label: string
  to?: CrumbLink
}

// CrumbNames are the titles the route does not carry. Each one names the
// thing it belongs to, so a name left over from another view never shows.
export interface CrumbNames {
  milestone?: { namespace: string; name: string; iid: number; title: string }
  issue?: { namespace: string; name: string; iid: number; title: string }
  // task: the task's milestone and issue IIDs (an Implement task has both).
  task?: { namespace: string; name: string; task: string; milestone?: number; issue?: number }
  run?: { namespace: string; name: string; id: string; title: string }
  plan?: { namespace: string; name: string; plan: string; title: string }
}

type ParamValue = string | string[] | undefined

export interface CrumbRoute {
  name: RouteName
  params: Record<string, ParamValue>
  // query is the route's; no crumb links to it (the tab stays out).
  query?: Record<string, unknown>
}

const overviewLabel = 'Overview'
const researchLabel = 'Research'

// milestoneLabel is a milestone's title, else %<iid>.
export function milestoneLabel(iid: number, title?: string): string {
  return title || `%${iid}`
}

// issueLabel is an issue's title, else #<iid>.
export function issueLabel(iid: number, title?: string): string {
  return title || `#${iid}`
}

function param(params: Record<string, ParamValue>, key: string): string {
  const v = params[key]
  return (Array.isArray(v) ? v[0] : v) ?? ''
}

function iidOf(s: string): number | undefined {
  return /^[1-9][0-9]*$/.test(s) && Number.isSafeInteger(Number(s)) ? Number(s) : undefined
}

function titleOf(
  entry: { namespace: string; name: string; iid: number; title: string } | undefined,
  namespace: string,
  name: string,
  iid: number,
): string | undefined {
  return entry && entry.namespace === namespace && entry.name === name && entry.iid === iid ? entry.title : undefined
}

// crumbsFor maps a route to its breadcrumbs; every route has at least one.
// problemLabel: "Problem #42" for issue-42, "Milestone problem" for
// issue-0, "Problem" for a row id.
function problemLabel(id: string): string {
  const m = /^issue-(\d+)$/.exec(id)
  if (!m) return 'Problem'
  return Number(m[1]) ? `Problem #${Number(m[1])}` : 'Milestone problem'
}

export function crumbsFor(route: CrumbRoute, names: CrumbNames = {}): Crumb[] {
  const p = route.params
  const namespace = param(p, 'namespace')
  const name = param(p, 'name')
  const overview: Crumb = { label: overviewLabel, to: { name: 'overview', params: {} } }
  const project: Crumb = { label: name, to: { name: 'stream-project', params: { namespace, name } } }
  const milestone = (iid: number): Crumb => ({
    label: milestoneLabel(iid, titleOf(names.milestone, namespace, name, iid)),
    to: { name: 'stream-milestone', params: { namespace, name, iid: String(iid) } },
  })
  const issueCrumb = (iid: number, issue: number): Crumb => ({
    label: issueLabel(issue, titleOf(names.issue, namespace, name, issue)),
    to: { name: 'issue', params: { namespace, name, iid: String(iid), issue: String(issue) } },
  })
  const research: Crumb = { label: researchLabel, to: { name: 'researches', params: {} } }
  const study: Crumb = { label: name, to: { name: 'research', params: { namespace, name } } }
  const runs: Crumb = { label: 'Runs', to: { name: 'research-runs', params: { namespace, name } } }

  let trail: Crumb[]
  switch (route.name) {
    case 'overview':
      trail = [overview]
      break
    case 'map':
      trail = [{ label: 'Map' }]
      break
    case 'inbox':
      trail = [{ label: 'Inbox' }]
      break
    case 'metrics':
      trail = [{ label: 'Metrics' }]
      break
    case 'stream-project':
      trail = [overview, project]
      break
    case 'dependencies':
      trail = [{ label: 'Dependencies' }]
      break
    case 'jobs':
      trail = [{ label: 'Jobs' }]
      break
    case 'lessons':
      trail = [{ label: 'Lessons' }]
      break
    case 'all-plans':
      trail = [{ label: 'Plans' }]
      break
    case 'plan-new':
      trail = [{ label: 'Plans', to: { name: 'all-plans', params: {} } }, { label: 'New plan' }]
      break
    // plans-list only redirects to the project's Plans tab.
    case 'plans-list':
      trail = [overview, project, { label: 'Plans' }]
      break
    case 'plans': {
      const plan = param(p, 'plan')
      const k = names.plan
      const title = k && k.namespace === namespace && k.name === name && k.plan === plan ? k.title : undefined
      const proj: Crumb = { ...project, to: { name: 'stream-project', params: { namespace, name }, query: { tab: 'plans' } } }
      trail = [{ label: 'Plans', to: { name: 'all-plans', params: {} } }, proj, { label: title || plan || 'Plan' }]
      break
    }
    case 'dependency': {
      const proj: Crumb = { ...project, to: { name: 'stream-project', params: { namespace, name }, query: { tab: 'dependencies' } } }
      trail = [{ label: 'Dependencies', to: { name: 'dependencies', params: {} } }, proj, { label: `!${param(p, 'mr')}` }]
      break
    }
    case 'stream-milestone': {
      const iid = iidOf(param(p, 'iid'))
      trail = iid ? [overview, project, milestone(iid)] : [overview, project, { label: param(p, 'iid') || 'Milestone' }]
      break
    }
    case 'problem': {
      // A problem's thread is a pinned card of the milestone's Cockpit.
      const iid = iidOf(param(p, 'iid'))
      trail = iid ? [overview, project, milestone(iid), { label: problemLabel(param(p, 'problem')) }] : [overview, project, { label: 'Problem' }]
      break
    }
    case 'issue': {
      const iid = iidOf(param(p, 'iid'))
      const issue = iidOf(param(p, 'issue'))
      trail =
        iid && issue
          ? [overview, project, milestone(iid), issueCrumb(iid, issue)]
          : [overview, project, { label: param(p, 'issue') || 'Issue' }]
      break
    }
    case 'task': {
      const task = param(p, 'task')
      const t = names.task
      const known = t && t.namespace === namespace && t.name === name && t.task === task ? t : undefined
      // A task with a milestone and an issue sits under its issue page.
      trail =
        known?.milestone && known.issue
          ? [overview, project, milestone(known.milestone), issueCrumb(known.milestone, known.issue), { label: task }]
          : [overview, project, { label: task || 'Task' }]
      break
    }
    case 'researches':
      trail = [research]
      break
    case 'research-new':
      trail = [research, { label: 'New research' }]
      break
    case 'research':
      trail = [research, study]
      break
    case 'research-runs':
      trail = [research, study, runs]
      break
    case 'research-run': {
      const id = param(p, 'id')
      const r = names.run
      const title = r && r.namespace === namespace && r.name === name && r.id === id ? r.title : undefined
      trail = [research, study, runs, { label: title || id.slice(0, 8) || 'Run' }]
      break
    }
    case 'not-found':
      trail = [{ label: 'Not found' }]
      break
  }
  // The last crumb is the current view: no link.
  const last = trail[trail.length - 1]!
  return [...trail.slice(0, -1), { label: last.label }]
}

// The top-level routes (decision 5, D626-P1): the sidebar's first level and
// Not found. Their header names the page, so they show no breadcrumb; every
// route below them does.
export const topLevelRoutes: ReadonlySet<RouteName> = new Set<RouteName>([
  'overview',
  'map',
  'inbox',
  'metrics',
  'all-plans',
  'dependencies',
  'jobs',
  'lessons',
  'researches',
  'not-found',
])

export function showsBreadcrumb(name: RouteName): boolean {
  return !topLevelRoutes.has(name)
}

// BreadcrumbItem is what UBreadcrumb takes: a link per level, and the last
// item, the current page, without one and active (aria-current="page").
// On phones the trail stays on one line, as the page heights below it
// assume: the middle items and the separators after them are hidden, so
// the first and the last remain.
export interface BreadcrumbItem {
  label: string
  to?: CrumbLink
  active?: true
  ui?: { item: string; separator: string }
}

export const phoneHidden = { item: 'max-tablet:hidden', separator: 'max-tablet:hidden' }

export function breadcrumbItems(crumbs: Crumb[]): BreadcrumbItem[] {
  const last = crumbs.length - 1
  return crumbs.map((c, i) =>
    i === last ? { label: c.label, active: true } : i > 0 ? { label: c.label, to: c.to, ui: phoneHidden } : { label: c.label, to: c.to },
  )
}

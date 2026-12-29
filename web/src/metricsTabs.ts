// The tabs and sections of the Metrics page (docs/contributing/web-ui.md,
// "Metrics page"): which tab a URL opens, the links that keep the filters,
// and the sections with their anchors, for the "On this tab" links and the
// ⌘K palette. Pure: no Vue.
import { costFiltersQuery, type CostFilters } from './costs.ts'
import type { Tab } from './streamTabs.ts'

export type MetricsTab = 'overview' | 'cost' | 'speed' | 'quality'

export const metricsTabs: Tab<MetricsTab>[] = [
  { id: 'overview', label: 'Overview' },
  { id: 'cost', label: 'Cost' },
  { id: 'speed', label: 'Speed' },
  { id: 'quality', label: 'Quality' },
]

// MetricsSection is a section of a tab: id is its heading's id, the anchor.
// words are more words the palette finds it by; a section without them is a
// short form of another one and not in the palette.
export interface MetricsSection {
  id: string
  tab: MetricsTab
  label: string
  words?: string
}

// In the page's order.
export const metricsSections = [
  { id: 'metrics-overview-pace', tab: 'overview', label: 'Time per 100 merged lines' },
  { id: 'metrics-overview-spend', tab: 'overview', label: 'Spend' },
  { id: 'costs-plan-usage', tab: 'overview', label: 'Plan usage', words: 'limit quota subscription 5 hours 7 days' },
  { id: 'costs-budgets', tab: 'overview', label: 'Budgets', words: 'limit milestone spend' },
  { id: 'costs-spend-over-time', tab: 'cost', label: 'Spend over time', words: 'cost money day week' },
  { id: 'costs-where-it-goes', tab: 'cost', label: 'Where it goes', words: 'cost by project kind model engine' },
  { id: 'costs-this-month', tab: 'cost', label: 'This month', words: 'cost month to date last month' },
  { id: 'costs-top', tab: 'cost', label: 'Most expensive', words: 'cost top milestones issues runs' },
  { id: 'costs-tokens', tab: 'cost', label: 'Tokens', words: 'cache read input output metered' },
  { id: 'costs-metrics', tab: 'cost', label: 'Cost per 100 written lines', words: 'model effort experiment arm step session' },
  { id: 'metrics-pace', tab: 'speed', label: 'Time to finish', words: 'time per 100 lines time per milestone duration elapsed agents working' },
  { id: 'metrics-milestones', tab: 'speed', label: 'Latest milestones', words: 'time finished duration lines' },
  { id: 'metrics-flow', tab: 'speed', label: 'Merged issues', words: 'flow wall time agent time review calls fix calls' },
  { id: 'metrics-code', tab: 'speed', label: 'Code', words: 'merged lines written lines production tests docs' },
  { id: 'metrics-pauses', tab: 'speed', label: 'Pauses', words: 'stuck waiting held paused hours' },
  { id: 'metrics-cases', tab: 'quality', label: 'Needed you', words: 'cases stuck questions owner pilot' },
  { id: 'metrics-findings', tab: 'quality', label: 'Review findings', words: 'reviewer severity blocking' },
  { id: 'metrics-versions', tab: 'quality', label: 'Prompt versions', words: 'guide version prompt change' },
  { id: 'costs-context', tab: 'quality', label: 'Context', words: 'base context tools tokens session' },
] as const satisfies readonly MetricsSection[]

export type SectionId = (typeof metricsSections)[number]['id']

export function sectionLabel(id: SectionId): string {
  return metricsSections.find((s) => s.id === id)!.label
}

export function sectionsOf(tab: MetricsTab): MetricsSection[] {
  return metricsSections.filter((s) => s.tab === tab)
}

type Query = Record<string, string | null | undefined | (string | null)[]>

// metricsTab is the tab a URL opens: ?tab=, else the one of the section the
// hash names. A link from before the tabs with a grouping, kind or engine
// opens Cost, the tab these apply to.
export function metricsTab(query: Query, hash = ''): MetricsTab {
  const tab = metricsTabs.find((t) => t.id === query.tab)
  if (tab) return tab.id
  const section = metricsSections.find((s) => `#${s.id}` === hash)
  if (section) return section.tab
  return query.group || query.kind || query.engine ? 'cost' : 'overview'
}

// metricsQuery is the URL query of a tab with the filters, which every tab
// keeps. The plain page is the Overview.
export function metricsQuery(filters: CostFilters, tab: MetricsTab): Record<string, string> {
  const q = costFiltersQuery(filters)
  return metricsTab(q) === tab && tab === 'overview' ? q : { ...q, tab }
}

// tabFilters are the filters that apply to a tab: the grouping, kind and
// engine only on Cost, where they are shown.
export function tabFilters(filters: CostFilters, tab: MetricsTab): CostFilters {
  if (tab === 'cost') return filters
  const { range, from, to, project } = filters
  return { range, from, to, project, group: 'project' }
}

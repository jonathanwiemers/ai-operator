// The parts of the Metrics page (docs/contributing/web-ui.md, "Metrics
// page"): one per request, each set when its own answer is back. A tab loads
// only its own parts, and a part another tab already has for the same
// filters is not loaded again.
import type { ComputedRef, InjectionKey } from 'vue'
import type { CostsParams } from './client.ts'
import type { CostFilters } from './costs.ts'
import type {
  CostsTopView,
  CostsView,
  MetricsCasesView,
  MetricsCodeView,
  MetricsFindingsView,
  MetricsFlowView,
  MetricsPaceView,
  MetricsPausesView,
  MetricsVersionsView,
  MetricsView,
} from './generated/views.ts'
import type { MetricsTab } from './metricsTabs.ts'

export interface PartData {
  costs: CostsView
  top: CostsTopView
  metrics: MetricsView
  versions: MetricsVersionsView
  code: MetricsCodeView
  flow: MetricsFlowView
  pace: MetricsPaceView
  findings: MetricsFindingsView
  cases: MetricsCasesView
  pauses: MetricsPausesView
}
export type PartName = keyof PartData

// Part is one request's place on the page. While it loads again it keeps the
// old data; filters are the ones data was loaded with, key and want the
// parameters of data and of the last request.
export interface Part<T> {
  state: 'loading' | 'shown' | 'failed'
  data: T | null
  filters: CostFilters | null
  key: string
  want: string
  // seq numbers the part's requests; an answer to an older one is dropped.
  seq: number
  error: unknown
}

export type Parts = { [K in PartName]: Part<PartData[K]> }

// partsKey gives the parts, and which of them the open tab shows, to
// MetricsPart.vue.
export const partsKey: InjectionKey<{ parts: Parts; shown: ComputedRef<PartName[]> }> = Symbol('metrics parts')

export type Loaders = { [K in PartName]: (params: CostsParams) => Promise<PartData[K]> }

// tabParts are the parts each tab shows, the first the one the header's date
// line is of.
export const tabParts: Record<MetricsTab, PartName[]> = {
  overview: ['costs', 'pace', 'flow', 'cases'],
  cost: ['costs', 'top', 'metrics'],
  speed: ['pace', 'flow', 'code', 'pauses'],
  quality: ['cases', 'findings', 'flow', 'versions', 'metrics'],
}

const names: PartName[] = ['costs', 'top', 'metrics', 'versions', 'code', 'flow', 'pace', 'findings', 'cases', 'pauses']

export function newParts(): Parts {
  const part = () => ({ state: 'loading', data: null, filters: null, key: '', want: '', seq: 0, error: null })
  return Object.fromEntries(names.map((n) => [n, part()])) as unknown as Parts
}

// pageError is what replaces every part of a tab: the error of /costs where
// the tab has it, else the first part's once all of them failed.
export function pageError(parts: Parts, shown: PartName[]): { error: unknown } | null {
  const failed = (n: PartName) => parts[n].state === 'failed'
  const all = shown.includes('costs') ? failed('costs') : shown.every(failed)
  return all ? { error: parts[shown.includes('costs') ? 'costs' : shown[0]!].error } : null
}

// loadParts sends the requests of the shown parts with params, those of
// filters, and sets each part when its answer is back, whatever the order. A
// part that has or awaits this answer is left alone. A failed part loses
// its old data too. An error that signedOut names changes nothing: the
// sign-in follows.
export async function loadParts(
  parts: Parts,
  shown: PartName[],
  loaders: Loaders,
  params: CostsParams,
  filters: CostFilters,
  signedOut: (e: unknown) => boolean,
): Promise<void> {
  // The page's error replaced every figure, so none counts as an old one.
  const afresh = pageError(parts, shown) !== null
  const want = JSON.stringify(params)
  await Promise.all(
    shown.map(async (name) => {
      const part: Part<unknown> = parts[name]
      if (part.want === want && part.state !== 'failed') return
      const mine = ++part.seq
      Object.assign(part, { state: 'loading', want, error: null })
      if (afresh) part.data = null
      try {
        const data = await loaders[name](params)
        if (mine === part.seq) Object.assign(part, { state: 'shown', data, filters, key: want })
      } catch (error) {
        if (mine === part.seq && !signedOut(error)) Object.assign(part, { state: 'failed', data: null, error })
      }
    }),
  )
}

// dropOld forgets the figures of other filters when a tab opens: another tab
// loaded them, for filters this one may not even show, such as Cost's engine.
// On the same tab they stay, dimmed, until the new ones are there.
export function dropOld(parts: Parts, shown: PartName[], params: CostsParams): void {
  const want = JSON.stringify(params)
  for (const n of shown) if (parts[n].key !== want) parts[n].data = null
}

export function anyLoading(parts: Parts, shown: PartName[]): boolean {
  return shown.some((n) => parts[n].state === 'loading')
}

// isOld: the part still shows figures of older filters while another part of
// the tab shows figures of different ones. Such a part is dimmed; as long
// as all figures belong together none is.
export function isOld(parts: Parts, shown: PartName[], part: Part<unknown>): boolean {
  return part.state === 'loading' && part.data !== null && shown.some((n) => parts[n].data !== null && parts[n].key !== part.key)
}

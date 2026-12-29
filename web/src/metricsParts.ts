// The parts of the Metrics page (docs/contributing/web-ui.md, "Metrics
// page"): one per request, each set when its own answer is back.
import type { CostsParams } from './client.ts'
import type { CostFilters } from './costs.ts'
import type { CostsTopView, CostsView, MetricsCasesView, MetricsCodeView, MetricsFindingsView, MetricsFlowView, MetricsPausesView, MetricsVersionsView, MetricsView } from './generated/views.ts'

interface PartData {
  costs: CostsView
  top: CostsTopView
  metrics: MetricsView
  versions: MetricsVersionsView
  code: MetricsCodeView
  flow: MetricsFlowView
  findings: MetricsFindingsView
  cases: MetricsCasesView
  pauses: MetricsPausesView
}
type PartName = keyof PartData

// Part is one request's place on the page. While it loads again it keeps the
// old data; filters are the ones data was loaded with.
export interface Part<T> {
  state: 'loading' | 'shown' | 'failed'
  data: T | null
  filters: CostFilters | null
}

export type Parts = { [K in PartName]: Part<PartData[K]> }

export interface PartsPage {
  // seq numbers the loads; an answer to an older one is dropped.
  seq: number
  // error is why /costs failed (its state says that it did).
  error: unknown
  parts: Parts
}

const names: PartName[] = ['costs', 'top', 'metrics', 'versions', 'code', 'flow', 'findings', 'cases', 'pauses']

export function newPage(): PartsPage {
  const part = () => ({ state: 'loading', data: null, filters: null })
  return { seq: 0, error: null, parts: Object.fromEntries(names.map((n) => [n, part()])) as unknown as Parts }
}

// loadParts sends every request with params, those of filters, and sets each part when its
// answer is back, whatever the order. A failed part loses its old data too.
// An error that signedOut names changes nothing: the sign-in follows.
export async function loadParts(
  page: PartsPage,
  loaders: { [K in PartName]: (params: CostsParams) => Promise<PartData[K]> },
  params: CostsParams,
  filters: CostFilters,
  signedOut: (e: unknown) => boolean,
): Promise<void> {
  const mine = ++page.seq
  // The page's error replaced every figure, so none counts as an old one.
  const afresh = page.parts.costs.state === 'failed'
  page.error = null
  await Promise.all(
    names.map(async (name) => {
      const part: Part<unknown> = page.parts[name]
      part.state = 'loading'
      if (afresh) part.data = null
      try {
        const data = await loaders[name](params)
        if (mine === page.seq) Object.assign(part, { state: 'shown', data, filters })
      } catch (e) {
        if (mine !== page.seq || signedOut(e)) return
        Object.assign(part, { state: 'failed', data: null })
        if (name === 'costs') page.error = e
      }
    }),
  )
}

export function anyLoading(parts: Parts): boolean {
  return names.some((n) => parts[n].state === 'loading')
}

// isOld: the part still shows figures of older filters while another part
// shows figures of different ones. Such a part is dimmed; as long as all
// figures belong together none is.
export function isOld(parts: Parts, part: Part<unknown>): boolean {
  return part.state === 'loading' && part.data !== null && names.some((n) => parts[n].data !== null && parts[n].filters !== part.filters)
}

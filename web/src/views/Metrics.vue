<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import { alertColor } from '../badgeTone'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UFormField from '@nuxt/ui/components/FormField.vue'
import UInput from '@nuxt/ui/components/Input.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import USelect from '@nuxt/ui/components/Select.vue'
import USelectMenu from '@nuxt/ui/components/SelectMenu.vue'
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, provide, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { session } from '../api'
import {
  ApiError,
  getCosts,
  getCostsMetrics,
  getCostsTop,
  getMetricsCases,
  getMetricsCode,
  getMetricsFindings,
  getMetricsFlow,
  getMetricsPace,
  getMetricsPauses,
  getMetricsVersions,
  LoginRequiredError,
  NotFoundError,
} from '../client'
import {
  costEngines,
  costGroups,
  costKinds,
  costParams,
  breakdownsCsv,
  downloadCsv,
  seriesCsv,
  costRanges,
  parseCostFilters,
  rangeLabels,
  type CostFilters,
} from '../costs'
import { errorMessage } from '../format'
import { activeFilters, filtersLabel } from '../metrics'
import { anyLoading, dropOld, loadParts, newParts, pageError, partsKey, tabParts, type Loaders } from '../metricsParts'
import { inputUi, menuProps, selectProps } from '../metricsSelect'
import { metricsQuery, metricsTab, metricsTabs, sectionsOf, tabFilters, type MetricsTab } from '../metricsTabs'
import { pageHeaderUi } from '../pageHeader'
import { paletteHint, paletteOpen } from '../searchPalette'
import MetricsOverviewTab from '../components/MetricsOverviewTab.vue'
import RouteTabs from '../ui/RouteTabs.vue'
import SwipeTabs from '../ui/SwipeTabs.vue'
import { useBackClose } from '../ui/useBackClose'
import { useSectionLink } from '../useSectionLink'

// The Metrics page (docs/contributing/web-ui.md, "Metrics page"): what the
// projects the viewer may see, and research, cost, how fast they were and how
// often they needed someone, over a range. Four tabs, each loading only its
// own figures. The tab and the filters live in the URL (metricsTabs.ts,
// costs.ts); a change replaces the query and refetches, no reload. Overview
// comes with the page, the other tabs in chunks of their own.
const MetricsCostTab = defineAsyncComponent(() => import('../components/MetricsCostTab.vue'))
const MetricsSpeedTab = defineAsyncComponent(() => import('../components/MetricsSpeedTab.vue'))
const MetricsQualityTab = defineAsyncComponent(() => import('../components/MetricsQualityTab.vue'))

const route = useRoute()
const router = useRouter()

// The browser's zone, never in the URL (decision D362-P3): a shared link
// shows the same range in the viewer's own days.
const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
const filters = computed(() => parseCostFilters(route.query))
const tab = computed(() => metricsTab(route.query, route.hash))
const tabTo = (id: MetricsTab) => ({ name: 'metrics', query: metricsQuery(filters.value, id) })

// Each part is set when its own answer is back (metricsParts.ts).
const parts = reactive(newParts())
const shown = computed(() => tabParts[tab.value])
provide(partsKey, { parts, shown })
const costs = computed(() => (shown.value.includes('costs') ? parts.costs.data : null))
const loading = computed(() => anyLoading(parts, shown.value))
const loaders: Loaders = {
  costs: getCosts,
  top: getCostsTop,
  metrics: getCostsMetrics,
  versions: getMetricsVersions,
  code: getMetricsCode,
  flow: getMetricsFlow,
  pace: getMetricsPace,
  findings: getMetricsFindings,
  cases: getMetricsCases,
  pauses: getMetricsPauses,
}

const error = computed(() => {
  const e = pageError(parts, shown.value)?.error
  if (!e) return ''
  if (e instanceof NotFoundError) {
    return filters.value.project
      ? `There is no project ${filters.value.project} you may see.`
      : 'Metrics need the history database, which is not configured.'
  }
  if (e instanceof ApiError && e.status === 503) return 'The history database is not connected yet.'
  return errorMessage(e)
})

watch(
  () => [tab.value, JSON.stringify(filters.value)],
  ([opened], before) => {
    const f = tabFilters(filters.value, tab.value)
    const params = costParams(f, tz)
    if (opened !== before?.[0]) dropOld(parts, shown.value, params)
    void loadParts(parts, shown.value, loaders, params, f, (e) => e instanceof LoginRequiredError)
  },
  { immediate: true },
)

function setFilters(patch: Partial<CostFilters>) {
  void router.replace({ query: metricsQuery({ ...filters.value, ...patch }, tab.value) })
}

// The links under the tabs, and a link to a section from elsewhere, scroll
// to it. The tab's chunk may come after its figures, so its mount counts too.
const mounts = ref(0)
useSectionLink(
  () => [mounts.value, shown.value.map((n) => parts[n].state).join()].join(),
  () => loading.value,
)
const sectionLinks = computed(() => sectionsOf(tab.value).map((s) => ({ ...s, to: { ...tabTo(tab.value), hash: `#${s.id}` } })))

// Selects take no empty value: "all" stands for no filter.
const all = 'all'
const rangeItems = [...costRanges, 'custom' as const].map((r) => ({ value: r, label: rangeLabels[r] }))
const groupItems = costGroups.map((g) => ({ value: g, label: g }))
const kindItems = [{ value: all, label: 'All kinds' }, ...costKinds.map((k) => ({ value: k, label: k }))]
const engineItems = [{ value: all, label: 'All engines' }, ...costEngines.map((e) => ({ value: e, label: e }))]
// The viewer's projects are the rail's list; until it is there only the URL's.
const projectItems = computed(() => {
  const refs = new Set(session.projects?.map((p) => `${p.namespace}/${p.name}`).sort())
  if (filters.value.project) refs.add(filters.value.project)
  return [{ value: all, label: 'All projects' }, ...[...refs].map((p) => ({ value: p, label: p }))]
})

function onRange(v: string) {
  if (v === 'custom') {
    // Custom starts from the range shown.
    const from = dates.value?.from ?? filters.value.from
    const to = dates.value?.to ?? filters.value.to
    if (from && to) setFilters({ range: 'custom', from, to })
    return
  }
  setFilters({ range: v as CostFilters['range'], from: undefined, to: undefined })
}

function onDate(which: 'from' | 'to', v: string | number) {
  const next = { ...filters.value, [which]: String(v) }
  if (next.from && next.to && next.from <= next.to) setFilters({ range: 'custom', from: next.from, to: next.to })
}

// The project and the range apply to every tab and sit in the header. The
// grouping, kind and engine apply to the Cost tab only: one wrapping row
// there from 760 px, below it a sheet from the bottom behind "Filters (n)".
type ValueKey = 'project' | 'kind' | 'engine'
function onFilter(key: ValueKey, v: string) {
  setFilters({ [key]: v === all ? undefined : v })
}
const valueFilters: { key: 'kind' | 'engine'; label: string; items: { value: string; label: string }[] }[] = [
  { key: 'kind', label: 'Kind', items: kindItems },
  { key: 'engine', label: 'Engine', items: engineItems },
]
const filterCount = computed(() => activeFilters(filters.value))

// The sheet is loaded on phones only, where the Filters button is. Back
// closes it (useBackClose); it goes when the window widens.
const USlideover = defineAsyncComponent(() => import('@nuxt/ui/components/Slideover.vue'))
const phoneQuery = window.matchMedia('(max-width: 759.98px)')
const phone = ref(phoneQuery.matches)
const sheetOpen = ref(false)
useBackClose(sheetOpen, { keepOnQuery: true })
function onWidth() {
  phone.value = phoneQuery.matches
  if (!phoneQuery.matches) sheetOpen.value = false
}
onMounted(() => phoneQuery.addEventListener('change', onWidth))
onBeforeUnmount(() => phoneQuery.removeEventListener('change', onWidth))

// Download CSV (R16): built here from the response, no request.
// It is the header's secondary action (decision 4), a menu of the two files.
const csvMenu = ref<HTMLDetailsElement | null>(null)
function download(what: 'series' | 'breakdowns') {
  const d = costs.value
  if (!d) return
  if (what === 'series') downloadCsv(`costs-series-${d.from}-${d.to}.csv`, seriesCsv(d))
  else downloadCsv(`costs-breakdowns-${d.from}-${d.to}.csv`, breakdownsCsv(d))
  if (csvMenu.value) csvMenu.value.open = false
}
// The meta line: the range of the figures shown, and Loading… until every
// part has its answer. reserve is the text that is not there now: it is laid
// out invisibly after the line, so the line wraps the same at any width and
// with any zone's name, and the page below does not move when it comes or
// goes.
const dates = computed(() => {
  for (const n of shown.value) {
    const d = parts[n].data
    if (d && 'from' in d) return d
  }
  return null
})
const rangeLine = computed(() => {
  const d = dates.value
  if (!d) return { text: 'Loading…', reserve: ` · 0000-00-00 to 0000-00-00, ${tz}` }
  const range = `${d.from} to ${d.to}, ${d.tz}`
  return loading.value ? { text: `${range} · Loading…`, reserve: '' } : { text: range, reserve: ' · Loading…' }
})

const fieldUI = { label: 'font-semibold text-meta' }
</script>

<template>
  <div class="page">
    <UPageHeader title="Metrics" :ui="pageHeaderUi">
      <template v-if="!error" #description>
        <span :data-reserve="rangeLine.reserve" class="after:invisible after:content-[attr(data-reserve)]">{{ rangeLine.text }}</span>
      </template>
      <template #links>
        <!-- On phones the header of the app has the search. -->
        <UTooltip :text="paletteHint">
          <UButton
            color="neutral"
            variant="outline"
            icon="i-lucide-search"
            label="Find a figure"
            class="max-tablet:hidden"
            data-find-figure
            @click="paletteOpen = true"
          />
        </UTooltip>
        <USelectMenu
          :model-value="filters.project ?? all"
          :items="projectItems"
          v-bind="menuProps"
          class="max-tablet:flex-[1_1_9rem]"
          aria-label="Project"
          data-filter="project"
          @update:model-value="onFilter('project', $event)"
        />
        <USelect
          :model-value="filters.range"
          :items="rangeItems"
          v-bind="selectProps"
          class="max-tablet:flex-[1_1_9rem]"
          aria-label="Range"
          data-filter="range"
          @update:model-value="onRange"
        />
        <!-- A <details> menu, not UDropdownMenu: that adds 16 kB gzipped to
             this route, past its bundle budget. -->
        <details v-if="costs && costs.totals.calls > 0" ref="csvMenu" class="relative" data-costs-csv>
          <summary class="card flex min-h-11 cursor-pointer list-none items-center px-3 text-sm font-semibold tablet:min-h-0 tablet:py-1.5">Download CSV</summary>
          <div class="card absolute end-0 z-10 mt-1 flex w-52 flex-col gap-1 p-2">
            <UButton color="neutral" variant="ghost" label="Series" data-csv="series" @click="download('series')" />
            <UButton color="neutral" variant="ghost" label="Breakdowns" data-csv="breakdowns" @click="download('breakdowns')" />
          </div>
        </details>
      </template>
    </UPageHeader>

    <RouteTabs :tabs="metricsTabs" :active="tab" :to="tabTo" label="Metrics" />

    <SwipeTabs :tabs="metricsTabs" :active="tab" :to="tabTo">
      <div class="flex flex-wrap items-end justify-between gap-x-6 gap-y-3 py-3">
        <nav aria-label="On this tab" class="flex min-w-0 flex-wrap gap-x-4" data-section-links>
          <RouterLink v-for="s in sectionLinks" :key="s.id" :to="s.to" class="inline-flex min-h-11 items-center text-meta tablet:min-h-0">{{ s.label }}</RouterLink>
        </nav>
        <form
          v-if="tab === 'cost' || filters.range === 'custom'"
          class="flex flex-col gap-3 max-tablet:w-full tablet:flex-row tablet:flex-wrap tablet:items-end"
          aria-label="Filters"
          data-costs-filters
          @submit.prevent
        >
          <template v-if="filters.range === 'custom'">
            <UFormField label="From" name="from" :ui="fieldUI">
              <UInput
                type="date"
                :model-value="filters.from"
                :min="parts.costs.data?.earliest"
                class="w-full tablet:w-auto"
                :ui="inputUi"
                @update:model-value="onDate('from', $event)"
              />
            </UFormField>
            <UFormField label="To" name="to" :ui="fieldUI">
              <UInput type="date" :model-value="filters.to" class="w-full tablet:w-auto" :ui="inputUi" @update:model-value="onDate('to', $event)" />
            </UFormField>
          </template>
          <template v-if="tab === 'cost'">
            <UButton
              v-if="phone"
              :label="filtersLabel(filterCount)"
              color="neutral"
              variant="outline"
              class="min-h-11 self-start"
              aria-haspopup="dialog"
              data-filters-open
              @click="sheetOpen = true"
            />
            <template v-else>
              <UFormField label="Group by" name="group" :ui="fieldUI">
                <USelect
                  :model-value="filters.group"
                  :items="groupItems"
                  data-filter="group"
                  v-bind="selectProps"
                  @update:model-value="setFilters({ group: $event as CostFilters['group'] })"
                />
              </UFormField>
              <UFormField v-for="f in valueFilters" :key="f.key" :label="f.label" :name="f.key" :ui="fieldUI">
                <USelectMenu
                  :model-value="filters[f.key] ?? all"
                  :items="f.items"
                  v-bind="menuProps"
                  :data-filter="f.key"
                  @update:model-value="onFilter(f.key, $event)"
                />
              </UFormField>
            </template>
          </template>
        </form>
      </div>

      <UAlert v-if="error" data-costs-error :color="alertColor('danger')" variant="subtle" class="mt-3 [overflow-wrap:anywhere]" :description="error" />
      <UEmpty
        v-else-if="costs?.totals.calls === 0"
        icon="i-lucide-receipt"
        title="No calls"
        description="No agent call of the projects you may see falls into this range and these filters."
        data-costs-empty
      />
      <MetricsOverviewTab v-else-if="tab === 'overview'" :filters="filters" />
      <MetricsCostTab v-else-if="tab === 'cost'" :costs="costs" :tz="tz" @vue:mounted="mounts++" />
      <MetricsSpeedTab v-else-if="tab === 'speed'" @vue:mounted="mounts++" />
      <MetricsQualityTab v-else @vue:mounted="mounts++" />
    </SwipeTabs>

    <!-- Below 760 px: the Cost tab's grouping and filters in a sheet from
         the bottom (docs/contributing/web-ui.md, "Sheets"). -->
    <USlideover
      v-if="phone && tab === 'cost'"
      v-model:open="sheetOpen"
      side="bottom"
      title="Filters"
      description="Group and filter the costs"
      close-icon="i-lucide-x"
      :ui="{
        content: 'pb-[env(safe-area-inset-bottom)]',
        header: 'min-h-0 gap-2 py-1 ps-4 pe-1 sm:ps-4 sm:pe-1',
        title: 'text-base font-bold',
        description: 'sr-only',
        close: 'static ms-auto',
        body: 'flex flex-col gap-3',
      }"
    >
      <template #body>
        <div class="flex flex-col gap-3" data-filters-sheet>
          <UFormField label="Group by" name="group" :ui="fieldUI">
            <USelect
              :model-value="filters.group"
              :items="groupItems"
              data-filter="group"
              v-bind="selectProps"
              @update:model-value="setFilters({ group: $event as CostFilters['group'] })"
            />
          </UFormField>
          <UFormField v-for="f in valueFilters" :key="f.key" :label="f.label" :name="f.key" :ui="fieldUI">
            <USelectMenu
              :model-value="filters[f.key] ?? all"
              :items="f.items"
              v-bind="menuProps"
              :data-filter="f.key"
              @update:model-value="onFilter(f.key, $event)"
            />
          </UFormField>
        </div>
      </template>
    </USlideover>
  </div>
</template>

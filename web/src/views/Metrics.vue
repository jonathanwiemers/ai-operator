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
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { session } from '../api'
import { ApiError, getCosts, getCostsMetrics, getCostsTop, getMetricsCases, getMetricsCode, getMetricsFindings, getMetricsFlow, getMetricsPauses, getMetricsVersions, LoginRequiredError, NotFoundError } from '../client'
import {
  changeLabel,
  costChange,
  costEngines,
  costFiltersQuery,
  costGroups,
  costKinds,
  costParams,
  breakdownsCsv,
  downloadCsv,
  seriesCsv,
  costRanges,
  monthToDate,
  parseCostFilters,
  rangeLabels,
  type CostFilters,
} from '../costs'
import { chartSummary, cumulativeMonth, monthSummary, stackedChart, thisMonth, tokensChart, tokensSummary } from '../chartData'
import { cost, dateLabel, errorMessage, plural, tokenCount } from '../format'
import { activeFilters, filtersLabel } from '../metrics'
import { anyLoading, loadParts, newPage } from '../metricsParts'
import { pageHeaderUi } from '../pageHeader'
import { basisNote, basisTitle, shareLabel, spendTokens, spendUSD, tokenBreakdown, unmeteredNote } from '../spend'
import BudgetsSection from '../components/BudgetsSection.vue'
import MetricsBreakdown from '../components/MetricsBreakdown.vue'
import MetricsCases from '../components/MetricsCases.vue'
import MetricsCode from '../components/MetricsCode.vue'
import MetricsContext from '../components/MetricsContext.vue'
import MetricsFindings from '../components/MetricsFindings.vue'
import MetricsFlow from '../components/MetricsFlow.vue'
import MetricsPart from '../components/MetricsPart.vue'
import MetricsPauses from '../components/MetricsPauses.vue'
import MetricsVersions from '../components/MetricsVersions.vue'
import MostExpensive from '../components/MostExpensive.vue'
import PlanUsage from '../components/PlanUsage.vue'
import StatTile from '../components/StatTile.vue'
import WhereItGoes from '../components/WhereItGoes.vue'
import ChartLegend from '../ui/charts/ChartLegend.vue'
import ChartTable from '../ui/charts/ChartTable.vue'
import LineCompare from '../ui/charts/LineCompare.vue'
import StackedBars from '../ui/charts/StackedBars.vue'
import { useBackClose } from '../ui/useBackClose'

// The Costs page (docs/contributing/web-ui.md, "Metrics page"): what the projects the viewer
// may see, and research, cost over a range. The filters live in the URL
// (src/costs.ts); a change replaces the query and refetches, no reload.
// The KPI row, then the charts (src/ui/charts, Chart.js in this chunk only).
const route = useRoute()
const router = useRouter()

// The browser's zone, never in the URL (decision D362-P3): a shared link
// shows the same range in the viewer's own days.
const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
const filters = computed(() => parseCostFilters(route.query))

// Each part is set when its own answer is back (metricsParts.ts). /costs
// decides the page: its error or "No calls" replaces every part.
const page = reactive(newPage())
const parts = page.parts
const data = computed(() => parts.costs.data)
const loading = computed(() => anyLoading(parts))
const loaders = {
  costs: getCosts,
  top: getCostsTop,
  metrics: getCostsMetrics,
  versions: getMetricsVersions,
  code: getMetricsCode,
  flow: getMetricsFlow,
  findings: getMetricsFindings,
  cases: getMetricsCases,
  pauses: getMetricsPauses,
}

const error = computed(() => {
  if (parts.costs.state !== 'failed') return ''
  const e = page.error
  if (e instanceof NotFoundError) {
    return filters.value.project
      ? `There is no project ${filters.value.project} you may see.`
      : 'Costs need the history database, which is not configured.'
  }
  if (e instanceof ApiError && e.status === 503) return 'The history database is not connected yet.'
  return errorMessage(e)
})

watch(
  () => JSON.stringify(filters.value),
  () => void loadParts(page, loaders, costParams(filters.value, tz), filters.value, (e) => e instanceof LoginRequiredError),
  { immediate: true },
)

function setFilters(patch: Partial<CostFilters>) {
  void router.replace({ query: costFiltersQuery({ ...filters.value, ...patch }) })
}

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
    const from = data.value?.from ?? filters.value.from
    const to = data.value?.to ?? filters.value.to
    if (from && to) setFilters({ range: 'custom', from, to })
    return
  }
  setFilters({ range: v as CostFilters['range'], from: undefined, to: undefined })
}

function onDate(which: 'from' | 'to', v: string | number) {
  const next = { ...filters.value, [which]: String(v) }
  if (next.from && next.to && next.from <= next.to) setFilters({ range: 'custom', from: next.from, to: next.to })
}

type ValueKey = 'project' | 'kind' | 'engine'
function onFilter(key: ValueKey, v: string) {
  setFilters({ [key]: v === all ? undefined : v })
}

// The value filters (decision 8): searchable single-select menus with an
// All item (D630-P1), in one wrapping row from 760 px and in a sheet from
// the bottom behind "Filters (n)" below. The range stays a select beside
// the header actions (D630-P2); the grouping goes with the value filters.
const valueFilters = computed(() => [
  { key: 'project' as ValueKey, label: 'Project', items: projectItems.value },
  { key: 'kind' as ValueKey, label: 'Kind', items: kindItems },
  { key: 'engine' as ValueKey, label: 'Engine', items: engineItems },
])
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

const change = computed(() => (data.value ? changeLabel(costChange(data.value.totals, data.value.previous)) : ''))
const month = computed(() => (data.value ? monthToDate(data.value.month) : null))
const monthChange = computed(() => changeLabel(month.value?.change ?? null))

// Spend over time (R9): known cost per bucket, stacked by the chosen group,
// top six plus Other.
const spendChart = computed(() => (data.value ? stackedChart(data.value.buckets, data.value.bucket, data.value.series, 'cost') : null))
const spendTitle = computed(() => (data.value ? `Known cost per ${data.value.bucket} by ${data.value.group}` : ''))
const spendSummary = computed(() => (spendChart.value ? chartSummary(spendTitle.value, spendChart.value) : ''))

// This month (R10): cumulative known cost to today, last month dashed over
// its own days, by day of month; independent of the range.
const monthChart = computed(() => (data.value ? cumulativeMonth(data.value.month, thisMonth(data.value.month, new Date(), tz)) : null))

// Tokens (R12): metered tokens per bucket by type, the cache-read share as a
// line. Calls not metered are named, not drawn as 0-token bars.
const tokens = computed(() => (data.value ? tokensChart(data.value.buckets, data.value.bucket, data.value.series) : null))

// Download CSV (R16): built here from the response, no request.
// It is the header's secondary action (decision 4), a menu of the two files.
const csvMenu = ref<HTMLDetailsElement | null>(null)
function download(what: 'series' | 'breakdowns') {
  const d = data.value
  if (!d) return
  if (what === 'series') downloadCsv(`costs-series-${d.from}-${d.to}.csv`, seriesCsv(d))
  else downloadCsv(`costs-breakdowns-${d.from}-${d.to}.csv`, breakdownsCsv(d))
  if (csvMenu.value) csvMenu.value.open = false
}
// The meta line: the range of the costs shown, and Loading… until every part
// has its answer. reserve is the text that is not there now: it is laid out
// invisibly after the line, so the line wraps the same at any width and with
// any zone's name, and the page below does not move when it comes or goes.
const rangeLine = computed(() => {
  const d = data.value
  if (!d) return { text: 'Loading…', reserve: ` · 0000-00-00 to 0000-00-00, ${tz}` }
  const range = `${d.from} to ${d.to}, ${d.tz}`
  return loading.value ? { text: `${range} · Loading…`, reserve: '' } : { text: range, reserve: ' · Loading…' }
})

const fieldUI = { label: 'font-semibold text-meta' }
const control = 'text-base/5 tablet:text-sm/5'
const selectProps = {
  trailingIcon: 'i-lucide-chevron-down',
  selectedIcon: 'i-lucide-check',
  class: 'min-h-11 w-full tablet:min-h-0 tablet:w-auto tablet:min-w-36',
  ui: { base: control, item: 'min-h-11 tablet:min-h-0' },
} as const
const menuProps = {
  ...selectProps,
  valueKey: 'value',
  searchInput: { placeholder: 'Search…', ui: { base: control } },
} as const
</script>

<template>
  <div class="page">
    <UPageHeader title="Metrics" :ui="pageHeaderUi">
      <template v-if="!error" #description>
        <span :data-reserve="rangeLine.reserve" class="after:invisible after:content-[attr(data-reserve)]">{{ rangeLine.text }}</span>
      </template>
      <template #links>
        <USelect
          :model-value="filters.range"
          :items="rangeItems"
          v-bind="selectProps"
          class="min-h-11 min-w-36 tablet:min-h-0"
          aria-label="Range"
          data-filter="range"
          @update:model-value="onRange"
        />
        <!-- A <details> menu, not UDropdownMenu: that adds 16 kB gzipped to
             this route, past its bundle budget. -->
        <details v-if="data && data.totals.calls > 0" ref="csvMenu" class="relative" data-costs-csv>
          <summary class="card flex min-h-11 cursor-pointer list-none items-center px-3 text-sm font-semibold tablet:min-h-0 tablet:py-1.5">Download CSV</summary>
          <div class="card absolute end-0 z-10 mt-1 flex w-52 flex-col gap-1 p-2">
            <UButton color="neutral" variant="ghost" label="Series" data-csv="series" @click="download('series')" />
            <UButton color="neutral" variant="ghost" label="Breakdowns" data-csv="breakdowns" @click="download('breakdowns')" />
          </div>
        </details>
      </template>
    </UPageHeader>

    <form class="mb-4 flex flex-col gap-3 tablet:flex-row tablet:flex-wrap tablet:items-end" aria-label="Filters" data-costs-filters @submit.prevent>
      <template v-if="filters.range === 'custom'">
        <UFormField label="From" name="from" :ui="fieldUI">
          <UInput
            type="date"
            :model-value="filters.from"
            :min="data?.earliest"
            class="w-full tablet:w-auto"
            :ui="{ base: control }"
            @update:model-value="onDate('from', $event)"
          />
        </UFormField>
        <UFormField label="To" name="to" :ui="fieldUI">
          <UInput type="date" :model-value="filters.to" class="w-full tablet:w-auto" :ui="{ base: control }" @update:model-value="onDate('to', $event)" />
        </UFormField>
      </template>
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
    </form>

    <!-- Below 760 px: the grouping and the value filters in a sheet from the
         bottom (docs/contributing/web-ui.md, "Sheets"). -->
    <USlideover
      v-if="phone"
      v-model:open="sheetOpen"
      side="bottom"
      title="Filters"
      description="Group and filter the metrics"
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

    <UAlert v-if="error" data-costs-error :color="alertColor('danger')" variant="subtle" class="mt-3 [overflow-wrap:anywhere]" :description="error" />
    <UEmpty
      v-else-if="data?.totals.calls === 0"
      icon="i-lucide-receipt"
      title="No calls"
      description="No agent call of the projects you may see falls into this range and these filters."
      data-costs-empty
    />
    <template v-else>
      <MetricsPart
        v-slot="{ data: costs, data: { totals }, filters: of }"
        :parts="parts"
        :part="parts.costs"
        tiles
        :sections="[
          ['Spend over time', 'h-88 tablet:h-96'],
          ['This month', 'h-88 tablet:h-96'],
          ['Where it goes', 'h-96'],
          ['Tokens', 'h-96 tablet:h-104'],
        ]"
      >
        <!-- As many tiles as fit, six in one row on desktop. -->
        <div class="stat-tiles desktop:grid-cols-6" data-costs-kpis>
          <StatTile label="Known cost" :sub="change ? `${change} vs the period before` : 'no previous cost to compare'" data-kpi="cost">
            <span :class="{ italic: !totals.costKnown }">{{ spendUSD(totals) }}</span>
          </StatTile>
          <StatTile
            v-if="month"
            label="Month to date"
            :sub="`${month.previous.costKnown ? cost(month.previous.costUSD) : 'n/a'} the same days last month${monthChange ? ` (${monthChange})` : ''}`"
            data-kpi="month"
          >
            <span :class="{ italic: !month.current.costKnown }">{{ month.current.costKnown ? cost(month.current.costUSD) : 'n/a' }}</span>
          </StatTile>
          <StatTile label="Calls" :value="totals.calls" :sub="totals.subagentCalls ? `${totals.subagentCalls} subagent` : undefined" data-kpi="calls" />
          <StatTile
            label="Metered tokens"
            :value="tokenCount(spendTokens(totals))"
            :sub="`${tokenCount(totals.inputTokens)} in · ${tokenCount(totals.outputTokens)} out`"
            :title="tokenBreakdown(totals)"
            data-kpi="tokens"
          />
          <StatTile
            label="Cache-read share"
            :value="shareLabel(costs.cacheReadShare)"
            :sub="costs.previous.calls ? `${shareLabel(costs.previousCacheReadShare)} the period before` : undefined"
            title="Cache reads of all input tokens (input, cache read and cache write)"
            data-kpi="cache"
          />
          <StatTile
            label="Unknown cost"
            :value="`${totals.unknownCalls} ${plural(totals.unknownCalls, 'call')}`"
            title="Calls without a reported or estimated cost are not in the sum"
            data-kpi="unknown"
          >
            <template v-if="unmeteredNote(totals)" #sub>
              <span title="Calls that report neither a cost nor tokens (cursor's model auto)">{{ unmeteredNote(totals) }}</span>
            </template>
          </StatTile>
        </div>
        <p v-if="costs.researchSince" class="faint mt-2" data-costs-research>
          Research counted since {{ dateLabel(costs.researchSince) }}
        </p>

        <section v-if="spendChart" class="section" aria-labelledby="costs-spend-over-time" data-chart="spend">
          <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <h2 id="costs-spend-over-time">Spend over time</h2>
            <span class="faint">{{ spendTitle }}</span>
          </div>
          <div class="card flex min-w-0 flex-col gap-3 p-3 tablet:p-4">
            <StackedBars :chart="spendChart" :summary="spendSummary" />
            <ChartLegend :chart="spendChart" />
            <ChartTable :chart="spendChart" :label="`${spendTitle}, as a table`" />
          </div>
        </section>

        <section v-if="monthChart" class="section" aria-labelledby="costs-this-month" data-chart="month">
          <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <h2 id="costs-this-month">This month</h2>
            <span class="faint">Known cost to date, against last month by day of month</span>
          </div>
          <div class="card flex min-w-0 flex-col gap-3 p-3 tablet:p-4">
            <LineCompare :chart="monthChart" :summary="monthSummary(monthChart)" title="Day " />
            <ChartLegend :chart="monthChart" />
            <ChartTable
              :chart="monthChart"
              :sum="false"
              row-label="Day"
              label="Cumulative known cost by day of month, this month and last month, as a table"
            />
          </div>
        </section>
        <WhereItGoes :data="costs" :filters="of" />

        <section v-if="tokens" class="section" aria-labelledby="costs-tokens" data-chart="tokens">
          <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <h2 id="costs-tokens">Tokens</h2>
            <span class="faint">Metered tokens per {{ costs.bucket }}, the line is the cache-read share</span>
          </div>
          <div class="card flex min-w-0 flex-col gap-3 p-3 tablet:p-4">
            <p v-if="basisNote(totals)" class="faint m-0" :title="basisTitle" data-costs-basis>{{ basisNote(totals) }}</p>
            <p v-if="unmeteredNote(totals)" class="faint m-0" data-costs-unmetered>
              {{ unmeteredNote(totals) }}: no tokens to draw, so no bars for them.
            </p>
            <StackedBars :chart="tokens.bars" :line="tokens.line" :summary="tokensSummary(tokens)" unit="tokens" />
            <ChartLegend :chart="tokens.view" unit="tokens" />
            <ChartTable :chart="tokens.view" unit="tokens" label="Metered tokens per bucket by type and the cache-read share, as a table" />
          </div>
        </section>
      </MetricsPart>

      <MetricsPart v-slot="{ data: top }" :parts="parts" :part="parts.top" :sections="[['Most expensive', 'h-96']]">
        <MostExpensive :top="top" />
      </MetricsPart>
      <MetricsPart
        v-slot="{ data: metrics, filtered }"
        :parts="parts"
        :part="parts.metrics"
        :sections="[['Cost per 100 written lines', 'h-96'], ['Context', 'h-72']]"
      >
        <MetricsBreakdown :metrics="metrics" :filtered="filtered" />
        <MetricsContext :context="metrics.context" />
      </MetricsPart>
      <MetricsPart v-slot="{ data: versions, filtered, project }" :parts="parts" :part="parts.versions" :sections="[['Prompt versions', 'h-96']]">
        <MetricsVersions :versions="versions" :filtered="filtered" :project="project" />
      </MetricsPart>
      <MetricsPart v-slot="{ data: costs }" :parts="parts" :part="parts.costs" :sections="[['Plan usage', 'h-24'], ['Budgets', 'h-40']]">
        <PlanUsage :usage="costs.planUsage" />
        <BudgetsSection :budgets="costs.budgets" />
      </MetricsPart>
      <MetricsPart v-slot="{ data: code, filtered, project }" :parts="parts" :part="parts.code" :sections="[['Code', 'h-120']]">
        <MetricsCode :code="code" :filtered="filtered" :project="project" />
      </MetricsPart>
      <MetricsPart v-slot="{ data: flow, filtered }" :parts="parts" :part="parts.flow" :sections="[['Flow', 'h-120']]">
        <MetricsFlow :flow="flow" :filtered="filtered" />
      </MetricsPart>
      <MetricsPart v-slot="{ data: findings, filtered, project }" :parts="parts" :part="parts.findings" :sections="[['Review findings', 'h-72']]">
        <MetricsFindings :findings="findings" :filtered="filtered" :project="project" />
      </MetricsPart>
      <MetricsPart v-slot="{ data: cases, filtered }" :parts="parts" :part="parts.cases" :sections="[['Needed you', 'h-120']]">
        <MetricsCases :cases="cases" :filtered="filtered" />
      </MetricsPart>
      <MetricsPart v-slot="{ data: pauses, filtered, project }" :parts="parts" :part="parts.pauses" :sections="[['Pauses', 'h-160']]">
        <MetricsPauses :pauses="pauses" :filtered="filtered" :project="project" />
      </MetricsPart>
    </template>
  </div>
</template>

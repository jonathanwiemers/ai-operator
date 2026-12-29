<script setup lang="ts">
// The Metrics page's Cost tab (docs/contributing/web-ui.md, "Metrics page"):
// what the agents cost over the range, in the grouping and with the kind and
// engine filters, which apply only here.
import { computed } from 'vue'
import { cumulativeMonth, monthSummary, thisMonth, tokensChart, tokensSummary } from '../chartData'
import { basisNote, basisTitle, unmeteredNote } from '../spend'
import type { CostsView } from '../generated/views'
import ChartLegend from '../ui/charts/ChartLegend.vue'
import ChartTable from '../ui/charts/ChartTable.vue'
import LineCompare from '../ui/charts/LineCompare.vue'
import StackedBars from '../ui/charts/StackedBars.vue'
import CostsKpis from './CostsKpis.vue'
import MetricsBreakdown from './MetricsBreakdown.vue'
import MetricsPart from './MetricsPart.vue'
import MostExpensive from './MostExpensive.vue'
import SpendChart from './SpendChart.vue'
import WhereItGoes from './WhereItGoes.vue'

const props = defineProps<{ costs: CostsView | null; tz: string }>()

// Cumulative known cost to today, last month dashed over its own days, by
// day of month; independent of the range.
const monthChart = computed(() => (props.costs ? cumulativeMonth(props.costs.month, thisMonth(props.costs.month, new Date(), props.tz)) : null))

// Metered tokens per bucket by type, the cache-read share as a line. Calls
// not metered are named, not drawn as 0-token bars.
const tokens = computed(() => (props.costs ? tokensChart(props.costs.buckets, props.costs.bucket, props.costs.series) : null))
</script>

<template>
  <div>
    <MetricsPart
      v-slot="{ data, filters }"
      part="costs"
      :tiles="6"
      :sections="[
        ['costs-spend-over-time', 'h-88 tablet:h-96'],
        ['costs-where-it-goes', 'h-96'],
        ['costs-this-month', 'h-88 tablet:h-96'],
      ]"
    >
      <CostsKpis :costs="data" />
      <SpendChart :costs="data" />
      <div class="grid min-w-0 desktop:grid-cols-2 desktop:gap-x-4">
        <WhereItGoes :data="data" :filters="filters" />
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
      </div>
    </MetricsPart>
    <MetricsPart v-slot="{ data }" part="top" :sections="[['costs-top', 'h-72']]"><MostExpensive :top="data" /></MetricsPart>
    <MetricsPart v-slot="{ data: { bucket, totals } }" part="costs" :sections="[['costs-tokens', 'h-96 tablet:h-104']]">
      <section v-if="tokens" class="section" aria-labelledby="costs-tokens" data-chart="tokens">
        <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
          <h2 id="costs-tokens">Tokens</h2>
          <span class="faint">Metered tokens per {{ bucket }}, the line is the cache-read share</span>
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
    <MetricsPart v-slot="{ data, filtered }" part="metrics" :sections="[['costs-metrics', 'h-72']]">
      <MetricsBreakdown :metrics="data" :filtered="filtered" />
    </MetricsPart>
  </div>
</template>

<script setup lang="ts">
// Spend over time (docs/contributing/web-ui.md, "Metrics page"): the known
// cost per bucket, stacked by the chosen group, top six plus Other. The Cost
// tab groups it by the filter, the Overview by project.
import { computed } from 'vue'
import { chartSummary, stackedChart } from '../chartData'
import type { CostsView } from '../generated/views'
import { sectionLabel } from '../metricsTabs'
import ChartLegend from '../ui/charts/ChartLegend.vue'
import ChartTable from '../ui/charts/ChartTable.vue'
import StackedBars from '../ui/charts/StackedBars.vue'

const props = defineProps<{ costs: CostsView; short?: boolean }>()

const id = computed(() => (props.short ? 'metrics-overview-spend' : 'costs-spend-over-time'))
const chart = computed(() => stackedChart(props.costs.buckets, props.costs.bucket, props.costs.series, 'cost'))
const title = computed(() => `Known cost per ${props.costs.bucket} by ${props.costs.group}`)
</script>

<template>
  <section class="section" :aria-labelledby="id" data-chart="spend">
    <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h2 :id="id">{{ sectionLabel(id) }}</h2>
      <span class="faint">{{ title }}</span>
      <slot />
    </div>
    <div class="card flex min-w-0 flex-col gap-3 p-3 tablet:p-4">
      <StackedBars :chart="chart" :summary="chartSummary(title, chart)" />
      <ChartLegend :chart="chart" />
      <ChartTable :chart="chart" :label="`${title}, as a table`" />
    </div>
  </section>
</template>

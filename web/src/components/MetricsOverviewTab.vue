<script setup lang="ts">
// The Metrics page's Overview tab (docs/contributing/web-ui.md, "Metrics
// page"): a figure of each other tab, the two main charts, and the live
// plan usage and budgets.
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import type { CostFilters } from '../costs'
import { metricsQuery, type MetricsTab } from '../metricsTabs'
import { costTile, issuesTile, neededTile, paceTile } from '../metricsTiles'
import BudgetsSection from './BudgetsSection.vue'
import MetricsPace from './MetricsPace.vue'
import MetricsPart from './MetricsPart.vue'
import MetricsTile from './MetricsTile.vue'
import PlanUsage from './PlanUsage.vue'
import SpendChart from './SpendChart.vue'

const props = defineProps<{ filters: CostFilters }>()

const to = computed(() => (tab: MetricsTab, hash?: string) => ({ name: 'metrics', query: metricsQuery(props.filters, tab), hash }))
const more = 'ms-auto text-meta underline underline-offset-2'
</script>

<template>
  <div>
    <div class="stat-tiles max-tablet:grid-cols-2" data-metrics-tiles>
      <MetricsTile part="costs" label="Known cost" :view="costTile" :to="to('cost')" data-tile="cost" />
      <MetricsTile part="pace" label="Time per 100 merged lines" :view="paceTile" :to="to('speed')" data-tile="per100" />
      <MetricsTile part="flow" label="Merged issues" :view="issuesTile" :to="to('speed', '#metrics-flow')" data-tile="issues" />
      <MetricsTile part="cases" label="Needed you" :view="neededTile" :to="to('quality')" data-tile="needed" />
    </div>
    <div class="grid min-w-0 desktop:grid-cols-2 desktop:gap-x-4">
      <MetricsPart v-slot="{ data }" part="pace" :sections="[['metrics-overview-pace', 'h-88 tablet:h-96']]">
        <MetricsPace :pace="data" short><RouterLink :to="to('speed')" :class="more">Open Speed</RouterLink></MetricsPace>
      </MetricsPart>
      <MetricsPart v-slot="{ data }" part="costs" :sections="[['metrics-overview-spend', 'h-88 tablet:h-96']]">
        <SpendChart :costs="data" short><RouterLink :to="to('cost')" :class="more">Open Cost</RouterLink></SpendChart>
      </MetricsPart>
      <MetricsPart v-slot="{ data }" part="costs" :sections="[['costs-plan-usage', 'h-24']]"><PlanUsage :usage="data.planUsage" /></MetricsPart>
      <MetricsPart v-slot="{ data }" part="costs" :sections="[['costs-budgets', 'h-24']]"><BudgetsSection :budgets="data.budgets" /></MetricsPart>
    </div>
  </div>
</template>

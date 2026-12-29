<script setup lang="ts">
// The Metrics page's Speed tab (docs/contributing/web-ui.md, "Metrics page"):
// how long milestones and issues took, the lines they merged, and what held
// them.
import { paceTiles } from '../metricsPace'
import MetricsCode from './MetricsCode.vue'
import MetricsFlow from './MetricsFlow.vue'
import MetricsMilestones from './MetricsMilestones.vue'
import MetricsPace from './MetricsPace.vue'
import MetricsPart from './MetricsPart.vue'
import MetricsPauses from './MetricsPauses.vue'
import StatTile from './StatTile.vue'
</script>

<template>
  <div>
    <MetricsPart v-slot="{ data }" part="pace" :tiles="4" :sections="[['metrics-pace', 'h-96 tablet:h-120'], ['metrics-milestones', 'h-72']]">
      <div class="stat-tiles max-tablet:grid-cols-2" data-metrics-tiles>
        <StatTile v-for="t in paceTiles(data)" :key="t.id" :label="t.label" :value="t.value" :delta="t.before.text" :tone="t.before.tone" :data-tile="t.id" />
      </div>
      <MetricsPace :pace="data" />
      <MetricsMilestones :pace="data" />
    </MetricsPart>
    <div class="grid min-w-0 desktop:grid-cols-2 desktop:gap-x-4">
      <MetricsPart v-slot="{ data }" part="flow" :sections="[['metrics-flow', 'h-120']]"><MetricsFlow :flow="data" /></MetricsPart>
      <MetricsPart v-slot="{ data, project }" part="code" :sections="[['metrics-code', 'h-120']]"><MetricsCode :code="data" :project="project" /></MetricsPart>
    </div>
    <MetricsPart v-slot="{ data, project }" part="pauses" :sections="[['metrics-pauses', 'h-160']]">
      <MetricsPauses :pauses="data" :project="project" />
    </MetricsPart>
  </div>
</template>

<script setup lang="ts">
// The Metrics page's Quality tab (docs/contributing/web-ui.md, "Metrics
// page"): how often work needed an owner, what reviewers found, and how
// prompt versions and contexts compare.
import { findingsTile, fixesTile, neededTile, perMilestoneTile, pilotTile } from '../metricsTiles'
import MetricsCases from './MetricsCases.vue'
import MetricsContext from './MetricsContext.vue'
import MetricsFindings from './MetricsFindings.vue'
import MetricsPart from './MetricsPart.vue'
import MetricsTile from './MetricsTile.vue'
import MetricsVersions from './MetricsVersions.vue'
</script>

<template>
  <div>
    <div class="stat-tiles max-tablet:grid-cols-2" data-metrics-tiles>
      <MetricsTile part="cases" label="Needed you" :view="neededTile" data-tile="owner" />
      <MetricsTile part="cases" label="Needed you per milestone" :view="perMilestoneTile" data-tile="perMilestone" />
      <MetricsTile part="cases" label="Handled by the pilot" :view="pilotTile" data-tile="pilot" />
      <MetricsTile part="findings" label="Review findings" :view="findingsTile" data-tile="findings" />
      <MetricsTile part="flow" label="Fix calls per issue" :view="fixesTile" data-tile="fixes" />
    </div>
    <div class="grid min-w-0 desktop:grid-cols-2 desktop:gap-x-4">
      <MetricsPart v-slot="{ data }" part="cases" :sections="[['metrics-cases', 'h-120']]"><MetricsCases :cases="data" /></MetricsPart>
      <MetricsPart v-slot="{ data, project }" part="findings" :sections="[['metrics-findings', 'h-96']]">
        <MetricsFindings :findings="data" :project="project" />
      </MetricsPart>
    </div>
    <MetricsPart v-slot="{ data, project }" part="versions" :sections="[['metrics-versions', 'h-96']]">
      <MetricsVersions :versions="data" :project="project" />
    </MetricsPart>
    <MetricsPart v-slot="{ data, project }" part="metrics" :sections="[['costs-context', 'h-72']]">
      <MetricsContext :context="data.context" :project="project" />
    </MetricsPart>
  </div>
</template>

<script setup lang="ts">
// The time chart of the Metrics page (docs/contributing/web-ui.md, "Metrics
// page"): how long finished milestones took, elapsed as a solid line and
// the time agents worked dashed. Agents that work in parallel are added up,
// so the gap between the lines is not the waiting time. On the Overview
// (short) it shows the time per 100 merged lines without the switch.
import UEmpty from '@nuxt/ui/components/Empty.vue'
import { computed, ref } from 'vue'
import type { MetricsPaceView } from '../generated/views'
import { noPaceTitle, openBucketNote, paceChart, paceSummary, paceTitle, paceUnit, partialNote, unmeasuredNote, type PaceMode } from '../metricsPace'
import { sectionLabel } from '../metricsTabs'
import ChartLegend from '../ui/charts/ChartLegend.vue'
import ChartTable from '../ui/charts/ChartTable.vue'
import LineCompare from '../ui/charts/LineCompare.vue'
import MetricsSwitch from './MetricsSwitch.vue'

const props = defineProps<{ pace: MetricsPaceView; short?: boolean }>()

const modes: { value: PaceMode; label: string }[] = [
  { value: 'per100', label: 'Per 100 lines' },
  { value: 'milestone', label: 'Per milestone' },
]
const mode = ref<PaceMode>('per100')
const id = computed(() => (props.short ? 'metrics-overview-pace' : 'metrics-pace'))
const chart = computed(() => paceChart(props.pace, mode.value))
const title = computed(() => paceTitle(props.pace, mode.value))
const notes = computed(() => [openBucketNote(props.pace), unmeasuredNote(props.pace.unmeasured), partialNote(props.pace.partial)].filter(Boolean).join(' '))
</script>

<template>
  <section class="section" :aria-labelledby="id" data-chart="pace">
    <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h2 :id="id">{{ sectionLabel(id) }}</h2>
      <span class="faint">Finished milestones, by {{ pace.bucket }} of their last merge</span>
      <slot />
    </div>
    <UEmpty v-if="!pace.totals.milestones" icon="i-lucide-flag" :title="noPaceTitle(pace)" :description="notes || undefined" size="sm" data-pace-empty />
    <div v-else class="card flex min-w-0 flex-col gap-3 p-3 tablet:p-4">
      <MetricsSwitch v-if="!short" v-model="mode" :items="modes" label="Measure" data-pace-mode />
      <LineCompare :chart="chart" :summary="paceSummary(pace, mode)" :unit="paceUnit(mode)" points />
      <ChartLegend :chart="chart" :unit="paceUnit(mode)" />
      <ChartTable :chart="chart" :unit="paceUnit(mode)" :sum="false" notes-label="Milestones" :label="`${title}, as a table`" />
      <p v-if="!short" class="faint m-0">
        Elapsed runs from the first run on a milestone's issues to its last merge, with nights and pauses. The agents' time includes planning, and
        agents that work at the same time are added up, so more was spent waiting than the gap between the lines shows.
      </p>
      <p v-if="notes" class="faint m-0" data-pace-notes>{{ notes }}</p>
    </div>
  </section>
</template>

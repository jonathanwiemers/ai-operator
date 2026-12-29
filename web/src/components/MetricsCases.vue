<script setup lang="ts">
import UEmpty from '@nuxt/ui/components/Empty.vue'
// Needed you (docs/contributing/web-ui.md, "Metrics page"): how often work
// that stopped needed an owner in the range, who handled the cases per
// bucket, what the pilot solved by kind, and the 10 most frequent causes an
// owner handled. Causes are untrusted, shown as text. The figures are the
// Quality tab's tiles.
import { computed } from 'vue'
import type { MetricsCasesView } from '../generated/views'
import { caseCauseColumns, caseCauseRows, caseKindColumns, caseKindRows, casesChart, hasCases, type CaseCauseRow, type CaseKindRow } from '../metricsCases'
import { pausesChartSummary } from '../metricsPauses'
import ChartLegend from '../ui/charts/ChartLegend.vue'
import ChartTable from '../ui/charts/ChartTable.vue'
import StackedBars from '../ui/charts/StackedBars.vue'
import DataList from '../ui/DataList.vue'

const props = defineProps<{ cases: MetricsCasesView }>()

const chart = computed(() => casesChart(props.cases))
const title = computed(() => `Cases per ${props.cases.bucket} by who handled them`)
const kinds = computed(() => caseKindRows(props.cases))
const causes = computed(() => caseCauseRows(props.cases))
const kindKey = (r: CaseKindRow) => r.kind
const causeKey = (r: CaseCauseRow) => r.id
</script>

<template>
  <section class="section" aria-labelledby="metrics-cases" data-metrics-cases>
    <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h2 id="metrics-cases">Needed you</h2>
      <span class="faint">Problems and questions that stopped the work, by the day they came up</span>
    </div>

    <UEmpty v-if="!hasCases(cases)" icon="i-lucide-flag" title="Nothing stopped the work in this range." size="sm" data-cases-empty />
    <div v-else class="grid min-w-0 gap-3">
      <div class="card flex min-w-0 flex-col gap-3 p-3 tablet:p-4" data-chart="cases">
        <h3 class="m-0 text-meta font-semibold">{{ title }}</h3>
        <StackedBars :chart="chart" :summary="pausesChartSummary(title, chart, 'count')" unit="count" />
        <ChartLegend :chart="chart" unit="count" />
        <ChartTable :chart="chart" unit="count" :label="`${title}, as a table`" />
      </div>
      <div v-if="kinds.length" class="min-w-0" data-cases-table="kind">
        <h3 class="m-0 pb-1 text-meta font-semibold">Closed cases by kind</h3>
        <DataList :columns="caseKindColumns" :rows="kinds" :row-key="kindKey" :top="5" />
      </div>
      <div v-if="causes.length" class="min-w-0" data-cases-table="cause">
        <h3 class="m-0 pb-1 text-meta font-semibold">Most frequent causes you handled</h3>
        <DataList :columns="caseCauseColumns" :rows="causes" :row-key="causeKey" :top="5">
          <template #cell-cause="{ row }"><span class="[overflow-wrap:anywhere]">{{ row.cause }}</span></template>
        </DataList>
      </div>
    </div>
  </section>
</template>

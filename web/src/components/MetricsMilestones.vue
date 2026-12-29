<script setup lang="ts">
// Latest milestones (docs/contributing/web-ui.md, "Metrics page"): the
// milestones the time figures are of, last finished first, each opening its
// page.
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { absTime } from '../format'
import type { MetricsPaceView } from '../generated/views'
import { noPaceTitle, paceColumns, paceRows, type PaceRow } from '../metricsPace'
import DataList from '../ui/DataList.vue'

const props = defineProps<{ pace: MetricsPaceView }>()
const rows = computed(() => paceRows(props.pace))
const rowKey = (r: PaceRow) => r.id
</script>

<template>
  <section class="section" aria-labelledby="metrics-milestones" data-metrics-milestones>
    <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h2 id="metrics-milestones">Latest milestones</h2>
      <span class="faint">
        <template v-if="pace.totals.milestones > rows.length">The latest {{ rows.length }} of {{ pace.totals.milestones }}, last finished first</template>
        <template v-else>Last finished first</template>
      </span>
    </div>
    <p v-if="!rows.length" class="faint m-0 py-2">{{ noPaceTitle(pace) }}</p>
    <DataList v-else :columns="paceColumns" :rows="rows" :row-key="rowKey" :top="5">
      <template #cell-title="{ row }">
        <RouterLink :to="row.to" class="row-link underline-offset-2 [overflow-wrap:anywhere] hover:underline">{{ row.title }}</RouterLink>
        <span class="faint block text-xs [overflow-wrap:anywhere]">{{ row.project }}</span>
      </template>
      <template #cell-finished="{ row }"><span class="whitespace-nowrap" :title="absTime(row.finishedAt)">{{ row.finished }}</span></template>
    </DataList>
  </section>
</template>

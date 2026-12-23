<script setup lang="ts">
import UEmpty from '@nuxt/ui/components/Empty.vue'
// Review findings (docs/contributing/web-ui.md, "Metrics page"): what the
// reviewers found in the range, by project, reviewer and severity, and the
// 10 most frequent titles. Titles are untrusted agent text, shown as text.
// Kind and engine do not apply.
import { computed } from 'vue'
import type { FindingTitleView, MetricsFindingsView } from '../generated/views'
import { keyLabel } from '../metrics'
import { findingColumns, findingKey, titleColumns } from '../metricsFindings'
import { metricsFilterNote } from '../metricsPauses'
import DataList from '../ui/DataList.vue'

const props = defineProps<{ findings: MetricsFindingsView; filtered: boolean; project?: string }>()

const columns = computed(() => findingColumns(props.project))
const titleKey = (r: FindingTitleView) => r.title
</script>

<template>
  <section class="section" aria-labelledby="metrics-findings" data-metrics-findings>
    <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h2 id="metrics-findings">Review findings</h2>
      <span class="faint">What the reviewers found in the range, every review round counted</span>
    </div>
    <p v-if="filtered" class="faint mt-0 mb-2" data-metrics-filter-note>{{ metricsFilterNote }}</p>

    <UEmpty v-if="!findings.total" icon="i-lucide-git-pull-request" title="No review finding in this range." size="sm" data-findings-empty />
    <div v-else class="grid min-w-0 gap-3">
      <div class="min-w-0" data-findings-table="counts">
        <h3 class="m-0 pb-1 text-meta font-semibold">By reviewer and severity</h3>
        <DataList :columns="columns" :rows="findings.counts" :row-key="findingKey">
          <template #cell-project="{ row }"><span class="[overflow-wrap:anywhere]">{{ row.project }}</span></template>
          <template #cell-reviewer="{ row }"><span class="[overflow-wrap:anywhere]">{{ keyLabel(row.reviewer) }}</span></template>
          <template #cell-severity="{ row }">{{ keyLabel(row.severity) }}</template>
        </DataList>
      </div>
      <div v-if="findings.titles.length" class="min-w-0" data-findings-table="titles">
        <h3 class="m-0 pb-1 text-meta font-semibold">Most frequent titles</h3>
        <DataList :columns="titleColumns" :rows="findings.titles" :row-key="titleKey">
          <template #cell-title="{ row }"><span class="[overflow-wrap:anywhere]">{{ row.title }}</span></template>
        </DataList>
      </div>
    </div>
  </section>
</template>

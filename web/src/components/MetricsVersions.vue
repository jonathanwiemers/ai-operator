<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
// Prompt versions (docs/contributing/web-ui.md, "Metrics page"): how issues
// went under each prompt version of a role and each guide version of a
// project, newest first, 20 rows per table and Show older. A row with fewer
// than 5 merged issues is greyed out with the hint. Kind and engine do not
// apply.
import { computed, ref, watch } from 'vue'
import { absTime, dateLabel } from '../format'
import type { MetricsVersionsView, VersionGroupView } from '../generated/views'
import { PAGE_SIZE, windowed } from '../listWindow'
import { lowHint, per100Label } from '../metrics'
import { perIssue } from '../metricsFlow'
import { metricsFilterNote } from '../metricsPauses'
import { promptVersionsDoc, versionIssues, versionKey, versionTables } from '../metricsVersions'
import DataList from '../ui/DataList.vue'
import ExtLink from './ExtLink.vue'

const props = defineProps<{ versions: MetricsVersionsView; filtered: boolean; project?: string }>()

// How many rows each table shows; a new answer (range or filter) starts again.
const shown = ref({ prompts: PAGE_SIZE, guides: PAGE_SIZE })
watch(() => props.versions, () => (shown.value = { prompts: PAGE_SIZE, guides: PAGE_SIZE }))
const tables = computed(() => versionTables(props.versions, props.project).map((t) => ({ ...t, view: windowed(t.rows, shown.value[t.id]) })))
const empty = computed(() => tables.value.every((t) => !t.rows.length))

const dim = (r: VersionGroupView) => (r.low ? 'text-(--text-3)' : '')
</script>

<template>
  <section class="section" aria-labelledby="metrics-versions" data-metrics-versions>
    <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h2 id="metrics-versions">Prompt versions</h2>
      <span class="faint">How issues went before and after a prompt or guide change</span>
    </div>
    <p v-if="filtered" class="faint mt-0 mb-2" data-metrics-filter-note>{{ metricsFilterNote }}</p>
    <p class="faint mt-0 mb-2">
      A prompt version is a hash of a role's system prompt, a guide version one of the repository's CLAUDE.md and AGENTS.md.
      <ExtLink :href="promptVersionsDoc">Measure a prompt change</ExtLink>
    </p>

    <UEmpty v-if="empty" icon="i-lucide-history" title="No call with a version in this range." size="sm" data-versions-empty />
    <div v-else class="grid min-w-0 gap-3">
      <div v-for="t in tables" :key="t.id" class="min-w-0" :data-versions-table="t.id">
        <h3 class="m-0 pb-1 text-meta font-semibold">{{ t.title }}</h3>
        <p v-if="!t.rows.length" class="faint m-0 py-2">None in this range.</p>
        <DataList v-else :columns="t.columns" :rows="t.view.items" :row-key="versionKey" wide>
          <template #cell-project="{ row }"><span :class="dim(row)" class="[overflow-wrap:anywhere]">{{ row.project }}</span></template>
          <template #cell-role="{ row }"><span :class="dim(row)">{{ row.role }}</span></template>
          <template #cell-version="{ row }">
            <span :class="dim(row)" class="font-mono text-xs" :data-low="row.low || undefined">{{ row.version }}</span>
            <span v-if="row.low" class="block text-xs text-(--text-3) desktop:max-w-40">{{ lowHint }}</span>
          </template>
          <template #cell-firstSeen="{ row }"><span :class="dim(row)" :title="absTime(row.firstSeen)">{{ dateLabel(row.firstSeen) }}</span></template>
          <template #cell-lastSeen="{ row }"><span :class="dim(row)" :title="absTime(row.lastSeen)">{{ dateLabel(row.lastSeen) }}</span></template>
          <template #cell-issues="{ row }"><span :class="dim(row)">{{ versionIssues(row) }}</span></template>
          <template #cell-reviews="{ row }"><span :class="dim(row)">{{ perIssue(row.reviewCallsPerIssue, row.issues) }}</span></template>
          <template #cell-blocking="{ row }"><span :class="dim(row)">{{ perIssue(row.blockingPerIssue, row.issues) }}</span></template>
          <template #cell-fixes="{ row }"><span :class="dim(row)">{{ perIssue(row.fixCallsPerIssue, row.issues) }}</span></template>
          <template #cell-per100="{ row }"><span :class="dim(row)">{{ per100Label(row) }}</span></template>
        </DataList>
        <div v-if="t.view.hidden" class="mt-2 flex justify-center">
          <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" data-list-older @click="shown[t.id] += PAGE_SIZE">Show older</UButton>
        </div>
      </div>
    </div>
  </section>
</template>

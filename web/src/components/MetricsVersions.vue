<script setup lang="ts">
import UEmpty from '@nuxt/ui/components/Empty.vue'
// Prompt versions (docs/contributing/web-ui.md, "Metrics page"): how issues
// went under each prompt version of a role and each guide version of a
// project, newest first, 5 rows per table and Show all. While the page shows
// every project the section shows one, picked here: versions of two projects
// do not compare. A row with fewer than 5 merged issues is greyed out with
// the hint.
import { computed, ref } from 'vue'
import { absTime, dateLabel } from '../format'
import type { MetricsVersionsView, VersionGroupView } from '../generated/views'
import { lowHint, per100Label } from '../metrics'
import { perIssue } from '../metricsFlow'
import { promptVersionsDoc, versionIssues, versionKey, versionProjects, versionTables } from '../metricsVersions'
import DataList from '../ui/DataList.vue'
import ExtLink from './ExtLink.vue'
import MetricsProjectPicker from './MetricsProjectPicker.vue'

const props = defineProps<{ versions: MetricsVersionsView; project?: string }>()

const projects = computed(() => versionProjects(props.versions))
const chosen = ref('')
const picked = computed({
  get: () => props.project ?? (projects.value.includes(chosen.value) ? chosen.value : (projects.value[0] ?? '')),
  set: (p: string) => (chosen.value = p),
})
const tables = computed(() => versionTables(props.versions, picked.value))

const dim = (r: VersionGroupView) => (r.low ? 'text-(--text-3)' : '')
</script>

<template>
  <section class="section" aria-labelledby="metrics-versions" data-metrics-versions>
    <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h2 id="metrics-versions">Prompt versions</h2>
      <span class="faint">How issues went before and after a prompt or guide change</span>
    </div>
    <p class="faint mt-0 mb-2">
      A prompt version is a hash of a role's system prompt, a guide version one of the repository's CLAUDE.md and AGENTS.md.
      <ExtLink :href="promptVersionsDoc">Measure a prompt change</ExtLink>
    </p>

    <UEmpty v-if="!projects.length" icon="i-lucide-history" title="No call with a version in this range." size="sm" data-versions-empty />
    <div v-else class="grid min-w-0 gap-3">
      <MetricsProjectPicker v-if="!project" v-model="picked" :projects="projects" />
      <div v-for="t in tables" :key="t.id" class="min-w-0" :data-versions-table="t.id">
        <h3 class="m-0 pb-1 text-meta font-semibold">{{ t.title }}</h3>
        <p v-if="!t.rows.length" class="faint m-0 py-2">None in this range.</p>
        <DataList v-else :columns="t.columns" :rows="t.rows" :row-key="versionKey" :top="5" wide>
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
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import UEmpty from '@nuxt/ui/components/Empty.vue'
// Context (docs/contributing/web-ui.md, "Metrics page"): per project, how big
// a fresh context is before the agent starts (the median first turn of the
// calls that started their session, per role), and the five tools whose
// results put the most into the context over the range, in tokens estimated
// from their bytes. While the page shows every project the section shows one,
// picked here.
import { computed, ref } from 'vue'
import { tokenCount } from '../format'
import type { ProjectContext, RoleMedian, ToolUsage } from '../generated/views'
import { byteLabel, contextProjects } from '../metrics'
import DataList, { type DataListColumn } from '../ui/DataList.vue'
import MetricsProjectPicker from './MetricsProjectPicker.vue'

const props = defineProps<{ context: ProjectContext[]; project?: string }>()

const projects = computed(() => contextProjects(props.context))
const names = computed(() => projects.value.map((p) => p.project))
const chosen = ref('')
const p = computed(() => projects.value.find((x) => x.project === chosen.value) ?? projects.value[0])

const baseColumns: DataListColumn[] = [
  { key: 'role', label: 'Role' },
  { key: 'median', label: 'Median base context', numeric: true },
  { key: 'calls', label: 'Fresh calls', numeric: true },
]
const toolColumns: DataListColumn[] = [
  { key: 'tool', label: 'Tool' },
  { key: 'tokens', label: 'Result tokens', numeric: true },
  { key: 'bytes', label: 'Size', numeric: true },
  { key: 'calls', label: 'Results', numeric: true },
]
const roleKey = (r: RoleMedian) => r.role
const toolKey = (t: ToolUsage) => t.tool
</script>

<template>
  <section class="section" aria-labelledby="costs-context" data-costs-context>
    <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h2 id="costs-context">Context</h2>
      <span class="faint">What a fresh session starts with, and the tools that fill it most</span>
    </div>
    <UEmpty v-if="!p" icon="i-lucide-receipt" title="No context recorded in this range." size="sm" data-context-empty />
    <div v-else class="grid min-w-0 gap-3">
      <MetricsProjectPicker v-if="!project" :model-value="p.project" :projects="names" @update:model-value="chosen = $event" />
      <div class="min-w-0" :data-context-project="p.project">
        <h3 class="m-0 pb-1 text-meta font-semibold [overflow-wrap:anywhere]">{{ p.project }}</h3>
        <div class="grid min-w-0 gap-3 desktop:grid-cols-2">
          <div class="min-w-0" data-context-base>
            <h4 class="m-0 pt-2 text-xs font-semibold text-(--text-3)">Base context by role</h4>
            <p v-if="!p.baseContext.length" class="faint m-0 py-2">No fresh session in this range.</p>
            <DataList v-else :columns="baseColumns" :rows="p.baseContext" :row-key="roleKey" :top="5">
              <template #cell-median="{ row }">{{ tokenCount(row.medianTokens) }} tokens</template>
            </DataList>
          </div>
          <div class="min-w-0" data-context-tools>
            <h4 class="m-0 pt-2 text-xs font-semibold text-(--text-3)">Top tools by result tokens</h4>
            <p v-if="!p.topTools.length" class="faint m-0 py-2">No tool results in this range.</p>
            <DataList v-else :columns="toolColumns" :rows="p.topTools" :row-key="toolKey">
              <template #cell-tool="{ row }"><span class="[overflow-wrap:anywhere]">{{ row.tool }}</span></template>
              <template #cell-tokens="{ row }">~{{ tokenCount(row.tokens) }}</template>
              <template #cell-bytes="{ row }">{{ byteLabel(row.bytes) }}</template>
            </DataList>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

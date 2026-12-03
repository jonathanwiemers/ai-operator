<script setup lang="ts">
import type { TableColumn } from '@nuxt/ui'
import UButton from '@nuxt/ui/components/Button.vue'
import UTable from '@nuxt/ui/components/Table.vue'
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { computed, ref, watch } from 'vue'
import { bumpURL, ciLook, sortRows, verdictBadge } from '../dependencies'
import { cost } from '../format'
import type { DependencyRow } from '../generated/views'
import { PAGE_SIZE, windowed } from '../listWindow'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'
import RelTime from './RelTime.vue'

// DependenciesTable: the open Renovate merge requests in the verdict order,
// 20 at a time; a row expands to its assessment. Shared by the Dependencies
// page and a project's tab, which fixes the project (no Project column).
// Titles, answers and reasons are data, rendered as text.
const props = defineProps<{ rows: DependencyRow[]; project?: boolean }>()

const sorted = computed(() => sortRows(props.rows))
const shown = ref(PAGE_SIZE)
watch(() => props.rows, () => (shown.value = PAGE_SIZE))
const view = computed(() => windowed(sorted.value, shown.value))
const expanded = ref<Record<string, boolean>>({})
const key = (r: DependencyRow) => `${r.namespace}/${r.project}!${r.mr}`

const columns = computed((): TableColumn<DependencyRow>[] => [
  { id: 'expand', header: 'Details' },
  ...(props.project ? [] : [{ accessorKey: 'project', header: 'Project' } as TableColumn<DependencyRow>]),
  { id: 'mr', header: 'Merge request' },
  { id: 'verdict', header: 'Verdict' },
  { id: 'ci', header: 'CI' },
  { id: 'assessed', header: 'Assessed' },
  { id: 'cost', header: 'Cost' },
])
const answers = (r: DependencyRow) => [
  { q: 'Does it make sense?', a: r.answers?.sense },
  { q: 'Harmless, or a change that keeps the behaviour?', a: r.answers?.behaviour },
  { q: 'Other dependencies feasible?', a: r.answers?.feasibility },
]
</script>

<template>
  <div class="grid min-w-0 gap-2 text-[13px]">
    <UTable v-model:expanded="expanded" :data="view.items" :columns="columns" :get-row-id="key" empty="No open Renovate merge requests" data-dependencies>
      <template #expand-header><span class="sr-only">Details</span></template>
      <template #expand-cell="{ row }">
        <UButton
          color="neutral"
          variant="ghost"
          size="xs"
          :icon="row.getIsExpanded() ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
          :aria-label="`Details of !${row.original.mr}`"
          :aria-expanded="row.getIsExpanded()"
          :data-dependency-expand="row.original.mr"
          @click="row.toggleExpanded()"
        />
      </template>
      <template #mr-cell="{ row }">
        <ExtLink :href="row.original.webURL" class="font-mono text-xs">!{{ row.original.mr }}</ExtLink>
        <span class="ms-2 [overflow-wrap:anywhere] whitespace-normal">{{ row.original.title }}</span>
      </template>
      <template #verdict-cell="{ row }">
        <UTooltip v-if="verdictBadge(row.original).hint" :text="verdictBadge(row.original).hint">
          <Badge :tone="verdictBadge(row.original).tone" tabindex="0" :data-dependency-verdict="row.original.mr">{{ verdictBadge(row.original).label }}</Badge>
        </UTooltip>
        <Badge v-else :tone="verdictBadge(row.original).tone" :data-dependency-verdict="row.original.mr">{{ verdictBadge(row.original).label }}</Badge>
      </template>
      <template #ci-cell="{ row }">
        <Badge :tone="ciLook(row.original.pipelineStatus).tone">{{ ciLook(row.original.pipelineStatus).label }}</Badge>
      </template>
      <template #assessed-cell="{ row }"><RelTime :time="row.original.assessedAt" /></template>
      <template #cost-cell="{ row }">{{ row.original.costUSD ? cost(row.original.costUSD) : '—' }}</template>
      <template #expanded="{ row }">
        <dl class="m-0 grid gap-1 whitespace-normal [overflow-wrap:anywhere]" :data-dependency-details="row.original.mr">
          <div><dt class="inline font-semibold">Author: </dt><dd class="inline">{{ row.original.author || '—' }}</dd></div>
          <div v-if="row.original.reason"><dt class="inline font-semibold">Reason: </dt><dd class="inline">{{ row.original.reason }}</dd></div>
          <div v-for="x in answers(row.original)" :key="x.q"><dt class="inline font-semibold">{{ x.q }} </dt><dd class="inline">{{ x.a || '—' }}</dd></div>
          <div>
            <dt class="inline font-semibold">Extra bumps: </dt>
            <dd class="inline">
              <template v-if="!row.original.extraBumps?.length">none</template>
              <span v-for="(b, i) in row.original.extraBumps" :key="b.name">
                {{ i ? ', ' : '' }}{{ b.name }} {{ b.from }} → {{ b.to }}
                <ExtLink v-if="b.mr" :href="bumpURL(row.original.webURL, b.mr)" class="font-mono text-xs">!{{ b.mr }}</ExtLink>
              </span>
            </dd>
          </div>
          <div><dt class="inline font-semibold">Estimated lines of a fix: </dt><dd class="inline">{{ row.original.estimatedLines ?? '—' }}</dd></div>
        </dl>
      </template>
    </UTable>
    <div v-if="view.hidden" class="flex justify-center">
      <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" data-list-older @click="shown += PAGE_SIZE">Show older</UButton>
    </div>
  </div>
</template>

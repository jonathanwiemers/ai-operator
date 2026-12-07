<script setup lang="ts">
import type { TableColumn } from '@nuxt/ui'
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UTable from '@nuxt/ui/components/Table.vue'
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { computed, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { alertColor } from '../badgeTone'
import { ciLook, projectKey, queueNote, sortRows, stateLabel, verdictBadge } from '../dependencies'
import type { DependencyProject, DependencyRow } from '../generated/views'
import { PAGE_SIZE, windowed } from '../listWindow'
import Badge from './Badge.vue'
import DependenciesRowMenu from './DependenciesRowMenu.vue'
import ExtLink from './ExtLink.vue'
import RelTime from './RelTime.vue'

// DependenciesTable: the open Renovate merge requests in the verdict order,
// 20 at a time; a title opens the merge request's page. Shared by the Dependencies
// page and a project's tab, which fixes the project (no Project column).
// Titles, answers and reasons are data, rendered as text. projects are the
// listed projects and picked the one shown (the tab's or the page filter's):
// the note while the queue is off names them.
const props = defineProps<{ rows: DependencyRow[]; projects: DependencyProject[]; picked: string | null; project?: boolean }>()
const note = computed(() => queueNote(props.projects, props.picked))
// changed: an action was sent; the page reloads its view.
const emit = defineEmits<{ changed: [] }>()
// The Actions column shows when the caller may act or plan in a project listed.
const canAct = computed(() => props.projects.some((p) => p.canAct || p.canPlan))
const projectOf = (r: DependencyRow) => props.projects.find((p) => projectKey(p) === projectKey(r))

const sorted = computed(() => sortRows(props.rows))
const shown = ref(PAGE_SIZE)
watch(() => props.rows, () => (shown.value = PAGE_SIZE))
const view = computed(() => windowed(sorted.value, shown.value))
const key = (r: DependencyRow) => `${r.namespace}/${r.project}!${r.mr}`

const columns = computed((): TableColumn<DependencyRow>[] => [
  ...(props.project ? [] : [{ accessorKey: 'project', header: 'Project' } as TableColumn<DependencyRow>]),
  { id: 'mr', header: 'Merge request' },
  { id: 'verdict', header: 'Verdict' },
  { id: 'state', header: 'State' },
  { id: 'ci', header: 'CI' },
  { id: 'assessed', header: 'Assessed' },
  ...(canAct.value ? [{ id: 'actions', header: 'Actions' } as TableColumn<DependencyRow>] : []),
])
</script>

<template>
  <div class="grid min-w-0 gap-2 text-[13px]">
    <UAlert v-if="note" :color="alertColor('neutral')" variant="subtle" icon="i-lucide-info" :title="note" data-dependencies-needs-queue />
    <UTable :data="view.items" :columns="columns" :get-row-id="key" empty="No open Renovate merge requests" data-dependencies>
      <template #mr-cell="{ row }">
        <ExtLink :href="row.original.webURL" class="font-mono text-xs">!{{ row.original.mr }}</ExtLink>
        <RouterLink
          :to="{ name: 'dependency', params: { namespace: row.original.namespace, name: row.original.project, mr: String(row.original.mr) } }"
          class="ms-2 [overflow-wrap:anywhere] whitespace-normal underline-offset-2 hover:underline"
          :data-dependency-open="row.original.mr"
        >{{ row.original.title }}</RouterLink>
      </template>
      <template #verdict-cell="{ row }">
        <UTooltip v-if="verdictBadge(row.original).hint" :text="verdictBadge(row.original).hint">
          <Badge :tone="verdictBadge(row.original).tone" tabindex="0" :data-dependency-verdict="row.original.mr">{{ verdictBadge(row.original).label }}</Badge>
        </UTooltip>
        <Badge v-else :tone="verdictBadge(row.original).tone" :data-dependency-verdict="row.original.mr">{{ verdictBadge(row.original).label }}</Badge>
      </template>
      <template #state-cell="{ row }">
        <template v-for="s in [stateLabel(row.original)]" :key="s.label">
          <span class="inline-flex flex-wrap items-center gap-1.5" :data-dependency-state="row.original.mr">
            <UTooltip v-if="s.hint" :text="s.hint">
              <Badge :tone="s.tone" tabindex="0">{{ s.label }}</Badge>
            </UTooltip>
            <Badge v-else :tone="s.tone">{{ s.label }}</Badge>
            <RouterLink v-if="s.link?.to" :to="s.link.to" class="text-xs underline-offset-2 hover:underline" :data-dependency-plan="row.original.mr">{{ s.link.text }}</RouterLink>
            <ExtLink v-else-if="s.link?.href" :href="s.link.href" class="font-mono text-xs">{{ s.link.text }}</ExtLink>
            <span v-else-if="s.link" class="font-mono text-xs">{{ s.link.text }}</span>
          </span>
          <!-- A tooltip cannot be read on touch: on a phone the hint is text. -->
          <span v-if="s.hint" class="block whitespace-normal text-(--text-2) tablet:hidden">{{ s.hint }}</span>
        </template>
      </template>
      <template #ci-cell="{ row }">
        <Badge :tone="ciLook(row.original.pipelineStatus).tone">{{ ciLook(row.original.pipelineStatus).label }}</Badge>
      </template>
      <template #assessed-cell="{ row }"><RelTime :time="row.original.assessedAt" /></template>
      <template #actions-header><span class="sr-only">Actions</span></template>
      <template #actions-cell="{ row }"><DependenciesRowMenu :row="row.original" :project="projectOf(row.original)" @done="emit('changed')" /></template>
    </UTable>
    <div v-if="view.hidden" class="flex justify-center">
      <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" data-list-older @click="shown += PAGE_SIZE">Show older</UButton>
    </div>
  </div>
</template>

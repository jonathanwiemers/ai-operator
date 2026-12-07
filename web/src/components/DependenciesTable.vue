<script setup lang="ts">
import type { TableColumn } from '@nuxt/ui'
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UTable from '@nuxt/ui/components/Table.vue'
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { computed, nextTick, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { alertColor } from '../badgeTone'
import { bumpURL, ciLook, projectKey, queueNote, sortRows, stateLabel, verdictBadge } from '../dependencies'
import { cost } from '../format'
import type { DependencyProject, DependencyRow } from '../generated/views'
import { PAGE_SIZE, windowed } from '../listWindow'
import Badge from './Badge.vue'
import DependenciesRowMenu from './DependenciesRowMenu.vue'
import ExtLink from './ExtLink.vue'
import RelTime from './RelTime.vue'

// DependenciesTable: the open Renovate merge requests in the verdict order,
// 20 at a time; a row expands to its assessment. Shared by the Dependencies
// page and a project's tab, which fixes the project (no Project column).
// Titles, answers and reasons are data, rendered as text. projects are the
// listed projects and picked the one shown (the tab's or the page filter's):
// the note while the queue is off names them. focus is the merge request
// the Inbox links to (?mr=N on the tab): its row is expanded once, scrolled
// to, and stays inside the window of 20.
const props = defineProps<{ rows: DependencyRow[]; projects: DependencyProject[]; picked: string | null; project?: boolean; focus?: number }>()
const note = computed(() => queueNote(props.projects, props.picked))
// changed: an action was sent; the page reloads its view.
const emit = defineEmits<{ changed: [] }>()
// The Actions column shows when the caller may act or plan in a project listed.
const canAct = computed(() => props.projects.some((p) => p.canAct || p.canPlan))
const projectOf = (r: DependencyRow) => props.projects.find((p) => projectKey(p) === projectKey(r))

const sorted = computed(() => sortRows(props.rows))
const shown = ref(PAGE_SIZE)
watch(() => props.rows, () => (shown.value = PAGE_SIZE))
const focusAt = computed(() => (props.focus ? sorted.value.findIndex((r) => r.mr === props.focus) : -1))
const view = computed(() => windowed(sorted.value, Math.max(shown.value, Math.ceil((focusAt.value + 1) / PAGE_SIZE) * PAGE_SIZE)))
const expanded = ref<Record<string, boolean>>({})
const key = (r: DependencyRow) => `${r.namespace}/${r.project}!${r.mr}`
const root = ref<HTMLElement>()
let focused: number | undefined
watch(
  focusAt,
  async (i) => {
    const r = sorted.value[i]
    if (!r || focused === r.mr) return
    focused = r.mr
    expanded.value = { ...expanded.value, [key(r)]: true }
    await nextTick()
    root.value?.querySelector(`[data-dependency-expand="${r.mr}"]`)?.scrollIntoView({ block: 'center' })
  },
  { immediate: true },
)

const columns = computed((): TableColumn<DependencyRow>[] => [
  { id: 'expand', header: 'Details' },
  ...(props.project ? [] : [{ accessorKey: 'project', header: 'Project' } as TableColumn<DependencyRow>]),
  { id: 'mr', header: 'Merge request' },
  { id: 'verdict', header: 'Verdict' },
  { id: 'state', header: 'State' },
  { id: 'ci', header: 'CI' },
  { id: 'assessed', header: 'Assessed' },
  { id: 'cost', header: 'Cost' },
  ...(canAct.value ? [{ id: 'actions', header: 'Actions' } as TableColumn<DependencyRow>] : []),
])
const answers = (r: DependencyRow) => [
  { q: 'Does it make sense?', a: r.answers?.sense },
  { q: 'Harmless, or a change that keeps the behaviour?', a: r.answers?.behaviour },
  { q: 'Other dependencies feasible?', a: r.answers?.feasibility },
]
</script>

<template>
  <div ref="root" class="grid min-w-0 gap-2 text-[13px]">
    <UAlert v-if="note" :color="alertColor('neutral')" variant="subtle" icon="i-lucide-info" :title="note" data-dependencies-needs-queue />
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
      <template #cost-cell="{ row }">{{ row.original.costUSD ? cost(row.original.costUSD) : '—' }}</template>
      <template #actions-header><span class="sr-only">Actions</span></template>
      <template #actions-cell="{ row }"><DependenciesRowMenu :row="row.original" :project="projectOf(row.original)" @done="emit('changed')" /></template>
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

<script setup lang="ts">
import { computed } from 'vue'
import Badge from './Badge.vue'
import RelTime from './RelTime.vue'
import UProgress from '@nuxt/ui/components/Progress.vue'
import { costTooltip } from '../format'
import { measuredLabel, totalsLabel, totalsTooltip } from '../lines'
import { leftoversLabel, progressBar, progressUI, milestoneBadge, rowCost, rowTokens } from '../milestoneRows'
import type { WorkState } from '../generated/views'
import { useNow } from '../live'
import { stateLine } from '../projectState'
import type { MilestoneRow } from '../types'
import { shownState } from '../workState'

// One milestone row (decision 5): project, title, state, progress, merged
// of total, open issues, cost, tokens and merged production lines ("M of N
// measured" below them while some merged issues have none, R16), and its
// open leftovers. The
// project column is left out on a project's own list. The columns are
// MilestoneList's.
//
// Optional slots, each rendered only when given (a row without them keeps
// its DOM): lead, a cell before the title (MilestoneList's lead column);
// state, the state cell's content instead of the badge; trail, a cell after
// Lines (the trail column); below, a full-width line under the row. Below
// desktop width lead sits first in the wrapping row and trail at its end.
// Extra attributes (data-queue-entry) land on the li. stack: the row stacks
// at every width (its list is too narrow for the columns). done: a Done
// cell after State, when the milestone was done (MilestoneList's done). work:
// what goes on in it, the line under its title (rowWork).
const props = defineProps<{ row: MilestoneRow; showProject?: boolean; stack?: boolean; done?: boolean; work?: WorkState }>()
const now = useNow()
const line = computed(() => props.work && stateLine(shownState(props.work, now.value), now.value))
// dk drops a desktop class while the row stacks.
const dk = (c: string) => (props.stack ? '' : c)

const leftovers = computed(() => leftoversLabel(props.row))
const to = computed(() => ({
  name: 'stream-milestone' as const,
  params: { namespace: props.row.namespace, name: props.row.project, iid: String(props.row.iid) },
}))
const project = computed(() => ({
  name: 'stream-project' as const,
  params: { namespace: props.row.namespace, name: props.row.project },
}))
const badge = computed(() => milestoneBadge(props.row))
const bar = computed(() => progressBar(props.row.progress, String(props.row.title || props.row.iid)))
const measured = computed(() => measuredLabel(props.row.mergedLines))
const num = 'text-right whitespace-nowrap text-(--text-2) tabular-nums'
</script>

<template>
  <!-- From desktop width a subgrid of MilestoneList's columns, with the
       list's column gap (a subgrid's own gap moves its lines off the heads');
       below it title and state on one line, the figures wrapping below. -->
  <li
    class="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-t border-(--border) px-3 py-1.5 text-meta first:border-t-0"
    :class="dk('desktop:col-span-full desktop:grid desktop:grid-cols-subgrid desktop:gap-x-2')"
  >
    <RouterLink v-if="showProject" class="min-w-0 basis-full truncate text-xs font-semibold text-(--text-3)" :to="project">
      {{ row.project }}
    </RouterLink>
    <span v-if="$slots.lead" class="flex shrink-0 items-center gap-1.5"><slot name="lead" /></span>
    <span class="flex min-w-0 flex-1 flex-wrap items-baseline gap-2 font-semibold [overflow-wrap:anywhere]">
      <RouterLink class="row-link" :to="to">{{ row.title || `%${row.iid}` }}</RouterLink>
      <span v-if="leftovers" class="text-xs font-medium whitespace-nowrap text-(--tone-warning-fg)">{{ leftovers }}</span>
      <span v-if="line" class="min-w-0 basis-full text-xs font-normal text-(--text-2)" data-milestone-line>{{ line }}</span>
    </span>
    <span class="flex shrink-0 flex-wrap items-center gap-x-1.5">
      <slot name="state">
        <Badge :tone="badge.tone" :title="row.needsYou ? 'Needs you: see the Inbox' : undefined">
          {{ badge.label }}
        </Badge>
        <span v-if="row.needsYou && work?.state !== 'needsYou'" class="text-xs whitespace-nowrap text-(--tone-warning-fg)">needs you</span>
      </slot>
    </span>
    <span class="flex basis-full flex-wrap items-center gap-x-3 gap-y-1.5" :class="dk('desktop:contents')">
      <span v-if="done" class="whitespace-nowrap text-(--text-2)" data-done>
        <span class="text-(--text-3)" :class="dk('desktop:hidden')">done </span><RelTime short :time="row.doneAt" />
      </span>
      <span class="flex flex-[1_1_10rem] items-center gap-2">
        <UProgress v-bind="progressUI" :model-value="bar.value" :max="bar.max" :get-value-label="() => bar.label" />
        <span class="min-w-9 text-right whitespace-nowrap text-(--text-2) tabular-nums">{{ row.progress.merged }}/{{ row.progress.total }}</span>
      </span>
      <span :class="num" :title="`${row.progress.open} open issues`">
        <span class="text-(--text-3)" :class="dk('desktop:hidden')">open </span>{{ row.progress.open }}
      </span>
      <span :class="num" :title="costTooltip(row)">{{ rowCost(row) }}</span>
      <span :class="num" :title="`${row.tokens} tokens`">
        <span class="text-(--text-3)" :class="dk('desktop:hidden')">tok </span>{{ rowTokens(row) }}
      </span>
      <span :class="num" :title="totalsTooltip(row.mergedLines)" data-merged>
        <span class="text-(--text-3)" :class="dk('desktop:hidden')">merged </span>{{ totalsLabel(row.mergedLines) }}
        <small v-if="measured" class="text-xs text-(--text-3)" :class="dk('desktop:block desktop:whitespace-normal')">{{ measured }}</small>
      </span>
    </span>
    <span v-if="$slots.trail" class="ms-auto flex shrink-0 items-center gap-1.5" :class="dk('desktop:ms-0')"><slot name="trail" /></span>
    <div v-if="$slots.below" class="min-w-0 basis-full" :class="dk('desktop:col-span-full')"><slot name="below" /></div>
  </li>
</template>

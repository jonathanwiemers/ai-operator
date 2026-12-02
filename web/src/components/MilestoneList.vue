<script setup lang="ts">
import MilestoneRowItem from './MilestoneRow.vue'
import { milestoneColumns, milestoneRowKey, rowGroupClass } from '../milestoneRows'
import type { MilestoneRow } from '../types'

// A list of milestone rows (decision 5), the dashboard's and the project
// page's. showProject: the rows span projects, so each names its own.
//
// The list owns the one column grid (docs/contributing/web-ui.md, "Milestone rows"): from
// desktop width the column heads and every MilestoneRow are subgrids of it.
// milestoneColumns gives the tracks (the --mc variable): only the title's
// grows (at least 8rem beside the context panel), so the heads never run
// into each other. A subgrid's padding (px-3.5) adds to its edge tracks. Below desktop width
// the heads are hidden and the rows stack, labelling their figures: a
// tablet's content pane is too narrow for eight columns.
//
// lead and trail add a column before Milestone and after Lines, with an
// empty head, for rows that fill MilestoneRow's lead and trail slots. The
// default slot replaces the one ul of rows: the caller renders one or more
// ul elements with rowGroupClass, each sharing this grid and its heads.
const props = defineProps<{ rows?: MilestoneRow[]; showProject?: boolean; label?: string; lead?: boolean; trail?: boolean }>()
</script>

<template>
  <div class="card overflow-hidden p-0 desktop:grid desktop:grid-cols-(--mc) desktop:gap-x-2" :style="milestoneColumns(props)">
    <div
      class="hidden border-b border-(--border) bg-(--surface-2) px-3.5 py-[7px] text-[11px] font-semibold tracking-[0.04em] text-(--text-3) uppercase desktop:col-span-full desktop:grid desktop:grid-cols-subgrid"
      aria-hidden="true"
      data-heads
    >
      <span v-if="showProject">Project</span>
      <span v-if="lead" />
      <span>Milestone</span>
      <span>State</span>
      <span>Merged</span>
      <span class="text-right">Open</span>
      <span class="text-right">Cost</span>
      <span class="text-right">Tokens</span>
      <span class="text-right" title="Merged production lines">Lines</span>
      <span v-if="trail" />
    </div>
    <slot>
      <ul :class="rowGroupClass" :aria-label="label">
        <MilestoneRowItem v-for="r in rows" :key="milestoneRowKey(r)" :row="r" :show-project="showProject" />
      </ul>
    </slot>
  </div>
</template>

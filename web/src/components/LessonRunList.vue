<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { reactive } from 'vue'
import { relTime } from '../format'
import type { LessonProject } from '../generated/views'
import { nextRunText, runCost, runsLine, splitOutcome } from '../lessonRuns'
import { useNow } from '../live'
import DataList, { type DataListColumn } from '../ui/DataList.vue'
import LessonRunNow from './LessonRunNow.vue'
import RelTime from './RelTime.vue'

// LessonRunList is Runs of the Lessons page: each listed project's last run,
// outcome, cost, next run and Run now. An outcome may quote the agent: plain
// text. The reasons of dropped proposals open in the row.
defineProps<{ projects: LessonProject[] }>()
const emit = defineEmits<{ requested: [] }>()
const now = useNow()
const open = reactive<Record<string, boolean>>({})
const key = (p: LessonProject) => `${p.namespace}/${p.name}`
const outcome = (p: LessonProject) => splitOutcome(p.lastOutcome)

const columns: DataListColumn[] = [
  { key: 'name', label: 'Project' },
  { key: 'lastRun', label: 'Last run', class: 'tablet:whitespace-nowrap' },
  { key: 'outcome', label: 'Outcome' },
  { key: 'cost', label: 'Cost', numeric: true },
  { key: 'nextRun', label: 'Next run', class: 'tablet:whitespace-nowrap' },
  { key: 'action', label: 'Action' },
]
</script>

<template>
  <section class="grid min-w-0 gap-2" aria-label="Runs" data-lesson-runs>
    <p class="m-0 text-meta text-(--text-2)" data-lesson-runs-line>{{ runsLine(projects) }}</p>
    <DataList :columns="columns" :rows="projects" :row-key="key" :expanded="(p) => !!open[key(p)]">
      <template #cell-name="{ row }">
        <span class="font-semibold wrap-anywhere" :data-lesson-run="row.name">{{ row.name }}</span>
      </template>
      <template #cell-lastRun="{ row }">
        <RelTime v-if="row.lastRun" short :time="row.lastRun" />
        <span v-else class="faint">Not run so far</span>
      </template>
      <template #cell-outcome="{ row }">
        <span class="wrap-anywhere">
          <template v-if="!row.lastRun && !row.lastOutcome">Not run so far</template>
          <UButton
            v-else-if="outcome(row).reasons.length"
            color="neutral"
            variant="link"
            class="min-h-11 px-0 text-left text-(--link) tablet:min-h-0"
            :aria-expanded="!!open[key(row)]"
            :aria-label="`Reasons of dropped proposals of ${row.name}`"
            data-lesson-run-reasons
            @click="open[key(row)] = !open[key(row)]"
          >
            {{ outcome(row).short }}
          </UButton>
          <template v-else>{{ outcome(row).short || '—' }}</template>
        </span>
      </template>
      <template #cell-cost="{ row }">{{ runCost(row) }}</template>
      <template #cell-nextRun="{ row }">{{ nextRunText(row, now, relTime) }}</template>
      <template #cell-action="{ row }">
        <LessonRunNow v-if="row.canRun" :project="row" @requested="emit('requested')" />
      </template>
      <template #detail="{ row }">
        <ul class="m-0 list-none p-0 text-meta wrap-anywhere" :aria-label="`Reasons of dropped proposals of ${row.name}`">
          <li v-for="(reason, i) in outcome(row).reasons" :key="i">{{ reason }}</li>
        </ul>
      </template>
    </DataList>
  </section>
</template>

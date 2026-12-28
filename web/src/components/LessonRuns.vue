<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UCollapsible from '@nuxt/ui/components/Collapsible.vue'
import { relTime } from '../format'
import type { LessonProject } from '../generated/views'
import { nextRunText } from '../lessonRuns'
import { useNow } from '../live'
import RelTime from './RelTime.vue'

// LessonRuns: each listed project's last lessons run with its outcome, and
// the next one. Closed at first when many projects would push the proposals
// down. An outcome may quote the agent: plain text.
defineProps<{ projects: LessonProject[] }>()
const now = useNow()
</script>

<template>
  <UCollapsible :default-open="projects.length <= 3" class="mb-3 min-w-0" data-lesson-runs>
    <template #default="{ open }">
      <UButton
        color="neutral"
        variant="ghost"
        size="sm"
        label="Weekly runs"
        icon="i-lucide-history"
        :trailing-icon="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
        class="-ml-2 w-fit"
      />
    </template>
    <template #content>
      <ul class="m-0 list-none divide-y divide-(--border) p-0 text-meta" aria-label="Weekly runs">
        <li v-for="p in projects" :key="`${p.namespace}/${p.name}`" class="flex min-w-0 flex-wrap gap-x-3 gap-y-0.5 py-1.5" :data-lesson-run="p.name">
          <span class="font-semibold [overflow-wrap:anywhere]">{{ p.name }}</span>
          <span class="min-w-0 [overflow-wrap:anywhere] text-(--text-2)">
            <template v-if="p.lastRun">Last run <RelTime :time="p.lastRun" /><template v-if="p.lastOutcome">: {{ p.lastOutcome }}</template></template>
            <template v-else>Not run so far</template>
          </span>
          <span class="text-(--text-2)">{{ nextRunText(p, now, relTime) }}</span>
        </li>
      </ul>
    </template>
  </UCollapsible>
</template>

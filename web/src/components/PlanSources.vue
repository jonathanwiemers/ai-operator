<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import { computed, ref } from 'vue'
import type { PlanWebSource } from '../generated/api'
import { helpfulLabel, turnsLabel } from '../webSources'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'
import RelTime from './RelTime.vue'

// A plan's Sources tab (R5 of "Desk: the plan chat shows which websites its
// research used"): every web page of the plan's turns in the status order
// (already ranked), 20 at a time with Show more at the bottom. Titles and
// notes come from web pages and render as plain text; links are http(s)
// only, nofollow.
const PAGE = 20
const props = defineProps<{ webSources: PlanWebSource[] }>()
const limit = ref(PAGE)
const shown = computed(() => props.webSources.slice(0, limit.value))
</script>

<template>
  <section class="card flex min-w-0 flex-col gap-2 px-4 py-3.5" aria-label="Sources" data-plan-sources>
    <header class="flex min-h-11 items-center"><h2 class="m-0 text-base">Sources</h2></header>
    <UEmpty v-if="!webSources.length" icon="i-lucide-globe" variant="naked" size="sm" data-sources-empty
      title="No web sources yet. The planner looks things up on the web when the project turns on web research." />
    <ol v-else class="m-0 flex list-none flex-col gap-3 p-0 text-[13px]">
      <li v-for="(s, i) in shown" :key="s.url" class="flex min-w-0 gap-2" data-plan-source>
        <span class="w-6 flex-none text-right tabular-nums text-dimmed">{{ i + 1 }}.</span>
        <div class="flex min-w-0 flex-col gap-0.5">
          <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
            <ExtLink :href="s.url" nofollow class="min-w-0 break-words">{{ s.title || s.host }}</ExtLink>
            <span class="text-dimmed" data-source-host>{{ s.host }}</span>
          </div>
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-dimmed">
            <Badge :tone="helpfulLabel(s.best).tone">{{ helpfulLabel(s.best).text }}</Badge>
            <span>{{ turnsLabel(s.turns) }}</span>
            <RelTime :time="s.lastAt" />
          </div>
          <p v-if="s.usedFor" class="m-0 break-words">{{ s.usedFor }}</p>
        </div>
      </li>
    </ol>
    <UButton v-if="webSources.length > limit" class="w-fit" size="sm" color="neutral" variant="link" label="Show more"
      data-sources-more @click="limit += PAGE" />
  </section>
</template>

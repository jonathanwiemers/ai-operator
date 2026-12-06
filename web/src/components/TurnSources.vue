<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UCollapsible from '@nuxt/ui/components/Collapsible.vue'
import { computed } from 'vue'
import type { TurnWeb } from '../generated/store'
import { helpfulLabel, sortedSources, turnSourcesLabel } from '../webSources'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'

// TurnSources is a Planner answer's collapsed Sources list (R4 of "Desk:
// the plan chat shows which websites its research used"): the turn's pages
// by rating, then its searches. Titles, notes and searches come from web
// pages and render as plain text; links are http(s) only, nofollow.
const props = defineProps<{ web: TurnWeb }>()
const label = computed(() => turnSourcesLabel(props.web))
const sources = computed(() => sortedSources(props.web.sources))
</script>

<template>
  <UCollapsible v-if="label" class="min-w-0" data-turn-sources>
    <template #default="{ open }">
      <UButton color="neutral" variant="ghost" size="sm" :label="label" icon="i-lucide-globe"
        :trailing-icon="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'" class="-ml-2 w-fit" data-turn-sources-toggle />
    </template>
    <template #content>
      <div class="flex flex-col gap-2 pt-1 text-[13px]">
        <ul v-if="sources.length" class="m-0 flex list-none flex-col gap-2 p-0" aria-label="Sources">
          <li v-for="(s, i) in sources" :key="`${i}-${s.url}`" class="flex min-w-0 flex-col gap-0.5" data-source-row>
            <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
              <Badge :tone="helpfulLabel(s.helpful).tone">{{ helpfulLabel(s.helpful).text }}</Badge>
              <ExtLink :href="s.url" nofollow class="min-w-0 break-words">{{ s.title || s.host }}</ExtLink>
              <span class="text-dimmed" data-source-host>{{ s.host }}</span>
            </div>
            <p v-if="s.usedFor" class="m-0 break-words">{{ s.usedFor }}</p>
            <p v-if="!s.opened || s.by === 'planner'" class="m-0 text-xs text-dimmed">
              <span v-if="!s.opened" data-source-not-opened>not opened</span>
              <span v-else data-source-by-planner>opened by the planner</span>
            </p>
          </li>
        </ul>
        <div v-if="web.searches?.length" data-turn-searches>
          <h3 class="m-0 text-xs font-semibold text-dimmed">Searches</h3>
          <ul class="m-0 list-disc pl-5">
            <li v-for="(q, i) in web.searches" :key="i" class="break-words">{{ q }}</li>
          </ul>
        </div>
      </div>
    </template>
  </UCollapsible>
</template>

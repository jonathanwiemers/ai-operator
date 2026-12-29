<script setup lang="ts" generic="T">
import USkeleton from '@nuxt/ui/components/Skeleton.vue'
import { computed } from 'vue'
import { isOld, type Part, type Parts } from '../metricsParts'

// One request's sections on the Metrics page (docs/contributing/web-ui.md,
// "Metrics page"): until its first answer a placeholder per section, with the
// section's heading and about its later height, then the slot with the data
// and the filters it was loaded with. A failed part shows nothing. Figures of
// older filters are dimmed while newer ones are on the page: their text takes
// --text-3, which keeps its contrast, and only the charts fade.
const props = defineProps<{
  parts: Parts
  part: Part<T>
  // sections are the placeholders: heading and height classes.
  sections: [title: string, height: string][]
  tiles?: boolean
}>()

const old = computed(() => isOld(props.parts, props.part))
// Nuxt UI's --ui-text-* are resolved on :root, so they need their own
// override. An alert's description is at 90% opacity, too little contrast here.
const dimmed = [
  'text-(--text-3) [--link:var(--text-3)] [--text-2:var(--text-3)] [--text:var(--text-3)]',
  '[--ui-text:var(--text-3)] [--ui-text-highlighted:var(--text-3)] [--ui-text-muted:var(--text-3)] [--ui-text-toned:var(--text-3)]',
  '[&_:is(canvas,i)]:opacity-40 [&_[data-slot=description]]:opacity-100',
]
const filters = computed(() => props.part.filters!)
</script>

<template>
  <div
    v-if="part.data"
    :aria-busy="old || undefined"
    :class="old && dimmed"
  >
    <slot :data="part.data" :filters="filters" :filtered="!!(filters.kind || filters.engine)" :project="filters.project" />
  </div>
  <template v-else-if="part.state === 'loading'">
    <div v-if="tiles" class="stat-tiles desktop:grid-cols-6" aria-busy="true">
      <USkeleton v-for="n in 6" :key="n" class="h-24" aria-hidden="true" />
    </div>
    <section v-for="[title, height] in sections" :key="title" class="section" :aria-label="title" aria-busy="true" data-metrics-loading>
      <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2>{{ title }}</h2>
        <span class="faint">Loading…</span>
      </div>
      <USkeleton :class="height" aria-hidden="true" />
    </section>
  </template>
</template>

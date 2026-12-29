<script setup lang="ts" generic="K extends PartName">
import USkeleton from '@nuxt/ui/components/Skeleton.vue'
import { computed, inject } from 'vue'
import { isOld, partsKey, type Part, type PartData, type PartName } from '../metricsParts'
import { sectionLabel, type SectionId } from '../metricsTabs'

// One request's sections on the Metrics page (docs/contributing/web-ui.md,
// "Metrics page"): until its first answer a placeholder per section, with the
// section's heading, its anchor and about its later height, then the slot
// with the data and the filters it was loaded with. A failed part says so
// under its headings. Figures of older filters are dimmed while newer ones
// are on the tab: their text takes --text-3, which keeps its contrast, and
// only the charts fade.
const props = defineProps<{
  part: K
  // sections are the placeholders: section and height classes.
  sections?: [id: SectionId, height: string][]
  // tiles is how many stat tiles come first.
  tiles?: number
}>()

const { parts, shown } = inject(partsKey)!
const part = computed(() => parts[props.part] as Part<PartData[K]>)
const old = computed(() => isOld(parts, shown.value, part.value))
// Nuxt UI's --ui-text-* are resolved on :root, so they need their own
// override. An alert's description is at 90% opacity, too little contrast here.
const dimmed = [
  'text-(--text-3) [--link:var(--text-3)] [--text-2:var(--text-3)] [--text:var(--text-3)]',
  '[--ui-text:var(--text-3)] [--ui-text-highlighted:var(--text-3)] [--ui-text-muted:var(--text-3)] [--ui-text-toned:var(--text-3)]',
  '[&_:is(canvas,i,svg)]:opacity-40 [&_[data-slot=description]]:opacity-100',
]
const filters = computed(() => part.value.filters!)
</script>

<template>
  <div v-if="part.data" class="min-w-0" :aria-busy="old || undefined" :class="old && dimmed">
    <slot :data="(part.data as PartData[K])" :filters="filters" :filtered="!!(filters.kind || filters.engine)" :project="filters.project" />
  </div>
  <div v-else class="min-w-0">
    <div v-if="tiles && part.state === 'loading'" class="stat-tiles" aria-busy="true">
      <USkeleton v-for="n in tiles" :key="n" class="h-30 tablet:h-24" aria-hidden="true" />
    </div>
    <section
      v-for="[id, height] in sections"
      :key="id"
      class="section"
      :aria-labelledby="id"
      :aria-busy="part.state === 'loading' || undefined"
      :data-metrics-loading="part.state === 'loading' || undefined"
      :data-metrics-failed="part.state === 'failed' || undefined"
    >
      <div class="section-head flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2 :id="id">{{ sectionLabel(id) }}</h2>
        <span v-if="part.state === 'loading'" class="faint">Loading…</span>
      </div>
      <USkeleton v-if="part.state === 'loading'" :class="height" aria-hidden="true" />
      <p v-else class="faint m-0 py-2">These figures could not be loaded. Reload the page to try again.</p>
    </section>
  </div>
</template>

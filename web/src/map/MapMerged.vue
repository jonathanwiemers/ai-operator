<script setup lang="ts">
// What stands in a milestone in place of its merged issues while their rows are
// too low to read: how many there are and, if all of them fit, their numbers.
// It lies over the area of those rows, so it keeps to it on every frame of a
// zoom. It is a picture of what the milestone's name and bar say already: no
// target, and nothing for a screen reader.
//
// What does not fit whole is left out by the layout alone, whatever the size of
// the text: it wraps into a column, or a row, that nobody sees.
import { computed } from 'vue'
import type { MapCard } from '../generated/views'
import MapMark from './MapMark.vue'
import type { Area } from './places'

const props = defineProps<{ cards: MapCard[]; area: Area }>()
const percent = (v: number) => `${v * 100}%`
const style = computed(() => ({ left: percent(props.area.x), top: percent(props.area.y), width: percent(props.area.w), height: percent(props.area.h) }))
// One that was closed or skipped is done, and not merged.
const counts = computed(() =>
  (['merged', 'closed', 'skipped'] as const)
    .map((word) => ({ word, n: props.cards.filter((c) => (c.issueInfo?.state === 'closed' || c.issueInfo?.state === 'skipped' ? c.issueInfo.state : 'merged') === word).length }))
    .filter((c) => c.n),
)
const numbers = computed(() => props.cards.map((c) => `#${c.iid}`))
const columns = computed(() => ({ gridTemplateColumns: `repeat(auto-fill, ${Math.max(...numbers.value.map((n) => n.length))}ch)` }))
</script>

<template>
  <div class="absolute flex flex-col flex-wrap content-start gap-x-4 overflow-clip text-map-note text-(--text-2) *:w-full *:shrink-0" :style="style" aria-hidden="true" data-map-merged>
    <!-- The first of a column never wraps, so the count comes second. -->
    <span class="h-0" />
    <div class="flex flex-wrap gap-x-2">
      <span v-for="c in counts" :key="c.word" class="flex h-[1.3em] max-w-full flex-wrap content-start items-center gap-x-1 gap-y-2 overflow-clip" data-map-merged-count>
        <MapMark :mark="c.word === 'merged' ? 'done' : 'off'" :class="c.word === 'merged' && 'text-(--tone-success-fg)'" />
        <span>{{ c.n }}</span><span>{{ c.word }}</span>
      </span>
    </div>
    <div class="grid gap-x-[1ch] font-mono" :style="columns" data-map-merged-numbers><span v-for="n in numbers" :key="n">{{ n }}</span></div>
  </div>
</template>

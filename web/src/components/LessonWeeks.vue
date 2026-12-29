<script setup lang="ts">
import { computed } from 'vue'
import type { LessonWeek } from '../generated/views'
import { weeksBox as b, weeksChart } from '../lessonResults'

// LessonWeeks is the share of issues with a lesson's problem by week, with a
// dashed line where the lesson went live. Bars before it are outlined, bars
// after it are solid. A week without issues has a dash, not 0%. Every week is
// also there as text for a screen reader.
const props = defineProps<{ weeks: readonly LessonWeek[]; liveAt?: string }>()
const chart = computed(() => weeksChart(props.weeks, props.liveAt))
// The word stands on the side of the line that has room.
const flip = computed(() => (chart.value.line ?? 0) < 30)
</script>

<template>
  <figure class="relative m-0 grid max-w-[396px] min-w-0 gap-1" data-lesson-weeks>
    <figcaption class="text-meta text-(--text-2)">Share of issues with the problem, by week</figcaption>
    <svg :viewBox="`0 0 ${b.width} ${b.height}`" class="block h-auto w-full" role="img" :aria-label="`Share of issues with the problem by week, from ${chart.first}${chart.last ? ` to ${chart.last}` : ''}`" font-size="11">
      <line x1="0" :x2="b.width" :y1="b.base" :y2="b.base" class="stroke-(--border-strong)" />
      <g v-for="w in chart.bars" :key="w.week">
        <rect
          v-if="w.height !== null"
          :x="w.x"
          :y="b.base - w.height"
          :width="w.width"
          :height="w.height"
          rx="1"
          :class="w.after ? 'fill-(--tone-progress-fg) stroke-(--tone-progress-fg)' : 'fill-(--tone-muted-bg) stroke-(--tone-muted-fg)'"
          :data-after="w.after || undefined"
          data-week-bar
        />
        <text :x="w.x + w.width / 2" :y="b.base - (w.height ?? 0) - 4" text-anchor="middle" class="fill-(--text-2)">{{ w.label }}</text>
      </g>
      <template v-if="chart.line !== null">
        <line :x1="chart.line" :x2="chart.line" y1="0" :y2="b.base" stroke-dasharray="3 3" stroke-width="1.5" class="stroke-(--text)" data-week-live />
        <text :x="chart.line + (flip ? 5 : -5)" y="9" :text-anchor="flip ? 'start' : 'end'" class="fill-(--text)">live</text>
      </template>
      <text x="0" :y="b.height - 6" class="fill-(--text-3)">{{ chart.first }}</text>
      <text :x="b.width" :y="b.height - 6" text-anchor="end" class="fill-(--text-3)">{{ chart.last }}</text>
    </svg>
    <ul class="sr-only" aria-label="The weeks">
      <li v-for="w in chart.bars" :key="w.week">{{ w.text }}</li>
    </ul>
  </figure>
</template>

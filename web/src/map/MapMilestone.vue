<script setup lang="ts">
// A milestone, or the loose issues, on the live map: a sheet with its text and
// its bar on top. The issues in it are cards of their own. Without any the
// sheet is a card like the others.
import { computed } from 'vue'
import { barWords, markOf, type Mark } from './describe'
import { lines, type Face } from './face'
import MapHead from './MapHead.vue'
import MapLinks from './MapLinks.vue'
import MapMark from './MapMark.vue'
import MapCardNeeds from './MapCardNeeds.vue'
import MapPaper from './MapPaper.vue'

const props = defineProps<Face>()
const holds = computed(() => props.head !== undefined)
const top = computed(() => ({ ...props.room, h: props.head ? Math.floor(props.room.w * props.head) - 4 : props.room.h }))
const rows = computed(() => lines(top.value, holds.value ? 10 : 14))
const info = computed(() => props.card.milestoneInfo)
const count = computed(() => (props.card.kind === 'milestone' && info.value?.total ? `${info.value.merged}/${info.value.total}` : ''))
const more = computed(() => [props.card.kind === 'milestone' && info.value?.total ? '' : props.text.line, props.bar?.length ? barWords(props.bar) : '', ...props.text.facts.filter((f) => !f.label.includes('need')).map((f) => `${f.label}: ${f.text}`)].filter(Boolean).join(' · '))
const needs = computed(() => props.card.needs ?? [])
const links = computed(() => props.step > 2)
// high: the milestone of a window that is higher than wide. Its links stand in
// the first row, and the title has the whole width, on two lines if it needs.
const high = computed(() => (props.head ?? 0) > 0.2)
const titled = computed(() => {
  if (!holds.value) return props.room.whole ? 3 : 1
  const { h, line } = top.value
  return high.value && rows.value > 1 && h - 14 - line * 1.4 >= line * 2.24 ? 2 : 1
})
const signs: Record<Mark, string> = { needs: 'text-(--map-needs)', run: 'text-(--tone-progress-fg)', done: 'text-(--tone-success-fg)', fail: 'text-(--tone-danger-fg)', pause: 'text-(--text-2)', off: 'text-(--text-2)', wait: 'text-(--text-2)' }
const colour: Record<Mark, string> = { done: 'bg-(--tone-success-fg)', run: 'bg-(--tone-progress-fg)', needs: 'bg-(--map-needs)', fail: 'bg-(--tone-danger-fg)', wait: 'bg-(--map-rest)', pause: 'bg-(--map-rest)', off: 'bg-(--map-rest)' }
</script>

<template>
  <component :is="holds ? 'div' : MapPaper" :id="card.id" :room="top" :class="[holds && 'absolute top-0 left-0 flex flex-col overflow-clip', [holds ? 'px-[calc(2.258%-1px)]' : 'px-3', rows > 4 ? 'gap-1 pt-3' : rows ? 'gap-0.5 pt-1.5' : 'px-1'], !holds && (rows > 2 ? 'pb-3' : 'pb-1')]" :style="holds ? { width: `${room.w}px`, height: `${top.h}px` } : undefined">
    <div v-if="rows > 1" class="flex min-w-0 items-center gap-2">
      <MapHead :face="{ card, text, step }"><span v-if="count" class="font-mono text-map-note text-(--text-2)" data-map-count>{{ count }}</span><MapLinks v-if="links && high" :card="card" :step="step" /></MapHead>
    </div>
    <div v-if="rows" class="flex min-w-0 items-center gap-2">
      <MapMark v-if="rows < 2" :mark="markOf(card, text.tone)" class="text-map" :class="signs[markOf(card, text.tone)]" />
      <span class="min-w-0 font-medium" :class="[['', 'truncate', 'line-clamp-2 [overflow-wrap:anywhere]', 'line-clamp-3 [overflow-wrap:anywhere]'][titled], rows < 2 ? 'text-map' : step > 3 ? 'text-map-lead' : 'text-map-title']" data-map-title>{{ card.title }}</span>
      <span v-if="rows < 2 && count && room.w > 200" class="ms-auto font-mono text-map-note text-(--text-2)">{{ count }}</span>
      <span v-if="links && !(high && rows > 1)" class="ms-auto flex shrink-0 gap-1.5"><MapLinks :card="card" :step="step" /></span>
    </div>
    <div v-if="rows > 5 && needs.length"><MapCardNeeds :needs="needs" :most="3" class="flex-nowrap!" /></div>
    <span v-else-if="more && rows > (holds ? 4 : 2)" class="truncate text-map text-(--text-2)">{{ more }}</span>
    <div v-if="bar?.length" class="my-auto flex h-1 shrink-0 gap-[3px]" data-map-bar aria-hidden="true">
      <span v-for="(s, i) in bar" :key="i" class="min-w-px rounded-full" :class="colour[s.mark]" :style="{ flexGrow: s.n, flexBasis: 0 }" :data-mark="s.mark" />
    </div>
  </component>
</template>

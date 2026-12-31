<script setup lang="ts">
// A project on the live map: a small tile with its name and its state, a little
// larger above its milestone at work. Close up a card with its links. Its size
// is in places.ts, its colour in MapCardView.vue.
import { computed } from 'vue'
import { markOf } from './describe'
import { closeUp, fitting, markText, needsIn, unnamed, type Face } from './face'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapMark from './MapMark.vue'
import MapCardNeeds from './MapCardNeeds.vue'
import MapPaper from './MapPaper.vue'

const props = defineProps<Face>()
const mark = computed(() => markOf(props.card, props.text.tone))
const needs = computed(() => props.card.needs ?? [])
const rows = computed(() => Math.floor((props.room.h - 5) / props.room.line))
// word is its state, with how much needs its owner, as far as there is room.
const word = computed(() => {
  const n = props.card.projectInfo?.state.needs?.count || needs.value.length
  const all = mark.value === 'needs' ? [`Needs you: ${n}`, `${n}`] : [props.text.word]
  return fitting(all, props.room.w - 20 - props.room.line, props.room.line)
})
</script>

<template>
  <MapPaper v-if="closeUp(props)" :id="card.id" :room="room" class="gap-y-2 py-3 ps-4 pe-3">
    <template #header><MapHead :face="{ card, text, step }" :links="room" /></template>
    <MapCardNeeds v-if="needs.length" :card="card" :needs="needs" :most="needsIn(room)" />
    <span class="truncate font-medium" :class="step > 3 ? 'text-map-lead' : 'text-map-title'">{{ card.title }}</span>
    <span class="truncate text-map text-(--text-2)">{{ text.line }}</span>
    <template #footer><MapFacts :face="{ card, text, room, now, connected }" :taken="needs.length ? 7 : 5" /></template>
  </MapPaper>
  <!-- Too small for its name: the sign of its state. -->
  <MapMark v-else-if="unnamed(room)" :mark="mark" class="absolute inset-0 m-auto text-map-note" :class="markText[mark]" />
  <!-- With a single row the sign of its state is at the end of it. -->
  <MapPaper v-else :id="card.id" :room="room" :fill="form === 'project'" :class="[room.w < 100 ? 'px-1' : 'px-2.5', rows > 2 ? 'pt-1 pb-1.5' : rows > 1 ? 'pt-0.5 pb-1.5' : mark === 'wait' ? 'justify-center' : 'justify-center pe-4!']">
    <template #header><MapMark v-if="rows < 2 && mark !== 'wait'" :mark="mark" class="absolute inset-y-0 right-1 my-auto size-2.5!" /><span class="min-w-0 font-medium [overflow-wrap:anywhere]" :class="[rows > 2 ? 'line-clamp-2' : 'truncate', rows > 3 && room.w > 120 ? 'text-map-title' : room.w < 60 ? 'text-map-note' : 'text-map']">{{ card.title }}</span></template>
    <span v-if="rows > 1" class="flex items-center gap-1 text-map-note"><MapMark :mark="mark" /><span class="truncate">{{ word }}</span></span>
    <span v-if="rows > 5 && mark !== 'needs' && text.line !== text.word" class="mt-0.5 truncate text-map-note">{{ text.line }}</span>
  </MapPaper>
</template>

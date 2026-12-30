<script setup lang="ts">
// A project on the live map: a small pill with its state and its name. Close
// up a card with its links.
import { computed } from 'vue'
import { markOf } from './describe'
import { closeUp, needsIn, type Face } from './face'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapMark from './MapMark.vue'
import MapCardNeeds from './MapCardNeeds.vue'
import MapPaper from './MapPaper.vue'

const props = defineProps<Face>()
const mark = computed(() => markOf(props.card, props.text.tone))
const needs = computed(() => props.card.needs ?? [])
// asks: something in the project needs you, not only an item of its own.
const asks = computed(() => props.text.tone === 'warning')
const two = computed(() => props.room.h >= props.room.line * 2 + 8 && props.text.line !== props.text.word)
const colour = { needs: '', run: 'text-(--tone-progress-fg)', done: '', fail: 'text-(--tone-danger-fg)', pause: 'text-(--text-2)', off: '', wait: 'text-(--map-rest)' }
</script>

<template>
  <MapPaper v-if="closeUp(props)" :id="card.id" :room="room" class="gap-y-2 py-3 ps-4 pe-3">
    <template #header><MapHead :face="{ card, text, step }" :links="room" /></template>
    <MapCardNeeds v-if="needs.length" :needs="needs" :most="needsIn(room)" />
    <span class="truncate font-medium" :class="step > 3 ? 'text-map-lead' : 'text-map-title'">{{ card.title }}</span>
    <span class="truncate text-map text-(--text-2)">{{ text.line }}</span>
    <template #footer><MapFacts :face="{ card, text, room, now, connected }" :taken="needs.length ? 7 : 5" /></template>
  </MapPaper>
  <MapPaper v-else :id="card.id" :room="room" :middle="!two" class="px-3" :class="two && 'py-1.5'">
    <template #header>
      <span class="flex w-full min-w-0 items-center gap-1.5" :style="two ? undefined : { height: `${Math.min(room.h, room.line * 2)}px` }">
        <MapMark :mark="mark" class="text-map" :class="!asks && colour[mark]" />
        <span class="min-w-0 truncate font-medium" :class="two ? 'text-map-title' : 'text-map'">{{ card.title }}</span>
        <span v-if="room.w >= (asks ? 220 : 200) && !two" class="ms-auto shrink-0 ps-1 text-map-note" :class="!asks && 'text-(--text-2)'">{{ text.word }}</span>
      </span>
    </template>
    <span v-if="two" class="truncate ps-[calc(1.1em+0.375rem)] text-map-note" :class="!asks && 'text-(--text-2)'">{{ text.line }}</span>
  </MapPaper>
</template>

<script setup lang="ts">
// A release on the live map: a station on its milestone's track, filled once
// it is out, with its version or the issue it comes after. Close up a card.
import { computed } from 'vue'
import { closeUp, type Face } from './face'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapPaper from './MapPaper.vue'
import MapStation from './MapStation.vue'

const props = defineProps<Face>()
const info = computed(() => props.card.releaseInfo)
const look = computed(() => (props.card.state === 'done' ? 'done' : props.card.state === 'failed' ? 'fail' : props.next ? 'next' : 'later'))
// label is the longest of its words that fits whole, or none.
const label = computed(() => {
  const after = info.value?.afterIssue
  const all = props.card.state === 'done' ? [info.value?.version || props.text.word] : props.card.state === 'failed' || props.card.state === 'running' || !after ? [props.text.word] : [`after #${after}`, `#${after}`]
  const { w, h, line } = props.room
  // A letter of the monospace type is 0.41 of a line wide.
  return h < line + 16 ? '' : (all.find((t) => t.length * line * 0.41 + 8 <= w) ?? '')
})
</script>

<template>
  <MapPaper v-if="closeUp(props)" :id="card.id" :room="room" class="gap-y-2 py-3 ps-4 pe-3">
    <template #header><MapHead :face="{ card, text, step }" :links="room" /></template>
    <span class="line-clamp-2 font-medium [overflow-wrap:anywhere]" :class="step > 3 ? 'text-map-lead' : 'text-map-title'">{{ card.title }}</span>
    <span v-if="text.line" class="truncate text-map text-(--text-2)">{{ text.line }}</span>
    <template #footer><MapFacts :face="{ card, text, room, now, connected }" :taken="5" /></template>
  </MapPaper>
  <MapStation v-else class="absolute inset-x-0 top-0" :look="look" :label="label" :high="Math.min(16, room.h)" />
</template>

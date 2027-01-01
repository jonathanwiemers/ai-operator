<script setup lang="ts">
// A finished milestone on the shelf of a project's map: a line with its number, its title,
// its merged issues, its version and when it was done, as far as they fit.
import { computed } from 'vue'
import { textWidth, type ShelfFace } from './face'
import MapMark from './MapMark.vue'
import MapPaper from './MapPaper.vue'
import { lineShows, saidBy } from './past'

const props = defineProps<ShelfFace>()
// What is left of the line beside its padding, its sign and its number.
const free = computed(() => props.room.w - 20 - props.room.line * 1.4 - textWidth(props.text.ref, props.room))
const shows = computed(() => lineShows(props.card.title, saidBy(props.card, props.now), free.value, (t) => textWidth(t, props.room)))
</script>

<template>
  <MapPaper :id="card.id" :room="room" middle class="px-2">
    <template #header>
      <span class="flex w-full items-center gap-1" :style="{ height: `${room.h}px` }">
        <MapMark :mark="text.mark" class="text-map-note" />
        <span class="shrink-0 font-mono text-map-note">{{ text.ref }}</span>
        <span class="min-w-0 truncate ps-1 text-map font-medium" data-map-name>{{ card.title }}</span>
        <span class="ms-auto flex shrink-0 gap-3 ps-3 text-map-note empty:hidden">
          <span v-if="shows.issues">{{ shows.issues }}</span>
          <span v-if="shows.version" class="font-mono">{{ shows.version }}</span>
          <span v-if="shows.time">{{ shows.time }}</span>
        </span>
      </span>
    </template>
  </MapPaper>
</template>

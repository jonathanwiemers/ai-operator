<script setup lang="ts">
// A running pipeline on the live map: a smaller circle, without the arcs of an
// agent. When it ends, it goes, and the merge request takes its colour.
import { fitting, type Face } from './face'
import MapLinks from './MapLinks.vue'
import MapMark from './MapMark.vue'

defineProps<Face>()
</script>

<template>
  <div class="absolute top-1/2 left-1/2 flex -translate-1/2 flex-col items-center justify-center gap-1 overflow-clip rounded-full text-center" :style="{ width: `${room.w}px`, height: `${room.h}px`, paddingInline: `${room.w * 0.12}px` }" data-map-words>
    <MapMark v-if="room.w < room.line * 1.25" mark="run" class="text-map text-(--tone-progress-fg)" />
    <span v-else class="text-map-note font-medium">{{ room.w < 96 ? 'CI' : 'Pipeline' }}</span>
    <span v-if="room.w >= 72 && fitting([text.word], room.w * 0.76, room.line)" class="text-map-note text-(--tone-progress-fg)">{{ text.word }}</span>
    <span v-if="step > 2" class="line-clamp-3 text-map-note text-(--text-2)">{{ text.line }}</span>
    <span v-if="step > 2" class="mt-1 flex gap-1.5"><MapLinks :card="card" :step="step" :room="room" /></span>
  </div>
</template>

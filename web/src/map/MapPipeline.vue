<script setup lang="ts">
// A running pipeline on the live map: a smaller circle, without the arcs of an
// agent. With its jobs it is a ring with a part for each and how many passed. When
// it ends, it goes, and the merge request takes its colour.
import { computed } from 'vue'
import { fitting, type Face } from './face'
import { jobsCount } from './jobs'
import MapLinks from './MapLinks.vue'
import MapMark from './MapMark.vue'
import MapRing from './MapRing.vue'

const props = defineProps<Face>()
const jobs = computed(() => props.card.pipelines?.[0]?.jobs)
const count = computed(() => fitting([jobsCount(jobs.value)], props.room.w * 0.76, props.room.line))
</script>

<template>
  <MapRing v-if="jobs" :jobs="jobs" :size="room.w" class="absolute inset-0 size-full" />
  <div class="absolute top-1/2 left-1/2 flex -translate-1/2 flex-col items-center justify-center gap-1 overflow-clip rounded-full text-center" :style="{ width: `${room.w}px`, height: `${room.h}px`, paddingInline: `${room.w * (jobs ? 0.15 : 0.12)}px` }" data-map-words>
    <!-- A ring too small for words has no room for a sign either: it is one. -->
    <template v-if="room.w < room.line * 1.25"><MapMark v-if="!jobs" mark="run" class="text-map text-(--word)" /></template>
    <span v-else-if="!count || room.w >= 72" class="text-map-note font-medium">CI</span>
    <span v-if="count" class="text-map-note" data-map-jobs-count>{{ count }}</span>
    <span v-else-if="room.w >= 72 && fitting([text.word], room.w * 0.76, room.line)" class="text-map-note text-(--word)">{{ text.word }}</span>
    <span v-if="step > 2" class="line-clamp-3 text-map-note text-(--text-2)">{{ text.line }}</span>
    <span v-if="step > 2" class="mt-1 flex gap-1.5"><MapLinks :card="card" :step="step" :room="room" /></span>
  </div>
</template>

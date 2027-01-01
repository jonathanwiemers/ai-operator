<script setup lang="ts">
// The CI jobs of a pipeline as a ring with a part per job
// (docs/contributing/live-map-design.md, "The ring"). It fills the box its parent
// gives it and knows nothing of the card around it. Each part stands on the ground
// of that card, with a gap to the next one: a solid one passed, failed or runs, an
// outline waits, a thin line did not run. The parent says the same in words.
import { computed } from 'vue'
import type { CIJobs } from '../generated/api'
import { stateLook } from './face'
import { partMark, ringOf, ringPaths, type JobPart } from './jobs'

// size is how large the ring is about to be drawn, in pixels: its lines are as
// strong as that asks for. moves: it is the sign of the step an issue is at, and what
// runs in it moves.
const props = defineProps<{ jobs?: CIJobs; size: number; moves?: boolean }>()

const parts = computed(() => ringPaths(ringOf(props.jobs), props.size))
// What runs moves as one, so a ring has one animation at most.
const groups = computed(() => {
  const states = [...new Set(parts.value.map((p) => p.state))]
  return states.map((state: JobPart) => ({ state, d: parts.value.filter((p) => p.state === state).map((p) => p.d) }))
})
</script>

<template>
  <svg v-if="parts.length" :viewBox="`0 0 ${size} ${size}`" aria-hidden="true" data-map-ring>
    <g v-for="g in groups" :key="g.state" :class="[stateLook[partMark[g.state]], g.state === 'waiting' ? 'fill-none stroke-(--word)' : 'fill-(--word)', moves && g.state === 'running' && 'origin-center animate-[map-ring_2.4s_ease-in-out_infinite]']" fill-rule="evenodd" :data-ring-state="g.state">
      <path v-for="(d, n) in g.d" :key="n" :d="d" data-ring-part />
    </g>
  </svg>
</template>

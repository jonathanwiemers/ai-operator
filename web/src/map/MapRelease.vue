<script setup lang="ts">
// A release on the live map: a tile at the issue it comes after, whose diamond
// is all of it while its text does not fit, or in a long milestone on a phone a
// station of a track. Close up a card.
import { computed } from 'vue'
import { closeUp, fitting, type Face } from './face'
import { jobsLine } from './jobs'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapPaper from './MapPaper.vue'
import MapRing from './MapRing.vue'
import MapSeal from './MapSeal.vue'
import { nameOf } from './places'

const props = defineProps<Face>()
const info = computed(() => props.card.releaseInfo)
const mark = computed(() => props.text.mark)
const two = computed(() => props.room.h >= props.room.line * 1.85)
// beside: the diamond has room beside both rows. Else it stands in one of them.
const size = computed(() => Math.min(20, props.room.w - nameOf(props.card).length * 0.41 * props.room.line - 13))
const beside = computed(() => two.value && size.value >= 14)
// jobs are those of its pipeline while it is built and when that failed. says is
// what stands in the second row of a tile: how far they are, where that fits whole.
const jobs = computed(() => props.card.pipelines?.[0]?.jobs)
const says = computed(() => fitting([jobsLine(jobs.value)], props.room.w - (beside.value ? size.value + 17 : 18 + props.room.line * 0.8), props.room.line) || props.text.word)
// label is the longest of its words that fits whole, or none.
const label = computed(() => {
  const after = info.value?.afterIssue
  const all = props.card.state === 'done' ? [info.value?.version || props.text.word] : props.card.state === 'failed' || props.card.state === 'running' || !after ? [props.text.word] : [`after #${after}`, `#${after}`]
  const { w, h, line } = props.room
  // A letter of the monospace type is 0.41 of a line wide.
  return h < line + 16 ? '' : (all.find((t) => t.length * line * 0.41 + 2 <= w) ?? '')
})
</script>

<template>
  <MapPaper v-if="closeUp(props)" :id="card.id" :room="room" class="gap-y-2 p-3">
    <template #header><MapHead :face="{ card, text, step }" :links="room" seal /></template>
    <span class="line-clamp-2 font-medium [overflow-wrap:anywhere]" :class="step > 3 ? 'text-map-lead' : 'text-map-title'">{{ card.title }}</span>
    <span v-if="jobs" class="flex items-center gap-3 text-map text-(--text-2)" data-map-jobs-line><MapRing :jobs="jobs" :size="40" class="size-10 shrink-0" /><span class="line-clamp-2 [overflow-wrap:anywhere]">{{ text.line }}</span></span>
    <span v-else-if="text.line" class="truncate text-map text-(--text-2)">{{ text.line }}</span>
    <template #footer><MapFacts :face="{ card, text, room, now, connected }" :taken="jobs ? 7 : 5" /></template>
  </MapPaper>
  <!-- A tile: the diamond, its version or its name, and its state in a word. -->
  <MapPaper v-else-if="form === 'tag'" :id="card.id" :room="room" fill class="justify-center" :class="!beside && 'px-1.5'" :style="beside ? { paddingLeft: `${size + 11}px` } : undefined">
    <template #header>
      <span class="flex w-full min-w-0 items-center gap-1.5 text-map-note">
        <MapSeal v-if="beside" kind="release" :mark="mark" inked class="absolute! inset-y-0 left-1.5 my-auto" :style="{ height: `${size}px` }" :data-look="mark" />
        <MapSeal v-else-if="!two" kind="release" :mark="mark" inked class="h-[1.1em]" :data-look="mark" />
        <span class="shrink-0 font-medium" :class="info?.version && 'font-mono'">{{ nameOf(card) }}</span>
        <span v-if="!two && room.w > (nameOf(card).length + text.word.length) * room.line * 0.41 + room.line * 1.8" class="truncate">{{ text.word }}</span>
      </span>
    </template>
    <span v-if="two" class="flex items-center gap-1.5 text-map-note"><MapSeal v-if="!beside" kind="release" :mark="mark" inked class="h-[1.1em]" :data-look="mark" /><span class="truncate">{{ says }}</span></span>
  </MapPaper>
  <MapSeal v-else-if="form === 'mark'" kind="release" :mark="mark" class="absolute! inset-0 m-auto h-full" :data-look="mark" />
  <!-- Stations stand side by side, so their lines make the track. -->
  <div v-else class="absolute inset-x-0 top-0 grid justify-items-center gap-1">
    <div class="relative grid h-4 w-full place-items-center">
      <span class="absolute inset-x-0 h-px bg-(--border-strong)" />
      <MapSeal kind="release" :mark="mark" class="h-4" :data-look="mark" />
    </div>
    <span v-if="label" class="max-w-full truncate text-map-note text-(--text-2)" :class="label !== text.word && 'font-mono'">{{ label }}</span>
  </div>
</template>

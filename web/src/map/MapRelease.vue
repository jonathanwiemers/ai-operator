<script setup lang="ts">
// A release on the live map: a tile at the issue it comes after, whose diamond
// is all of it while its text does not fit, or in a long milestone on a phone a
// station of a track. The diamond is filled once it is out. Close up a card.
import { computed } from 'vue'
import { markOf, type Mark } from './describe'
import { closeUp, type Face } from './face'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapPaper from './MapPaper.vue'
import { nameOf } from './places'

const props = defineProps<Face>()
const info = computed(() => props.card.releaseInfo)
const mark = computed(() => markOf(props.card, props.text.tone))
const two = computed(() => props.room.h >= props.room.line * 1.85)
const diamond = computed(() => ['aspect-square shrink-0 rotate-45 rounded-xs border-[1.5px] border-current', ['wait', 'off', 'pause'].includes(mark.value) ? 'bg-(--surface)' : 'bg-current'])
// colours are those of a diamond without a tile.
const colours: Record<Mark, string> = { done: 'text-(--map-done)', run: 'text-(--map-run)', needs: 'text-(--map-needs)', fail: 'text-(--tone-danger-fg)', wait: 'text-(--map-rest)', off: 'text-(--map-rest)', pause: 'text-(--map-rest)' }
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
  <MapPaper v-if="closeUp(props)" :id="card.id" :room="room" class="gap-y-2 py-3 ps-4 pe-3">
    <template #header><MapHead :face="{ card, text, step }" :links="room" /></template>
    <span class="line-clamp-2 font-medium [overflow-wrap:anywhere]" :class="step > 3 ? 'text-map-lead' : 'text-map-title'">{{ card.title }}</span>
    <span v-if="text.line" class="truncate text-map text-(--text-2)">{{ text.line }}</span>
    <template #footer><MapFacts :face="{ card, text, room, now, connected }" :taken="5" /></template>
  </MapPaper>
  <!-- A tile: the diamond, its version or its name, and its state in a word. -->
  <MapPaper v-else-if="form === 'tag'" :id="card.id" :room="room" fill class="justify-center px-1.5">
    <template #header>
      <span class="flex w-full min-w-0 items-center gap-1.5 text-map-note">
        <span v-if="!two" class="h-[0.7em]" :class="diamond" :data-look="mark" />
        <span class="shrink-0 font-mono font-medium">{{ nameOf(card) }}</span>
        <span v-if="!two && room.w > (nameOf(card).length + text.word.length) * room.line * 0.41 + room.line * 1.8" class="truncate">{{ text.word }}</span>
      </span>
    </template>
    <span v-if="two" class="flex items-center gap-1.5 ps-px text-map-note"><span class="h-[0.7em]" :class="diamond" :data-look="mark" /><span class="truncate">{{ text.word }}</span></span>
  </MapPaper>
  <span v-else-if="form === 'mark'" class="absolute inset-0 m-auto h-[66%]" :class="[diamond, colours[mark]]" :data-look="mark" />
  <!-- Stations stand side by side, so their lines make the track. -->
  <div v-else class="absolute inset-x-0 top-0 grid justify-items-center gap-1">
    <div class="relative grid h-4 w-full place-items-center">
      <span class="absolute inset-x-0 h-px bg-(--border-strong)" />
      <span class="relative h-2.5" :class="[diamond, colours[mark]]" :data-look="mark" />
    </div>
    <span v-if="label" class="max-w-full truncate font-mono text-map-note text-(--text-2)">{{ label }}</span>
  </div>
</template>

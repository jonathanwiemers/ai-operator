<script setup lang="ts">
// A draft of a plan on the live map: a milestone to be. It names its requirements, a
// row each, as many as there is room for, and what the last change did to them. One
// undoes that on the plan's page and in the panel.
import { computed } from 'vue'
import { describe, removedNames } from './describe'
import { closeUp, lines, type Face } from './face'
import MapChange from './MapChange.vue'
import MapHead from './MapHead.vue'
import MapMark from './MapMark.vue'
import MapPaper from './MapPaper.vue'
import MapSeal from './MapSeal.vue'

const props = defineProps<Face>()
const close = computed(() => closeUp(props))
const info = computed(() => props.card.draftInfo)
const rows = computed(() => lines(props.room, 12))
const wide = computed(() => props.room.w > props.room.line * 13)
const removed = computed(() => (info.value?.removed?.length ? `Removed: ${removedNames(info.value.removed)}` : ''))
const all = computed(() => (props.requirements ?? []).map((card) => ({ card, text: describe(card, props.now) })))
// shown are the rows below its name. What they take is in lines of text: its first
// row, its name, how it stands and what left it stand above.
const shown = computed(() => {
  const more = info.value?.requirementsLeftOut ?? 0
  if (props.room.whole) return { rows: all.value, more }
  const taken = (close.value ? 5.5 : 3.2) + (removed.value ? 1 : 0)
  const fit = Math.max(0, Math.floor((props.room.h - 16 - taken * props.room.line) / (props.room.line + 4)))
  const n = all.value.length + more > fit ? Math.max(0, Math.min(all.value.length, fit - 1)) : all.value.length
  return { rows: all.value.slice(0, n), more: n ? all.value.length + more - n : 0 }
})
</script>

<template>
  <MapPaper :id="card.id" :room="room" :middle="rows < 2" :class="close ? 'gap-y-2 p-3' : rows > 1 ? 'gap-y-0.5 px-2.5 py-2' : 'px-2.5'">
    <template #header>
      <!-- A narrow one says what changed before its state, which its dashed edge has too. -->
      <template v-if="rows > 1 && text.change && !wide"><MapSeal v-if="room.w > room.line * 8" kind="draft" :mark="text.mark" class="h-6" /><MapChange :change="text.change" /></template>
      <MapHead v-else-if="rows > 1" :face="{ card, text, step }" :links="close ? room : undefined" seal><MapChange v-if="text.change" :change="text.change" /></MapHead>
      <span v-else class="flex min-w-0 items-center text-map font-medium" :style="{ height: `${room.h}px` }"><MapSeal v-if="room.w > room.line * 5" kind="draft" :mark="text.mark" class="me-1.5 h-[min(1.25rem,80%)]" /><MapMark v-else :mark="text.mark" class="me-1 text-map-note text-(--word)" /><span class="truncate">{{ card.title }}</span></span>
    </template>
    <span v-if="rows > 1" class="font-medium [overflow-wrap:anywhere]" :class="[room.whole ? '' : rows > 3 ? 'line-clamp-2' : 'line-clamp-1', step > 3 ? 'text-map-lead' : close ? 'text-map-title' : 'text-map']">{{ card.title }}</span>
    <span v-if="rows > 3" class="truncate text-map-note text-(--text-2)">{{ text.line }}</span>
    <span v-if="removed && rows > 4" class="text-map-note text-(--text-2) [overflow-wrap:anywhere]" :class="!room.whole && 'line-clamp-1'" data-map-removed>{{ removed }}</span>
    <ul v-if="shown.rows.length" class="m-0 flex list-none flex-col gap-1 p-0 text-map" data-map-requirements>
      <li v-for="r in shown.rows" :key="r.card.id" class="flex min-w-0 items-center gap-1.5">
        <MapSeal kind="requirement" :mark="r.text.mark" class="h-4" />
        <span class="shrink-0 font-mono text-map-note text-(--text-2)">{{ r.text.ref }}</span>
        <span class="min-w-0" :class="room.whole ? '[overflow-wrap:anywhere]' : 'truncate'">{{ r.card.title }}</span>
        <MapChange v-if="r.text.change" class="ms-auto" :change="r.text.change" />
      </li>
      <li v-if="shown.more" class="text-map-note text-(--text-2)">and {{ shown.more }} more</li>
    </ul>
  </MapPaper>
</template>

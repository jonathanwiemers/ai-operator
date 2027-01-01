<script setup lang="ts">
// A plan on the live map: a sheet with a dashed edge, since it is no milestone
// yet. Its own text stands on top of its drafts (head) while they are large enough
// to see; else it is a card like the others.
import { computed } from 'vue'
import { inboxReason } from '../inboxRoute'
import { capital } from '../workState'
import { bandHolds, closeUp, lines, needsIn, rem, type Face } from './face'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapLinks from './MapLinks.vue'
import MapCardNeeds from './MapCardNeeds.vue'
import MapMark from './MapMark.vue'
import MapPaper from './MapPaper.vue'
import MapSeal from './MapSeal.vue'

const props = defineProps<Face>()
const top = computed(() => (props.head === undefined || props.alone ? null : { ...props.room, h: Math.floor(props.room.w * props.head) - 4 }))
// under is how many lines fit below the first row on top of the drafts. Without one, as
// on a phone, the name stands in that row, and the seal alone says the state.
const under = computed(() => (top.value ? lines(top.value, 34) : 0))
const linked = computed(() => props.step > 2 && bandHolds(props.room.w, props.head!, rem()))
const close = computed(() => closeUp(props))
const needs = computed(() => props.card.needs ?? [])
const rows = computed(() => lines(props.room, 12))
// asks is what it needs from its owner, and for which plan.
const asks = computed(() => (!close.value && rows.value > 1 && needs.value[0] ? `${capital(inboxReason(needs.value[0]))}: ${props.card.title}` : ''))
</script>

<template>
  <div v-if="top" class="absolute inset-x-0 top-0 flex flex-col gap-y-0.5 overflow-clip px-3 pt-1.5 *:shrink-0" :style="{ height: `${top.h}px` }" data-map-band>
    <div class="flex min-w-0 items-center gap-2">
      <template v-if="!under">
        <MapSeal kind="plan" :mark="text.mark" class="h-6" />
        <span class="min-w-0 flex-1 truncate text-map font-medium">{{ card.title }}</span>
        <span v-if="linked" class="flex shrink-0 items-center gap-1.5"><MapLinks :card="card" :step="step" :room="room" /></span>
      </template>
      <MapHead v-else :face="{ card, text, step }" :links="linked ? room : undefined" seal><MapCardNeeds v-if="needs.length && room.w > 640" :card="card" :needs="needs" :most="1" class="flex-nowrap!" /></MapHead>
    </div>
    <span v-if="under" class="truncate font-medium" :class="under > 1 ? 'text-map-title' : 'text-map'">{{ card.title }}</span>
    <span v-if="under > 2" class="truncate text-map-note text-(--text-2)">{{ text.line }}</span>
  </div>
  <MapPaper v-else :id="card.id" :room="room" :fill="head !== undefined" :middle="rows < 2" :class="close ? 'gap-y-2 p-3' : rows > 1 ? 'gap-y-0.5 px-2.5 py-2' : 'px-2.5'">
    <template #header>
      <template v-if="asks"><MapSeal kind="plan" :mark="text.mark" class="h-6" /><span class="line-clamp-2 min-w-0 text-meta leading-tight font-medium [overflow-wrap:anywhere]">{{ asks }}</span></template>
      <MapHead v-else-if="rows > 1" :face="{ card, text, step }" :links="close ? room : undefined" seal />
      <span v-else class="flex min-w-0 items-center text-map font-medium" :style="{ height: `${room.h}px` }"><MapSeal v-if="room.w > room.line * 5" kind="plan" :mark="text.mark" class="me-1.5 h-[min(1.25rem,80%)]" /><MapMark v-else :mark="text.mark" class="me-1 text-map-note text-(--word)" /><span class="truncate">{{ card.title }}</span></span>
    </template>
    <MapCardNeeds v-if="close && needs.length" :card="card" :needs="needs" :most="needsIn(room)" spare />
    <span v-if="!asks && rows > 1" class="font-medium [overflow-wrap:anywhere]" :class="[rows > 3 ? 'line-clamp-2' : 'line-clamp-1', step > 3 ? 'text-map-lead' : close ? 'text-map-title' : 'text-map']">{{ card.title }}</span>
    <span v-if="rows > 4 && !asks" class="truncate text-map-note text-(--text-2)">{{ text.line }}</span>
    <template v-if="close" #footer><MapFacts :face="{ card, text, room, now, connected }" :taken="needs.length ? 7 : 5" /></template>
  </MapPaper>
</template>

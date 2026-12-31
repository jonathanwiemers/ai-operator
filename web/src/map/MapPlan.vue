<script setup lang="ts">
// A plan on the live map: a sheet with a dashed edge, since it is no milestone
// yet.
import { computed } from 'vue'
import { inboxReason } from '../inboxRoute'
import { capital } from '../workState'
import { closeUp, lines, needsIn, type Face } from './face'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapCardNeeds from './MapCardNeeds.vue'
import MapMark from './MapMark.vue'
import MapPaper from './MapPaper.vue'
import MapSeal from './MapSeal.vue'

const props = defineProps<Face>()
const close = computed(() => closeUp(props))
const needs = computed(() => props.card.needs ?? [])
const rows = computed(() => lines(props.room, 12))
// asks is what it needs from its owner, and for which plan.
const asks = computed(() => (!close.value && rows.value > 1 && needs.value[0] ? `${capital(inboxReason(needs.value[0]))}: ${props.card.title}` : ''))
</script>

<template>
  <MapPaper :id="card.id" :room="room" :middle="rows < 2" :class="close ? 'gap-y-2 p-3' : rows > 1 ? 'gap-y-0.5 px-2.5 py-2' : 'px-2.5'">
    <template #header>
      <template v-if="asks"><MapSeal kind="plan" :mark="text.mark" class="h-6" /><span class="line-clamp-2 min-w-0 text-meta leading-tight font-medium [overflow-wrap:anywhere]">{{ asks }}</span></template>
      <MapHead v-else-if="rows > 1" :face="{ card, text, step }" :links="close ? room : undefined" seal />
      <span v-else class="flex min-w-0 items-center text-map font-medium" :style="{ height: `${room.h}px` }"><MapSeal v-if="room.w > room.line * 5" kind="plan" :mark="text.mark" class="me-1.5 h-[min(1.25rem,80%)]" /><MapMark v-else :mark="text.mark" class="me-1 text-map-note text-(--word)" /><span class="truncate">{{ card.title }}</span></span>
    </template>
    <MapCardNeeds v-if="close && needs.length" :card="card" :needs="needs" :most="needsIn(room)" />
    <span v-if="!asks && rows > 1" class="font-medium [overflow-wrap:anywhere]" :class="[rows > 3 ? 'line-clamp-2' : 'line-clamp-1', step > 3 ? 'text-map-lead' : close ? 'text-map-title' : 'text-map']">{{ card.title }}</span>
    <span v-if="rows > 4 && !asks" class="truncate text-map-note text-(--text-2)">{{ text.line }}</span>
    <template v-if="close" #footer><MapFacts :face="{ card, text, room, now, connected }" :taken="needs.length ? 7 : 5" /></template>
  </MapPaper>
</template>

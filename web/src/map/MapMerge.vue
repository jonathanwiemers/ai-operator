<script setup lang="ts">
// A merge request on the live map: a small slip of paper beside its milestone,
// with a plate in the colour of its pipeline, its number and what CI says. What
// it says is all here: a header, a body and a footer.
import { computed } from 'vue'
import { closeUp, fitting, footOf, lines, needsIn, type Face } from './face'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapCardNeeds from './MapCardNeeds.vue'
import MapMark from './MapMark.vue'
import MapPaper from './MapPaper.vue'
import MapSeal from './MapSeal.vue'

const props = defineProps<Face>()
const close = computed(() => closeUp(props))
const needs = computed(() => props.card.needs ?? [])
const rows = computed(() => lines(props.room, props.of ? 4 : 10))
// whose is the issue it belongs to, where no line says so: below its number, or
// in its place in a low one.
const whose = computed(() => (props.of ? `of ${props.of}` : ''))
// Close up the foot has a way to that issue, where there is room for one.
const taken = computed(() => (needs.value.length ? 7 : 5))
const told = computed(() => footOf(props, taken.value).linked.some((c) => c.cards.some((o) => o.kind === 'issue')))
// plate: its seal has room beside all its rows. Else it stands in the first one.
const plate = computed(() => !close.value && rows.value > 1 && props.room.w > props.room.line * 6.5)
// word is the state in a row of its own; without room for it whole its sign
// stands beside the number.
const word = computed(() => (rows.value > (whose.value ? 2 : 1) ? fitting([props.text.word], props.room.w - (plate.value ? 50 : 20), props.room.line) : ''))
</script>

<template>
  <MapPaper :id="card.id" :room="room" :fill="!close" :middle="!close" :class="close ? 'gap-y-2 p-3' : ['justify-center gap-y-0.5 py-1', plate ? 'ps-10 pe-2' : room.w > room.line * (whose && rows < 2 ? 5 : 4) ? 'px-2.5' : 'px-0.5']">
    <template #header><span v-if="!close && whose && rows < 2" class="flex min-w-0 items-center gap-0.5 font-mono text-map-note"><MapMark :mark="text.mark" class="text-(--word)" /><span class="truncate">{{ whose }}</span></span><template v-else><MapSeal v-if="plate" kind="mergeRequest" :mark="text.mark" class="absolute! inset-y-0 left-2 my-auto h-6" /><MapSeal v-else-if="!close && room.w > room.line * 5" kind="mergeRequest" :mark="text.mark" class="h-4" /><MapHead :face="{ card, text, step }" :links="close ? room : undefined" :bare="!close && (!!word || room.w > room.line * 5)" :seal="close" /></template></template>
    <template v-if="close">
      <MapCardNeeds v-if="needs.length" :card="card" :needs="needs" :most="needsIn(room)" spare />
      <span class="line-clamp-2 font-medium [overflow-wrap:anywhere]" :class="step > 3 ? 'text-map-lead' : 'text-map-title'">{{ card.title }}</span>
      <span v-if="(whose && !told) || text.line" class="truncate text-map text-(--text-2)">{{ [whose && !told && `Of ${of}`, text.line].filter(Boolean).join(' · ') }}</span>
    </template>
    <template v-else-if="!whose || rows > 1">
      <span v-if="whose" class="truncate font-mono text-map-note" :class="room.w <= room.line * 5 && 'ps-0.5'">{{ whose }}</span>
      <span v-if="word" class="truncate text-map text-(--word)">{{ word }}</span>
      <span v-if="rows > (whose ? 4 : 3)" class="text-map text-(--text-2) [overflow-wrap:anywhere]" :class="rows > 4 ? 'line-clamp-2' : 'line-clamp-1'">{{ card.title }}</span>
      <span v-if="rows > 5 && text.line" class="truncate text-map-note text-(--text-2)">{{ text.line }}</span>
    </template>
    <template v-if="close" #footer><MapFacts :face="{ card, text, room, now, connected }" :taken="taken" /></template>
  </MapPaper>
</template>

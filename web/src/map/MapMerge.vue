<script setup lang="ts">
// A merge request on the live map: a small tile beside its milestone with its
// number and its pipeline. What it says is all here: a header, a body and a
// footer.
import UIcon from '@nuxt/ui/components/Icon.vue'
import { computed } from 'vue'
import { markOf } from './describe'
import { closeUp, fitting, footOf, lines, markText, needsIn, type Face } from './face'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapCardNeeds from './MapCardNeeds.vue'
import MapPaper from './MapPaper.vue'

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
// word is the state in a row of its own; without room for it whole its sign
// stands beside the number.
const word = computed(() => (rows.value > (whose.value ? 2 : 1) ? fitting(needs.value.length ? ['Needs you'] : [props.text.word, props.text.word.replace('Pipeline:', 'CI:')], props.room.w - 20, props.room.line) : ''))
</script>

<template>
  <MapPaper :id="card.id" :room="room" :fill="!close" :middle="!close" :class="close ? 'gap-y-2 py-3 ps-4 pe-3' : ['justify-center gap-y-0.5 py-1', room.w > room.line * 4 ? 'px-2.5' : 'px-0.5']">
    <template #header><span v-if="!close && whose && rows < 2" class="font-mono text-map-note">{{ whose }}</span><template v-else><UIcon v-if="!close && room.w > room.line * 5" name="i-lucide-git-pull-request" class="size-3.5 shrink-0 text-(--text-2)" /><MapHead :face="{ card, text, step }" :links="close ? room : undefined" :bare="!close && !!word" /></template></template>
    <template v-if="close">
      <MapCardNeeds v-if="needs.length" :card="card" :needs="needs" :most="needsIn(room)" />
      <span class="line-clamp-2 font-medium [overflow-wrap:anywhere]" :class="step > 3 ? 'text-map-lead' : 'text-map-title'">{{ card.title }}</span>
      <span v-if="(whose && !told) || text.line" class="truncate text-map text-(--text-2)">{{ [whose && !told && `Of ${of}`, text.line].filter(Boolean).join(' · ') }}</span>
    </template>
    <template v-else-if="!whose || rows > 1">
      <span v-if="whose" class="truncate font-mono text-map-note" :class="room.w <= room.line * 5 && 'ps-0.5'">{{ whose }}</span>
      <span v-if="word" class="truncate text-map" :class="markText[markOf(card, text.tone)]">{{ word }}</span>
      <span v-if="rows > (whose ? 4 : 3)" class="text-map text-(--text-2) [overflow-wrap:anywhere]" :class="rows > 4 ? 'line-clamp-2' : 'line-clamp-1'">{{ card.title }}</span>
      <span v-if="rows > 5 && text.line" class="truncate text-map-note text-(--text-2)">{{ text.line }}</span>
    </template>
    <template v-if="close" #footer><MapFacts :face="{ card, text, room, now, connected }" :taken="taken" /></template>
  </MapPaper>
</template>

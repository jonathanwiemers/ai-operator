<script setup lang="ts">
// An issue on the live map: a tile with its number and its title, or among many
// a line. Close up a card says all of it.
import { computed } from 'vue'
import { markOf, workOf } from './describe'
import { closeUp, needsIn, type Face } from './face'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapMark from './MapMark.vue'
import MapCardNeeds from './MapCardNeeds.vue'
import MapPaper from './MapPaper.vue'

const props = defineProps<Face>()
const work = computed(() => workOf(props.agent, props.now))
const needs = computed(() => props.card.needs ?? [])
const asks = computed(() => props.text.tone === 'warning')
const mark = computed(() => markOf(props.card, props.text.tone))
const close = computed(() => closeUp(props))
const info = computed(() => props.card.issueInfo)
const mergeRequest = computed(() => (info.value?.mergeRequestIID ? `!${info.value.mergeRequestIID}` : ''))
const facts = computed(() => ({ ...props.text, facts: needs.value.length ? props.text.facts.slice(0, -1) : props.text.facts }))
// rows is how many lines of text a tile has room for: its number, its title on
// up to two, and what happens. In a low and wide one that stands in the first.
const rows = computed(() => Math.max(1, 1 + Math.floor((props.room.h - 6 - props.room.line * 0.9) / props.room.line)))
const flat = computed(() => rows.value < 2)
// narrow: just wide enough for the number, also when it gets narrower on the way.
const narrow = computed(() => props.room.w < props.room.line * 5.5)
const says = computed(() => {
  const all = needs.value[0]?.title || work.value.doing || props.text.line
  return mark.value === 'run' || asks.value || mark.value === 'fail' ? all : ''
})
</script>

<template>
  <!-- One row: its sign, the number, the title. -->
  <MapPaper v-if="!close && (form === 'line' || flat)" :id="card.id" :room="room" middle :class="narrow ? 'px-px' : 'px-2'">
    <template #header>
      <span class="flex w-full items-center" :class="narrow ? 'gap-0.5' : 'gap-1'" :style="{ height: `${form === 'line' ? Math.min(room.h, Math.max(24, room.line)) : room.h}px` }">
        <MapMark v-if="mark !== 'wait'" :mark="mark" class="text-map-note" />
        <span class="shrink-0 font-mono text-map-note">{{ text.ref }}</span>
        <template v-if="room.w >= room.line * 7.5">
          <span class="min-w-0 truncate ps-1 font-medium" :class="form === 'line' ? 'text-map' : 'text-meta'">{{ card.title }}</span>
          <span v-if="mergeRequest && room.w >= 280" class="ms-auto shrink-0 font-mono text-map-note">{{ mergeRequest }}</span>
        </template>
      </span>
    </template>
  </MapPaper>

  <MapPaper v-else-if="!close" :id="card.id" :room="room" fill :class="[narrow ? 'px-0.5' : 'px-2.5', rows > 3 ? 'py-1.5' : 'pt-1']">
    <template #header>
      <span class="flex min-w-0 items-center text-map-note" :class="narrow ? 'gap-0.5' : 'gap-1.5'"><MapMark v-if="mark !== 'wait'" :mark="mark" /><span class="shrink-0 font-mono">{{ text.ref }}</span><span v-if="says && rows < 4 && room.w >= 220" class="truncate">{{ says }}</span></span>
    </template>
    <span class="font-medium [overflow-wrap:anywhere]" :class="[rows > 2 ? 'line-clamp-2' : 'truncate', rows > 5 && room.w >= 200 ? 'text-map-lead' : rows > 4 && room.w >= 150 ? 'text-map-title' : 'text-meta leading-tight']">{{ card.title }}</span>
    <span v-if="says && rows > 3" class="mt-0.5 truncate text-map-note">{{ says }}</span>
  </MapPaper>

  <MapPaper v-else :id="card.id" :room="room" class="gap-y-2 py-3 ps-4 pe-3">
    <template #header><MapHead :face="{ card, text, step }" :links="room" /></template>
    <MapCardNeeds v-if="needs.length" :needs="needs" :most="needsIn(room)" />
    <span class="line-clamp-2 font-medium [overflow-wrap:anywhere]" :class="step > 3 ? 'text-map-lead' : 'text-map-title'">{{ card.title }}</span>
    <span class="line-clamp-2 text-map text-(--text-2) [overflow-wrap:anywhere]">
      <template v-if="work.doing"><span class="text-(--text)">Now:</span> {{ work.doing }}</template><template v-else>{{ text.line }}</template>
      <template v-if="work.time"> · {{ work.time }}</template>
    </span>
    <template #footer><MapFacts :face="{ card, text: facts, room: room, now, connected }" :taken="needs.length ? 7 : 5" /></template>
  </MapPaper>
</template>

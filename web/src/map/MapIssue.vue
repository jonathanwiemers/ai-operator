<script setup lang="ts">
// An issue on the live map: a tile with its number and its title, or among many
// a line. Close up a card says all of it.
import { computed } from 'vue'
import { asksFor, markOf, waitsFor, workOf } from './describe'
import { closeUp, fitting, needsIn, tileText, type Face } from './face'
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
// held: its sign shows although it only waits.
const held = computed(() => !!info.value?.hold && !asks.value && props.card.state !== 'done')
const sign = computed(() => (mark.value !== 'wait' || held.value ? (held.value && mark.value === 'wait' ? 'pause' : mark.value) : undefined))
const mergeRequest = computed(() => (info.value?.mergeRequestIID ? `!${info.value.mergeRequestIID}` : ''))
const facts = computed(() => ({ ...props.text, facts: needs.value.length ? props.text.facts.slice(0, -1) : props.text.facts }))
// rows is how many lines of text a tile has room for: its number, its title on
// up to three, and what happens. In a low and wide one that stands in the first.
const rows = computed(() => Math.max(1, 1 + Math.floor(props.room.h / props.room.line - 1.27)))
const flat = computed(() => rows.value < 2)
// narrow: just wide enough for the number, also when it gets narrower on the way.
const narrow = computed(() => props.room.w < props.room.line * 5.5)
const says = computed(() => {
  const all = needs.value.length ? asksFor(needs.value[0]!, props.card) : work.value.doing || props.text.line
  if (mark.value === 'run' || asks.value || mark.value === 'fail') return all
  return waitsFor(props.card, props.text)
})
// type is how large its name is and how many lines the two get.
const type = computed(() => tileText(props.card.title, says.value, props.room, asks.value ? 2 : 1))
// aside is what it says at the end of a single row, beside its title.
const aside = computed(() => fitting([says.value, held.value ? 'Held' : ''], props.room.w * 0.4, props.room.line))
// beside is what it says next to its number, in a tile without a line for it:
// cut where there is much room, else only whole.
const beside = computed(() => (type.value.note ? '' : props.room.w >= 220 ? says.value : fitting([says.value, held.value ? 'Held' : ''], props.room.w - 26 - (props.text.ref.length * 0.4 + 1.4) * props.room.line, props.room.line)))
</script>

<template>
  <!-- One row: its sign, the number, the title. -->
  <MapPaper v-if="!close && (form === 'line' || flat)" :id="card.id" :room="room" middle :class="narrow ? 'px-px' : 'px-2'">
    <template #header>
      <span class="flex w-full items-center" :class="narrow ? 'gap-0.5' : 'gap-1'" :style="{ height: `${form === 'line' ? Math.min(room.h, Math.max(24, room.line)) : room.h}px` }">
        <MapMark v-if="sign" :mark="sign" class="text-map-note" />
        <span class="shrink-0 font-mono text-map-note">{{ text.ref }}</span>
        <template v-if="room.w >= room.line * 7.5">
          <span class="min-w-0 truncate ps-1 font-medium" :class="form === 'line' ? 'text-map' : 'text-meta'">{{ card.title }}</span>
          <span v-if="mergeRequest && room.w >= 280" class="ms-auto shrink-0 font-mono text-map-note">{{ mergeRequest }}</span>
          <span v-else-if="aside" class="ms-auto shrink-0 text-map-note">{{ aside }}</span>
        </template>
      </span>
    </template>
  </MapPaper>

  <MapPaper v-else-if="!close" :id="card.id" :room="room" fill :class="narrow ? 'px-0.5' : 'px-2.5'" :style="{ paddingTop: `${room.line * (0.25 + type.air * 0.375)}px`, paddingBottom: `${room.line * type.air * 0.625}px`, rowGap: `${room.line * type.air * 0.125}px` }">
    <template #header>
      <span class="flex min-w-0 items-center text-map-note" :class="narrow ? 'gap-0.5' : 'gap-1.5'"><MapMark v-if="sign" :mark="sign" /><span class="shrink-0 font-mono">{{ text.ref }}</span><span v-if="beside" class="truncate">{{ beside }}</span></span>
    </template>
    <span class="line-clamp-(--lines) font-medium [overflow-wrap:anywhere]" :class="type.name" :style="{ '--lines': type.lines }" data-map-name>{{ card.title }}</span>
    <span v-if="type.note" class="mt-0.5 line-clamp-(--lines) [overflow-wrap:anywhere]" :class="type.large ? 'text-map' : 'text-map-note'" :style="{ '--lines': type.note }" data-map-note>{{ says }}</span>
  </MapPaper>

  <MapPaper v-else :id="card.id" :room="room" class="gap-y-2 py-3 ps-4 pe-3">
    <template #header><MapHead :face="{ card, text, step }" :links="room" /></template>
    <MapCardNeeds v-if="needs.length" :card="card" :needs="needs" :most="needsIn(room)" />
    <span class="line-clamp-2 font-medium [overflow-wrap:anywhere]" :class="step > 3 ? 'text-map-lead' : 'text-map-title'">{{ card.title }}</span>
    <span class="line-clamp-2 text-map text-(--text-2) [overflow-wrap:anywhere]">
      <template v-if="work.doing"><span class="text-(--text)">Now:</span> {{ work.doing }}</template><template v-else>{{ text.line }}</template>
      <template v-if="work.time"> · {{ work.time }}</template>
    </span>
    <template #footer><MapFacts :face="{ card, text: facts, room: room, now, connected }" :taken="needs.length ? 7 : 5" /></template>
  </MapPaper>
</template>

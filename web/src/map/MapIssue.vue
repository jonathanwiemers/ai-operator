<script setup lang="ts">
// An issue on the live map. Its form is that of its place in the milestone: a
// card with what happens now for one in work, a ticket for one that waits, a
// line for one that is merged. Close up they all say the same.
import { computed } from 'vue'
import { relTime } from '../format'
import { markOf, workOf } from './describe'
import { closeUp, fitting, lines, needsIn, type Face } from './face'
import MapFacts from './MapFacts.vue'
import MapHead from './MapHead.vue'
import MapLinks from './MapLinks.vue'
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
// The needs are the buttons of a card close up.
const question = computed(() => (narrow.value && asks.value ? fitting(['Needs you'], props.room.w - 20, props.room.line) : needs.value[0]?.title || props.card.title))
const facts = computed(() => ({ ...props.text, facts: needs.value.length ? props.text.facts.slice(0, -1) : props.text.facts }))
// stacked: there is room for more than one row. under is how many lines fit
// below the first one.
const stacked = computed(() => props.room.h >= props.room.line * 2 + 4)
const three = computed(() => props.room.h >= props.room.line * 3.3)
// narrow: a ticket too narrow for a word beside its number.
const narrow = computed(() => props.room.w < 160)
// after is a ticket's last row; the title takes the others below the number.
const after = computed(() => three.value && !narrow.value && !asks.value && !!props.text.line)
const clamp = computed(() => ['line-clamp-1', 'line-clamp-2', 'line-clamp-3'][Math.min(2, Math.max(0, lines(props.room, 14 + props.room.line * 0.9) - (after.value ? 2 : 1)))])
const under = computed(() => lines(props.room, 32))
</script>

<template>
  <!-- One line: a check, the number, the title and the merge request. -->
  <MapPaper v-if="form === 'line' && !close" :id="card.id" :room="room" middle class="px-0.5">
    <template #header>
      <span class="flex w-full items-center gap-1" :style="{ height: `${Math.min(room.h, Math.max(24, room.line))}px` }">
        <MapMark :mark="mark" class="text-map-note" :class="mark === 'done' ? 'text-(--tone-success-fg)' : 'text-(--text-2)'" />
        <span class="shrink-0 font-mono text-map-note text-(--text-2)">{{ text.ref }}</span>
        <template v-if="room.w >= 200">
          <span class="min-w-0 truncate ps-0.5 text-map-note">{{ card.title }}</span>
          <span v-if="room.w >= 440 && info?.mergedAt" class="ms-auto shrink-0 text-map-note text-(--text-2)">{{ relTime(info.mergedAt, now) }}</span>
          <span v-if="mergeRequest" class="shrink-0 font-mono text-map-note text-(--text-2)" :class="!(room.w >= 440 && info?.mergedAt) && 'ms-auto'">{{ mergeRequest }}</span>
          <span v-if="current && step > 2" class="flex shrink-0 gap-1.5"><MapLinks :card="card" :step="step" :room="room" /></span>
        </template>
      </span>
    </template>
  </MapPaper>

  <!-- A ticket: the number, then the title. -->
  <MapPaper v-else-if="form === 'ticket' && !close" :id="card.id" :room="room" :middle="!stacked" :class="three ? 'gap-y-0.5 px-2.5 py-1.5' : stacked ? 'px-2.5 py-0.5' : 'px-2'">
    <template #header>
      <template v-if="stacked">
        <MapHead :face="{ card, text, step }" :solid="asks" :bare="narrow || (!asks && text.word === 'Waiting')">
          <MapMark v-if="narrow && asks" mark="needs" class="text-map" />
          <span v-if="!asks && !three && !narrow && text.line" class="truncate text-map-note text-(--text-2)">{{ text.line }}</span>
        </MapHead>
      </template>
      <span v-else class="flex w-full items-center gap-1.5" :style="{ height: `${room.h}px` }">
        <MapMark v-if="asks" mark="needs" class="text-map" />
        <span class="shrink-0 font-mono text-map-note" :class="!asks && 'text-(--text-2)'">{{ text.ref }}</span>
        <span v-if="room.w >= 90" class="min-w-0 truncate text-map">{{ card.title }}</span>
      </span>
    </template>
    <span v-if="stacked && question" class="text-map [overflow-wrap:anywhere]" :class="clamp">{{ question }}</span>
    <span v-if="after" class="truncate text-map-note text-(--text-2)">{{ text.line }}</span>
  </MapPaper>

  <!-- In work: what happens now. -->
  <MapPaper v-else-if="!close" :id="card.id" :room="room" :middle="!stacked" :class="stacked ? 'gap-y-0.5 py-1.5 ps-3.5 pe-3' : 'ps-2.5 pe-2'">
    <template #header>
      <MapHead v-if="stacked" :face="{ card, text, step }" />
      <span v-else class="flex w-full items-center gap-1.5" :style="{ height: `${room.h}px` }">
        <span class="shrink-0 font-mono text-map-note text-(--text-2)">{{ text.ref }}</span>
        <span class="min-w-0 truncate text-map">{{ card.title }}</span>
      </span>
    </template>
    <span v-if="stacked" class="text-map-title font-medium [overflow-wrap:anywhere]" :class="under > 4 ? 'line-clamp-2' : 'line-clamp-1'">{{ card.title }}</span>
    <span class="line-clamp-2 text-map text-(--text-2) [overflow-wrap:anywhere]">
      <template v-if="work.doing"><span class="text-(--text)">Now:</span> {{ work.doing }}</template><template v-else>{{ text.line }}</template>
    </span>
    <span v-if="work.time" class="truncate text-map-note text-(--text-2)">{{ work.time }}</span>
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
